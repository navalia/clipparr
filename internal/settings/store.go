// Package settings owns settings.json and the pages that edit it.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Store is settings.json: one section per key, each read and written by its owner.
type Store struct {
	path string

	mutex    sync.RWMutex
	sections map[string]json.RawMessage
}

// Open reads settings.json from configDir; a missing file means nothing is set yet.
//
// It returns an error when the file exists but cannot be read. It is then never overwritten.
func Open(configDir string) (*Store, error) {
	store := &Store{path: filepath.Join(configDir, "settings.json"), sections: map[string]json.RawMessage{}}
	content, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	// The decoder's message can quote the file, which holds secrets: report the place only.
	var syntax *json.SyntaxError
	if err := json.Unmarshal(content, &store.sections); errors.As(err, &syntax) {
		return nil, fmt.Errorf("%s is damaged at byte %d; fix it or move it away, it will not be overwritten", store.path, syntax.Offset)
	} else if err != nil {
		return nil, fmt.Errorf("%s is damaged; fix it or move it away, it will not be overwritten", store.path)
	}
	// Each section is checked now, so that a damaged one stops the start too.
	if _, err := store.media(); err != nil {
		return nil, err
	}
	return store, nil
}

// Read fills value from a section, leaving it as it is when the section is missing.
func (s *Store) Read(key string, value any) error {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.read(key, value)
}

func (s *Store) read(key string, value any) error {
	content, found := s.sections[key]
	if !found {
		return nil
	}
	if err := json.Unmarshal(content, value); err != nil {
		return fmt.Errorf("%s: the %q section is damaged; fix it or move the file away", s.path, key)
	}
	return nil
}

// Write saves a section; nothing changes when saving fails.
func (s *Store) Write(key string, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode the settings: %w", err)
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	next := map[string]json.RawMessage{}
	for name, section := range s.sections {
		next[name] = section
	}
	next[key] = content
	if err := s.save(next); err != nil {
		return err
	}
	s.sections = next
	return nil
}

// save replaces settings.json in one step, readable by its owner only.
func (s *Store) save(sections map[string]json.RawMessage) error {
	content, err := json.MarshalIndent(sections, "", " ")
	if err != nil {
		return fmt.Errorf("encode the settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o775); err != nil {
		return fmt.Errorf("create the config folder: %w", err)
	}
	temporary := s.path + ".tmp"
	// A leftover keeps its old permissions, so it is never reused.
	if err := os.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the leftover %s: %w", temporary, err)
	}
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write the settings: %w", err)
	}
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("write %s: %w", temporary, err)
	}
	if err := os.Rename(temporary, s.path); err != nil {
		return fmt.Errorf("replace %s: %w", s.path, err)
	}
	return nil
}
