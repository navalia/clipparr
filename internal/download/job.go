package download

import (
	"time"

	"clipparr/internal/library"
)

// Status is where a job is in its life.
type Status string

const (
	Queued      Status = "queued"
	Downloading Status = "downloading"
	Processing  Status = "processing"
	Importing   Status = "importing"
	Completed   Status = "completed"
	Failed      Status = "failed"
	Cancelled   Status = "cancelled"
)

// Active reports whether a worker is on the job.
func (s Status) Active() bool {
	return s == Downloading || s == Processing || s == Importing
}

// Request is what the user chose to download.
type Request struct {
	YouTubeID   string        `json:"youtube_id"`
	Kind        library.Kind  `json:"kind"`
	Artist      string        `json:"artist"`
	Title       string        `json:"title"`
	Profile     string        `json:"profile"`
	SourceTitle string        `json:"source_title"`
	Channel     string        `json:"channel"`
	Duration    time.Duration `json:"duration"`
	Thumbnail   string        `json:"thumbnail_url"`
	// UploadDate is yt-dlp's "20070305"; empty when unknown.
	UploadDate string `json:"upload_date,omitempty"`
}

// Year returns the upload year, or 0 when unknown.
func (r Request) Year() int {
	date, err := time.Parse("20060102", r.UploadDate)
	if err != nil {
		return 0
	}
	return date.Year()
}

// Progress is only kept in memory: it means nothing after a restart.
type Progress struct {
	Percent float64 // Negative when the size is unknown.
	Speed   float64 // Bytes per second.
	ETA     time.Duration
}

// Job is one download, from the queue to the history.
type Job struct {
	ID string `json:"id"`
	Request
	Status   Status   `json:"status"`
	Progress Progress `json:"-"`
	Step     string   `json:"step"`
	// Path is relative to the root folder of Kind.
	Path        string `json:"target_path"`
	ImportSize  int64  `json:"import_size,omitempty"`
	ErrorCode   string `json:"error_code,omitempty"`
	Error       string `json:"error,omitempty"`
	ErrorDetail string `json:"error_detail,omitempty"`
	// Dismissed hides a finished job from the queue; it stays in the history.
	Dismissed bool      `json:"dismissed,omitempty"`
	Created   time.Time `json:"created_at"`
	Started   time.Time `json:"started_at"`
	Finished  time.Time `json:"finished_at"`
}

// InQueue reports whether the job belongs on the queue page.
func (j Job) InQueue() bool {
	return j.Status == Queued || j.Status.Active() || (j.Status == Failed && !j.Dismissed)
}

// InHistory reports whether the job is over.
func (j Job) InHistory() bool {
	return j.Status == Completed || j.Status == Failed || j.Status == Cancelled
}
