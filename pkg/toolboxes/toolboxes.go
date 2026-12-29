// Package toolboxes ...
package toolboxes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"log"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aerth/orchard/pkg/rege"
	"github.com/aerth/orchard/pkg/yoke"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
)

// LoadDynamicTools colon separated list of dirs
//
// should replace [New]
func LoadDynamicTools(dir string) (mllm.Tools, error) {
	homedir, _ := os.UserHomeDir()
	if homedir == "" {
		homedir = "."
	}
	var a mllm.Tools
	for dir := range strings.SplitSeq(dir, ":") {
		dir = strings.Replace(dir, "~", homedir, 1)
		dir = os.ExpandEnv(dir)
		dir = strings.TrimSpace(dir)
		dir = filepath.Clean(dir)
		if dir == "." { // Clean returns '.'
			continue
		}
		box, err := loadDynamicToolsSingleDir(dir)
		if err != nil {
			return a, stackerr.Errorf("%w", err)
		}
		a = append(a, box...)
	}
	return a, nil
}

func loadDynamicToolsSingleDir(dir string) (mllm.Tools, error) {
	box, err := NewToolboxFS(dir)
	if err != nil {
		return nil, stackerr.Errorf("%w", err)
	}
	return box.AllTools(), nil
}

// AllTools does not include the manager t.ToolSpec()
func (t *ToolboxManager) AllTools() Tools {
	if t == nil {
		return nil
	}
	var a Tools
	for i := range t.Toolboxes {
		a = append(a, t.Toolboxes[i].ToolSpecs()...)
	}
	a = append(a, t.AdditionalTools...)
	//a = append(a, t.ToolSpec())
	return a
}

func (t *ToolboxManager) CountAllTools() int {
	n := 0
	for i := range t.Toolboxes {
		n += len(t.Toolboxes[i].Tools)
	}
	return n
}

func (t *ToolboxManager) GetName() string {
	return ToolboxManagerName
}

func (t *ToolboxManager) GetDescription() string {
	return "Open a toolbox that contains more tools."
}

type Toolbox struct {
	Name    string
	Ordered []string // optional
	Tools   map[string]AnyTool
}

type AnyTool interface {
	// GetName() string
	// GetDescription() string
	json.Marshaler
}
type Toolboxes []Toolbox

func (t Toolboxes) NamesAny() []any {
	a := make([]any, len(t))
	for i := range a {
		a[i] = t[i].Name
	}
	return a
}

func (t Toolboxes) Names() []string {
	a := make([]string, len(t))
	for i := range a {
		a[i] = t[i].Name
	}
	return a
}

func (t *Toolboxes) Add(t2 ...Toolbox) Toolboxes {
	*t = append(*t, t2...)
	return *t
}

type (
	Tools = mllm.Tools
	Tool  = mllm.Tool
	//ToolFunctionRaw struct {
	//	Name, Description string
	//	Parameters        any
	//}
)

type ToolFunction struct {
	Name        string            `json:"name,omitempty"`
	Description string            `json:"description,omitempty"`
	Parameters  OrchParamsWrapper `json:"parameters"`
	Features    Features          `json:"features,omitempty"`
}
type OrchParamsWrapper struct {
	Type       string       `json:"type,omitempty"`
	Required   []string     `json:"required,omitempty"`
	Properties OrchParamMap `json:"properties"`
}

func (o OrchParamsWrapper) ToList() []OrchParam {
	a := make([]OrchParam, len(o.Properties))
	i := 0
	for _, v := range o.Properties {
		a[i] = v
		i++
	}
	return a
}

func (t *Toolbox) ToolSpecs() Tools {
	var a Tools
	// iterate in a deterministic order (t.Ordered) so the tool list sent
	// to the API is stable across restarts, keeping the prompt cache warm.
	names := t.Ordered
	if len(names) == 0 {
		names = slices.Collect(maps.Keys(t.Tools))
		slices.Sort(names)
	}
	for _, name := range names {
		v := t.Tools[name]
		if orchtool, ok := v.(Tool); ok {
			a = append(a, orchtool)
			continue
		} else {
			slog.Warn("invalid tool", "name", name, "typ", fmt.Sprintf("%T", v))
		}
	}
	return a
}

func (t Toolbox) Export() Tools {
	return t.ToolSpecs()
}

func (t Toolboxes) MustByName(name string) *Toolbox {
	x, ok := t.ByName(name)
	if !ok {
		panic(fmt.Sprintf("not ok: %s is not in %q", name, t.Names()))
	}
	return x
}

