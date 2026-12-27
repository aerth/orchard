package orchard_test

import (
	"strings"
	"testing"

	"github.com/aerth/orchard/pkg/systemprompts"
	"github.com/aerth/orchard/prompts"
)

func TestSystemTemplate(t *testing.T) {
	tpl, err := prompts.ParseTemplateFile("testdata/system-template-test.tpl")
	if err != nil {
		t.Fatal(err)
	}
	systemprompts.SystemPromptTemplate = tpl
	t.Cleanup(func() { systemprompts.SystemPromptTemplate = nil })

	s, err := systemprompts.DefaultSystemPrompt(0, systemprompts.StateConfig{}, systemprompts.PromptPackage{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "pirate-speak"; !strings.Contains(s, want) {
		t.Fatalf("got %q, want containing %q", s, want)
	}
}
