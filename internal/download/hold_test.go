package download

import "testing"

func TestHoldKeepsJobsWaiting(t *testing.T) {
	q := &Queue{jobs: []Job{{ID: "a", Status: Queued}}, wake: make(chan struct{}, 1), listeners: map[chan struct{}]bool{}}
	release, ok := q.Hold()
	if !ok {
		t.Fatal("an idle queue could not be held")
	}
	if _, again := q.Hold(); again {
		t.Error("held twice")
	}
	if _, _, started := q.next(t.Context()); started {
		t.Error("a job started while held")
	}
	release()
	if _, _, started := q.next(t.Context()); !started {
		t.Fatal("the job did not start after release")
	}
	if _, running := q.Hold(); running {
		t.Error("held while a job runs")
	}
}
