package system

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Entry is one log line.
type Entry struct {
	Time  time.Time
	Level slog.Level
	Text  string
}

// Log is a slog.Handler that keeps the latest lines in memory and passes them on.
type Log struct {
	next slog.Handler
	ring *ring
}

type ring struct {
	mutex   sync.Mutex
	entries []Entry
	limit   int
}

// NewLog keeps the last limit lines written through next.
func NewLog(next slog.Handler, limit int) Log {
	return Log{next: next, ring: &ring{limit: limit}}
}

// Enabled follows the next handler.
func (l Log) Enabled(ctx context.Context, level slog.Level) bool {
	return l.next.Enabled(ctx, level)
}

// Handle records the line and passes it on.
func (l Log) Handle(ctx context.Context, record slog.Record) error {
	text := strings.Builder{}
	text.WriteString(record.Message)
	record.Attrs(func(attribute slog.Attr) bool {
		value := attribute.Value.String()
		if strings.ContainsAny(value, " \n\"") {
			value = strconv.Quote(value)
		}
		text.WriteString(" " + attribute.Key + "=" + value)
		return true
	})
	l.ring.mutex.Lock()
	l.ring.entries = append(l.ring.entries, Entry{record.Time, record.Level, text.String()})
	if extra := len(l.ring.entries) - l.ring.limit; extra > 0 {
		l.ring.entries = slices.Delete(l.ring.entries, 0, extra)
	}
	l.ring.mutex.Unlock()
	return l.next.Handle(ctx, record)
}

// WithAttrs keeps recording; the attributes show in the next handler only.
func (l Log) WithAttrs(attributes []slog.Attr) slog.Handler {
	return Log{next: l.next.WithAttrs(attributes), ring: l.ring}
}

// WithGroup keeps recording; the group shows in the next handler only.
func (l Log) WithGroup(name string) slog.Handler {
	return Log{next: l.next.WithGroup(name), ring: l.ring}
}

// Entries returns the kept lines of at least this level, newest first.
func (l Log) Entries(least slog.Level) []Entry {
	l.ring.mutex.Lock()
	defer l.ring.mutex.Unlock()
	var found []Entry
	for _, entry := range slices.Backward(l.ring.entries) {
		if entry.Level >= least {
			found = append(found, entry)
		}
	}
	return found
}
