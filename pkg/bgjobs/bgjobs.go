// Package bgjobs for background jobs
package bgjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
)

// JobState holds the read-only state of a background job
//
// created by [NewJob]
type JobState struct {
	Ctx        context.Context
	Cancel     context.CancelCauseFunc
	Args       json.RawMessage
	JobID      uuid.UUID
	isFinished bool
	reportArgs
}

// IsFinished returns true if the job is finished-but-not-consumed
func IsFinished(jobID uuid.UUID) (bool, bool) {
	j, ok := PeekJob(jobID)
	return j.isFinished, ok
}

type jobst[T any] struct {
	m  map[uuid.UUID]T
	mu sync.Mutex
}

var jobs = jobst[JobState]{m: map[uuid.UUID]JobState{}}

// PeekJob returns the job state without consuming it
func PeekJob(id uuid.UUID) (JobState, bool) {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	a, ok := jobs.m[id]
	return a, ok
}

// UpdateJob marks the job as finished
func UpdateJob(id uuid.UUID, isFinished bool) {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()

	jobs.m[id] = JobState{
		Ctx:        jobs.m[id].Ctx,
		Cancel:     jobs.m[id].Cancel,
		Args:       jobs.m[id].Args,
		JobID:      jobs.m[id].JobID,
		isFinished: isFinished,
	}
}

// ConsumeJob removes the job from the list.
//
// Caller must call Cancel if not nil
func ConsumeJob(id uuid.UUID) (JobState, bool) {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	a, ok := jobs.m[id]
	delete(jobs.m, id)
	return a, ok
}

// ListJobs lists known jobs managed by this instance
func ListJobs() []uuid.UUID {
	return jobs.ListJobs()
}

func (j *jobst[T]) UpdateJob(id uuid.UUID, v T) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.m[id] = v
}

func (j *jobst[T]) ListJobs() []uuid.UUID {
	j.mu.Lock()
	defer j.mu.Unlock()
	a := slices.Collect(maps.Keys(j.m))
	return a
}

func (j *jobst[T]) RegisterJob(id uuid.UUID, v T) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.m == nil {
		j.m = map[uuid.UUID]T{}
	}
	j.m[id] = v
}

var noBg = os.Getenv("ORCHARD_WAIT") == "1"

// BgwrapV1 wraps execFn in a background goroutine
//
// signature matches toolboxes.ExecFunc
func BgwrapV1(execFn func(ctx context.Context, args json.RawMessage) (any, error)) func(ctx context.Context, args json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		if noBg {
			return execFn(ctx, args)
		}
		call, ok := mllm.CtxCall[json.RawMessage](ctx)
		if !ok {
			slog.Warn("no ctx was found for background job, will run in foreground")
			return execFn(ctx, args)
		}
		name := call.Function.Name
		jobID, ok := CtxJobID(ctx)
		if ok {
			slog.Warn(string(debug.Stack()))
			slog.Warn("job id was found for background job, will use that one", "name", name)
		} else {
			jobID = uuid.New()
			ctx = WithJobID(ctx, jobID)
		}
		job := NewJob(ctx, jobID, args)
		jobs.RegisterJob(jobID, job)
		go job.run(execFn)
		return makejobmessage(job.reportArgs), nil
	}
}

var ErrFinishedOK = errors.New("job finished ok")

func ListJobsFS() []uuid.UUID {
	found, err := filepath.Glob(filepath.Join(bgdir, "*", "started.txt"))
	if err != nil {
		slog.Error("glob", "err", err)
	}
	if len(found) == 0 {
		slog.Info("none found")
		return nil
	}
	a := make([]uuid.UUID, len(found))
	for i := range found {
		//println(i, found[i])
		id, err := uuid.Parse(filepath.Base(filepath.Dir(found[i])))
		if err != nil {
			slog.Error("parse", "err", err)
			continue
		}
		a[i] = id
	}
	return a
}

func (j JobState) run(execFn func(ctx context.Context, args json.RawMessage) (any, error)) {
	t1 := time.Now()
	goingFile := j.StartedFile
	_ = os.MkdirAll(filepath.Dir(goingFile), 0o755)
	_ = os.WriteFile(goingFile, fmt.Appendf(nil, "%d", time.Now().Unix()), 0o644)
	defer func() {
		if r := recover(); r != nil {
			slog.Error("job panic", "job", j.JobID, "panic", r, "stack", string(debug.Stack()))
			j.Cancel(stackerr.Errorf("panic: %v", r))
		}
		j.Cancel(ErrFinishedOK)
		slog.Info("done with job", "id", j.JobID, "d", time.Since(t1).Truncate(time.Second).String())

		_ = os.Remove(goingFile)
	}()
	outputFile := j.Output
	got, err := execFn(j.Ctx, j.Args)
	if err != nil {
		j.Cancel(err)
		_ = os.WriteFile(outputFile, []byte(fmt.Sprintf("%+v", err)), 0o644)
		return
	}
	_ = os.WriteFile(outputFile, []byte(fmt.Sprintf("%+v", got)), 0o644)
	j.Cancel(ErrFinishedOK)
}

