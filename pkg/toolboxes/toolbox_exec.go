package toolboxes

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/aerth/mostly/godotenv"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/bashtooler"
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/orchardenv"
)

var Options = struct {
	// ToolDirEnv if true (default), load env from toolbox dir (e.g. toolbox/web/.env) for exec tool func
	ToolDirEnv bool
}{
	ToolDirEnv: true,
}

var toolargenvprefix = "TOOLARG_" // a nice prefix for tool scripts to use. none would break 'path'=>PATH 💥.

func getEnvironment(pyFilePath string) []string {
	if _, err := os.Stat(pyFilePath); err != nil {
		slog.Error("script not found, no env mode")
		return nil
	}

	envmap := map[string]string{}
	if Options.ToolDirEnv { // default true.
		// example:
		// otools/toolboxes/web/web_search.bash script should load FIRST OF otools/toolboxes/web/.env or otools/.env
		envFilename := filepath.Join(filepath.Dir(pyFilePath), ".env")
		if _, err := os.Stat(envFilename); err != nil { // otools/toolsboxes/web/.env does not exist
			// ../../ = skip box name, skip 'toolboxes'
			envFilename = filepath.Join(filepath.Dir(pyFilePath), "../../.env") // maybe otools/.env exists
		}
		if _, err := os.Stat(envFilename); err == nil {
			envmap, _ = godotenv.Read(envFilename) // toolboxes/boxname
		}
	}
	for _, v := range orchardenv.OKENVNAMES() {
		e := os.Getenv(v)
		v = strings.TrimPrefix(v, "SUBAGENT_") // pass SUBAGENT_ envs to tool call
		if _, found := envmap[v]; !found {     // allow dot env to override per-tool
			if e != "" {
				envmap[v] = e
			}
		}
	}

	// map2env
	eenv := make([]string, len(envmap))
	i := 0
	for k, v := range envmap {
		eenv[i] = k + "=" + v
		i++
	}
	return eenv
}

type (
	//ExecFunc         = mllm.callFuncV1B
	ExecFunc         = func(ctx context.Context, args json.RawMessage) (any, error)
	StaticExecFuncFS struct {
		Name string // eg: tooltest or read_file
		// readFile   func(string) ([]byte, error)
		toolmaker
		params     OrchParams // slice
		doInputEnv bool
		required   []string
		pyFilePath string
		features   Features
	}
)

// tool needs readFile at runtime (toolcall => readFile(script_name) => python stdin)
type toolmaker struct {
	basepath string
	readFile func(string) ([]byte, error)
	readDir  func(name string) ([]fs.DirEntry, error)
}

// makeExecFn for [mllm.Tool.Exec]
func (tmm toolmaker) makeExecFn(toolName string, params OrchParams, doInputEnv bool, pyFilePath string, features []Feature) ExecFunc {
	if toolName == "" {
		panic("toolName cannot be empty")
	}
	if pyFilePath == "" {
		panic("tool path cannot be empty")
	}
	var required []string
	for i := range params {
		if params[i].IsRequired {
			required = append(required, params[i].Name)
		}
	}
	s := StaticExecFuncFS{Name: toolName, toolmaker: tmm, required: required, doInputEnv: doInputEnv, pyFilePath: pyFilePath, params: params, features: features}
	return s.ExecV2
}

// ExecV2 wraps all toolbox funcs. if features require background/wait/job_id we wrap execFn in a bgwrap func.
func (s StaticExecFuncFS) ExecV2(ctx context.Context, args json.RawMessage) (any, error) {
	execFn := s.ExecV1
	features := s.features
	shouldWait := true
	if len(features) != 0 { // feature wait:true wait:false or wait (arg option)
		wf, hasWait := features.Get("wait")
		if wf.Args == "false" {
			hasWait = false
		}
		_, hasBG := features.Get("background")
		shouldWait = !hasWait && !hasBG
	}
	if !shouldWait {
		// usually [bgjobs.BgwrapV1]
		execFn = BackgroundToolWrapFunc(execFn)
	}
	got, err := execFn(ctx, args)
	if err != nil {
		return got, stackerr.Errorf("%w", err)
	}
	if got == nil {
		return nil, stackerr.Errorf("no result from tool")
	}
	return got, nil
}

