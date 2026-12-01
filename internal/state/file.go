package state

import "time"

// FileStore is a JSON-file-backed Store. STUB — owned by subagent 3.
type FileStore struct{}

// NewFileStore returns a store backed by path (not loaded yet; call Load).
func NewFileStore(path string) *FileStore { return &FileStore{} }

func (f *FileStore) Load() error                      { panic("TODO") }
func (f *FileStore) Get(key string) (time.Time, bool) { panic("TODO") }
func (f *FileStore) Set(key string, t time.Time)      { panic("TODO") }
func (f *FileStore) Delete(key string)                { panic("TODO") }
func (f *FileStore) Keys() []string                   { panic("TODO") }
func (f *FileStore) Save() error                      { panic("TODO") }

var _ Store = (*FileStore)(nil)

// WriteHeartbeat atomically writes t (RFC3339) to path. STUB.
func WriteHeartbeat(path string, t time.Time) error { panic("TODO") }

// ReadHeartbeat reads the time written by WriteHeartbeat. STUB.
func ReadHeartbeat(path string) (time.Time, error) { panic("TODO") }
