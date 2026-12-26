package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// account is the only user of the app. The zero value means "not set up yet".
type account struct {
	User     string   `json:"user"`
	Password password `json:"password"`
	// Key signs session cookies; a new one signs everybody out.
	Key []byte `json:"session_key"`
	// LocalBypass is "Authentication required: disabled for local addresses".
	LocalBypass bool `json:"disabled_for_local_addresses"`
}

// settings is the content of settings.json.
type settings struct {
	Login account `json:"login"`
}

// load reads settings.json; a missing file means the app is not set up yet.
func load(path string) (settings, error) {
	var found settings
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return found, nil
	}
	if err != nil {
		return found, fmt.Errorf("read the settings: %w", err)
	}
	// The decoder's message can quote the file, which holds secrets: report the place only.
	var syntax *json.SyntaxError
	if err := json.Unmarshal(content, &found); errors.As(err, &syntax) {
		return found, fmt.Errorf("%s is damaged at byte %d; fix it or move it away, it will not be overwritten", path, syntax.Offset)
	} else if err != nil {
		return found, fmt.Errorf("%s is damaged; fix it or move it away, it will not be overwritten", path)
	}
	return found, nil
}

// save replaces settings.json in one step, readable by its owner only.
func save(path string, current settings) error {
	content, err := json.MarshalIndent(current, "", " ")
	if err != nil {
		return fmt.Errorf("encode the settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o775); err != nil {
		return fmt.Errorf("create the config folder: %w", err)
	}
	temporary := path + ".tmp"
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
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
