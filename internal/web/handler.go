package web

import (
	"net/http"

	"webplugin/internal/plugins"
)

func NewHandler(manager *plugins.Manager, configs configStore, assets string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/plugins", catalogJSON(manager))
	mux.HandleFunc("GET /api/plugins/events", catalogEvents(manager))
	registerConfig(mux, manager, configs)
	mux.HandleFunc("GET /plugins/{id}/{revision}/ui/{path...}", func(w http.ResponseWriter, r *http.Request) {
		instance, release, ok := manager.Acquire(r.PathValue("id"), r.PathValue("revision"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		defer release()
		file, err := instance.OpenUI(r.PathValue("path"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	})
	mux.HandleFunc("/plugins/{id}/{revision}/api/{path...}", func(w http.ResponseWriter, r *http.Request) {
		instance, release, ok := manager.Acquire(r.PathValue("id"), r.PathValue("revision"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		defer release()
		instance.ServeAPI(w, r)
	})
	mux.HandleFunc("/plugins/", http.NotFound)
	files := http.FileServer(http.Dir(assets))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	return mux
}
