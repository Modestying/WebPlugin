package pluginconfig

import (
	"context"
	"path/filepath"
	"testing"
)

func TestConfigurationSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "plugin-config.db")
	ctx := context.Background()
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "wechat", map[string]string{"address": "https://wechat.example", "secret": "wx-secret"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "github", map[string]string{"username": "octocat", "password": "github-secret"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "wechat", map[string]string{"address": "https://wechat.example/new", "secret": "rotated"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	wechat, err := reopened.Get(ctx, "wechat")
	if err != nil || wechat["secret"] != "rotated" || wechat["address"] != "https://wechat.example/new" {
		t.Fatalf("wechat configuration = %#v, %v", wechat, err)
	}
	github, err := reopened.Get(ctx, "github")
	if err != nil || github["username"] != "octocat" || github["password"] != "github-secret" {
		t.Fatalf("github configuration = %#v, %v", github, err)
	}
	missing, err := reopened.Get(ctx, "removed-plugin")
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing configuration = %#v, %v", missing, err)
	}
}