func (t Toolboxes) ByName(name string) (*Toolbox, bool) {
	for i := range t {
		if t[i].Name == name {
			//		mllm.Slog().Warn("byname", "want", name, "checking", t[i].Name)
			return &t[i], true
		}
	}
	return nil, false
}

func (t Toolbox) GetDescriptionUnopened() string {
	return fmt.Sprintf("open %s", t.DescribeUnopened())
}

func (t Toolbox) DescribeUnopened() string {
	return fmt.Sprintf("toolbox %q: contains %d tools that are currently unavailable (%q)", t.Name, len(t.Tools), slices.Collect(t.Names()))
}

func (t Toolbox) DescribeOpened() string {
	return fmt.Sprintf("toolbox %q: contains %d tools that are currently available (%q)", t.Name, len(t.Tools), slices.Collect(t.Names()))
}

func (t Toolbox) Names() iter.Seq[string] {
	return maps.Keys(t.Tools)
}

func (t Toolbox) ByName(name string) AnyTool {
	x := t.Tools[name]
	return x
}

// GetFileEnvironDetect eturns [FOO,BAR,BAZ] from FOO=42\nBAR=x\nBAZ=123
func GetFileEnvironDetect(b []byte, reg *regexp.Regexp) ([]string, error) {
	// Matches: export KEY="val", KEY='val', or KEY=val
	matches := reg.FindAllStringSubmatch(string(b), -1)

	keys := make([]string, 0, len(matches))
	seen := make(map[string]bool)
	for _, m := range matches {
		if !seen[m[1]] {
			keys = append(keys, m[1])
			seen[m[1]] = true
		}
	}
	return keys, nil
}

// GetPythonFileEnvironKeys returns [FOO,BAR,BAZ] from `.get(` or `getenv(`
func GetPythonFileEnvironKeys(b []byte) ([]string, error) {
	matches := rege.PythonEnvironKeys.FindAllStringSubmatch(string(b), -1)

	keys := make([]string, len(matches))
	for i, m := range matches {
		keys[i] = m[1] // Extract the captured quote group
	}
	return keys, nil
}

const MaxToolboxes = 20

type (
	OrchParams []OrchParam
	OrchParam  struct { // a single param arg such as 'filename' string
		Name        string            `json:"-"`
		Description string            `json:"description"`
		Type        yoke.PropertyType `json:"type"`
		Properties  *yoke.Property    `json:"properties,omitempty"` // for inner
		Required    []string          `json:"required,omitempty"`   // if any
		IsRequired  bool              `json:"-"`
		isSynthetic bool              // internal for adding feature args
	}
)

func (o OrchParam) MarshalJSON() ([]byte, error) {
	var props yoke.Property
	if o.Properties != nil {
		props = *o.Properties
	}
	if props.Description == "" {
		props.Description = o.Description
	}
	if len(props.Type) == 0 {
		props.Type = o.Type
	}
	return json.Marshal(props)
}

func (o OrchParams) Export() any {
	return map[string]any{
		"properties": o.ToMap(),
		"type":       "object",
	}
}

type OrchParamMap map[string]OrchParam

// Without deletes from map in place
func (o OrchParamMap) Without(k ...string) OrchParamMap {
	if len(k) == 0 {
		return o
	}
	ok := false
	for _, v := range k {
		ok = true
		delete(o, v)
	}
	if !ok {
		mllm.Slog().Error("did not remove any...")
	}
	return o
}

func (o OrchParams) ToMap() OrchParamMap {
	m := map[string]OrchParam{}
	for i := range o {
		m[o[i].Name] = o[i]
	}
	return m
}

/*
	type OrchParam struct {
		Type        string        `json:"type"`
		Name        string        `json:"name"`
		Description string        `json:"description,omitempty"`
		IsRequired  bool          `json:"-"`          // syntactic sugar only. added to main parameters 'required' list at Export
		Props       yoke.Property `json:"properties"` // for this prop
	}
*/

func isPrivateDir(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "disabled") || name == "tmp"
}

