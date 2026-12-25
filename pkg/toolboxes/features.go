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

func SupportedFeatures() []string {
	return []string{
		"env", "path", "background", "database",
		"thread_id", "bgdir", "jobs_list", "wait",
		"job_id", "perm",
	}
}

type Feature struct {
	Name string // Feature: foo:bar baz => Name = "foo"
	Args string // Feature: foo:bar baz => Args = "bar baz"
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
	ErrFeaturePath     = errors.New("executable not found in path")
	ErrFeatureEnv      = errors.New("environment variable not present")
	ErrToolUnsupported = errors.New("tool is unsupported")
	ErrToolWritable    = errors.New("tool is writable but orchard session is read-only")
)

var allowUnsupported = os.Getenv("ORCHARD_ALLOW_UNSUPPORTED_FEATURES") == "1"

// checkFeatureRequirements for checking at runtime (at parse time) if a tool will be included
//
// non-nil error should skip the tool
func checkFeatureRequirements(filename string, feature Feature) error {
	switch feature.Name {
	default:
		if !allowUnsupported && !slices.Contains(SupportedFeatures(), feature.Name) {
			return stackerr.Errorf("unknown tool feature in %q: %s %w", filepath.Base(filename), feature.Name, ErrToolUnsupported) // we cant silently ignore unknown features
		}
		return nil
	case "perm":
		if feature.Args == "" {
			return stackerr.Errorf("missing args for perm tool feature in %q", filepath.Base(filename))
		}
		if feature.Args != "read" && feature.Args != "write" {
			return stackerr.Errorf("perm tool feature in %q must be 'read' or 'write'", filepath.Base(filename))
		}
		if feature.Args == "write" && orchardenv.IsReadOnly() {
			return stackerr.Errorf("%w", ErrToolWritable)
		}
		return nil
	case "path": // the tool requires a command to be in the path
		needCommands := strings.Split(feature.Args, ",")
		for _, needCommand := range needCommands {
			if _, err := exec.LookPath(needCommand); err != nil {
				return stackerr.Errorf("path %s %w", needCommand, ErrFeaturePath)
			}
		}
		return nil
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
				slog.Warn("tool feature missing env", "env", needEnv, "filename", filename)
				return stackerr.Errorf("env %s %w", needEnv, ErrFeatureEnv)
			}
			ok = true
		}
		if !ok {
			return stackerr.Errorf("bad 'env' tool feature spec in tool script %q, use: \"Feature: env:FOO,BAR\"", filename)
		}
		return nil
	}
}

func dontSetPlainVar(s string) bool {
	s = strings.ToLower(s)
	return slices.Contains([]string{"path", "env", "job_id", "perm"}, s)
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
	case "job_id", "path", "env", "perm": // feature "requirement"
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
