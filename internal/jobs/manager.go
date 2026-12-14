// Package jobs tracks short-lived, in-memory operations owned by the service.
package jobs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxLines     = 2000
	maxLineBytes = 4096
	maxHistory   = 50
)

var (
	ErrConflict = errors.New("该资源已有任务正在执行")
	ErrNotFound = errors.New("任务不存在或已过期")
	ErrFinished = errors.New("任务已结束")
)

type Job struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Resource   string     `json:"resource,omitempty"`
	State      string     `json:"state"`
	Stage      string     `json:"stage,omitempty"`
	Progress   *float64   `json:"progress,omitempty"`
	Message    string     `json:"message,omitempty"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	LineCount  int        `json:"lineCount"`
}

type LogLine struct {
	Seq  int       `json:"seq"`
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

type Manager struct {
	baseCtx context.Context
	mu      sync.Mutex
	tasks   map[string]*Recorder
	history []string // completion order, oldest first
}

type Recorder struct {
	manager *Manager
	job     Job
	cancel  context.CancelFunc
	lines   []LogLine
}

func NewManager(baseCtx context.Context) *Manager {
	return &Manager{baseCtx: baseCtx, tasks: make(map[string]*Recorder)}
}

func (m *Manager) Start(kind, resource, initialStage string, fn func(context.Context, *Recorder) error) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.baseCtx.Err(); err != nil {
		return Job{}, err
	}
	if resource != "" {
		for _, r := range m.tasks {
			if r.job.State == "running" && r.job.Resource == resource {
				return Job{}, fmt.Errorf("%w: %s", ErrConflict, resource)
			}
		}
	}
	ctx, cancel := context.WithCancel(m.baseCtx)
	job := Job{ID: rand.Text(), Kind: kind, Resource: resource, State: "running", Stage: initialStage, CreatedAt: time.Now()}
	r := &Recorder{manager: m, job: job, cancel: cancel}
	m.tasks[job.ID] = r
	go func() {
		var err error
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("任务异常: %v", v)
			}
			r.finish(ctx, err)
		}()
		err = fn(ctx, r)
	}()
	return job, nil
}

func (r *Recorder) finish(ctx context.Context, err error) {
	m := r.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	defer r.cancel()
	switch {
	case ctx.Err() != nil:
		r.job.State = "canceled"
	case err != nil:
		r.job.State = "failed"
		r.job.Error = bounded(err.Error())
	default:
		r.job.State = "succeeded"
	}
	now := time.Now()
	r.job.FinishedAt = &now
	m.history = append(m.history, r.job.ID)
	if len(m.history) > maxHistory {
		delete(m.tasks, m.history[0])
		m.history = m.history[1:]
	}
}

func bounded(s string) string {
	if len(s) <= maxLineBytes {
		return s
	}
	n := maxLineBytes - len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n]) + "…"
}

func (r *Recorder) Log(line string) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.LineCount++
	entry := LogLine{Seq: r.job.LineCount, Time: time.Now(), Text: bounded(line)}
	if len(r.lines) < maxLines {
		r.lines = append(r.lines, entry)
	} else {
		r.lines[(entry.Seq-1)%maxLines] = entry
	}
}

func (r *Recorder) SetStage(stage string) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.Stage = bounded(stage)
}

func (r *Recorder) SetMessage(msg string) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.Message = bounded(msg)
}

func (r *Recorder) SetProgress(pct float64) {
	if math.IsNaN(pct) || pct < 0 || pct > 100 {
		return
	}
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.Progress = &pct
}

func (j Job) snapshot() Job {
	if j.Progress != nil {
		v := *j.Progress
		j.Progress = &v
	}
	if j.FinishedAt != nil {
		v := *j.FinishedAt
		j.FinishedAt = &v
	}
	return j
}

func (m *Manager) Get(id string, after int) (Job, []LogLine, int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.tasks[id]
	if !ok {
		return Job{}, nil, 0, false
	}
	next := r.job.LineCount
	start := min(next, max(after, next-len(r.lines)))
	lines := make([]LogLine, 0, next-start)
	for i := start; i < next; i++ {
		lines = append(lines, r.lines[i%maxLines])
	}
	return r.job.snapshot(), lines, next, true
}

func (m *Manager) List(activeOnly bool) []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	items := make([]Job, 0, len(m.tasks))
	for _, r := range m.tasks {
		if !activeOnly || r.job.State == "running" {
			items = append(items, r.job.snapshot())
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return items
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.tasks[id]
	if !ok {
		return ErrNotFound
	}
	if r.job.State != "running" {
		return ErrFinished
	}
	r.cancel()
	return nil
}
