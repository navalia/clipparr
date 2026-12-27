package download

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clipparr/internal/library"
	"clipparr/internal/settings"
)

const stallTimeout = 5 * time.Minute

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Options configure a Queue.
type Options struct {
	// ConfigDir holds jobs.json and the work folders.
	ConfigDir string
	YtDlp     string
	Cookies   string
	// Folder returns the library root of a kind.
	Folder func(library.Kind) string
	// Imported is called after a file reaches the library.
	Imported     func()
	StallTimeout time.Duration
	// Media returns the Media Management settings; the defaults when nil.
	Media func() settings.Media
}

// Queue owns the job list and downloads one job at a time.
type Queue struct {
	options Options
	wake    chan struct{}

	mutex     sync.Mutex
	jobs      []Job // Oldest first.
	running   string
	held      bool // Nothing starts while yt-dlp is being updated.
	stop      context.CancelFunc
	listeners map[chan struct{}]bool
}

// Open loads the job list and puts jobs cut off by a restart back in the queue.
//
// It returns an error when jobs.json cannot be read.
func Open(options Options) (*Queue, error) {
	if options.YtDlp == "" {
		options.YtDlp = "yt-dlp"
	}
	if options.StallTimeout == 0 {
		options.StallTimeout = stallTimeout
	}
	if options.Media == nil {
		options.Media = settings.DefaultMedia
	}
	if options.Imported == nil {
		options.Imported = func() {}
	}
	q := &Queue{options: options, wake: make(chan struct{}, 1), listeners: map[chan struct{}]bool{}}
	jobs, err := loadJobs(q.file())
	if err != nil {
		return nil, err
	}
	q.jobs = jobs
	q.recover()
	if err := saveJobs(q.file(), q.jobs); err != nil {
		// The app still starts, to show which folder to fix; every later change reports it too.
		slog.Error("save the job list", "error", err)
	}
	return q, nil
}

func (q *Queue) file() string    { return filepath.Join(q.options.ConfigDir, "jobs.json") }
func (q *Queue) workDir() string { return filepath.Join(q.options.ConfigDir, "work") }

// recover removes leftovers of known jobs and settles those that were active.
func (q *Queue) recover() {
	for index := range q.jobs {
		job := &q.jobs[index]
		folder := q.options.Folder(job.Kind)
		imported := false
		if root, err := os.OpenRoot(folder); err == nil && job.Path != "" {
			// The final name may already be in place if the stop came right after it.
			if info, err := root.Stat(job.Path); err == nil && job.Status == Importing && info.Size() == job.ImportSize {
				imported = true
			}
			if err := root.Remove(partialName(job.Path, job.ID)); err == nil {
				slog.Info("removed a partial file left by a restart", "job", job.ID)
			}
			root.Close()
		}
		switch {
		case imported:
			job.Status, job.Step, job.Finished = Completed, "", time.Now()
		case job.Status.Active():
			job.Status, job.Step = Queued, ""
		}
	}
	if err := os.RemoveAll(q.workDir()); err != nil {
		slog.Warn("clear work folders", "error", err)
	}
}

// Run downloads queued jobs until ctx ends. A job cut off then is resumed by the next Open.
func (q *Queue) Run(ctx context.Context) {
	for ctx.Err() == nil {
		job, jobContext, ok := q.next(ctx)
		if !ok {
			select {
			case <-ctx.Done():
			case <-q.wake:
			}
			continue
		}
		err := q.process(jobContext, job)
		if ctx.Err() != nil {
			return
		}
		q.finish(job.ID, err)
	}
}

func (q *Queue) next(ctx context.Context) (Job, context.Context, bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	index := slices.IndexFunc(q.jobs, func(job Job) bool { return job.Status == Queued })
	if index < 0 || q.held {
		return Job{}, nil, false
	}
	job := &q.jobs[index]
	job.Status, job.Step, job.Started = Downloading, "Starting", time.Now()
	jobContext, stop := context.WithCancel(ctx)
	q.running, q.stop = job.ID, stop
	q.changed()
	return *job, jobContext, true
}

