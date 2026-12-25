package orchard_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"text/template"
	"time"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/systemprompts"
)

func must1[T any](v T, err error) T {
	if err != nil {
		panic(err.Error())
	}
	return v
}

func TestPrompt(t *testing.T) {
	b := must1(os.ReadFile("prompts/system.v1.md"))
	tpl := template.Must(template.New("").Parse(string(b)))
	_ = tpl
	t.Run("no tools", func(t *testing.T) {
		got, err := systemPrompt(orchard.New(), systemprompts.StateConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if debugging {
			println(got)
		}
		if strings.Contains(got, "tool names:") {
			println(got)
			t.Fatal("unexpected tool names")
		}
	})
	t.Run("with toolbox tool names", func(t *testing.T) {
		if true {
			t.Skip("toolbox names are no longer in system prompt for now")
			return
		}
		ocfg := orchard.Config{
			Toolbox: []mllm.Tool{{Spec: mllm.Spec(`{"name": "dd"}`)}},
		}
		//
		ocfg.ToolNames = mllm.ToolNames(ocfg.Toolbox)
		got, err := systemPrompt(ocfg, ocfg.StateConfig)
		if err != nil {
			t.Fatal(err)
		}
		if debugging {
			println(got)
		}
		if !strings.Contains(got, `Available tool names: ["dd"]`) {
			println(got)
			t.Fatal("expected tool name to be in prompt")
		}
	})
	t.Run("superblank trimspace", func(t *testing.T) {
		ocfg := orchard.Config{
			Persona:      "",
			Prefix:       "",
			Suffix:       "",
			PromptPrefix: "",
			PromptSuffix: "",
		}
		ocfg.PromptType = 2
		t.Cleanup(func() {
			ocfg.PromptType = 0
		})
		got := getSystemPrompt(t, ocfg)
		if got != "" {
			t.Fatalf("wanted empty, got %q", got)
		}
	})
	t.Run("time-wd", func(t *testing.T) {
		ran0, ran1, ran2 := randomString(), randomString(), randomString()
		ocfg := orchard.Config{
			Persona: ran0,
			Prefix:  ran1,
			Suffix:  ran2,
		}
		ocfg.PromptType = 3 // template but no time or wd
		got := getSystemPrompt(t, ocfg)
		t.Cleanup(func() {
			if t.Failed() {
				println(got)
			}
			ocfg.PromptType = 0
		})
		fmt.Printf("got: %q", got)
		if !strings.HasPrefix(got, ran0) {
			t.Fatal("oops1")
		}
		if !strings.HasPrefix(got, ran0+"\n"+ran1) {
			t.Fatal("oops2")
		}
		if !strings.HasSuffix(got, ran2) {
			t.Fatal("oops3")
		}

		// with no tools, with persona+prefix+suffix, with PromptType != 0
		// there should be only the supplied 3 strings.
		if !strings.HasPrefix(got, ran0+"\n"+ran1+"\n"+ran2) {
			t.Fatal("oops4")
		}
	})
	t.Run("persona-prefix-suffix", func(t *testing.T) {
		ran0, ran1, ran2 := randomString(), randomString(), randomString()
		ocfg := orchard.Config{
			Persona: ran0,
			Prefix:  ran1,
			Suffix:  ran2,
		}
		got := getSystemPrompt(t, ocfg)
		if !strings.HasPrefix(got, ran0) {
			t.Fatal("oops1")
		}
		if !strings.HasPrefix(got, ran0+"\n"+ran1) {
			t.Fatal("oops2")
		}
		if !strings.HasSuffix(got, ran2) {
			t.Fatal("oops3")
		}
	})
	t.Run("persona", func(t *testing.T) {
		ocfg := orchard.Config{
			Persona: "Foo",
		}
		got := getSystemPrompt(t, ocfg)
		if strings.Contains(got, "You are Orchard") {
			t.Fatal("oops")
		}
	})
	t.Run("custom tool names", func(t *testing.T) {
		if true {
			t.Skip("toolbox names are no longer in system prompt for now")
			return
		}
		ocfg := orchard.Config{
			ToolNames: []string{"x", "y"},
		}
		got := getSystemPrompt(t, ocfg)
		if !strings.Contains(got, `Available tool names: ["x","y"]`) {
			t.Fatal("oops")
		}
	})
	t.Run("cacheable", func(t *testing.T) {
		ocfg := orchard.Config{}
		s1, err := systemPrompt(ocfg, ocfg.StateConfig)
		if err != nil {
			panic(err)
		}
		time.Sleep(time.Second * 2)
		s2, err := systemPrompt(ocfg, ocfg.StateConfig)
		if err != nil {
			panic(err)
		}
		if s1 != s2 {
			t.Fatal("wanted same")
		}
	})
}

func systemPrompt(ocfg orchard.Config, st systemprompts.StateConfig) (string, error) {
	return systemprompts.DefaultSystemPrompt(ocfg.PromptType, st, ocfg.PromptPackage)
}

var debugging = os.Getenv("DEBUG_PROMPT") == "1"

func getSystemPrompt(t *testing.T, ocfg orchard.Config) string {
	s, err := systemPrompt(ocfg, ocfg.StateConfig)
	if err != nil {
		t.Fatal(err)
	}
	if debugging {
		println(s)
	}
	return s
}

func randomString() string {
	return fmt.Sprintf("%02x.%02x.%02x.%02x",
		rand.Int64(),
		rand.Int64(),
		rand.Int64(),
		rand.Int64(),
	)
}
