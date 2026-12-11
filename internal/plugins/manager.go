package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type View struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Revision string `json:"revision"`
	UIURL    string `json:"uiUrl"`
}

type Instance struct {
	view      View
	root      string
	uiEntry   string
	process   *backend
	proxy     http.Handler
	transport *http.Transport
	origin    *source
	fields    []ConfigField

	// References and retirement are serialized by Manager.mu.
	refs     int
	retiring bool
	drained  chan struct{}
}

func (i *Instance) OpenUI(path string) (*os.File, error) {
	if path == "" {
		path = i.uiEntry
	}
	if !validPath(path) {
		return nil, os.ErrNotExist
	}
	return os.OpenInRoot(filepath.Join(i.root, "ui"), filepath.FromSlash(path))
}

func (i *Instance) ServeAPI(w http.ResponseWriter, r *http.Request) {
	i.proxy.ServeHTTP(w, r)
}

type source struct {
	info      os.FileInfo
	cancel    context.CancelFunc
	restartAt time.Time
}

type Manager struct {
	dir      string
	interval time.Duration

	mu      sync.Mutex
	sources map[string]*source
	active  map[string]*Instance
	changed chan struct{}
	closed  bool
	jobs    sync.WaitGroup
}

func NewManager(dir string, interval time.Duration) (*Manager, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("plugin scan interval must be positive")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, err
	}
	return &Manager{
		dir: dir, interval: interval,
		sources: make(map[string]*source), active: make(map[string]*Instance),
		changed: make(chan struct{}),
	}, nil
}

// Run scans immediately and then at the configured interval. Call it once.
// On cancellation it drains active plugins and waits for all child cleanup.
func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		m.scan(ctx)
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	m.mu.Lock()
	m.closed = true
	for _, s := range m.sources {
		s.cancel()
	}
	for id, instance := range m.active {
		delete(m.active, id)
		m.retireLocked(instance)
	}
	close(m.changed)
	m.mu.Unlock()
	m.jobs.Wait()
}

func (m *Manager) scan(ctx context.Context) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		// A temporary failure listing the directory is not a request to unload everything.
		log.Printf("scan plugins: %v", err)
		return
	}
	seen := make(map[string]bool)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range entries {
		id, zip := strings.CutSuffix(entry.Name(), ".zip")
		if !zip || !validID.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			seen[id] = true // Leave existing state alone until the next scan.
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		seen[id] = true
		s := m.sources[id]
		if instance := m.active[id]; instance != nil {
			select {
			case <-instance.process.done:
				log.Printf("plugin %s exited: %v", id, instance.process.err)
				delete(m.active, id)
				m.retireLocked(instance)
				m.publishLocked()
				if s != nil && instance.origin == s {
					s.restartAt = time.Now().Add(2 * time.Second)
				}
			default:
			}
		}
		if s != nil {
			if sameFile(s.info, info) && (s.restartAt.IsZero() || time.Now().Before(s.restartAt)) {
				continue
			}
			s.cancel()
		}
		attempt, cancel := context.WithCancel(ctx)
		s = &source{info: info, cancel: cancel}
		m.sources[id] = s
		m.jobs.Add(1)
		go m.load(attempt, id, s)
	}

	for id, s := range m.sources {
		if !seen[id] {
			s.cancel()
			delete(m.sources, id)
			if instance := m.active[id]; instance != nil {
				delete(m.active, id)
				m.retireLocked(instance)
				m.publishLocked()
				log.Printf("plugin %s removed", id)
			}
		}
	}
}

func sameFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (m *Manager) load(ctx context.Context, id string, s *source) {
	defer m.jobs.Done()
	staged, err := os.MkdirTemp("", "webplugin-")
	if err != nil {
		log.Printf("load plugin %s: %v", id, err)
		return
	}
	var process *backend
	promoted := false
	defer func() {
		if !promoted {
			if process != nil {
				process.stop()
			}
			_ = os.RemoveAll(staged)
		}
	}()
	bad := func(err error) {
		if ctx.Err() == nil {
			log.Printf("load plugin %s (current version unchanged): %v", id, err)
		}
	}
	archivePath := filepath.Join(m.dir, id+".zip")
	file, err := os.Open(archivePath)
	if err != nil {
		bad(err)
		return
	}
	info, err := file.Stat()
	if err != nil || !sameFile(s.info, info) {
		file.Close()
		return
	}
	root := filepath.Join(staged, "package")
	manifest, err := unpack(file, info.Size(), root, id, runtime.GOOS, runtime.GOARCH)
	file.Close()
	if err != nil || ctx.Err() != nil {
		if err != nil {
			bad(err)
		}
		return
	}

	readyFile := filepath.Join(staged, "ready")
	process, err = startBackend(root, readyFile, manifest)
	if err != nil {
		bad(err)
		return
	}
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	target, err := process.waitHealthy(startup, readyFile)
	cancel()
	if err != nil {
		bad(err)
		return
	}
	revision := newRevision()
	base := "/plugins/" + id + "/" + revision
	uiURL := (&url.URL{Path: base + "/" + manifest.UI}).EscapedPath()
	proxy, transport := makeProxy(target, base+"/api")
	instance := &Instance{
		view: View{ID: id, Name: manifest.Name, Version: manifest.Version, Revision: revision, UIURL: uiURL},
		root: root, uiEntry: strings.TrimPrefix(manifest.UI, "ui/"), process: process,
		proxy: proxy, transport: transport, drained: make(chan struct{}), origin: s,
		fields: append([]ConfigField(nil), manifest.Config...),
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	info, err = os.Lstat(archivePath)
	if m.closed || ctx.Err() != nil || m.sources[id] != s ||
		err != nil || !info.Mode().IsRegular() || !sameFile(s.info, info) {
		return
	}
	select {
	case <-process.done:
		bad(fmt.Errorf("backend exited during startup: %v", process.err))
		return
	default:
	}
	if old := m.active[id]; old != nil {
		m.retireLocked(old)
	}
	m.active[id] = instance
	promoted = true
	m.publishLocked()
	log.Printf("plugin %s activated version %s (%s)", id, manifest.Version, revision)
}

func newRevision() string {
	var data [12]byte
	_, _ = rand.Read(data[:])
	return hex.EncodeToString(data[:])
}

func (m *Manager) retireLocked(instance *Instance) {
	instance.retiring = true
	if instance.refs == 0 {
		close(instance.drained)
	}
	m.jobs.Add(1)
	go func() {
		defer m.jobs.Done()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-instance.drained:
		case <-timer.C:
		}
		instance.process.stop()
		instance.transport.CloseIdleConnections()
		if err := os.RemoveAll(filepath.Dir(instance.root)); err != nil {
			log.Printf("remove plugin %s working directory: %v", instance.view.ID, err)
		}
	}()
}

func (m *Manager) publishLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// Snapshot returns the entire catalog and a channel closed whenever it changes.
// Taking them under the same lock avoids gaps between an SSE snapshot and updates.
func (m *Manager) Snapshot() ([]View, <-chan struct{}, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	views := make([]View, 0, len(m.active))
	for _, instance := range m.active {
		views = append(views, instance.view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].ID < views[j].ID })
	return views, m.changed, m.closed
}

// ConfigFields reports whether id is active and returns a copy of its declared settings.
// Removal leaves previously saved values untouched; this only describes the running plugin.
func (m *Manager) ConfigFields(id string) ([]ConfigField, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	instance := m.active[id]
	if instance == nil {
		return nil, false
	}
	return append([]ConfigField(nil), instance.fields...), true
}

// Acquire pins the active revision until the calling handler releases it.
func (m *Manager) Acquire(id, revision string) (*Instance, func(), bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	instance := m.active[id]
	if instance == nil || instance.view.Revision != revision {
		return nil, nil, false
	}
	instance.refs++
	return instance, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		instance.refs--
		if instance.retiring && instance.refs == 0 {
			close(instance.drained)
		}
	}, true
}
