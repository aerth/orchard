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
	"strings"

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

//featureOptionNames = []string{"wait"} // Features to KEEP for arguments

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
//var featureRequirements = map[string][]string{
//"wait": {"job_id"}, //
//}

/*func (f Features) NamesForWithout() []string {
	return slices.DeleteFunc(f.Names(), func(toolfeaturename string) bool {
		return !slices.Contains(featureOptionNames, toolfeaturename)
	})
}*/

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

// checkFeatureRequirements for checking at runtime (at parse time) if a tool will be included
//
// non-nil error should skip the tool
func checkFeatureRequirements(filename string, feature Feature) error {
	switch feature.Name {
	default:
		return nil
	case "path": // the tool requires a command to be in the path
		needCommands := strings.Split(feature.Args, ",")
		for _, needCommand := range needCommands {
			if _, err := exec.LookPath(needCommand); err != nil {
				return stackerr.Errorf("command %s %w", needCommand, ErrFeaturePath)
			}
		}
	case "env": // the tool requires an environment variable to be set at runtime (not at parse/load)

		// first collect all env k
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
		ok := false
		// now split arg by comma
		for needEnv := range strings.SplitSeq(feature.Args, ",") {
			needEnv = strings.TrimSpace(needEnv)
			if _, ok := ee[needEnv]; !ok {
				slog.Warn("feature missing env", "env", needEnv, "filename", filename)
				return stackerr.Errorf("env %s %w", needEnv, ErrFeatureEnv)
			}
			ok = true
		}
		if !ok {
			return stackerr.Errorf("bad 'env' feature spec in tool script %q, need env to check", filename)
		}
	}
	return nil
}

func dontSetPlainVar(s string) bool {
	s = strings.ToLower(s)
	return slices.Contains([]string{"path", "env", "job_id"}, s)
}

func SupportedFeatures() []string {
	return []string{"env", "path", "job_id"}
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
	case "database": // gives the chat database to the tool (convo_introspection tool for example)
		argsmap["database"] = JSON(orchardenv.DatabasePath()) // TODO: use other path and move it after?
	case "thread_id": // gives the conversation thread id (convo_introspection tool for example)
		argsmap["thread_id"] = JSON(e.ThreadID)
	case "job_id", "path", "env": // feature "requirement"
		// handled elsewhere ([loadFeature])
	case "bgdir": // main bgdir
		bgdir := bgjobs.BGDir()
		argsmap["bgdir"] = JSON(bgdir)
	case "jobs_list":
		argsmap["jobs_list"] = JSON(bgjobs.ListJobs())
	case "background", "wait": // TODO: remove 'wait' prefer 'background'
		if feature.Args != "" {
			return ctx, stackerr.Errorf("background feature requires no arguments")
		}
		// no change, will be detected elsewhere
	default:
		slog.Warn("unknown feature, should you update orchard?", "feature_name", feature.Name)
		if debugTools {
			return ctx, stackerr.Errorf("unknown feature: %s", feature.Name)
		}
		// ignore
	}

	return ctx, nil
}

var debugTools = os.Getenv("ORCHARD_DEBUG_TOOLS") == "1"

func must[T any](s T, err error) T {
	if err != nil {
		panic(err.Error())
	}
	return s
}
