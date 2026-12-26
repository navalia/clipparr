package download

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// loadJobs reads jobs.json; a missing file is an empty list.
func loadJobs(path string) ([]Job, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the job list: %w", err)
	}
	var jobs []Job
	if err := json.Unmarshal(content, &jobs); err != nil {
		return nil, fmt.Errorf("%s is damaged; fix it or move it away, it will not be overwritten: %w", path, err)
	}
	return jobs, nil
}

// saveJobs replaces jobs.json in one step, so it is never half written.
func saveJobs(path string, jobs []Job) error {
	content, err := json.MarshalIndent(jobs, "", " ")
	if err != nil {
		return fmt.Errorf("encode the job list: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o775); err != nil {
		return fmt.Errorf("create the config folder: %w", err)
	}
	temporary := path + ".tmp"
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o664)
	if err != nil {
		return fmt.Errorf("write the job list: %w", err)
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
