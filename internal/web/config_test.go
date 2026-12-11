package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"webplugin/internal/plugins"
)

type memoryConfig struct {
	mu        sync.Mutex
	rows      map[string]map[string]string
	installed map[string][]plugins.ConfigField
}

func (m *memoryConfig) ConfigFields(id string) ([]plugins.ConfigField, bool) {
	fields, ok := m.installed[id]
	return fields, ok
}

func (m *memoryConfig) Get(_ context.Context, id string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	values := map[string]string{}
	for key, value := range m.rows[id] {
		values[key] = value
	}
	return values, nil
}

func (m *memoryConfig) Put(_ context.Context, id string, values map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]map[string]string{}
	}
	copied := map[string]string{}
	for key, value := range values {
		copied[key] = value
	}
	m.rows[id] = copied
	return nil
}

func TestPluginConfigurationSurvivesRemoval(t *testing.T) {
	wechat := []plugins.ConfigField{
		{Key: "address", Label: "服务器地址", Type: "url", Required: true},
		{Key: "secret", Label: "密钥", Type: "secret", Required: true},
	}
	github := []plugins.ConfigField{
		{Key: "username", Label: "账号", Type: "text", Required: true},
		{Key: "password", Label: "密码", Type: "secret", Required: true},
	}
	state := &memoryConfig{installed: map[string][]plugins.ConfigField{"wechat": wechat, "github": github}}
	mux := http.NewServeMux()
	registerConfig(mux, state, state)
	server := httptest.NewServer(mux)
	defer server.Close()

	save := func(id, body string, status int) string {
		t.Helper()
		request, err := http.NewRequest(http.MethodPut, server.URL+"/api/plugins/"+id+"/config", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status {
			t.Fatalf("PUT %s: %d %s", id, response.StatusCode, raw)
		}
		return string(raw)
	}
	read := func(id string, status int) string {
		t.Helper()
		response, err := http.Get(server.URL + "/api/plugins/" + id + "/config")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s: %d %s", id, response.StatusCode, raw)
		}
		return string(raw)
	}

	if !strings.Contains(save("wechat", `{"address":"https://wechat.example","secret":"wx-secret"}`, http.StatusOK), `"secret":"wx-secret"`) {
		t.Fatal("saved WeChat configuration was not returned")
	}
	save("github", `{"username":"octocat","password":"github-secret"}`, http.StatusOK)
	save("wechat", `{"address":"ftp://wechat.example","secret":"replacement"}`, http.StatusBadRequest)
	if got := read("wechat", http.StatusOK); !strings.Contains(got, "wx-secret") || strings.Contains(got, "replacement") {
		t.Fatalf("invalid save changed the stored configuration: %s", got)
	}

	delete(state.installed, "wechat")
	read("wechat", http.StatusNotFound)
	stored, err := state.Get(context.Background(), "wechat")
	if err != nil || stored["secret"] != "wx-secret" {
		t.Fatalf("removing the plugin deleted its configuration: %#v, %v", stored, err)
	}
	if got := read("github", http.StatusOK); !strings.Contains(got, "octocat") || strings.Contains(got, "wx-secret") {
		t.Fatalf("GitHub configuration was affected: %s", got)
	}

	state.installed["wechat"] = wechat
	if got := read("wechat", http.StatusOK); !strings.Contains(got, `"address":"https://wechat.example"`) || !strings.Contains(got, `"secret":"wx-secret"`) {
		t.Fatalf("reinstalled plugin did not display its saved configuration: %s", got)
	}
}
