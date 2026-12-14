package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func awaitDone(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		j, _, _, ok := m.Get(id, maxLines+100)
		if ok && j.FinishedAt != nil {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return Job{}
}

func TestResourceAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := NewManager(ctx)
	wait := func(ctx context.Context, r *Recorder) error { <-ctx.Done(); return ctx.Err() }
	a, err := m.Start("pull", "image:x", "pending", wait)
	if err != nil || a.Progress != nil || a.State != "running" {
		t.Fatal(a, err)
	}
	if _, err = m.Start("other", "image:x", "", wait); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	b, _ := m.Start("pull", "", "", wait)
	c, _ := m.Start("pull", "", "", wait)
	if len(m.List(true)) != 3 {
		t.Fatal(m.List(true))
	}
	if err = m.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	if awaitDone(t, m, a.ID).State != "canceled" || m.Cancel(a.ID) != ErrFinished || m.Cancel("missing") != ErrNotFound {
		t.Fatal("cancel")
	}
	d, err := m.Start("pull", "image:x", "", wait)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	for _, job := range []Job{b, c, d} {
		if awaitDone(t, m, job.ID).State != "canceled" {
			t.Fatal(job)
		}
	}
	if len(m.List(true)) != 0 {
		t.Fatal("active after shutdown")
	}
	if _, err = m.Start("pull", "", "", wait); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLogsAndSnapshots(t *testing.T) {
	m := NewManager(t.Context())
	j, _ := m.Start("pull", "", "", func(ctx context.Context, r *Recorder) error {
		r.SetMessage("working")
		r.SetStage("layers")
		r.SetProgress(42)
		for range maxLines + 2 {
			r.Log("line")
		}
		r.Log(strings.Repeat("中", maxLineBytes))
		return errors.New("failed stream")
	})
	done := awaitDone(t, m, j.ID)
	if done.State != "failed" || done.Error != "failed stream" || done.Stage != "layers" || done.Message != "working" {
		t.Fatal(done)
	}
	*done.Progress = 99
	*done.FinishedAt = time.Time{}
	snap, lines, next, ok := m.Get(j.ID, 0)
	if !ok || *snap.Progress != 42 || snap.FinishedAt.IsZero() || len(lines) != maxLines || lines[0].Seq != 4 || next != maxLines+3 || next != snap.LineCount {
		t.Fatal(snap, next)
	}
	_, last, _, _ := m.Get(j.ID, next-1)
	if len(last) != 1 || last[0].Seq != next || !utf8.ValidString(last[0].Text) || len(last[0].Text) > maxLineBytes {
		t.Fatal(last)
	}
	_, empty, n, _ := m.Get(j.ID, next+1)
	if empty == nil || len(empty) != 0 || n != next {
		t.Fatal(empty, n)
	}
}

func TestHistory(t *testing.T) {
	m := NewManager(t.Context())
	active, _ := m.Start("busy", "", "", func(ctx context.Context, r *Recorder) error { <-ctx.Done(); return nil })
	var first string
	for i := 0; i <= maxHistory; i++ {
		j, _ := m.Start("test", "", "", func(context.Context, *Recorder) error { return nil })
		if i == 0 {
			first = j.ID
		}
		if awaitDone(t, m, j.ID).State != "succeeded" {
			t.Fatal(j)
		}
	}
	items := m.List(false)
	if _, _, _, ok := m.Get(first, 0); ok || len(items) != maxHistory+1 || items[maxHistory].ID != active.ID {
		t.Fatal(items)
	}
	for i := 1; i < len(items); i++ {
		if items[i].CreatedAt.After(items[i-1].CreatedAt) {
			t.Fatal("order")
		}
	}
}
