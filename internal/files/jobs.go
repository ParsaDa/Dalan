package files

import (
	"context"
	"errors"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

const (
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"

	// Most changes end within this time, so the page hears the outcome in the same answer.
	jobPatience = 1500 * time.Millisecond
	jobKept     = 10 * time.Minute
	maxJobs     = 20
)

// FileJob is a change that may take longer than one request.
type FileJob struct {
	Id string `json:"id" example:"p4k8s2m1"`
	// Kind is the kind of the change, upload, or send for a copy to another server.
	Kind string `json:"kind" example:"fetch"`
	Name string `json:"name" example:"geoip.dat"`
	Done int64  `json:"done" example:"1048576"`
	// Total is 0 while it is not known.
	Total int64 `json:"total" example:"4194304"`
	// State is running, done or failed.
	State  string     `json:"state" example:"running"`
	Error  string     `json:"error" example:""`
	Result FileResult `json:"result"`
}

type runner struct {
	mu   sync.Mutex
	list []*runningJob
}

type runningJob struct {
	FileJob
	cancel context.CancelFunc
	ended  time.Time
	over   chan struct{}
}

func newRunner() *runner { return &runner{} }

// Run starts work and waits a moment for it, so short work is answered at once.
func (s *Store) Run(kind, name string, work func(ctx context.Context, report func(done, total int64)) (FileResult, error)) (FileJob, error) {
	r := s.run
	ctx, cancel := context.WithCancel(context.Background())
	j := &runningJob{FileJob: FileJob{Id: random.Seq(12), Kind: kind, Name: name, State: JobRunning}, cancel: cancel, over: make(chan struct{})}
	r.mu.Lock()
	r.list = slices.DeleteFunc(r.list, func(o *runningJob) bool { return !o.ended.IsZero() && time.Since(o.ended) > jobKept })
	busy := 0
	for _, o := range r.list {
		if o.ended.IsZero() {
			busy++
		}
	}
	if busy >= maxJobs {
		r.mu.Unlock()
		cancel()
		return FileJob{}, errors.New("this server is still busy with earlier changes")
	}
	r.list = append(r.list, j)
	r.mu.Unlock()
	go func() {
		defer cancel()
		res, err := work(ctx, func(done, total int64) {
			r.mu.Lock()
			j.Done, j.Total = done, total
			r.mu.Unlock()
		})
		r.mu.Lock()
		j.Result, j.State, j.ended = res, JobDone, time.Now()
		if err != nil {
			j.State, j.Error = JobFailed, err.Error()
			if ctx.Err() != nil {
				j.Error = "canceled"
			}
		}
		r.mu.Unlock()
		close(j.over)
	}()
	select {
	case <-j.over:
	case <-time.After(jobPatience):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return j.FileJob, nil
}

// Change runs one Op as a job.
func (s *Store) Change(op Op, after func(FileResult)) (FileJob, error) {
	name := op.Name
	if name == "" && len(op.Paths) > 0 {
		name = path.Base(op.Paths[0])
	}
	if op.Kind == OpFetch {
		name = path.Base(op.URL)
	}
	if op.Kind == opPlace || op.Kind == opUnpack {
		return FileJob{}, ErrNotFound
	}
	return s.Run(op.Kind, name, func(ctx context.Context, report func(int64, int64)) (FileResult, error) {
		res, err := s.Apply(ctx, op, report)
		if after != nil {
			after(res)
		}
		return res, err
	})
}

func (s *Store) Jobs() []FileJob {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	out := []FileJob{}
	for _, j := range s.run.list {
		out = append(out, j.FileJob)
	}
	return out
}

func (s *Store) CancelJob(id string) {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	for _, j := range s.run.list {
		if j.Id == id {
			j.cancel()
		}
	}
}