func (q *Queue) process(ctx context.Context, job Job) error {
	profile, found := profileByID(job.Profile)
	if !found {
		return &Failure{"profile", "Unknown quality profile " + job.Profile + ". Add the video again.", nil}
	}
	work := filepath.Join(q.workDir(), job.ID)
	if err := os.MkdirAll(work, 0o775); err != nil {
		return &Failure{"folder", "Cannot create the work folder " + work + ". Check the permissions of the config folder.", err}
	}
	defer os.RemoveAll(work)
	folder := q.options.Folder(job.Kind)
	media := q.options.Media()
	if !media.SkipSpaceCheck {
		for _, disk := range []string{work, folder} {
			if err := checkSpace(disk, media.MinimumFreeMiB<<20); err != nil {
				return err
			}
		}
	}
	file, err := q.fetch(ctx, job, profile, work)
	if err != nil {
		return err
	}
	q.progress(job.ID, Processing, "Checking the file", Progress{Percent: 100})
	if err := validate(ctx, file, job.Duration); err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return &Failure{"import", "Cannot read the downloaded file. Retry the download.", err}
	}
	if !media.SkipSpaceCheck {
		if err := checkSpace(folder, uint64(info.Size())); err != nil {
			return err
		}
	}
	// The container yt-dlp chose decides the extension.
	// The name was chosen when the job was added, and shown to the user then.
	relative := library.WithExtension(job.Path, strings.TrimPrefix(filepath.Ext(file), "."))
	attributes, err := attributesFor(media, job.UploadDate)
	if err != nil {
		return &Failure{"permissions", "The group in Settings cannot be used.", err}
	}
	if err := q.update(job.ID, func(j *Job) { j.Status, j.Step, j.Path = Importing, "Moving to the library", relative }); err != nil {
		return &Failure{"import", "Cannot record the import. Check that the config folder is writable.", err}
	}
	return place(ctx, file, folder, relative, job.ID, attributes, func(size int64) error {
		return q.update(job.ID, func(j *Job) { j.ImportSize = size })
	})
}

func (q *Queue) finish(id string, err error) {
	saveErr := q.update(id, func(job *Job) {
		job.Finished, job.Step, job.Progress = time.Now(), "", Progress{}
		var failure *Failure
		switch {
		case err == nil: // The file is in the library, even if Cancel came too late.
			job.Status = Completed
		case job.Status == Cancelled:
		case errors.As(err, &failure):
			job.Status, job.ErrorCode, job.Error = Failed, failure.Code, failure.Message
			if failure.Cause != nil {
				job.ErrorDetail = failure.Cause.Error()
			}
		default:
			job.Status, job.ErrorCode, job.Error = Failed, "internal", "The download failed: "+err.Error()+". Retry it, and see System → Logs if it persists."
		}
	})
	if saveErr != nil {
		slog.Error("save the job list", "error", saveErr)
	}
	q.mutex.Lock()
	q.running = ""
	q.stop()
	job, _ := q.find(id)
	completed := job != nil && job.Status == Completed
	q.mutex.Unlock()
	if err != nil {
		slog.Warn("download ended", "job", id, "error", err)
	}
	if completed {
		q.options.Imported()
	}
}

// Add queues a request. It returns a Failure when the request cannot be accepted.
func (q *Queue) Add(request Request) error {
	if !videoID.MatchString(request.YouTubeID) {
		return &Failure{"request", "The video ID is not valid. Search or paste the link again.", nil}
	}
	if request.Kind != library.Video && request.Kind != library.Concert {
		return &Failure{"request", "Choose Music video or Concert.", nil}
	}
	if _, found := profileByID(request.Profile); !found {
		return &Failure{"request", "Choose a quality profile.", nil}
	}
	relative, err := library.RelativePath(library.NamingOf(q.options.Media().Naming, request.Kind), request.Artist, request.Title, request.Year(), Extension)
	if err != nil {
		return &Failure{"name", "Artist and title need at least one character other than dots, and the artist must be short enough.", err}
	}
	target := filepath.Join(q.options.Folder(request.Kind), relative)
	if exists(target) {
		return targetTaken(target)
	}

	q.mutex.Lock()
	defer q.mutex.Unlock()
	if slices.ContainsFunc(q.jobs, func(job Job) bool {
		return (job.Status == Queued || job.Status.Active()) && job.Kind == request.Kind && job.Path == relative
	}) {
		return &Failure{"queued", "A download with this target is already in the queue. See Activity → Queue.", nil}
	}
	q.jobs = append(q.jobs, Job{ID: strings.ToLower(rand.Text()), Request: request, Status: Queued, Path: relative, Created: time.Now()})
	if err := saveJobs(q.file(), q.jobs); err != nil {
		q.jobs = q.jobs[:len(q.jobs)-1]
		return &Failure{"config", "The job could not be saved. Check the config folder.", err}
	}
	q.changed()
	q.signal()
	return nil
}