// NewToolboxFS scans the filesystem under the base path and dynamically constructs Toolboxes.
// It ignores non-tool files, empty directories, and python files directly in the base directory.
func NewToolboxFS(basepath string) (*ToolboxManager, error) {
	slog.Debug("NewToolboxFS Reading filesystem", "basepath", basepath)
	// expand tilde
	if strings.HasPrefix(basepath, "~/") {
		basepath = strings.Replace(basepath, "~/", os.ExpandEnv("$HOME")+"/", 1)
	}
	basepath = os.ExpandEnv(basepath)
	basepath = filepath.Clean(basepath)
	// auto-descend into 'toolboxes' dir if found
	if _, err := os.Stat(filepath.Join(basepath, "toolboxes")); err == nil {
		basepath = filepath.Join(basepath, "toolboxes")
	}
	entries, err := os.ReadDir(basepath) // TODO: fs
	if err != nil {
		return nil, stackerr.Errorf("toolbox read dir: %w", err)
	}
	x, err := NewToolboxEntries(os.ReadDir, os.ReadFile, basepath, entries)
	if err != nil {
		return nil, stackerr.Errorf("toolbox scan: %w", err)
	}
	return x, nil
}

func isSupportedExtension(ext string) bool {
	switch ext {
	case ".py", ".bash", ".lua", ".js":
		return true
	default:
		return false
	}
}

func singleEntry(subEntry fs.DirEntry, subDirPath string, tmm toolmaker) (mllm.Tool, error) {
	if subEntry.IsDir() {
		return mllm.Tool{}, nil
	}
	ext := filepath.Ext(subEntry.Name())
	scriptFilename := subEntry.Name()
	toolName := scriptFilename
	if isSupportedExtension(ext) {
		toolName = strings.TrimSuffix(scriptFilename, ext)
	}
	scriptFilepath := filepath.Join(subDirPath, scriptFilename)

	// spec file first, then script
	specFile, err := tmm.readFile(scriptFilepath + ".spec.json")
	//if err == nil {
	//	slog.Info("found spec json for tool", "tool", toolName)
	//	}
	if errors.Is(err, os.ErrNotExist) { // normal, no spec.json. read the script.
		if !isSupportedExtension(ext) {
			// not a tool, ignore
			return mllm.Tool{}, nil
		}
		specFile, err = tmm.readFile(scriptFilepath)
	}
	if err != nil {
		return mllm.Tool{}, stackerr.Errorf("toolmaker readFile: %w", err)
	}
	if debugToolGen {
		mllm.Slog().Info("creating toolbox tool", "box", filepath.Base(subDirPath), "name", toolName, "file", scriptFilepath, "name", scriptFilename)
	}
	contentBytes := specFile
	if len(contentBytes) == 0 && !subEntry.IsDir() {
		err = os.ErrNotExist
	}
	//	contentBytes, err := readFile(scriptFilepath)
	if err != nil {
		mllm.Slog().Warn("could not read file", "path", scriptFilepath, "err", err)
		return mllm.Tool{}, nil
	}

	description, params, requiredParamNames,
		features, err := parsePythonMetadata(scriptFilepath, string(contentBytes))
	if errors.Is(err, ErrFeatureEnv) || errors.Is(err, ErrFeaturePath) || errors.Is(err, ErrToolWritable) {
		slog.Debug("skipping tool", "err", err, "tool", toolName, "file", scriptFilepath)
		return mllm.Tool{}, nil
	}
	if errors.Is(err, ErrToolUnsupported) {
		slog.Warn("skipping tool", "err", err, "tool", toolName, "file", scriptFilepath)
		time.Sleep(time.Second)
		return mllm.Tool{}, nil

	}
	if err != nil {
		return mllm.Tool{}, stackerr.Errorf("parse comment spec: %w", err)
	}
	if description == "" {
		description = "Executes " + toolName
	}
	if debugToolGen {
		log.Printf("found %d params for %q", len(params), toolName)
	}

	// get envs (future)
	doInputEnv := false
	if false {
		var envsDetectedInScript []string
		switch ext {
		case ".py":
			envsDetectedInScript, err = GetFileEnvironDetect(contentBytes, rege.PythonEnvironKeys)
		case ".bash":
			envsDetectedInScript, err = GetFileEnvironDetect(contentBytes, rege.BashEnvironKeys)
		case ".lua":
			envsDetectedInScript, err = GetFileEnvironDetect(contentBytes, rege.LuaEnvironKeys)
		}
		if err != nil {
			mllm.Slog().Error("env detect", "err", err)
		}

		// doInputEnv feature TODO: remove doInputEnv and make into a feature ?
		doInputEnv = slices.Contains(envsDetectedInScript, "INPUT_FILE")
	}

	// make the exec func for this tool
	execFn := tmm.makeExecFn(toolName, params, doInputEnv, scriptFilepath, features)

	// make the spec for this tool (spec is sent to llm)
	var specjs json.RawMessage
	{
		smalp := OrchParamsWrapper{
			Type:       "object",
			Required:   requiredParamNames,
			Properties: params.ToMap(),
		}
		spec := ToolFunction{Name: toolName, Description: description, Parameters: smalp} // no features in spec
		specjs, _ = json.Marshal(spec)
	}

	// register tool
	orchTool := Tool{
		Spec: specjs, // for llm, feature params omitted
		Exec: execFn, // for orchard tool runner, execFn has real spec with features
	}
	return orchTool, nil
}

