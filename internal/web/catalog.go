package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"webplugin/internal/plugins"
)

func catalogJSON(manager *plugins.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		views, _, _ := manager.Snapshot()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(views)
	}
}

func catalogEvents(manager *plugins.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		controller := http.NewResponseController(w)
		send := func(message string) error {
			err := controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
			if _, err := fmt.Fprint(w, message); err != nil {
				return err
			}
			if err := controller.Flush(); err != nil {
				return err
			}
			_ = controller.SetWriteDeadline(time.Time{})
			return nil
		}
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			views, changed, closed := manager.Snapshot()
			if closed {
				return
			}
			data, err := json.Marshal(views)
			if err != nil || send("data: "+string(data)+"\n\n") != nil {
				return
			}
		wait:
			for {
				select {
				case <-r.Context().Done():
					return
				case <-changed:
					break wait
				case <-heartbeat.C:
					if send(": heartbeat\n\n") != nil {
						return
					}
				}
			}
		}
	}
}