type reportArgs struct {
	JobID       string
	DB          string
	Output      string
	WorkLog     string
	StartedFile string // exists while running, deleted when finished // TODO:  .lock ?
}

var bgdir = "tmp/orchard/bg"

func SetBgDir(s string) error {
	if s == "" {
		slog.Warn("ignoring empty --bgdir")
		s = bgdir
	}
	if err := os.MkdirAll(s, 0o755); err != nil {
		return stackerr.Errorf("%w", err)
	}
	bgdir = s
	return nil
}

func BGDir() string {
	return bgdir
}

func NewJob(ctx context.Context, jobID uuid.UUID, args json.RawMessage) JobState {
	if jobID == uuid.Nil() {
		panic("job id is nil")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	job := JobState{Ctx: ctx, Cancel: cancel, Args: args, JobID: jobID}
	rep := reportArgs{
		JobID:       jobID.String(),
		WorkLog:     filepath.Join(bgdir, jobID.String(), "work.log"),
		StartedFile: filepath.Join(bgdir, jobID.String(), "started.txt"),
		DB:          filepath.Join(bgdir, jobID.String(), "history.db"),
		Output:      filepath.Join(bgdir, jobID.String(), "output.txt"),
	}
	job.reportArgs = rep
	return job
}

func makejobmessage(reportArgs reportArgs) string {
	return fmt.Sprintf("Created background job with id %s", reportArgs.JobID)
}

type ctxk string

var ctxkJobID ctxk = "ctxjobid"

func WithJobID(ctx context.Context, jobID uuid.UUID) context.Context {
	return context.WithValue(ctx, ctxkJobID, jobID)
}

func CtxJobID(ctx context.Context) (uuid.UUID, bool) {
	v, ok := ctx.Value(ctxkJobID).(uuid.UUID)
	return v, ok
}

func WaitForJobs(ctx context.Context, j string) error {
	knownJobs := ListJobsFS()
	wantJobs := knownJobs
	// list jobs that other orchard instance has
	if j != "all" {
		jobID, err := uuid.Parse(j)
		if err != nil {
			fmt.Printf("invalid job id: %q\n", j)
			fmt.Println("Known jobs:", wantJobs)
			return stackerr.Errorf("job id is not a valid uuid: %w", err)
		}
		wantJobs = []uuid.UUID{jobID}
	}
	bgdir := BGDir()
	if bgdir == "" {
		return stackerr.Errorf("bgdir is not set")
	}

	for _, jobID := range wantJobs {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var createTime time.Time
		jobdir := filepath.Join(bgdir, jobID.String())
		if st, err := os.Stat(jobdir); err == nil && st != nil {
			createTime = st.ModTime()
		}

		startedFile := filepath.Join(jobdir, "started.txt")
		outputFile := filepath.Join(jobdir, "output.json")
		jobLogFile := filepath.Join(jobdir, "worklog.json")
		t1 := time.Now()
		for i := 0; ; i++ {
			var isStarted, isFinished bool
			if _, err := os.Stat(startedFile); err == nil {
				isStarted = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return stackerr.Errorf("error checking if job is started: %w", err)
			}
			if _, err := os.Stat(outputFile); err == nil {
				isFinished = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return stackerr.Errorf("error checking if job is finished: %w", err)
			}
			if !isStarted && !isFinished && time.Since(createTime) > time.Minute {
				fmt.Println("Warning: Job was created but not started or finished.", jobID)
				continue
			}

			switch {
			case isStarted:
				time.Sleep(time.Second * 2)
				if i%10 == 0 {
					slog.Info("still waiting for job to start", "job", jobID.String(), "since", time.Since(t1).String())
				}
			case isFinished:
				fmt.Println("Job is finished. Detailed log is in", jobLogFile)
				fmt.Println("Job output is in", outputFile)
				return nil
			}

		}
	}
	fmt.Println("Done waiting.", wantJobs, len(wantJobs))
	return nil
}
