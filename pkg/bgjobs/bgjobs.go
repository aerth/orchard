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
	Name       string
	Args       json.RawMessage
	JobID      uuid.UUID
	isFinished bool
	// reportArgs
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

// ErrCancelled is the context cause for cancelled jobs
var ErrCancelled = errors.New("job cancelled")

// CancelFile returns the marker file path for a job.
//
// A separate process (e.g. orchard-io --cancel-job <uuid>) creates this file
// to cancel the job. [JobState.run] watches for it, which works across
// process boundaries where the in-memory jobs map cannot.
func CancelFile(jobID uuid.UUID) string {
	return filepath.Join(bgdir, jobID.String(), "cancel.txt")
}

// CancelJob asks a job to cancel via the filesystem marker, so it works from
// any orchard process, not just the one that started the job.
//
// Caller must call [JobState.Cancel] (from [PeekJob]) in the same process
// where the job is running, since a cancel in another process only writes
// the marker file.
func CancelJob(jobID uuid.UUID) error {
	jobdir := filepath.Join(bgdir, jobID.String())
	if _, err := os.Stat(jobdir); err != nil {
		return stackerr.Errorf("job dir not found: %w", err)
	}
	if err := os.WriteFile(CancelFile(jobID), fmt.Appendf(nil, "%d", time.Now().Unix()), 0o644); err != nil {
		return stackerr.Errorf("%w", err)
	}
	slog.Info("cancelled background job", "id", jobID)
	return nil
}

// CancelAllJobs cancels all in-process jobs (their cancel funcs) and all
// filesystem jobs (cancel markers). Intended for a TUI ctrl+c handler.
func CancelAllJobs() {
	for _, id := range ListJobs() {
		if j, ok := PeekJob(id); ok && j.Cancel != nil {
			j.Cancel(ErrCancelled)
		}
	}
	for _, id := range ListJobsFS() {
		_ = CancelJob(id) // markers reach jobs in other processes
	}
}

// watchCancel watches the cancel marker file and cancels the job when it appears
func (j JobState) watchCancel() {
	cancelFile := CancelFile(j.JobID)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-j.Ctx.Done():
			return
		case <-ticker.C:
			if _, err := os.Stat(cancelFile); err == nil {
				j.Cancel(ErrCancelled)
				return
			}
		}
	}
}

// BgwrapV1 wraps execFn in a background goroutine
//
// signature matches toolboxes.ExecFunc
func BgwrapV1(execFn func(ctx context.Context, args json.RawMessage) (any, error)) func(ctx context.Context, args json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		if noBg {
			slog.Warn("no-background mode, will run in foreground")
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
			//		slog.Warn("job id was found for background job, will use that one", "name", name)
		} else {
			slog.Warn("job id was not found for background job, will make new one", "name", name)
			jobID = uuid.New()
			ctx = WithJobID(ctx, jobID)
		}
		job := NewJob(ctx, jobID, name, args)
		jobs.RegisterJob(jobID, job)
		err := os.MkdirAll(filepath.Join(bgdir, jobID.String()), 0o750)
		if err != nil {
			return nil, stackerr.Errorf("%w", err)
		}
		_, err = os.Create(job.StartedFile())
		if err != nil {
			return nil, stackerr.Errorf("%w", err)
		}
		slog.Info("job starting", "jobID", jobID, "name", name)
		go job.run(execFn)
		return makejobmessage(job), nil
	}
}

var ErrFinishedOK = errors.New("job finished ok")

func ListJobsFS() []uuid.UUID {
	found, err := filepath.Glob(filepath.Join(bgdir, "*/"))
	if err != nil {
		slog.Error("glob", "err", err)
	}
	if err != nil {
		slog.Error("glob", "err", err)
	}
	if len(found) == 0 {
		slog.Info("no background jobs found")
		return nil
	}
	a := make([]uuid.UUID, 0, len(found))
	for i := range found {
		//println(i, found[i])
		id, err := uuid.Parse(filepath.Base(found[i]))
		if err != nil {
			slog.Error("parse", "err", err, "tried", found[i])
			continue
		}
		if _, err := os.Stat(FinishedFile(id)); err == nil {
			continue
		}
		a = append(a, id)
	}
	return a
}

