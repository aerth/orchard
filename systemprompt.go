package orchard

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

	"github.com/aerth/orchard/prompts"
)

var systemprompttemplate = prompts.GetTemplate("system.v1.md")

var PromptType = 0

// DefaultSystemPrompt implements [SystemPrompter] and is used if no [Config.SystemPromptFunc].
//
// Uses working directory and current time. ToolNames must be provided in StateConfig
//
// cfg.StateConfig is not referenced.
func (cfg Config) DefaultSystemPrompt(st StateConfig) (string, error) {
	var wd, now string
	switch PromptType {
	case 0:
		var err error
		wd, err = os.Getwd()
		if err != nil {
			slog.Error("getwd", "err", err)
			wd = fmt.Sprintf("Error getting working directory: %v", err) // give this one to llm too
		}
		now = time.Now().UTC().Format(time.DateTime + " MST")
	}
	s, err := executeTemplate(systemprompttemplate, templateData{
		Persona:          cfg.Persona,
		WorkingDirectory: wd,
		CurrentTime:      now,
		Tools:            st.ToolNames,
		StateConfig:      st,
		Prefix:           cfg.PromptPrefix,
		Extra:            cfg.PromptSuffix,
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(s), nil
}

type templateData struct {
	Persona          string
	WorkingDirectory string
	CurrentTime      string   // created
	Tools            []string //  tool names for HasTool
	Extra            string
	StateConfig
	Prefix string
}

func (t templateData) ToolsJSON() string {
	b, err := json.Marshal(t.Tools)
	if err != nil {
		panic(err.Error())
	}
	return string(b)
}

func (t templateData) HasTool(name string) bool {
	return slices.Contains(t.Tools, name)
}

func executeTemplate(t *template.Template, d templateData) (string, error) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return "", err
	}
	return buf.String(), nil
}
