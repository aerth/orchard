package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/bashtooler"
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/compression"
)

type parsedFlags struct {
	eflag                 string
	cflag                 string
	outputOnly            bool
	allowedToolNames      []string
	customSystemPrompt    string
	dbflag                bool // in this program, its a bool
	checkConfigOnly       bool // dry-run
	sleepDur              time.Duration
	genOnly               bool
	promptPre, promptPost string
	globaltimeout         time.Duration
}

var ParsedFlags parsedFlags

// Flags assigns to ParsedFlags
//
// These flags are ONLY for orchard-io SPECIFIC. Flags that are helpful for other commands should be in [orchard.Flags] or [orchard.ExtendedFlags]
func Flags() {
	ParsedFlags.eflag = os.Getenv("ORCHARD_ENV")
	ParsedFlags.cflag = ""

	mllm.Flags()
	compression.Flags()
	orchard.Flags(&sloglvl)

	flag.DurationVar(&ParsedFlags.globaltimeout, "limit-timeout", 0, "timeout for the whole run (not individual messages, disabled by default, useful for subagents)")
	flag.BoolVar(&ParsedFlags.outputOnly, "output-only", false, "only print output, no think/usage/tool calls")
	flag.BoolVar(&runmode.PrintBGDir, "print-bgdir", false, "print the background job directory and exit")
	flag.BoolVar(&runmode.PrintModel, "print-model", false, "print the model name and exit")
	flag.BoolVar(&runmode.PrintTools, "print-tools", false, "print the available tools as json and exit")
	flag.BoolVar(&runmode.VerifyTools, "verify-tools", false, "verify tools (orchard.yml, ORCHARD_TOOLS) and exit. exit code 0=ok 1=error, prints only errors")
	flag.BoolVar(&runmode.PrintJobs, "print-jobs", false, "print the current jobs and exit")
	flag.BoolVar(&runmode.PrintPrompt, "print-system", runmode.PrintPrompt, "print the request and exit before performing it")
	flag.Func("print-job-output", "print the output of a finished job", bs2(runmode.PrintJobOutput.UnmarshalText))
	flag.Func("bgdir", "directory for background jobs, default: "+bgjobs.BGDir(), bgjobs.SetBgDir)
	flag.StringVar(&ParsedFlags.promptPre, "prompt-pre", ParsedFlags.promptPre, "prefix for stdin prompt")
	flag.StringVar(&ParsedFlags.promptPost, "prompt-post", ParsedFlags.promptPost, "suffix for stdin prompt")
	flag.StringVar(&runmode.WaitForBG, "wait-for-job", "", "wait for background jobs to finish, use 'all' or a uuid")
	flag.Func("cancel-job", "cancel a background job by uuid (writes cancel marker file)", bs2(func(b []byte) error {
		id, err := uuid.Parse(string(b))
		if err != nil {
			return err
		}
		runmode.CancelJob = id
		return nil
	}))
	flag.StringVar(&ParsedFlags.eflag, "e", ParsedFlags.eflag, "use a different environment file instead of ~/.config/orchard/env")
	flag.StringVar(&writerConfig.ThinkPre, "think-pre", writerConfig.ThinkPre, "prefix for think output")
	flag.StringVar(&writerConfig.ThinkPost, "think-post", writerConfig.ThinkPost, "postfix for think output")
	//flag.StringVar(&customSystemPrompt, "system-prompt", customSystemPrompt, "same as '--system' flag")
	flag.StringVar(&ParsedFlags.customSystemPrompt, "system", ParsedFlags.customSystemPrompt, "for example, orchard-io -system 'explain this file, plaintext paragraph, no markdown' < README.md")
	flag.BoolVar(&ParsedFlags.checkConfigOnly, "check-config", ParsedFlags.checkConfigOnly, "check config/env and exit without action")
	flag.BoolFunc("dumb", "enable dumb mode, no tools, no loop", func(s string) error {
		orchard.AllTools = nil
		_ = os.Setenv("ORCHARD_TOOLS", "")
		ParsedFlags.allowedToolNames = []string{"none"}
		orchard.GetDefaults().LimitRounds = 1
		_ = os.Setenv("NO_COLOR", "1")
		return nil
	})
	flag.IntVar(&orchard.GetDefaults().PromptType, "mode", orchard.GetDefaults().PromptType, "if --mode 2 is used, default system prompt is not used.")
	//
	flag.DurationVar(&ParsedFlags.sleepDur, "toolslow", ParsedFlags.sleepDur, "sleep duration after tool response is created. set 0 to make quick. or 1s 2s 3s etc")
	flag.StringVar(&userPrompt, "prompt", userPrompt, "prompt to use instead of reading stdin, may be a filepath if begins with / or ./ to read file")
	flag.BoolVar(&ParsedFlags.genOnly, "generate", ParsedFlags.genOnly, "generate text completion from stdin, no tools, no loop, no think")
	flag.BoolVar(&ParsedFlags.dbflag, "db", ParsedFlags.dbflag, "this program explicity requires this (boolean) '-db' flag before using $ORCHARD_DB sqlite database if env is set")
	flag.BoolVar(&mllm.Defaults.ThinkNewline, "think-newline", mllm.Defaults.ThinkNewline, "add newline after think. since this is auto with fd-think flag, use --think-newline=false *after* that flag in the command line to disable")

	// flag funcs

	addToolWhitelist := func(toolName string) error {
		if slices.Contains(ParsedFlags.allowedToolNames, toolName) {
			return nil
		}
		toolName = strings.ReplaceAll(toolName, ",", " ")
		ParsedFlags.allowedToolNames = append(ParsedFlags.allowedToolNames, strings.Fields(toolName)...)
		return nil
	}
	flag.Func("tool", "whitelist add one or comma/space-separated list of tools to be allowed. may be used multiple times.", addToolWhitelist)
	flag.BoolFunc("no-bash", "remove bash tool, only use toolboxes, alternatively select whitelist with -tool foo -tool bar -tool foo,bar", func(s string) error {
		orchard.AllTools = nil
		return nil
	})

	// allow user to set all 4 streams easily with --fd-streams 3,4,5
	flag.Func("fd-streams", "set fd for think,toolcall,usage,slog streams. 0=discard. try: 3,2,2,2", func(s string) error {
		//	if s == "3,4,5,6" {
		//		slog.Warn("You may omit the fd-streams flag because 3,4,5,6 is default fd-streams")
		//	}
		ns := strings.Split(s, ",")
		for i, n := range ns {
			n = strings.TrimSpace(n)
			if n == "" {
				n = "0"
			}

			var err error
			switch i + 3 { // fd 3,4,5,6
			case 3: // 3 is think
				writerConfig.ThinkWriter, err = getWriter(n)
			case 4: // tool
				writerConfig.ToolWriter, err = getWriter(n)
			case 5: // usage
				writerConfig.UsageWriter, err = getWriter(n)
			case 6: // slog
				logwriter, err = getWriter(n)
			default:
				return Errorf("too many fd-streams, use (think,toolcall,usage)")
			}
			if err != nil {
				PrintOutputF("Fatal: %+v", err)
				os.Exit(1)
			}
		}
		return nil
	})

	flag.Func("fd-tool", "useful with --no-run, to print json object for tool calls and outputs. for 4: ( 4>&2 2> >(jq -C . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return Errorf("%w", err)
		}
		if w == nil {
			return fmt.Errorf("could not get writer")
		}
		writerConfig.ToolWriter = w
		return nil
	})
	flag.Func("fd-think", "for separating think and content streams example for 3: ( 3>&2 2> >(jq -Cc . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return Errorf("%w", err)
		}
		if w == nil {
			return fmt.Errorf("could not get writer")
		}
		writerConfig.ThinkWriter = w
		return nil
	})
	flag.Func("fd-usage", "for separating usage stats stream example for 5: ( 5>&2 2> >(jq -C . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return Errorf("%w", err)
		}
		if w == nil {
			return fmt.Errorf("could not get writer")
		}
		writerConfig.UsageWriter = w
		return nil
	})
	flag.BoolFunc("think-plain", "same as --think-pre \"\" --think-post \"\", for stream redirection", func(s string) error {
		writerConfig.ThinkPre = ""
		writerConfig.ThinkPost = ""
		return nil
	})
	flag.BoolFunc("no-tools", "same as --tool none", func(s string) error {
		orchard.AllTools = nil
		return nil
	})
	// TODO: better control for output
	flag.BoolFunc("v", "same as --log-level debug", func(v string) error {
		sloglvl.Set(slog.LevelDebug)
		bashtooler.Debug()
		return nil
	})
	flag.BoolFunc("q", "same as --log-level warn", func(v string) error {
		sloglvl.Set(slog.LevelWarn)
		return nil
	})

	flag.BoolFunc("qqq", "disable slog, hide thinking/toolcalls/toolouts, only printing content to stdout", func(s string) error {
		mllm.Defaults.HideThink = true
		mllm.Defaults.HideToolCalls = true
		sloglvl.Set(slog.LevelWarn)
		def := slog.New(slog.NewJSONHandler(logwriter, &slog.HandlerOptions{
			Level:     slog.LevelWarn,
			AddSource: true,
		}))
		mllm.Slog = func() *slog.Logger {
			return def
		}
		orchard.Slog = mllm.Slog
		return nil
	})
	flag.BoolFunc("qq", "hide thinking/toolcalls/toolouts, only printing content to stdout, see also -qqq", func(s string) error {
		mllm.Defaults.HideThink = true
		mllm.Defaults.HideToolCalls = true
		sloglvl.Set(slog.LevelWarn)
		return nil
	})
}