// newToolboxEntry is a box of tools
func newToolboxEntry(entry fs.DirEntry, subEntries []fs.DirEntry, tmm toolmaker) (Toolbox, error) {
	if entry.Name() == "README.md" {
		return Toolbox{}, nil
	}
	if !entry.IsDir() { // should not be here
		mllm.Slog().Warn("skipping toolbox nonbox", "e", entry.Name())
		return Toolbox{}, nil
	}
	subDirName := entry.Name()
	if subDirName == "hidden" || subDirName == "disabled" {
		return Toolbox{}, nil
	}
	// Ignore hidden directories like .git
	if strings.HasPrefix(subDirName, ".") {
		mllm.Slog().Error("skipping dotfile", "name", subDirName)
		return Toolbox{}, nil
	}

	//subEntries, err := readDir(subDirPath)
	//var err error
	//if err != nil {
	//	return Toolbox{}, stackerr.Errorf("subdir readdir: %w", err)
	//}

	subDirPath := filepath.Join(tmm.basepath, subDirName)
	toolsMap := make(map[string]AnyTool)
	// orderedToolnames preserves the natural order tools were registered
	// (subEntries come from ReadDir, which sorts by name). ToolSpecs uses
	// this so the tool list is deterministic across restarts, keeping the
	// API prompt cache warm.
	var orderedToolnames []string

	for _, subEntry := range subEntries {
		if strings.HasSuffix(subEntry.Name(), ".spec.json") {
			continue
		}
		tool, err := singleEntry(subEntry, subDirPath, tmm)
		if err != nil {
			return Toolbox{}, stackerr.Errorf("singleEntry: %w", err) // TODO: not break
		}
		if tool.Spec == nil {
			//		slog.Warn("no spec for func", "name", subEntry.Name())
			continue
		}
		if tool.Exec == nil {
			slog.Warn("no exec for func", "name", subEntry.Name())
			continue
		}
		toolsMap[tool.GetName()] = tool
		orderedToolnames = append(orderedToolnames, tool.GetName())
	}
	if len(toolsMap) == 0 {
		if !slices.Contains([]string{
			"private",
			"tmp",
		}, subDirName) {
			mllm.Slog().Warn("no tools in map", "box", subDirName)
		}
		return Toolbox{}, nil
	}
	mllm.Slog().Debug("adding toolbox", "box", subDirName, "tools", len(toolsMap), "available", orderedToolnames)
	return Toolbox{
		Name:    subDirName,
		Ordered: orderedToolnames,
		Tools:   toolsMap,
	}, nil
}

// NewToolboxEntries scan dir that has dirs
func NewToolboxEntries(readDir func(name string) ([]fs.DirEntry, error),
	readFile func(name string) ([]byte, error),
	basepath string, entries []fs.DirEntry,
) (*ToolboxManager, error) {
	// tools go in toolboxes.
	entries = slices.DeleteFunc(entries, func(v fs.DirEntry) bool {
		return !v.IsDir() || isPrivateDir(v.Name())
	})
	if len(entries) > MaxToolboxes {
		return nil, stackerr.Errorf("too many toolboxes (%d) > %d", len(entries), MaxToolboxes)
	}
	var tbs Toolboxes
	var err error
	for _, entry := range entries {
		var subEntries []fs.DirEntry
		if entry.IsDir() {
			subEntries, err = readDir(filepath.Join(basepath, entry.Name()))
			if err != nil {
				return nil, stackerr.Errorf("%w", err)
			}
		} else {
			slog.Debug("skipping", "entry", entry.Name())
			continue
		}
		tb, err := newToolboxEntry(entry, subEntries, toolmaker{basepath: basepath, readFile: readFile, readDir: readDir})
		if err != nil {
			return nil, stackerr.Errorf("%w", err)
		}
		if tb.Name != "" {
			if debugToolGen {
				slog.Info("found toolbox", "name", tb.Name, "tools", len(tb.Tools), "ordered", len(tb.Ordered), "available", slices.Collect(tb.Names()))
			}
			tbs = append(tbs, tb)
			//	} else {
			//		slog.Warn("toolbox not parsed, missing name", "entry", entry.Name(), "err", err)
		}
	}

	// Sort toolboxes by Name for stability
	slices.SortFunc(tbs, func(a, b Toolbox) int {
		return strings.Compare(a.Name, b.Name)
	})

	for i := range tbs {
		_ = tbs[i].Export() // crash early
	}

	var tb *Toolbox
	if len(tbs) != 0 {
		tb = &tbs[0]
	}
	return &ToolboxManager{Toolboxes: tbs, dir: basepath, Toolbox: tb}, nil
}

