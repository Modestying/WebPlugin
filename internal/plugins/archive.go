package plugins

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxArchiveSize  = 128 << 20
	maxExpandedSize = 256 << 20
	maxManifestSize = 64 << 10
	maxEntries      = 4096
)

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type Manifest struct {
	SchemaVersion int           `json:"schemaVersion"`
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Version       string        `json:"version"`
	UI            string        `json:"ui"`
	Backend       string        `json:"backend"`
	OS            string        `json:"os"`
	Arch          string        `json:"arch"`
	Config        []ConfigField `json:"config,omitempty"`
}

func (m Manifest) Validate() error {
	if m.SchemaVersion != 1 || !validID.MatchString(m.ID) ||
		strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Version) == "" ||
		m.OS == "" || m.Arch == "" {
		return fmt.Errorf("invalid manifest metadata (schema version 1 required)")
	}
	if !validPath(m.UI) || !strings.HasPrefix(m.UI, "ui/") || !strings.HasSuffix(m.UI, ".html") {
		return fmt.Errorf("UI entry must be an HTML file under ui/")
	}
	if !validPath(m.Backend) || !strings.HasPrefix(m.Backend, "bin/") {
		return fmt.Errorf("backend entry must be a file under bin/")
	}
	return validateConfigFields(m.Config)
}

func validPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00")
}

// unpack extracts a ZIP into a newly created, private directory. The caller
// owns the staging directory and discards it if validation fails.
func unpack(file io.ReaderAt, size int64, dest, id, targetOS, targetArch string) (Manifest, error) {
	var manifest Manifest
	if size <= 0 || size > maxArchiveSize {
		return manifest, fmt.Errorf("ZIP length must be between 1 byte and %d MiB", maxArchiveSize>>20)
	}
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return manifest, err
	}
	if len(archive.File) > maxEntries {
		return manifest, fmt.Errorf("ZIP has too many entries")
	}
	entries := make(map[string]*zip.File)
	var expanded uint64
	for _, entry := range archive.File {
		name := entry.Name
		isDir := entry.FileInfo().IsDir()
		if isDir {
			name = strings.TrimSuffix(name, "/")
		}
		if !validPath(name) || (isDir && entry.UncompressedSize64 != 0) || (!isDir && !entry.Mode().IsRegular()) {
			return manifest, fmt.Errorf("invalid ZIP entry %q", entry.Name)
		}
		if _, exists := entries[name]; exists {
			return manifest, fmt.Errorf("duplicate ZIP entry %q", name)
		}
		entries[name] = entry
		if entry.UncompressedSize64 > maxExpandedSize-expanded {
			return manifest, fmt.Errorf("ZIP exceeds %d MiB expanded", maxExpandedSize>>20)
		}
		expanded += entry.UncompressedSize64
	}
	meta := entries["manifest.json"]
	if meta == nil || !meta.Mode().IsRegular() || meta.UncompressedSize64 > maxManifestSize {
		return manifest, fmt.Errorf("missing or oversized manifest.json")
	}
	reader, err := meta.Open()
	if err != nil {
		return manifest, err
	}
	decoder := json.NewDecoder(io.LimitReader(reader, maxManifestSize+1))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&manifest)
	if err == nil && decoder.Decode(new(any)) != io.EOF {
		err = fmt.Errorf("unexpected trailing data in manifest.json")
	}
	_ = reader.Close()
	if err != nil {
		return manifest, err
	}
	if err := manifest.Validate(); err != nil {
		return manifest, err
	}
	if manifest.ID != id {
		return manifest, fmt.Errorf("manifest ID %q does not match %s.zip", manifest.ID, id)
	}
	if manifest.OS != targetOS || manifest.Arch != targetArch {
		return manifest, fmt.Errorf("package targets %s/%s; host is %s/%s", manifest.OS, manifest.Arch, targetOS, targetArch)
	}
	for _, name := range []string{manifest.UI, manifest.Backend} {
		if entry := entries[name]; entry == nil || !entry.Mode().IsRegular() {
			return manifest, fmt.Errorf("missing entry %q", name)
		}
	}
	for _, entry := range archive.File {
		path := filepath.Join(dest, filepath.FromSlash(entry.Name))
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0700); err != nil {
				return manifest, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return manifest, err
		}
		mode := fs.FileMode(0600)
		if entry.Name == manifest.Backend {
			mode = 0700
		}
		if err := extractFile(entry, path, mode); err != nil {
			return manifest, err
		}
	}
	return manifest, nil
}

func extractFile(entry *zip.File, path string, mode fs.FileMode) error {
	reader, err := entry.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	size := int64(entry.UncompressedSize64)
	n, copyErr := io.Copy(file, io.LimitReader(reader, size+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if n != size {
		return fmt.Errorf("size mismatch for %q", entry.Name)
	}
	return closeErr
}
