package web_test

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"webplugin/internal/pluginconfig"
	"webplugin/internal/plugins"
	"webplugin/internal/web"
)

func TestMain(m *testing.M) {
	if root, ready := os.Getenv("WEBPLUGIN_INTEGRATION_ROOT"), os.Getenv("PLUGIN_READY_FILE"); root != "" && ready != "" {
		os.Exit(testBackend(root, ready))
	}
	os.Exit(m.Run())
}

func testBackend(root, ready string) int {
	version := os.Getenv("PLUGIN_VERSION")
	if version == "broken" {
		_ = os.WriteFile(filepath.Join(root, "broken-attempted"), nil, 0600)
		return 17
	}
	listener, err := net.Listen("tcp", os.Getenv("PLUGIN_ADDR"))
	if err != nil {
		return 18
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Plugin-Id", os.Getenv("PLUGIN_ID"))
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(payload{Version: version, PID: os.Getpid()})
	})
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, r.URL.Query().Get("q"))
		_, _ = io.Copy(w, r.Body)
	})
	mux.HandleFunc("GET /hold", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "begin")
		_ = http.NewResponseController(w).Flush()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if _, err := os.Stat(filepath.Join(root, "release")); err == nil {
					fmt.Fprintln(w, "done")
					return
				}
			}
		}
	})
	if err := os.WriteFile(ready+".tmp", []byte(listener.Addr().String()), 0600); err != nil {
		return 19
	}
	if err := os.Rename(ready+".tmp", ready); err != nil {
		return 20
	}
	_ = http.Serve(listener, mux)
	return 21
}

type payload struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

func TestHotPluginLifecycle(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	t.Setenv("WEBPLUGIN_INTEGRATION_ROOT", root)
	manager, err := plugins.NewManager(dir, 25*time.Millisecond)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	managerDone := make(chan struct{})
	go func() {
		defer close(managerDone)
		manager.Run(ctx)
	}()
	defer func() { cancel(); <-managerDone }()

	must(t, os.WriteFile(filepath.Join(root, "index.html"), []byte("host shell"), 0600))
	configs, err := pluginconfig.Open(filepath.Join(t.TempDir(), "plugin-config.db"))
	must(t, err)
	t.Cleanup(func() { _ = configs.Close() })
	server := httptest.NewServer(web.NewHandler(manager, configs, root))
	defer server.Close()
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Get(server.URL + "/")
	must(t, err)
	assertBody(t, response, http.StatusOK, "host shell")

	eventURL := server.URL + "/api/plugins/events"
	first, firstBody := subscribe(t, client, eventURL)
	defer firstBody.Close()
	if initial := nextCatalog(t, first); len(initial) != 0 {
		t.Fatalf("initial catalog: %+v", initial)
	}
	install(t, dir, "1.0.0")
	v1 := onlyPlugin(t, nextCatalog(t, first), "1.0.0")
	v1API := apiPrefix(server.URL, v1)
	response, err = client.Get(server.URL + v1.UIURL)
	must(t, err)
	assertBody(t, response, http.StatusOK, "<h1>Version 1.0.0</h1>")
	response, err = client.Post(v1API+"echo?q=query", "text/plain", strings.NewReader("request body"))
	must(t, err)
	assertBody(t, response, http.StatusOK, "query\nrequest body")
	old := readBackend(t, client, v1API)
	if old.Version != "1.0.0" {
		t.Fatalf("v1 API returned %+v", old)
	}

	bad := filepath.Join(dir, ".bad.tmp")
	must(t, os.WriteFile(bad, []byte("not a ZIP"), 0600))
	must(t, os.Rename(bad, filepath.Join(dir, "hello.zip")))
	time.Sleep(150 * time.Millisecond) // let the scanner observe the bad replacement
	if got := readBackend(t, client, v1API); got != old {
		t.Fatalf("corrupt ZIP interrupted v1: %+v", got)
	}
	install(t, dir, "broken")
	waitFor(t, "failed backend startup", func() bool {
		_, err := os.Stat(filepath.Join(root, "broken-attempted"))
		return err == nil
	})
	if got := readBackend(t, client, v1API); got != old {
		t.Fatalf("failed startup interrupted v1: %+v", got)
	}

	hold, err := client.Get(v1API + "hold")
	must(t, err)
	defer hold.Body.Close()
	held := bufio.NewReader(hold.Body)
	begin, err := held.ReadString('\n')
	must(t, err)
	if begin != "begin\n" {
		t.Fatalf("stream did not begin: %q", begin)
	}
	install(t, dir, "2.0.0")
	v2 := onlyPlugin(t, nextCatalog(t, first), "2.0.0")
	if v1.Revision == v2.Revision {
		t.Fatal("replacement did not change revision")
	}
	v2API := apiPrefix(server.URL, v2)
	response, err = client.Get(server.URL + v2.UIURL)
	must(t, err)
	assertBody(t, response, http.StatusOK, "<h1>Version 2.0.0</h1>")
	fresh := readBackend(t, client, v2API)
	if fresh.Version != "2.0.0" || fresh.PID == old.PID {
		t.Fatalf("v2 API returned %+v", fresh)
	}
	assertNotFound(t, client, v1API+"hello")
	assertNotFound(t, client, server.URL+v1.UIURL)
	must(t, syscall.Kill(old.PID, 0)) // old request is still in flight
	must(t, os.WriteFile(filepath.Join(root, "release"), nil, 0600))
	rest, err := io.ReadAll(held)
	must(t, err)
	if string(rest) != "done\n" {
		t.Fatalf("in-flight request did not drain: %q", rest)
	}
	waitForExit(t, old.PID)
	firstBody.Close()

	reconnected, reconnectBody := subscribe(t, client, eventURL)
	defer reconnectBody.Close()
	if got := onlyPlugin(t, nextCatalog(t, reconnected), "2.0.0"); got != v2 {
		t.Fatalf("reconnect returned %+v, want %+v", got, v2)
	}
	must(t, os.Remove(filepath.Join(dir, "hello.zip")))
	if final := nextCatalog(t, reconnected); len(final) != 0 {
		t.Fatalf("removed package still listed: %+v", final)
	}
	assertNotFound(t, client, v2API+"hello")
	assertNotFound(t, client, server.URL+v2.UIURL)
	response, err = client.Get(server.URL + "/api/plugins")
	must(t, err)
	assertBody(t, response, http.StatusOK, "[]\n")
	waitForExit(t, fresh.PID)
}