// BackgroundToolWrapFunc for job_id feature (see [bgjobs.BgwrapV1])
var BackgroundToolWrapFunc = wrapBackground

func wrapBackground(execFn ExecFunc) ExecFunc {
	mllm.Slog().Warn("background job-runner is not implemented in this build, will wait for tool run to complete") // TODO: remove
	mllm.Slog().Warn("background job-runner is not implemented in this build, will wait for tool run to complete") // TODO: remove
	mllm.Slog().Warn("background job-runner is not implemented in this build, will wait for tool run to complete") // TODO: remove
	mllm.Slog().Warn("background job-runner is not implemented in this build, will wait for tool run to complete") // TODO: remove
	return execFn
}

// Exec opens a toolbox, assigning t.Toolbox
func (t *ToolboxManager) Exec(ctx context.Context, caller mllm.Message, callIndex int) (mllm.ChatMessages, error) {
	var call Call
	err := json.Unmarshal(caller.ToolCalls[callIndex], &call)
	if err != nil {
		mllm.Slog().Error("toolbox manager Exec called", "err", err)
		return nil, stackerr.Errorf("%w", err)
	}
	args := call.Function.Arguments
	isToolNotMan := call.Function.Name != ToolboxManagerName
	mllm.Slog().Info("executing toolbox manager", "isManagerTool", !isToolNotMan, "tool", call.Function.Name, "args", args)
	toolboxName, ok := args.ArgString("name")
	if !ok {
		return nil, stackerr.Errorf("need toolbox name to open (available: %q)", t.Toolboxes.Names())
	}
	toolbox, ok := t.Toolboxes.ByName(toolboxName)
	if !ok {
		return nil, stackerr.Errorf("toolbox not found by name: %s", toolboxName)
	}
	t.Toolbox = toolbox
	x := "Toolbox opened. " + toolbox.DescribeOpened()
	return mllm.ChatMessages{*call.ReplyTool(x).ToChatMessage("")}, nil // we dont know From and cant assume here (TODO: use ctx)
}

func RepairedToolCallIDs(ctxWithVal context.Context, call Call, msgs mllm.ChatMessages) mllm.ChatMessages {
	funcName := call.Function.Name
	callID := call.ID
	if funcName == "" || callID == "" {
		panic(fmt.Sprintf("missing info: funcname=%q callID=%q", funcName, callID))
	}
	return RepairedToolCallIDsNew(msgs, callID, funcName)
}

func RepairedToolCallIDsNew(msgs mllm.ChatMessages, callID string, funcName string) mllm.ChatMessages {
	for i := range msgs {
		if msgs[i].Role == "tool" && msgs[i].ToolCallID == "" {
			msgs[i].ToolCallID = callID
			msgs[i].ToolName = funcName
		}
	}
	return msgs
}

func (t *ToolboxManager) ToolSpec() Tool {
	props := yoke.Property{
		Type: []string{"string"},
		Enum: t.Toolboxes.NamesAny(),
	}
	params := OrchParams{{
		Name:        "name",
		Description: "name of toolbox to open",
		Type:        yoke.PropertyType{"string"},
		Properties:  &props,
	}}

	expo := params.Export()
	spec := map[string]any{
		"name": t.GetName(), "description": t.GetDescription(),
		"parameters": expo,
	}
	specjs, err := json.MarshalIndent(spec, "", " ")
	if err != nil {
		panic(err)
	}
	//println("SPEC", string(specjs))
	return (Tool{
		Spec: specjs,
		Exec: t.Exec,

		//	Description: t.GetDescription(),
		//	Required:        []string{"name"},
	})
}
