package systemprompts

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/prompts"
)

var systemprompttemplate = prompts.GetTemplate("system.v1.md")

// SystemPromptTemplate is a template loaded from disk, for example via the --system-template flag.
// When non-nil, [DefaultSystemPrompt] uses it instead of the embedded system.v1.md prompt.
var SystemPromptTemplate *template.Template

// DefaultSystemPrompt implements [SystemPrompter] and is used if no [Config.SystemPromptFunc].
//
// Uses working directory and current time. ToolNames must be provided in StateConfig
//
// cfg.StateConfig is not referenced.
func DefaultSystemPrompt(promptType int, st StateConfig, cfgPromptPackage PromptPackage) (string, error) {
	var wd, homedir, now string
	switch promptType {
	case -1, 2:
		return "", nil
	case 0, 1: // default
		var err error
		wd, err = os.Getwd()
		if err != nil {
			slog.Error("getwd", "err", err)
			wd = fmt.Sprintf("Error getting working directory: %v", err) // give this one to llm too
		}
		now = "Current Date: " + time.Now().UTC().Format(time.DateOnly) // more cacheable than with time
		homedir, err = os.UserHomeDir()
		if err != nil {
			slog.Error("getwd", "err", err)
			wd = fmt.Sprintf("Error getting homedir: %v", err) // give this one to llm too
		}
	}
	if homedir != "/" {
		homedir = strings.TrimSuffix(homedir, "/")
	}
	if wd != "/" {
		wd = strings.TrimSuffix(wd, "/")
	}
	s, err := executeTemplate(choseTemplate(), templateData{
		PromptPackage:    cfgPromptPackage,
		WorkingDirectory: wd,
		CurrentTime:      now,
		HomeDir:          homedir,
		StateConfig:      st, // has tool names
	})
	if err != nil {
		return "", err
	}
	if debugSystemPrompt {
		println(s)
	}
	return strings.TrimSpace(s), nil
}

// choseTemplate returns [SystemPromptTemplate] if set (by --system-template), else the embedded system.v1.md prompt.
func choseTemplate() *template.Template {
	if SystemPromptTemplate != nil {
		return SystemPromptTemplate
	}
	return systemprompttemplate
}

var debugSystemPrompt = os.Getenv("DEBUG_SYSTEM_PROMPT") != ""

// StateConfig for sticky system prompt
type StateConfig struct {
	Role       string
	SkillNames []string
	ToolNames  []string // unstable{}.Names(ocfg.Toolbox)
}
type PromptPackage struct {
	Persona string // You are Orchard, ...
	Prefix  string // used in template
	Suffix  string // used in template

	// AFTER template:
	Preamble string // after persona. Your task is to.. or non-persona You are an expert...
	Extra    string // You are in a multi-turn environment ...
}

type templateData struct {
	PromptPackage
	StateConfig             // role, skill, tools
	WorkingDirectory string // may be omitted or auto
	CurrentTime      string // may be omitted or auto
	HomeDir          string // may be omitted or auto
	// Tools            []string //  tool names for listing *and* HasTool
}

func (t templateData) ToolsJSON() string {
	b, err := json.Marshal(t.ToolNames)
	if err != nil {
		panic(err.Error())
	}
	return string(b)
}

// Depth shows *current* depth (top level is 1)
// used for adding/omitting prompt text by depth
func (t templateData) Depth() int {
	return orchardenv.Depth()
}

func (t templateData) HasTool(name string) bool {
	return slices.Contains(t.ToolNames, name)
}

func executeTemplate(t *template.Template, d templateData) (string, error) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return "", err
	}
	return buf.String(), nil
}
