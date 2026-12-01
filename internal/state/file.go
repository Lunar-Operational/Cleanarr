package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const fileVersion = 1

type fileFormat struct {
	Version int               `json:"version"`
	Items   map[string]string `json:"items"`
}

// FileStore is a JSON-file-backed Store.
type FileStore struct {
	mu    sync.Mutex
	path  string
	items map[string]time.Time
}

// NewFileStore returns a store backed by path (not loaded yet; call Load).
func NewFileStore(path string) *FileStore {
	return &FileStore{path: path, items: map[string]time.Time{}}
}

// Load replaces in-memory state with the file contents. A missing file yields
// empty state; corrupt JSON is an error.
func (f *FileStore) Load() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		f.items = map[string]time.Time{}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state %s: %w", f.path, err)
	}
	var ff fileFormat
	if err := json.Unmarshal(data, &ff); err != nil {
		return fmt.Errorf("parse state %s: %w", f.path, err)
	}
	items := make(map[string]time.Time, len(ff.Items))
	for k, v := range ff.Items {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return fmt.Errorf("parse state %s: item %q: %w", f.path, k, err)
		}
		items[k] = t.UTC()
	}
	f.items = items
	return nil
}

func (f *FileStore) Get(key string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.items[key]
	return t, ok
}

func (f *FileStore) Set(key string, t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[key] = t.UTC()
}

func (f *FileStore) Delete(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.items, key)
}

// Keys returns all keys, sorted.
func (f *FileStore) Keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.items))
	for k := range f.items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Save writes state atomically.
func (f *FileStore) Save() error {
	f.mu.Lock()
	ff := fileFormat{Version: fileVersion, Items: make(map[string]string, len(f.items))}
	for k, t := range f.items {
		ff.Items[k] = t.UTC().Format(time.RFC3339)
	}
	f.mu.Unlock()
	data, err := json.MarshalIndent(ff, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(f.path, append(data, '\n'))
}

var _ Store = (*FileStore)(nil)

// WriteHeartbeat atomically writes t (RFC3339Nano, UTC) to path.
func WriteHeartbeat(path string, t time.Time) error {
	return writeFileAtomic(path, []byte(t.UTC().Format(time.RFC3339Nano)+"\n"))
}

// ReadHeartbeat reads the time written by WriteHeartbeat.
func ReadHeartbeat(path string) (time.Time, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(data)))
	if err != nil {
		return time.Time{}, fmt.Errorf("parse heartbeat %s: %w", path, err)
	}
	return t, nil
}

func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, 0o644)
	return os.Rename(tmpName, path)
}
