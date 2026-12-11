package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestConfig(t *testing.T) {
	input := queryInput{
		Host: "[::1]", Port: 3306, Username: "reader", Password: "pass:@/?",
		Database: "demo", Table: "当月`报表",
	}
	cfg, query, err := input.config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "[::1]:3306" || cfg.User != "reader" || cfg.Passwd != input.Password ||
		cfg.DBName != "demo" || cfg.TLSConfig != "true" || cfg.MultiStatements {
		t.Fatal("unexpected connection configuration")
	}
	if query != "SELECT * FROM `当月``报表` LIMIT 10" {
		t.Fatalf("unexpected statement: %q", query)
	}
	disabled := false
	input.TLS, input.Host = &disabled, "db.example.test"
	if cfg, _, err := input.config(); err != nil || cfg.TLSConfig != "" || cfg.Addr != "db.example.test:3306" {
		t.Fatal("expected an explicit non-TLS TCP connection to the supplied hostname")
	}
	for _, invalid := range []queryInput{
		{Host: "https://db.example.test", Port: 3306, Username: "reader", Database: "demo", Table: "records"},
		{Host: "db.example.test:3306", Port: 3306, Username: "reader", Database: "demo", Table: "records"},
		{Host: "127.0.0.1", Port: 65536, Username: "reader", Database: "demo", Table: "records"},
		{Host: "localhost", Port: 3306, Username: "reader", Database: "demo", Table: "demo.records"},
		{Host: "localhost", Port: 3306, Database: "demo", Table: "records"},
	} {
		if _, _, err := invalid.config(); err == nil {
			t.Errorf("accepted invalid settings: %+v", invalid)
		}
	}
}

func TestCellPreview(t *testing.T) {
	for _, tt := range []struct {
		input     string
		limit     int
		want      string
		truncated bool
	}{
		{"", 0, "", false},
		{"18446744073709551615", 32, "18446744073709551615", false},
		{"数据预览", 8, "数…", true},
		{"\x00\xff", 16, "0x00ff", false},
		{"\x00\xff\xfe\xfc", 7, "0x00…", true},
		{"a", 0, "…", true},
	} {
		got, truncated := cellPreview([]byte(tt.input), tt.limit)
		if got != tt.want || truncated != tt.truncated {
			t.Errorf("preview(%q, %d) = %q, %v; want %q, %v", tt.input, tt.limit, got, truncated, tt.want, tt.truncated)
		}
	}
}

func TestHandler(t *testing.T) {
	request := `{"host":"localhost","port":3306,"username":"reader","password":"sensitive","database":"demo","table":"records","tls":false}`
	emptyString := ""
	for _, tt := range []struct {
		name        string
		contentType string
		body        string
		queryErr    error
		called      bool
		code        int
		want        string
	}{
		{"success", "application/json", request, nil, true, http.StatusOK, `"rows":[[null,""]]`},
		{"wrong credentials", "application/json", request, &mysql.MySQLError{Number: 1045, Message: "sensitive"}, true, http.StatusBadGateway, "登录失败"},
		{"timeout", "application/json", request, context.DeadlineExceeded, true, http.StatusGatewayTimeout, "超时"},
		{"invalid table", "application/json", strings.Replace(request, `"records"`, `"demo.records"`, 1), nil, false, http.StatusBadRequest, "请分别填写"},
		{"trailing data", "application/json", request + "{}", nil, false, http.StatusBadRequest, "无效的查询请求"},
		{"oversized body", "application/json", strings.Repeat(" ", 16<<10) + request, nil, false, http.StatusBadRequest, "无效的查询请求"},
		{"wrong media type", "text/plain", request, nil, false, http.StatusUnsupportedMediaType, "application/json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			app := handler("database", func(ctx context.Context, cfg *mysql.Config, statement string) (queryResult, error) {
				called = true
				if _, ok := ctx.Deadline(); !ok ||
					cfg.Passwd != "sensitive" || statement != "SELECT * FROM `records` LIMIT 10" {
					return queryResult{}, errors.New("request was not translated correctly")
				}
				return queryResult{Columns: []string{"a", "b"}, Rows: [][]*string{{nil, &emptyString}}}, tt.queryErr
			})
			r := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", tt.contentType)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if called != tt.called || w.Code != tt.code || !strings.Contains(w.Body.String(), tt.want) ||
				strings.Contains(w.Body.String(), "sensitive") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("called=%v; response=%d %s", called, w.Code, w.Body)
			}
		})
	}
}
