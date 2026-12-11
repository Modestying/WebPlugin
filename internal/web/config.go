package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"webplugin/internal/plugins"
)

type configStore interface {
	Get(ctx context.Context, id string) (map[string]string, error)
	Put(ctx context.Context, id string, values map[string]string) error
}

type configCatalog interface {
	ConfigFields(id string) ([]plugins.ConfigField, bool)
}

func registerConfig(mux *http.ServeMux, catalog configCatalog, store configStore) {
	mux.HandleFunc("GET /api/plugins/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		fields, installed := catalog.ConfigFields(r.PathValue("id"))
		if !installed || len(fields) == 0 {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		stored, err := store.Get(r.Context(), r.PathValue("id"))
		if err != nil {
			http.Error(w, "读取插件配置失败", http.StatusInternalServerError)
			return
		}
		visible := map[string]string{}
		for _, field := range fields {
			if value, ok := stored[field.Key]; ok {
				visible[field.Key] = value
			}
		}
		writeConfig(w, http.StatusOK, visible)
	})
	mux.HandleFunc("PUT /api/plugins/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		fields, installed := catalog.ConfigFields(r.PathValue("id"))
		if !installed || len(fields) == 0 {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		mediaType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
		if strings.TrimSpace(mediaType) != "application/json" {
			writeConfigError(w, http.StatusUnsupportedMediaType, "请求必须使用 application/json")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		decoder.DisallowUnknownFields()
		var input map[string]string
		if err := decoder.Decode(&input); err != nil || input == nil || decoder.Decode(new(any)) != io.EOF {
			writeConfigError(w, http.StatusBadRequest, "配置必须是字符串字段组成的 JSON 对象")
			return
		}
		values, err := plugins.NormalizeConfig(fields, input)
		if err != nil {
			writeConfigError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := store.Put(r.Context(), r.PathValue("id"), values); err != nil {
			writeConfigError(w, http.StatusInternalServerError, "保存插件配置失败")
			return
		}
		writeConfig(w, http.StatusOK, values)
	})
}

func writeConfig(w http.ResponseWriter, status int, values map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(values)
}

func writeConfigError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
