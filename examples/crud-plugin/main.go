package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	id, addr, ready := os.Getenv("PLUGIN_ID"), os.Getenv("PLUGIN_ADDR"), os.Getenv("PLUGIN_READY_FILE")
	if id == "" || addr == "" || ready == "" {
		return fmt.Errorf("start this backend through the WebPlugin host")
	}
	config, err := loadConfig()
	if err != nil {
		return configError(err)
	}
	notes, err := newMySQLNotes(config.mysql())
	if err != nil {
		return err
	}
	defer notes.Close()

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{
		Handler: handler(id, config, notes), ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := os.WriteFile(ready+".tmp", []byte(listener.Addr().String()), 0600); err != nil {
		return err
	}
	if err := os.Rename(ready+".tmp", ready); err != nil {
		return err
	}
	log.Printf("crud demo uses embedded database %s", config.target())
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	}()
	err = server.Serve(listener)
	stop()
	<-done
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func handler(id string, config dbConfig, notes noteStore) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Plugin-Id", id)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"host": config.Host, "port": config.Port, "database": config.Database, "tls": config.TLS,
		})
	})
	mux.HandleFunc("GET /notes", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()
		items, err := notes.List(ctx)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"notes": items})
	})
	mux.HandleFunc("POST /notes", func(w http.ResponseWriter, r *http.Request) {
		title, body, ok := readNote(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()
		item, err := notes.Create(ctx, title, body)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, item)
	})
	mux.HandleFunc("PUT /notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := noteID(w, r)
		if !ok {
			return
		}
		title, body, ok := readNote(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()
		item, found, err := notes.Update(ctx, id, title, body)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "记录不存在")
			return
		}
		writeJSON(w, http.StatusOK, item)
	})
	mux.HandleFunc("DELETE /notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := noteID(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()
		found, err := notes.Delete(ctx, id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "记录不存在")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func readNote(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "请求必须使用 application/json")
		return "", "", false
	}
	var input struct {
		Title *string `json:"title"`
		Body  *string `json:"body"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Title == nil || input.Body == nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "请求必须包含字符串类型的 title 和 body")
		return "", "", false
	}
	title, body, err := validateNote(*input.Title, *input.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", "", false
	}
	return title, body, true
}

func noteID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.PathValue("id")
	id, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != raw {
		writeError(w, http.StatusBadRequest, "记录编号无效")
		return 0, false
	}
	return int64(id), true
}

func writeStoreError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, context.DeadlineExceeded) {
		status = http.StatusGatewayTimeout
	}
	writeError(w, status, friendlyDBError(err))
}

func friendlyDBError(err error) string {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {
		case 1045:
			return "登录失败，请检查 dbconfig.json 中的账号、密码和访问来源"
		case 1044, 1049:
			return "无法使用 dbconfig.json 中的数据库，请检查库名和账号权限"
		case 1142, 1143:
			return "数据库账号权限不足，需要能创建并修改 notes 表"
		default:
			return fmt.Sprintf("MySQL 操作失败（错误码 %d）", mysqlErr.Number)
		}
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return "连接或操作超时，请检查 dbconfig.json 中的地址"
	}
	if errors.Is(err, mysql.ErrNoTLS) {
		return "TLS 连接失败，请检查数据库证书或在 dbconfig.json 中关闭 tls"
	}
	return "无法连接 dbconfig.json 中的数据库"
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
