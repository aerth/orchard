// Package builtintools the run_bash tool
//
// TOOD: read image tool, and other tools that are not able to be implemented as a tool script
package builtintools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math/rand"
	"os"
	"os/exec"
	"strings"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/bashtooler"
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/prompts"
)

// LLM2 may replace the default model (used by bash guardian)
var LLM2 = mllm.Default

const BashToolName = "run_bash"

func BashTool() mllm.Tool {
	return mllm.Tool{
		Spec: mllm.Spec(`{
  "name": "run_bash",
  "description": "general shell tool for any purpose",
  "parameters": {
    "type": "object",
    "properties": {
      "cmdline": {
        "type": "string",
        "description": "the bash command line"
      }
    },
    "required": [
      "cmdline"
    ]
  }
}`),
		Exec: func(ctx context.Context, args map[string]any) (any, error) {
			cmdline, ok := args["cmdline"].(string)
			if !ok {
				return nil, stackerr.Errorf("missing cmdline string")
			}

			if strings.HasPrefix(cmdline, "rm ") ||
				strings.Contains(cmdline, ";rm ") ||
				strings.Contains(cmdline, "; rm ") ||
				strings.Contains(cmdline, "rm -rf") {
				return nil, stackerr.Errorf("invalid cmdline (do not remove files. instead, move to a 'trash' directory)")
			}
			out, err := runbash(ctx, cmdline)
			if err != nil {
				return nil, stackerr.Errorf("run bash: %w", err)
			}
			return out, nil
		},
	}
}

var bashguardprompt, _ = prompts.Get("role.bashguard.txt")

func AddGuardPrompt(lines string) {
	if len(bashguardprompt) == 0 {
		panic("no bashguard prompt found")
	}
	bashguardprompt += "\n"
	bashguardprompt += lines
}

var pathenv = func() []string {
	var envs []string
	for _, key := range orchardenv.OKENVNAMES() {
		val := os.Getenv(key)
		if val != "" {
			envs = append(envs, key+"="+val)
		}
	}
	return envs
}()

var logBashOutputs = os.Getenv("ORCHARD_LOG_BASH_OUTPUTS") == "1"

// runbash is only used in run_bash tool ([BashTool]) [mllm.Tool.Exec] func
// it uses bashguard, then runs bash.
func runbash(ctx context.Context, cmdline string) (any, error) {
	if err := bashtooler.ValidateCommand(cmdline); err != nil {
		return nil, err
	}
	var guardreplies []string
	{
		bashg := LLM2()
		bashg.StreamWriter.Writer = nil // skip the GOOD/BAD streaming output in log
		if len(bashguardprompt) == 0 {
			return nil, stackerr.Errorf("no bash guardian prompt found in this version")
		}
		for range 3 {
			bashg.Options.Seed = rand.Int63()
			got, err := bashg.Single(ctx,
				bashguardprompt,
				cmdline,
				false)
			if err != nil {
				slog.Error("bash guardian", "err", err)
				return nil, stackerr.Errorf("could not communicate with bash guardian")
			}
			if strings.Contains(got.Content, "BAD") || !strings.Contains(got.Content, "GOOD") {
				slog.Error("bash guardian", "nope", got.Content, "cmdline", cmdline)
				return "Error: This command was denied by our bash guardian: " + got.Content, nil // add the reason so LLM can workaround
			}
			guardreplies = append(guardreplies, got.Content)
		}
	}
	if len(guardreplies) != 3 {
		slog.Warn("not running bash", "cmdline", cmdline, "guard_replies", guardreplies)
		return nil, stackerr.Errorf("bash guardian did not reply correctly")
	}
	out := new(bytes.Buffer)
	cmd := exec.CommandContext(ctx, "bash", "-c", cmdline)
	cmd.Stdout = out
	if logBashOutputs {
		cmd.Stdout = io.MultiWriter(out, log.Writer())
	}
	cmd.Stderr = cmd.Stdout
	cmd.Env = pathenv
	// show guard replies in single log line
	slog.Info("running bash", "cmdline", cmdline, "guard_replies", guardreplies)
	err := cmd.Run()
	if err != nil {
		return out.String() + "\nError: " + err.Error(), nil
	}

	if out.Len() == 0 {
		fmt.Fprintf(out, "No output from bash, Exit code: %d\n", cmd.ProcessState.ExitCode())
	}
	return out.String(), nil
}
