package toolboxes

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/aerth/mostly/godotenv"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"

	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/orchardenv"
)

type Feature struct {
	Name string // Features: foo:bar baz => foo
	Args string // Features: foo:bar baz => bar baz
}
type Features []Feature

func (f Features) Contains(name string) bool {
	return slices.Contains(f.Names(), name)
}

func (f Features) Get(name string) (Feature, bool) {
	for _, v := range f {
		if v.Name == name {
			return v, true
		}
	}
	return Feature{}, false
}

var (
	featureOptionNames = []string{"wait"} // Features to KEEP for arguments

	// featureRequirements must be set by llm if param required: TODO: use this func
	// other features are hidden/masked from llm tool spec and placed in cmdline args by [StaticExecFuncFS.ExecV1]
	//
	// Example using 'wait' feature:
	//
	// Param: prompt - Prompt for sub-agent
	// Param: wait - Wait for task to finish [boolean] [required]
	// Param: job_id - job id uuid given by manager [string] [required]
	// Feature: wait
	// Feature: job_id
	featureRequirements = map[string][]string{
		"wait": {"job_id"}, //
	}
)

func (f Features) NamesForWithout() []string {
	return slices.DeleteFunc(f.Names(), func(toolfeaturename string) bool {
		return !slices.Contains(featureOptionNames, toolfeaturename)
	})
}

func (f Features) Names() []string {
	if len(f) == 0 {
		return nil
	}
	a := make([]string, len(f))
	for i := range f {
		a[i] = f[i].Name
	}
	return a
}

var (
	ErrFeaturePath = errors.New("executable not found in path")
	ErrFeatureEnv  = errors.New("environment variable not present")
)

func loadFeature(filename string, feature Feature) error {
	switch feature.Name {
	case "path":
		needCommands := strings.Split(feature.Args, ",")
		for _, needCommand := range needCommands {
			if _, err := exec.LookPath(needCommand); err != nil {
				return stackerr.Errorf("command %s %w", needCommand, ErrFeaturePath)
			}
		}
	case "env":

		checkElsewhere := true //filepath.IsAbs(filename)
		ee := map[string]string{}
		maps.Copy(ee, orchardenv.OKENVMAP())
		if checkElsewhere {
			bucketenv := filepath.Join(filepath.Dir(filename), ".env")              // neighboring .env
			tbdirenv := filepath.Join(filepath.Dir(filepath.Dir(filename)), ".env") // or main toolbox .env
			{
				got, err := godotenv.Read(bucketenv)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					slog.Error("err", "err", err)
				}
				maps.Copy(ee, got)
			}
			{
				got, err := godotenv.Read(tbdirenv)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					slog.Error("err", "err", err)
				}
				maps.Copy(ee, got)
			}
		}
		for needEnv := range strings.SplitSeq(feature.Args, ",") {
			needEnv = strings.TrimSpace(needEnv)
			if _, ok := ee[needEnv]; !ok {
				slog.Warn("feature missing env", "env", needEnv, "filename", filename)
				return stackerr.Errorf("env %s %w", needEnv, ErrFeatureEnv)
			}
		}
	}
	return nil
}

func dontSetPlainVar(s string) bool {
	s = strings.ToLower(s)
	return slices.Contains([]string{"path", "env", "job_id"}, s)
}

// processFeature during tool run. argsmap is being modified
//
// see [parsePythonMetadata]
func processFeature(ctx context.Context, argsmap map[string]json.RawMessage, feature Feature) (context.Context, error) {
	//caller1, _ := mllm.CtxCaller(ctx)
	e, _ := mllm.CtxClient(ctx)
	if feature.Name == "" {
		slog.Warn("broken feature no name", "feature", feature)
		return ctx, nil
	}
	if dontSetPlainVar(feature.Name) {
		return ctx, nil
	}
	if _, ok := argsmap[feature.Name]; ok {
		return ctx, stackerr.Errorf("already had arg: %s", feature.Name)
	}
	// if this parameter matches the feature name
	// add the feature as if the llm called with these args
	switch feature.Name {
	case "database":
		argsmap["database"] = JSON(orchardenv.DatabasePath()) // TODO: use other path and move it after?
	case "thread_id":
		argsmap["thread_id"] = JSON(e.ThreadID)
	case "job_id":
		// handled elsewhere
	case "bgdir":
		jobID := uuid.MustParse(must(strconv.Unquote(string(argsmap["job_id"])))) // TODO: simplify
		jobdir := filepath.Join(bgjobs.BGDir(), jobID.String())
		argsmap["bgdir"] = JSON(jobdir)
		_ = os.MkdirAll(jobdir, 0o700)
	case "jobs_list":
		argsmap["jobs_list"] = JSON(bgjobs.ListJobs())
	case "wait":
		_ = featureRequirements // TODO:
		if feature.Args != "" {
			argsmap["wait"] = JSON(feature.Args)
		}
		// no change, will be detected elsewhere
	default:
		slog.Warn("unknown feature, should you update orchard?", "feature_name", feature.Name)
		// ignore
	}

	return ctx, nil
}

func must[T any](s T, err error) T {
	if err != nil {
		panic(err.Error())
	}
	return s
}
