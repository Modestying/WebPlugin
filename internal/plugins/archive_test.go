package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestUnpack(t *testing.T) {
	valid := Manifest{
		SchemaVersion: 1, ID: "hello", Name: "Hello", Version: "1",
		UI: "ui/index.html", Backend: "bin/backend", OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
	type zipEntry struct {
		name string
		mode os.FileMode
	}
	for _, tt := range []struct {
		name    string
		entries []zipEntry
		modify  func(*Manifest)
		omitUI  bool
		valid   bool
	}{
		{name: "valid", entries: []zipEntry{{"ui/assets/app.js", 0600}, {"ui/assets/", os.ModeDir | 0700}}, valid: true},
		{name: "invalid relative path", entries: []zipEntry{{"ui/../unexpected", 0600}}},
		{name: "windows separator", entries: []zipEntry{{`ui\unexpected`, 0600}}},
		{name: "symlink rejected", entries: []zipEntry{{"ui/link", os.ModeSymlink | 0777}}},
		{name: "duplicate", entries: []zipEntry{{"ui/index.html", 0600}}},
		{name: "wrong platform", modify: func(m *Manifest) { m.OS = "other" }},
		{name: "wrong ID", modify: func(m *Manifest) { m.ID = "other" }},
		{name: "missing UI", omitUI: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := valid
			if tt.modify != nil {
				tt.modify(&manifest)
			}
			var data bytes.Buffer
			archive := zip.NewWriter(&data)
			meta, err := archive.Create("manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := json.NewEncoder(meta).Encode(manifest); err != nil {
				t.Fatal(err)
			}
			entries := append([]zipEntry{{"bin/backend", 0600}}, tt.entries...)
			if !tt.omitUI {
				entries = append(entries, zipEntry{"ui/index.html", 0600})
			}
			for _, entry := range entries {
				header := &zip.FileHeader{Name: entry.name}
				header.SetMode(entry.mode)
				w, err := archive.CreateHeader(header)
				if err != nil {
					t.Fatal(err)
				}
				if entry.mode.IsRegular() {
					if _, err := w.Write([]byte("test")); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			got, err := unpack(bytes.NewReader(data.Bytes()), int64(data.Len()), dir, "hello", runtime.GOOS, runtime.GOARCH)
			if !tt.valid {
				if err == nil {
					t.Fatal("invalid package was accepted")
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, valid) {
				t.Fatalf("unpack = %+v, %v", got, err)
			}
			info, err := os.Stat(filepath.Join(dir, valid.Backend))
			if err != nil || info.Mode().Perm()&0100 == 0 {
				t.Fatalf("backend not executable: %v, %v", info, err)
			}
		})
	}
}