func (j JobState) run(execFn func(ctx context.Context, args json.RawMessage) (any, error)) {
	t1 := time.Now()
	goingFile := j.StartedFile()
	finishFile := j.FinishedFile()
	go j.watchCancel()
	if goingFile == "" {
		slog.Error("no started file for job", "job", j.JobID)
		return
	}
	_ = os.MkdirAll(filepath.Dir(goingFile), 0o755)
	_ = os.WriteFile(goingFile, fmt.Appendf(nil, "%d", time.Now().Unix()), 0o644)
	defer func() {
		if r := recover(); r != nil {
			slog.Error("job panic", "job", j.JobID, "panic", r, "stack", string(debug.Stack()))
			j.Cancel(stackerr.Errorf("panic: %v", r))
		}
		j.Cancel(ErrFinishedOK)
		_ = os.WriteFile(finishFile, fmt.Appendf(nil, "%d", time.Now().Unix()), 0o644) // for wait-for-job flag command [WaitForJobs]
		slog.Info("done with background job", "id", j.JobID, "name", j.Name, "d", time.Since(t1).Truncate(time.Second).String(), "name", j.Name)
	}()
	outputFile := j.OutputFile()
	got, err := execFn(j.Ctx, j.Args)
	if err != nil {
		j.Cancel(err)
		_ = os.WriteFile(outputFile, []byte(fmt.Sprintf("%+v", err)), 0o644)
		return
	}
	_ = os.WriteFile(outputFile, []byte(fmt.Sprintf("%+v", got)), 0o644)
	j.Cancel(ErrFinishedOK)
}

func (j JobState) StartedFile() string {
	startedFile := filepath.Join(bgdir, j.JobID.String(), "started.txt")
	return startedFile
}

func (j JobState) OutputFile() string {
	outputFile := filepath.Join(bgdir, j.JobID.String(), "output.txt")
	return outputFile
}

func (j JobState) FinishedFile() string {
	return FinishedFile(j.JobID)
}

func FinishedFile(jobID uuid.UUID) string {
	return filepath.Join(bgdir, jobID.String(), "finished.txt")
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

func NewJob(ctx context.Context, jobID uuid.UUID, name string, args json.RawMessage) JobState {
	if jobID == uuid.Nil() {
		panic("job id is nil")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	job := JobState{Ctx: ctx, Cancel: cancel, Args: args, JobID: jobID, Name: name, isFinished: false}
	/*	WorkLog:     filepath.Join(bgdir, jobID.String(), "work.log"),
		StartedFile: filepath.Join(bgdir, jobID.String(), "started.txt"),
		DB:          filepath.Join(bgdir, jobID.String(), "history.db"),
		Output:      filepath.Join(bgdir, jobID.String(), "output.txt"),
	*/
	return job
}

func makejobmessage(reportArgs JobState) string {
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
	t1 := time.Now()
	knownJobs := ListJobsFS()
	wantJobs := knownJobs
	// list jobs that other orchard instance has
	if j == "" {
		j = "all"
	}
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
	defer func() {
		if time.Since(t1) > time.Second*3 {
			slog.Info("done waiting for jobs to finish", "jobs", wantJobs, "d", time.Since(t1).Truncate(time.Millisecond).String())
		}
	}()
Waiting:
	for _, jobID := range wantJobs {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var createTime time.Time
		jobdir := filepath.Join(bgdir, jobID.String())
		if st, err := os.Stat(jobdir); err == nil && st != nil {
			createTime = st.ModTime()
		}
		if createTime.IsZero() {
			fmt.Printf("Warning: could not determine creation time for job %s.\n", jobID)
			continue Waiting
		}
		finishFile := FinishedFile(jobID)
		jobLogFile := filepath.Join(jobdir, "worklog.json")
		t1 := time.Now()
		for i := 0; ; i++ {
			var isStarted, isFinished bool
			if _, err := os.Stat(JobState{JobID: jobID}.StartedFile()); err == nil {
				isStarted = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return stackerr.Errorf("error checking if job is started: %w", err)
			}
			if _, err := os.Stat(finishFile); err == nil {
				isFinished = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return stackerr.Errorf("error checking if job is finished: %w", err)
			}
			if !isStarted && !isFinished && time.Since(createTime) > time.Minute {
				fmt.Println("Warning: Job was created but not started or finished.", jobID)
				continue Waiting
			}

			switch {
			case !isFinished:
				select {
				case <-time.After(time.Second):
				case <-ctx.Done():
					return context.Cause(ctx)
				}
				if i%60 == 0 {
					slog.Info("still waiting for job to finish", "job", jobID.String(), "since", time.Since(t1).String())
				}
			case isFinished:
				fmt.Println("Job is finished. Detailed log may be in", jobLogFile)
				fmt.Println("Job output is in", JobState{JobID: jobID}.OutputFile())
				continue Waiting
			}

		}
	}
	fmt.Printf("Done waiting for %d jobs to finished\n", len(wantJobs))
	return nil
}
