// Package toolboxes ...
package toolboxes

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"iter"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/aerth/orchard/pkg/rege"
	"github.com/aerth/orchard/pkg/yoke"

	"github.com/aerth/mostly/mllm"
)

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
}
type OrchParamsWrapper struct {
	Type       string               `json:"type,omitempty"`
	Required   []string             `json:"required,omitempty"`
	Properties map[string]OrchParam `json:"properties"`
}

func (t *Toolbox) ToolSpecs() Tools {
	var a Tools
	for _, v := range t.Tools {
		if orchtool, ok := v.(Tool); ok {
			a = append(a, orchtool)
			continue
		} else {
			println("invalid tool", fmt.Sprintf("%T", v))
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

// GetBashFileEnvironKeys returns [FOO,BAR,BAZ] from FOO=42\nBAR=x\nBAZ=123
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
var debugToolGen = os.Getenv("DEBUG_TOOL_GEN") == "1"

func parsePythonMetadata(filename string, content string) (description string, params OrchParams, requiredParamNames []string, features Features) {
	lines := strings.SplitSeq(content, "\n")
	commentPrefix := "#"
	if strings.HasSuffix(filename, ".lua") {
		commentPrefix = "--"
	}
	for line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#!") {
			continue
		}
		if line == "" || !strings.HasPrefix(line, commentPrefix) {
			if description != "" {
				//			mllm.Slog().Warn("stopparse", "line", line)
				break
			}
			//		mllm.Slog().Warn("skipping", "line", line)
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, commentPrefix)) // eg: Foo: bar
		if line == "" {
			continue
		}
		if debugToolGen {
			mllm.Slog().Info("Parsing metadata", "filename", filepath.Base(filename), "line", line)
		}
		if after, ok := strings.CutPrefix(line, "Feature:"); ok {
			after = strings.TrimSpace(after)
			arg1, arg2, _ := strings.Cut(after, " ")
			arg1 = strings.TrimSpace(arg1)
			arg2 = strings.TrimSpace(arg2)
			features = append(features, Feature{
				Name: arg1,
				Args: arg2,
			})
			continue
		}
		if after, ok := strings.CutPrefix(line, "Description:"); ok {
			if description != "" {
				description += "\n"
			}
			description += strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(line, "Param:"); ok {
			paramStr := strings.TrimSpace(after)
			// Format: name - description [type] [optional/required]
			splparts := strings.SplitN(paramStr, " - ", 2)
			if len(splparts) == 0 {
				mllm.Slog().Warn("no param args")
				continue
			}
			paramName := strings.TrimSpace(splparts[0])
			if paramName == "" {
				mllm.Slog().Warn("no param name split")
				continue
			}

			var paramDesc string
			paramType := "string"
			isRequired := true

			if len(splparts) > 1 { // split by -
				rem := strings.TrimSpace(strings.Join(splparts[1:], " "))
				// Extract type and optional/required indicators if specified
				if strings.Contains(rem, "[") { // eg: [string] [optional]
					// Extract parameter description up to the first bracket
					idx := strings.Index(rem, "[")
					paramDesc = strings.TrimSpace(rem[:idx])

					bracketContent := rem[idx:]
					if strings.Contains(bracketContent, "optional") {
						isRequired = false
					} else if strings.Contains(bracketContent, "required") {
						isRequired = true
					} else if strings.Contains(bracketContent, "int") {
						paramType = "integer"
					} else if strings.Contains(bracketContent, "bool") {
						paramType = "boolean"
					} else if bracketContent == "string" {
						// already
					} else {
						mllm.Slog().Warn("unhandled bracket word", "v", bracketContent)
					}
				} else if rem != "" {
					paramDesc += rem
					mllm.Slog().Warn("TOOLBOX: assuming param is [string] -- add [string] to end of param description to hide this log message", "param", paramName, "remainder", rem, "full_description", paramDesc, "file", filename)
				}
			}
			if isRequired {
				requiredParamNames = append(requiredParamNames, paramName)
			}

			params = append(params, OrchParam{
				Name:        paramName,
				Description: paramDesc,
				Type:        yoke.PropertyType{paramType},
			})
		}
	}
	return description, params, requiredParamNames, features
}

// NewToolboxFS scans the filesystem under the base path and dynamically constructs Toolboxes.
// It ignores non-tool files, empty directories, and python files directly in the base directory.
func NewToolboxFS(basepath string) (*ToolboxManager, error) {
	if debugToolGen {
		mllm.Slog().Info("NewToolboxFS Reading filesystem", "basepath", basepath)
	}
	if _, err := os.Stat(filepath.Join(basepath, "toolboxes")); err == nil {
		basepath = filepath.Join(basepath, "toolboxes")
	}
	if strings.HasPrefix(basepath, "~/") {
		basepath = strings.Replace(basepath, "~/", os.ExpandEnv("$HOME")+"/", 1)
	}
	entries, err := os.ReadDir(basepath)
	if err != nil {
		return nil, fmt.Errorf("toolbox scan: readdir %w", err)
	}
	entries = slices.DeleteFunc(entries, func(v fs.DirEntry) bool {
		return !v.IsDir() || strings.HasPrefix(v.Name(), ".") || strings.HasPrefix(v.Name(), "disabled") || v.Name() == "tmp"
	})
	if debugToolGen {
		for i := range entries {
			mllm.Slog().Info("found entry filesystem toolbox", "e", entries[i])
		}
	}
	return NewToolboxEntries(os.ReadDir, os.ReadFile, basepath, entries)
}

func NewToolboxEntries(readDir func(name string) ([]fs.DirEntry, error), readFile func(name string) ([]byte, error), basepath string, entries []fs.DirEntry) (*ToolboxManager, error) {
	var tbs Toolboxes

	if len(entries) > MaxToolboxes {
		return nil, fmt.Errorf("too many toolboxes (%d) > %d", len(entries), MaxToolboxes)
	}
	//log.Printf("Toolbox Directories: %q", entries)

	for _, entry := range entries {
		if entry.Name() == "README.md" {
			continue
		}
		if !entry.IsDir() { // should not be here
			mllm.Slog().Warn("skipping toolbox nonbox", "e", entry.Name())
			continue
		}
		subDirName := entry.Name()
		if subDirName == "hidden" || subDirName == "disabled" {
			continue
		}
		// Ignore hidden directories like .git
		if strings.HasPrefix(subDirName, ".") {
			mllm.Slog().Error("skipping dotfile", "name", subDirName)
			continue
		}

		subDirPath := filepath.Join(basepath, subDirName)
		subEntries, err := readDir(subDirPath)
		if err != nil {
			return nil, fmt.Errorf("subdir readdir: %w", err)
		}

		toolsMap := make(map[string]AnyTool)
		var alphabeticalToolnames []string

		for _, subEntry := range subEntries {
			if subEntry.IsDir() {
				continue
			}
			ext := filepath.Ext(subEntry.Name())
			switch ext {
			case ".py", ".bash", ".lua":
			default:
				continue
			}

			scriptFilename := subEntry.Name()
			toolName := strings.TrimSuffix(scriptFilename, ext)
			scriptFilepath := filepath.Join(subDirPath, scriptFilename)
			if debugToolGen {
				mllm.Slog().Info("creating toolbox tool", "box", subDirName, "name", toolName, "file", scriptFilepath, "name", scriptFilename)
			}
			contentBytes, err := readFile(scriptFilepath)
			if err != nil {
				mllm.Slog().Warn("could not read file", "path", scriptFilepath, "err", err)
				continue
			}

			description, params, requiredParamNames, features := parsePythonMetadata(scriptFilepath, string(contentBytes))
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
			//
			// make the exec func for this tool
			execFn := makeExecFn(toolName, params, doInputEnv, readFile, scriptFilepath, features)
			var specjs json.RawMessage
			// make the spec for this tool
			{
				par := OrchParamsWrapper{
					Required:   requiredParamNames,
					Properties: params.ToMap().Without(features.NamesForWithout()...),
					Type:       "object",
				}
				spec := ToolFunction{Name: toolName, Description: description, Parameters: par}
				specjs, _ = json.Marshal(spec)
			}

			// register tool
			orchTool := Tool{
				Spec: specjs,
				Exec: execFn,
			}
			if _, already := toolsMap[toolName]; !already {
				toolsMap[toolName] = orchTool
			}
			alphabeticalToolnames = append(alphabeticalToolnames, toolName)
			if debugToolGen {
				mllm.Slog().Info("added tool", "box", subDirName, "tool", toolName)
			}
		}

		if len(toolsMap) == 0 {
			if !slices.Contains([]string{
				"private",
				"tmp",
			}, subDirName) {
				mllm.Slog().Warn("no tools in map", "box", subDirName)
			}
			continue
		}
		mllm.Slog().Debug("adding toolbox", "box", subDirName, "tools", len(toolsMap), "available", alphabeticalToolnames)
		slices.Sort(alphabeticalToolnames)
		tbs = append(tbs, Toolbox{
			Name:    subDirName,
			Ordered: alphabeticalToolnames,
			Tools:   toolsMap,
		})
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

// BackgroundToolWrapFunc for job_id feature
var BackgroundToolWrapFunc = wrapBackground

func wrapBackground(execFn ExecFunc) ExecFunc {
	mllm.Slog().Warn("background not implemented in this program, will wait for completion")
	return execFn
}

// Exec opens a toolbox, assigning t.Toolbox
func (t *ToolboxManager) Exec(ctx context.Context, caller mllm.Message, callIndex int) (mllm.ChatMessages, error) {
	var call Call
	err := json.Unmarshal(caller.ToolCalls[callIndex], &call)
	if err != nil {
		mllm.Slog().Error("toolbox manager Exec called", "err", err)
		return nil, err
	}
	args := call.Function.Arguments
	isToolNotMan := call.Function.Name != ToolboxManagerName
	mllm.Slog().Info("executing toolbox manager", "isManagerTool", !isToolNotMan, "tool", call.Function.Name, "args", args)
	toolboxName, ok := args.ArgString("name")
	if !ok {
		return nil, fmt.Errorf("need toolbox name to open (available: %q)", t.Toolboxes.Names())
	}
	toolbox, ok := t.Toolboxes.ByName(toolboxName)
	if !ok {
		return nil, fmt.Errorf("toolbox not found by name: %s", toolboxName)
	}
	t.Toolbox = toolbox
	x := "Toolbox opened. " + toolbox.DescribeOpened()
	return mllm.ChatMessages{
		*call.ReplyTool(x).ToChatMessage(""),
	}, nil
	//return RepairedToolCallIDs(ctx, call, mllm.ChatMessages{*mllm.NewChatMessage("tool", "Toolbox opened. "+toolbox.DescribeOpened())}), nil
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
