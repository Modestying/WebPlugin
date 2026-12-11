package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedDatabaseConfig(t *testing.T) {
	config, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Host != "127.0.0.1" || config.Port != 3306 || config.Username != "crud_demo" ||
		config.Password != "crud-demo" || config.Database != "crud_demo" || config.TLS {
		t.Fatalf("unexpected embedded config: %+v", config)
	}
	settings := config.mysql()
	if settings.Addr != "127.0.0.1:3306" || settings.DBName != "crud_demo" || settings.TLSConfig != "" || settings.MultiStatements {
		t.Fatalf("MySQL settings were not derived from the embedded file: %+v", settings)
	}
	if _, err := parseConfig([]byte(`{"host":"[::1]","port":3306,"username":"crud_demo","password":"secret","database":"crud_demo","tls":true}`)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"host":"db.example:3306","port":3306,"username":"crud_demo","password":"x","database":"crud_demo","tls":false}`,
		`{"host":"127.0.0.1","port":3306,"username":"crud_demo","password":"x","database":"crud.demo","tls":false}`,
		`{"host":"127.0.0.1","port":3306,"username":"crud_demo","password":"x","database":"crud_demo","tls":false,"extra":true}`,
	} {
		if _, err := parseConfig([]byte(raw)); err == nil {
			t.Fatalf("accepted invalid embedded config %s", raw)
		}
	}
}

func TestValidateNote(t *testing.T) {
	title, body, err := validateNote("  第一条\t", "第一行\n第二行")
	if err != nil || title != "第一条" || body != "第一行\n第二行" {
		t.Fatalf("validateNote = %q, %q, %v", title, body, err)
	}
	if _, _, err := validateNote("", "内容"); err == nil {
		t.Fatal("accepted an empty title")
	}
	if _, _, err := validateNote("标题", "含有\x00控制字符"); err == nil {
		t.Fatal("accepted a control character")
	}
}

type fakeNotes struct {
	items []note
	err   error
}

func (f *fakeNotes) List(context.Context) ([]note, error) {
	return append([]note(nil), f.items...), f.err
}
func (f *fakeNotes) Create(_ context.Context, title, body string) (note, error) {
	if f.err != nil {
		return note{}, f.err
	}
	item := note{ID: int64(len(f.items) + 1), Title: title, Body: body}
	f.items = append(f.items, item)
	return item, nil
}
func (f *fakeNotes) Update(_ context.Context, id int64, title, body string) (note, bool, error) {
	for i := range f.items {
		if f.items[i].ID == id {
			f.items[i].Title, f.items[i].Body = title, body
			return f.items[i], true, f.err
		}
	}
	return note{}, false, f.err
}
func (f *fakeNotes) Delete(_ context.Context, id int64) (bool, error) {
	for i := range f.items {
		if f.items[i].ID == id {
			f.items = append(f.items[:i], f.items[i+1:]...)
			return true, f.err
		}
	}
	return false, f.err
}

func TestCRUDHTTP(t *testing.T) {
	store := &fakeNotes{}
	app := handler("crud", dbConfig{Host: "127.0.0.1", Port: 3306, Database: "crud_demo"}, store)
	server := httptest.NewServer(app)
	defer server.Close()
	client := server.Client()

	info, err := client.Get(server.URL + "/info")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(t, info, http.StatusOK)
	if strings.Contains(body, "crud-demo") || !strings.Contains(body, `"database":"crud_demo"`) {
		t.Fatalf("connection info leaked or omitted data: %s", body)
	}

	created := postJSON(t, client, server.URL+"/notes", `{"title":" 会议 ","body":"第一行\n第二行"}`, http.StatusCreated)
	if !strings.Contains(created, `"id":1`) || !strings.Contains(created, `"title":"会议"`) {
		t.Fatalf("create response: %s", created)
	}
	postJSON(t, client, server.URL+"/notes", `{"title":"标题","body":"内容","extra":1}`, http.StatusBadRequest)
	updated := putJSON(t, client, server.URL+"/notes/1", `{"title":"修订","body":""}`, http.StatusOK)
	if !strings.Contains(updated, `"title":"修订"`) {
		t.Fatalf("update response: %s", updated)
	}
	listed, err := client.Get(server.URL + "/notes")
	if err != nil {
		t.Fatal(err)
	}
	if body = readBody(t, listed, http.StatusOK); !strings.Contains(body, "修订") {
		t.Fatalf("list response: %s", body)
	}
	removed, err := http.NewRequest(http.MethodDelete, server.URL+"/notes/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(removed)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status %d", response.StatusCode)
	}
	missing, err := http.NewRequest(http.MethodDelete, server.URL+"/notes/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err = client.Do(missing)
	if err != nil {
		t.Fatal(err)
	}
	if body = readBody(t, response, http.StatusNotFound); !strings.Contains(body, "记录不存在") {
		t.Fatalf("missing delete response: %s", body)
	}

	store.err = errors.New("dial tcp: connection refused")
	failed, err := client.Get(server.URL + "/notes")
	if err != nil {
		t.Fatal(err)
	}
	if body = readBody(t, failed, http.StatusBadGateway); strings.Contains(body, "connection refused") || !strings.Contains(body, "无法连接") {
		t.Fatalf("database error was not masked: %s", body)
	}
}

func postJSON(t *testing.T, client *http.Client, url, payload string, status int) string {
	t.Helper()
	response, err := client.Post(url, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	return readBody(t, response, status)
}

func putJSON(t *testing.T, client *http.Client, url, payload string, status int) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodPut, url, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return readBody(t, response, status)
}

func readBody(t *testing.T, response *http.Response, status int) string {
	t.Helper()
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	if response.StatusCode != status {
		t.Fatalf("status %d, body %s", response.StatusCode, body)
	}
	return body
}