func install(t *testing.T, dir, version string) {
	t.Helper()
	tmp, err := os.CreateTemp(dir, ".package-*.tmp")
	must(t, err)
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	archive := zip.NewWriter(tmp)
	meta, err := archive.Create("manifest.json")
	must(t, err)
	must(t, json.NewEncoder(meta).Encode(plugins.Manifest{
		SchemaVersion: 1, ID: "hello", Name: "Hello", Version: version,
		UI: "ui/index.html", Backend: "bin/backend", OS: runtime.GOOS, Arch: runtime.GOARCH,
	}))
	ui, err := archive.Create("ui/index.html")
	must(t, err)
	_, err = fmt.Fprintf(ui, "<h1>Version %s</h1>", version)
	must(t, err)
	backend, err := archive.CreateHeader(&zip.FileHeader{Name: "bin/backend", Method: zip.Store})
	must(t, err)
	executable, err := os.Executable()
	must(t, err)
	source, err := os.Open(executable)
	must(t, err)
	defer source.Close()
	_, err = io.Copy(backend, source)
	must(t, err)
	must(t, archive.Close())
	must(t, tmp.Close())
	must(t, os.Rename(tmp.Name(), filepath.Join(dir, "hello.zip")))
}

func subscribe(t *testing.T, client *http.Client, url string) (*bufio.Reader, io.ReadCloser) {
	t.Helper()
	response, err := client.Get(url)
	must(t, err)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		response.Body.Close()
		t.Fatalf("invalid SSE response: %s", response.Status)
	}
	return bufio.NewReader(response.Body), response.Body
}

func nextCatalog(t *testing.T, stream *bufio.Reader) []plugins.View {
	t.Helper()
	for {
		line, err := stream.ReadString('\n')
		must(t, err)
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var catalog []plugins.View
			must(t, json.Unmarshal([]byte(data), &catalog))
			return catalog
		}
	}
}

func onlyPlugin(t *testing.T, views []plugins.View, version string) plugins.View {
	t.Helper()
	if len(views) != 1 || views[0].ID != "hello" || views[0].Version != version {
		t.Fatalf("catalog: %+v, want hello %s", views, version)
	}
	return views[0]
}

func apiPrefix(base string, view plugins.View) string {
	return base + "/plugins/" + view.ID + "/" + view.Revision + "/api/"
}

func readBackend(t *testing.T, client *http.Client, api string) payload {
	t.Helper()
	response, err := client.Get(api + "hello")
	must(t, err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("backend response: %s", response.Status)
	}
	var data payload
	must(t, json.NewDecoder(response.Body).Decode(&data))
	if data.PID <= 0 {
		t.Fatalf("backend did not report a PID: %+v", data)
	}
	return data
}

func assertBody(t *testing.T, response *http.Response, status int, body string) {
	t.Helper()
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	must(t, err)
	if response.StatusCode != status || string(raw) != body {
		t.Fatalf("response: %s %q, want %d %q", response.Status, raw, status, body)
	}
}

func assertNotFound(t *testing.T, client *http.Client, url string) {
	t.Helper()
	response, err := client.Get(url)
	must(t, err)
	assertBody(t, response, http.StatusNotFound, "404 page not found\n")
}

func waitForExit(t *testing.T, pid int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("process %d to exit", pid), func() bool {
		return syscall.Kill(pid, 0) == syscall.ESRCH
	})
}

func waitFor(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
