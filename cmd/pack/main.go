// Command pack bundles a built frontend and a platform-specific backend.
package main

import (
	"archive/zip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"webplugin/internal/plugins"
)

func main() {
	var manifest plugins.Manifest
	manifest.SchemaVersion = 1
	manifest.Backend = "bin/backend"
	flag.StringVar(&manifest.ID, "id", "", "plugin ID")
	flag.StringVar(&manifest.Name, "name", "", "display name")
	flag.StringVar(&manifest.Version, "version", "", "display version")
	entry := flag.String("ui-entry", "index.html", "HTML entry relative to ui-dir")
	flag.StringVar(&manifest.OS, "os", runtime.GOOS, "backend target OS")
	flag.StringVar(&manifest.Arch, "arch", runtime.GOARCH, "backend target architecture")
	ui := flag.String("ui-dir", "", "built frontend directory")
	bin := flag.String("backend", "", "compiled backend executable")
	configPath := flag.String("config", "", "optional JSON array of configuration fields")
	out := flag.String("out", "", "output ZIP (must be named <id>.zip)")
	flag.Parse()
	manifest.UI = "ui/" + *entry
	if *configPath != "" {
		file, err := os.Open(*configPath)
		if err != nil {
			log.Fatal(err)
		}
		decoder := json.NewDecoder(io.LimitReader(file, 64<<10))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&manifest.Config)
		closeErr := file.Close()
		if err != nil {
			log.Fatal(err)
		}
		if closeErr != nil {
			log.Fatal(closeErr)
		}
	}
	if err := pack(manifest, *ui, *bin, *out); err != nil {
		log.Fatal(err)
	}
	fmt.Println(*out)
}

func pack(manifest plugins.Manifest, ui, backend, out string) error {
	if err := manifest.Validate(); err != nil {
		return err
	}
	if ui == "" || backend == "" || filepath.Base(out) != manifest.ID+".zip" {
		return fmt.Errorf("provide -ui-dir, -backend and -out <id>.zip")
	}
	uiEntry := filepath.Join(ui, filepath.FromSlash(strings.TrimPrefix(manifest.UI, "ui/")))
	if info, err := os.Stat(uiEntry); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("missing UI entry %s", uiEntry)
	}
	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".plugin-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	archive := zip.NewWriter(tmp)
	meta, err := archive.Create("manifest.json")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(meta).Encode(manifest); err != nil {
		return err
	}
	add := func(src, dest string) error {
		info, err := os.Lstat(src)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", src)
		}
		file, err := os.Open(src)
		if err != nil {
			return err
		}
		defer file.Close()
		writer, err := archive.Create(dest)
		if err != nil {
			return err
		}
		_, err = io.Copy(writer, file)
		return err
	}
	if err := add(backend, manifest.Backend); err != nil {
		return err
	}
	err = filepath.WalkDir(ui, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(ui, path)
		if err != nil {
			return err
		}
		return add(path, "ui/"+filepath.ToSlash(rel))
	})
	if err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}