// Cancel stops a waiting or running job, or removes a failed one from the queue.
//
// A job being copied into the library can still be cancelled until it has its final name.
func (q *Queue) Cancel(id string) error {
	return q.update(id, func(job *Job) {
		switch {
		case job.Status == Queued:
			job.Status, job.Finished = Cancelled, time.Now()
		case job.Status.Active():
			job.Status = Cancelled
			if q.running == id {
				q.stop()
			}
		case job.Status == Failed:
			job.Dismissed = true
		}
	})
}

// Retry queues a new job with the choices of a failed or cancelled one.
func (q *Queue) Retry(id string) error {
	q.mutex.Lock()
	job, err := q.find(id)
	if err != nil || (job.Status != Failed && job.Status != Cancelled) {
		q.mutex.Unlock()
		return &Failure{"request", "Only a failed or cancelled download can be retried.", err}
	}
	request := job.Request
	q.mutex.Unlock()
	if err := q.Add(request); err != nil {
		return err
	}
	return q.update(id, func(job *Job) { job.Dismissed = true })
}

// Jobs returns a copy of every job, oldest first.
func (q *Queue) Jobs() []Job {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return slices.Clone(q.jobs)
}

// Waiting counts the jobs on the queue page.
func (q *Queue) Waiting() int {
	count := 0
	for _, job := range q.Jobs() {
		if job.InQueue() {
			count++
		}
	}
	return count
}

// Downloaded returns where a video was already saved, when that file is still there.
func (q *Queue) Downloaded(youtubeID string) (string, bool) {
	for _, job := range q.Jobs() {
		if job.YouTubeID != youtubeID || job.Status != Completed {
			continue
		}
		if target := filepath.Join(q.options.Folder(job.Kind), job.Path); exists(target) {
			return target, true
		}
	}
	return "", false
}

// Busy reports whether a queued or running download will write into an artist folder.
func (q *Queue) Busy(kind library.Kind, dir string) bool {
	for _, job := range q.Jobs() {
		folder, _, _ := strings.Cut(job.Path, "/")
		if job.Kind == kind && (job.Status == Queued || job.Status.Active()) && library.Fold(folder) == library.Fold(dir) {
			return true
		}
	}
	return false
}

// Hold keeps queued downloads waiting until release is called.
//
// It fails while a download runs or the queue is already held.
func (q *Queue) Hold() (release func(), ok bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.running != "" || q.held {
		return nil, false
	}
	q.held = true
	return func() {
		q.mutex.Lock()
		q.held = false
		q.mutex.Unlock()
		q.signal()
	}, true
}

// Subscribe returns a channel that receives after changes, and a function to stop.
func (q *Queue) Subscribe() (<-chan struct{}, func()) {
	listener := make(chan struct{}, 1)
	q.mutex.Lock()
	defer q.mutex.Unlock()
	q.listeners[listener] = true
	return listener, func() {
		q.mutex.Lock()
		defer q.mutex.Unlock()
		delete(q.listeners, listener)
	}
}

// progress records what a running job reports. It is not saved: only states are.
func (q *Queue) progress(id string, status Status, step string, progress Progress) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if job, err := q.find(id); err == nil && job.Status.Active() {
		job.Status, job.Step, job.Progress = status, step, progress
		q.changed()
	}
}

// update changes a job and saves the list. A cancelled job is only revived when its file arrived.
func (q *Queue) update(id string, change func(*Job)) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	job, err := q.find(id)
	if err != nil {
		return err
	}
	cancelled := job.Status == Cancelled
	change(job)
	if cancelled && job.Status != Completed {
		job.Status = Cancelled
	}
	q.changed()
	return saveJobs(q.file(), q.jobs)
}

// find needs the caller's lock, as changed does.
func (q *Queue) find(id string) (*Job, error) {
	for index := range q.jobs {
		if q.jobs[index].ID == id {
			return &q.jobs[index], nil
		}
	}
	return nil, fmt.Errorf("no job with ID %q", id)
}

func (q *Queue) changed() {
	for listener := range q.listeners {
		select {
		case listener <- struct{}{}:
		default: // It already has a change to read.
		}
	}
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
