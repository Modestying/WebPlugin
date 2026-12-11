package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"webplugin/internal/pluginconfig"
	"webplugin/internal/plugins"
	"webplugin/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	assets := flag.String("web-dir", "web/dist", "built Vue host directory")
	pluginDir := flag.String("plugin-dir", "plugin", "plugin ZIP directory")
	configDB := flag.String("config-db", "data/plugin-config.db", "SQLite database for plugin settings")
	scanInterval := flag.Duration("scan-interval", 500*time.Millisecond, "plugin directory scan interval")
	flag.Parse()
	if info, err := os.Stat(filepath.Join(*assets, "index.html")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%s must contain a built index.html (run make build)", *assets)
	}

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	manager, err := plugins.NewManager(*pluginDir, *scanInterval)
	if err != nil {
		return fmt.Errorf("plugin directory: %w", err)
	}
	configs, err := pluginconfig.Open(*configDB)
	if err != nil {
		return fmt.Errorf("plugin configuration database: %w", err)
	}
	defer configs.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pluginsDone := make(chan struct{})
	go func() {
		defer close(pluginsDone)
		manager.Run(ctx)
	}()
	server := &http.Server{
		Handler:           web.NewHandler(manager, configs, *assets),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	}()
	log.Printf("WebPlugin listening on %s, watching %s, configuration database %s", listener.Addr(), *pluginDir, *configDB)
	err = server.Serve(listener)
	stop()
	<-shutdownDone
	<-pluginsDone
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
