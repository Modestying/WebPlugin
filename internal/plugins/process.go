package plugins

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type backend struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error // set before done is closed
	id   string
}

func startBackend(root, readyFile string, manifest Manifest) (*backend, error) {
	cmd := exec.Command(filepath.Join(root, filepath.FromSlash(manifest.Backend)))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"PLUGIN_ID="+manifest.ID,
		"PLUGIN_VERSION="+manifest.Version,
		"PLUGIN_ROOT="+root,
		"PLUGIN_ADDR=127.0.0.1:0",
		"PLUGIN_READY_FILE="+readyFile,
	)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	process := &backend{cmd: cmd, done: make(chan struct{}), id: manifest.ID}
	go func() {
		process.err = cmd.Wait()
		close(process.done)
	}()
	return process, nil
}

func (b *backend) waitHealthy(ctx context.Context, readyFile string) (*url.URL, error) {
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   350 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("backend did not become ready: %w", ctx.Err())
		case <-b.done:
			return nil, fmt.Errorf("backend exited before ready: %v", b.err)
		case <-ticker.C:
			data, err := os.ReadFile(readyFile)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			addr, err := netip.ParseAddrPort(strings.TrimSpace(string(data)))
			if err != nil || addr.Addr() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) || addr.Port() == 0 {
				return nil, fmt.Errorf("backend must report a 127.0.0.1 listen address with a nonzero port")
			}
			target := &url.URL{Scheme: "http", Host: addr.String()}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String()+"/healthz", nil)
			if err != nil {
				return nil, err
			}
			res, err := client.Do(req)
			if err == nil {
				res.Body.Close()
				if res.StatusCode == http.StatusOK && res.Header.Get("X-Plugin-Id") == b.id {
					return target, nil
				}
			}
		}
	}
}

func (b *backend) stop() {
	group := -b.cmd.Process.Pid
	_ = syscall.Kill(group, syscall.SIGTERM)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-b.done:
	case <-timer.C:
	}
	// Also terminate any subprocesses left behind after the group leader exited.
	_ = syscall.Kill(group, syscall.SIGKILL)
	<-b.done
}

func makeProxy(target *url.URL, prefix string) (http.Handler, *http.Transport) {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
			req.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Plugin API unavailable", http.StatusBadGateway)
		},
	}
	return http.StripPrefix(prefix, proxy), transport
}