func toMap(args json.RawMessage) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	err := json.Unmarshal(args, &m)
	if err != nil {
		return nil, stackerr.Errorf("%w", err)
	}
	return m, nil
}

// ExecV1 for [mllm.Tool.Exec]
//
// Called by a ToolRunner after llm generates a matching tool call.
func (s StaticExecFuncFS) ExecV1(ctx context.Context, args json.RawMessage) (any, error) {
	caller1, _ := mllm.CtxCaller(ctx)
	if len(caller1.ToolCalls) == 0 {
		slog.Warn(string(debug.Stack()))
		return nil, stackerr.Errorf("no tool calls found in context (use mllm.WithCaller)")
	}
	callIndex, ok := mllm.CtxCallIndex(ctx)
	if !ok {
		return nil, stackerr.Errorf("no call index found in context (use mllm.WithCallIndex)")
	}
	e, ok := mllm.CtxClient(ctx)
	if !ok {
		return nil, stackerr.Errorf("no client found in context (use mllm.WithClient)")
	}
	t1 := time.Now()
	defer func() {
		if d := time.Since(t1); d > time.Second {
			mllm.Slog().Info("done running tool", "function", s.Name, "duration", d.String())
		}
	}()
	if ctx.Err() != nil {
		slog.Warn("context is finished before tool could run", "err", ctx.Err(), "cause", context.Cause(ctx))
		return nil, ctx.Err()
	}
	var caller mllm.Call[map[string]json.RawMessage]
	if len(s.required) == 0 && len(caller1.ToolCalls) == 0 {
		// to make testing easy, we can call a no-arg tooltest without any real tool calls
	} else {
		err := json.Unmarshal(caller1.ToolCalls[callIndex], &caller)
		if err != nil {
			slog.Error("check", "raw", caller1.ToolCalls[callIndex])
			return nil, stackerr.Errorf("parse tool call: %w", err)
		}
	}

	if len(caller1.ToolCalls) != 0 && caller.Function.Name != s.Name {
		slog.Error("Toolbox tool name mismatch", "x", caller.Function.Name, "want", s.Name, "caller", caller1, "i", callIndex)
		for i := range caller1.ToolCalls {
			slog.Warn("debug:\n" + string(caller1.ToolCalls[i]))
		}
		return nil, stackerr.Errorf("Tool %q is currently unavailable", s.Name)
	}

	if e.Options != nil && e.Options.Debug > 0 {
		mllm.Slog().Info("RUN TOOL", "function", caller.Function.Name, "args", caller.Function.Arguments)
	}
	var execArgs []string // positional
	var inputFileContents string
	if len(s.params) == 0 && len(args) > 4 {
		slog.Warn("no params for this func but args given", "nargs", len(args))
		return nil, stackerr.Errorf("args given (%q) but none are allowed for this function", args)
	}
	argsmap := map[string]json.RawMessage{}
	if err := json.Unmarshal(args, &argsmap); err != nil {
		return nil, err
	}
	var err error

	// TOOL FEATURES: add job_id first

	var eenv0 []string
	if alreadyJobID, ok := argsmap["job_id"]; !ok { // give a job_id always
		jobID, ok := bgjobs.CtxJobID(ctx)
		if !ok { // allow tool-runner to give a job_id
			slog.Debug("had to generate a job ID")
			jobID = uuid.New()
		}
		ctx = bgjobs.WithJobID(ctx, jobID)
		argsmap["job_id"] = JSON(jobID.String())
		eenv0 = append(eenv0, fmt.Sprintf("%sJOB_ID=%s", toolargenvprefix, jobID.String()))
	} else {
		// args already had a job_id
		slog.Warn("tool MUST NOT have job_id param, use a different param name!!", "tool_name", s.Name, "job_id_arg", alreadyJobID)
	}

	// add feature args/env
	if len(s.features) != 0 {
		mllm.Slog().Info("running with features", "tool", s.Name, "features", s.features.Names())
	}
	for _, v := range s.features {
		if ctx, err = processFeature(ctx, argsmap, v); err != nil {
			return nil, err
		}
	}

	for i, param := range s.params { // s.params is slice
		if param.isSynthetic {
			eenv0 = append(eenv0, fmt.Sprintf("%s%s=%s", toolargenvprefix, strings.ToUpper(param.Name), string(argsmap[param.Name]))) // TODO: might have quote
			slog.Debug("skipping synthetic param", "name", param.Name)
			continue
		}
		if param.Name == "" {
			return nil, stackerr.Errorf("param has no name")
		}
		val, ok := argsGet(argsmap, param.Name)
		if !ok && slices.Contains(param.Required, param.Name) {
			return nil, stackerr.Errorf("required param %q was missing from function call", param.Name)
		}
		eenv0 = append(eenv0, fmt.Sprintf("%s%s=%s", toolargenvprefix, strings.ToUpper(param.Name), val))
		if !ok {
			// NOTE: optional arg was not present but is still a ordered positional arg for the script
			execArgs = append(execArgs, "")
			continue
		}
		if s.doInputEnv && inputFileContents == "" && i == len(s.params)-1 && param.Type[0] == "string" {
			s, ok := val.(string)
			if !ok {
				return nil, stackerr.Errorf("val is not a string (is %T)", val)
			}
			inputFileContents = s
			slog.Warn("inserting file", "bytes", len(s))
			execArgs = append(execArgs, "")
		} else {
			execArgs = append(execArgs, fmt.Sprint(val))
		}
	}

envs:
	for k, v := range argsmap {
		w := fmt.Sprintf("%s%s", toolargenvprefix, strings.ToUpper(k))
		for i := range eenv0 {
			if strings.HasPrefix(eenv0[i], w+"=") {
				continue envs
			}
		}
		var val any
		if err := json.Unmarshal(v, &val); err != nil {
			slog.Error("couldnt unmarshal json", "err", err)
			continue envs
		}
		eenv0 = append(eenv0, fmt.Sprintf("%s=%s", w, fmt.Sprint(val)))
	}

	var inputfilename string
	pyFilePath := s.pyFilePath
	if inputFileContents != "" { // for when inputs are too big NOTE: disabled and never happens for now.
		file, err := os.CreateTemp("", "orchard_input_*")
		if err != nil {
			return nil, stackerr.Errorf("invalid: %w", err)
		}
		mllm.Slog().Info("creating input file...", "size", len(inputFileContents), "name", file.Name())
		_, err = file.WriteString(inputFileContents)
		_ = file.Close()
		if err != nil {
			return nil, stackerr.Errorf("invalid: %w", err)
		}
		inputfilename = file.Name()
	}
	eenv := getEnvironment(pyFilePath)
	if inputfilename != "" {
		eenv = append(eenv, "INPUT_FILE="+inputfilename)
	}
	eenv = append(eenv, eenv0...) // add feature envs
	eenv = append(eenv, "ORCHARD_DEPTH="+fmt.Sprint(orchardenv.Depth()+1))
	var outputMessage string

	ext := filepath.Ext(pyFilePath)
	mllm.Slog().Debug("toolbox tool script running", "file", filepath.Base(pyFilePath), "args", execArgs, "ext", ext)
	var stderr string
	var ct string
	switch ext {
	case ".py":
		outputMessage, ct, err = bashtooler.RunPy(ctx, ".", eenv, s.readFile, pyFilePath, execArgs...)
	case ".lua":
		outputMessage, ct, err = bashtooler.RunLua(ctx, ".", eenv, s.readFile, pyFilePath, execArgs...)
	case ".bash":
		outputMessage, stderr, ct, err = bashtooler.RunBash(ctx, ".", eenv, s.readFile, pyFilePath, execArgs...)
	case ".js", ".ts":
		panic("soon")
	default:
		outputMessage, stderr, ct, err = bashtooler.RunExecutable(ctx, ".", eenv, s.readFile, pyFilePath, execArgs...)
	}
	if err != nil {
		outputMessage += fmt.Sprintf("Error running tool script %q: %+v", shortish(pyFilePath), err)
	}
	outputMessage = strings.TrimPrefix(outputMessage, "/dev/stdin: ") // TODO: some errors show /dev/stdin because that is the name of the input file
	if strings.HasPrefix(ct, "image/") {                              // raw image tool
		if stderr == "" {
			stderr = "(Image attached)"
		}
		return &mllm.ToolOut{S: stderr, I: [][]byte{[]byte(outputMessage)}}, nil
	}
	return outputMessage, nil
}

func JSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err.Error())
	}
	return b
}

func shortish(full string) string {
	dir := filepath.Base(filepath.Dir(full))
	base := filepath.Base(full)
	return filepath.Join(dir, base)
}
