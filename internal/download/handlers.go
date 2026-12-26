package download

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"clipparr/internal/library"
	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

const (
	historyPage = 50
	// eventPause limits how often a browser redraws.
	eventPause = 500 * time.Millisecond
)

type row struct {
	Job
	Target   string
	Kind     string
	Quality  string
	Percent  string
	Speed    string
	TimeLeft string
}

type queueView struct {
	Rows    []row
	Message string
	// Busy makes the page ask again every second, also where the event stream does not arrive.
	Busy bool
}

type historyView struct {
	Rows        []row
	Older       int
	Newer       int
	HasNewer    bool
	CurrentPage int
}

// Register adds the queue, history, event stream and job actions to mux.
//
// It returns an error when a template does not parse.
func (q *Queue) Register(mux *http.ServeMux, shell *web.Shell) error {
	queue, err := shell.Template(nil, templates, "templates/queue.html", "templates/row.html")
	if err != nil {
		return err
	}
	history, err := shell.Template(nil, templates, "templates/history.html", "templates/row.html")
	if err != nil {
		return err
	}
	queuePage := web.Page{Title: "Queue", Section: "activity", Path: "activity/queue"}
	historyPageInfo := web.Page{Title: "History", Section: "activity", Path: "activity/history"}

	mux.HandleFunc("GET /activity/queue", func(w http.ResponseWriter, _ *http.Request) {
		queue.Render(w, queuePage, q.queueView(""))
	})
	mux.HandleFunc("GET /activity/queue/table", func(w http.ResponseWriter, _ *http.Request) {
		queue.Fragment(w, "queue-table", q.queueView(""))
	})
	mux.HandleFunc("GET /activity/queue/count", func(w http.ResponseWriter, _ *http.Request) {
		if count := q.Waiting(); count > 0 {
			fmt.Fprint(w, count)
		}
	})
	mux.HandleFunc("GET /activity/history", func(w http.ResponseWriter, r *http.Request) {
		number, _ := strconv.Atoi(r.URL.Query().Get("page")) // Anything else means the first page.
		history.Render(w, historyPageInfo, q.historyView(number))
	})
	action := func(do func(string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			message := ""
			if err := do(r.PathValue("id")); err != nil {
				message = userMessage(err)
			}
			if r.Header.Get("HX-Request") == "true" {
				queue.Fragment(w, "queue-table", q.queueView(message))
				return
			}
			if message != "" {
				queue.Render(w, queuePage, q.queueView(message))
				return
			}
			http.Redirect(w, r, shell.Base()+"activity/queue", http.StatusSeeOther)
		}
	}
	mux.HandleFunc("POST /queue/{id}/cancel", action(q.Cancel))
	mux.HandleFunc("POST /queue/{id}/retry", action(q.Retry))
	mux.HandleFunc("GET /events", q.events)
	return nil
}

func userMessage(err error) string {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure.Message
	}
	return err.Error()
}

// events tells the browser that the queue changed; it then asks for what it shows.
func (q *Queue) events(w http.ResponseWriter, r *http.Request) {
	changes, unsubscribe := q.Subscribe()
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	for {
		if _, err := io.WriteString(w, "event: queue\ndata: changed\n\n"); err != nil {
			return
		}
		if err := controller.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(eventPause):
		}
		select {
		case <-r.Context().Done():
			return
		case <-changes:
		}
	}
}

func (q *Queue) row(job Job) row {
	shown := row{Job: job, Target: q.options.Folder(job.Request.Kind) + "/" + job.Path, Kind: "Music video"}
	if job.Request.Kind == library.Concert {
		shown.Kind = "Concert"
	}
	if profile, found := profileByID(job.Profile); found {
		shown.Quality = profile.Label
	}
	if job.Status.Active() && job.Progress.Percent >= 0 {
		shown.Percent = strconv.Itoa(int(job.Progress.Percent))
	}
	if job.Progress.Speed > 0 {
		shown.Speed = fmt.Sprintf("%.1f MiB/s", job.Progress.Speed/(1<<20))
	}
	if job.Progress.ETA > 0 {
		shown.TimeLeft = library.FormatDuration(job.Progress.ETA)
	}
	return shown
}

func (q *Queue) queueView(message string) queueView {
	view := queueView{Message: message}
	for _, job := range q.Jobs() {
		if job.InQueue() {
			view.Rows = append(view.Rows, q.row(job))
			view.Busy = view.Busy || job.Status != Failed
		}
	}
	return view
}

func (q *Queue) historyView(number int) historyView {
	jobs := slices.DeleteFunc(q.Jobs(), func(job Job) bool { return !job.InHistory() })
	slices.SortStableFunc(jobs, func(a, b Job) int { return b.Finished.Compare(a.Finished) })
	number = max(1, min(number, (len(jobs)+historyPage-1)/historyPage))
	start := (number - 1) * historyPage
	view := historyView{CurrentPage: number, HasNewer: number > 1, Newer: number - 1}
	if start+historyPage < len(jobs) {
		view.Older = number + 1
	}
	for _, job := range jobs[min(start, len(jobs)):min(start+historyPage, len(jobs))] {
		view.Rows = append(view.Rows, q.row(job))
	}
	return view
}
