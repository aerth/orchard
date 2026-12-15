package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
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
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/pkg/orchardyml"
	"github.com/aerth/orchard/pkg/toolboxes"
)

var version string = "v0.0.0-unknown"

func init() {
	log.SetFlags(0)
	mllm.Defaults.TruncateLogToolOutChars = 500
	mllm.Defaults.From = "Orchard"
	toolboxes.BackgroundToolWrapFunc = bgjobs.BgwrapV1
	sloglvl.Set(slog.LevelInfo)
}

var writerConfig = mllm.W1{
	Writer:      os.Stdout,
	UsageWriter: defaultStderr,
	ThinkWriter: defaultStderr,
	ToolWriter:  defaultStderr,
	ThinkPost:   mllm.Defaults.ThinkPost,
	ThinkPre:    mllm.Defaults.ThinkPre,
}

func initSlog(w io.Writer, instanceID string) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		AddSource: false,
		Level:     &sloglvl,
	})).With("instance", instanceID))
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

type parsedFlags struct {
	eflag              string
	cflag              string
	outputOnly         bool
	allowedToolNames   []string
	customSystemPrompt string
	dbflag             bool // in this program, its a bool
	checkConfigOnly    bool // dry-run
	sleepDur           time.Duration
	genOnly            bool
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

	flag.BoolVar(&ParsedFlags.outputOnly, "output-only", false, "only print output, no think/usage/tool calls")
	flag.BoolVar(&runmode.PrintBGDir, "print-bgdir", false, "print the background job directory and exit")
	flag.BoolVar(&runmode.PrintModel, "print-model", false, "print the model name and exit")
	flag.BoolVar(&runmode.PrintJobs, "print-jobs", false, "print the current jobs and exit")
	flag.BoolVar(&runmode.PrintPrompt, "print-system", runmode.PrintPrompt, "print the request and exit before performing it")
	flag.Func("print-job-output", "print the output of a finished job", bs2(runmode.PrintJobOutput.UnmarshalText))
	flag.Func("bgdir", "directory for background jobs, default: "+bgjobs.BGDir(), bgjobs.SetBgDir)
	flag.StringVar(&runmode.WaitForBG, "wait-for-job", "", "wait for background jobs to finish, use 'all' or a uuid")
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
	flag.BoolVar(&mllm.Defaults.ThinkNewline, "think-newline", mllm.Defaults.ThinkNewline, "add newline after think. since this is auto with think-fd flag, use --think-newline=false *after* that flag in the command line to disable")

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
		if s == "3,4,5" {
			slog.Warn("You may omit the fd-streams flag because 3,4,5 is default fd-streams")
		}
		ns := strings.Split(s, ",")
		for i, n := range ns {
			n = strings.TrimSpace(n)
			if n == "" {
				n = "0"
			}
			var err error
			switch i {
			case 0: // think
				writerConfig.ThinkWriter, err = getWriter(n)
				if err != nil {
					return err
				}
			case 1: // tool
				writerConfig.ToolWriter, err = getWriter(n)
				if err != nil {
					return err
				}
			case 2: // usage
				writerConfig.UsageWriter, err = getWriter(n)
				if err != nil {
					return err
				}
			case 3: // slog
				logwriter, err = getWriter(n)
				if err != nil {
					return err
				}

			default:
				return Errorf("too many fd-streams, use (think,toolcall,usage)")
			}
		}
		return nil
	})

	flag.Func("fd-tool", "useful with --no-run, to print json object for tool calls and outputs. for 4: ( 4>&2 2> >(jq -C . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return err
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
			return err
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
			return err
		}
		if w == nil {
			return fmt.Errorf("could not get writer")
		}
		writerConfig.UsageWriter = w
		return nil
	})
	flag.BoolFunc("think-plain", "same as --think-pre \"\" --think-post \"\"", func(s string) error {
		mllm.Defaults.ThinkPre = ""
		mllm.Defaults.ThinkPost = ""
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

func main() {
	currentDepth := orchardenv.Depth()
	instanceID := fmt.Sprintf("%d:%s", currentDepth, uuid.New().String()[:4]) // e.g. "instance":"1:7ea5"
	logwriter = defaultStderr

	// add instance to slog
	// add instance to tool call writer
	{
		mllm.Defaults.ToolCallFormatter = func(w io.Writer, rawMessage json.RawMessage) (err error) {
			err = json.NewEncoder(w).Encode(map[string]any{"mllm_tool_call": rawMessage, "instance": instanceID})
			if err != nil {
				return err
			}
			// TODO: fflush again
			return nil
		}
	}

	if currentDepth >= 5 {
		fmt.Println("orchard: depth 5 too deep, unset ORCHARD_DEPTH if you know what you are doing")
		os.Exit(1)
	}
	//
	if err := orchardyml.Load(orchard.Custom.PostToolHookCommands); err != nil {
		println(err.Error())
		os.Exit(1)
	}
	Flags()
	flag.Parse()
	outputOnly := ParsedFlags.outputOnly
	envfile := ParsedFlags.eflag
	if envfile == "" {
		envfile = orchardenv.OrchardDir("env")
	}

	if logwriter == nil {
		if w, err := getWriter("6"); err == nil {
			logwriter = w
			// dedicated slog writer stream 6
			if err := json.NewEncoder(w).Encode(map[string]any{"orchard": version, "instance": instanceID}); err != nil {
				log.Fatal(err)
			}
		}
	}
	initSlog(logwriter, instanceID)
	if flag.NArg() != 0 {
		flag.Usage()
		println("\n\n\nFatal: no command-line arguments are allowed. To prompt, use '--prompt [prompt]' or pipe/redirect stdin.")
		println("Example:\n\torchard-io <<<\"In one line, summarize this repo.\"")
		os.Exit(1)
	}

	// POST FLAG

	if outputOnly {
		writerConfig.ThinkWriter = io.Discard
		writerConfig.ToolWriter = io.Discard
		writerConfig.UsageWriter = io.Discard
	}
	if err := initializeWriterConfig(&writerConfig); err != nil {
		log.Fatalf("%+v", err)
	}

	writerConfig.ThinkPre = strings.ReplaceAll(writerConfig.ThinkPre, "\\n", "\n")
	writerConfig.ThinkPost = strings.ReplaceAll(writerConfig.ThinkPost, "\\n", "\n")
	// colorize think
	if os.Getenv("TERM") != "" && os.Getenv("NO_COLOR") == "" && os.Getenv("ORCHARD_NO_COLOR") == "" {
		writerConfig.ThinkPre = colors.Dim + writerConfig.ThinkPre
		writerConfig.ThinkPost += colors.Reset
		mllm.Defaults.ThinkNewline = false
	}
	if err := testWriters(writerConfig); err != nil {
		log.Fatalf("oops: %+v", err)
	}

	// load the environment file
	orchardenv.LoadEnv(envfile)

	// get threadID
	if mllm.Defaults.Thread == uuid.Nil() {
		wd, err := os.Getwd()
		if err != nil {
			mllm.Defaults.Thread = uuid.New()
		} else {
			mllm.Defaults.Thread = mllm.ThreadHasher(wd)
		}
	}
	// make config
	ocfg := orchard.New()
	if ocfg.UserName == "" {
		ocfg.UserName = "Bob"
	}
	ocfg.E.StreamWriter = writerConfig
	ocfg.E.Handlers = append(ocfg.E.Handlers, ocfg.E.StreamWriter.New())

	ocfg.PreTextHookEditP1 = compression.V1
	ocfg.Toolbox = orchard.AllTools
	if ParsedFlags.customSystemPrompt != "" {
		if ocfg.PromptType == 0 {
			ocfg.PromptType = 2
		}
		ocfg.PromptSuffix = ParsedFlags.customSystemPrompt
	}

	// prompt type
	if ocfg.PromptType != 0 {
		if ocfg.Persona == "" { // HACK: blank canvas for: {"messages":[{"role":"system","content":"You are a pirate"},{"role":"user","content":"hi\n"}]}
			ocfg.Persona = " "
		}
		if ocfg.Prefix == "" {
			ocfg.Prefix = " "
		}
	}
	suffix := "" // TODO:
	if suffix != "" {
		ocfg.Suffix = suffix + "\n" + ocfg.Suffix
	}
	noTools := slices.Contains(ParsedFlags.allowedToolNames, "none")
	if otools := os.Getenv("ORCHARD_TOOLS"); otools != "" && !noTools {
		box, err := toolboxes.NewToolboxFS(otools)
		if err != nil {
			slog.Error("toolbox load", "err", fmt.Sprintf("%+v", err)) // TODO: slog stackerr auto slog trace is broken?
			os.Exit(1)
		}
		ocfg.Toolbox = box.AllTools()
		ocfg.Toolbox = append(ocfg.Toolbox, orchard.AllTools...) // always bash tool here
	}
	if !noTools && len(ParsedFlags.allowedToolNames) != 0 {
		ocfg.Toolbox = slices.DeleteFunc(ocfg.Toolbox, func(v mllm.Tool) bool {
			return !slices.Contains(ParsedFlags.allowedToolNames, v.GetName())
		})
	}
	if noTools {
		ocfg.Toolbox = nil
		orchard.AllTools = nil
		ocfg.E.Tools = nil
	}
	if err := main2(ocfg, ParsedFlags.dbflag, ParsedFlags.sleepDur, ParsedFlags.checkConfigOnly, ParsedFlags.genOnly); err != nil {
		if !errors.Is(err, bgjobs.ErrFinishedOK) {
			fmt.Println("Error:", err)
			log.Fatalf("fatal: %+v", err)
		}
	}
}

func bs2(fn func(b []byte) error) func(string) error {
	return func(s string) error {
		return fn([]byte(s))
	}
}

func initializeWriterConfig(w *mllm.W1) error {
	w.ThinkWriter, w.ToolWriter, w.UsageWriter = initializeWriters(
		w.ThinkWriter, w.ToolWriter, w.UsageWriter)
	return nil
}

func testWriters(w mllm.W1) error {
	_, err := w.Writer.Write([]byte{})
	if err != nil {
		return Errorf("output writer: %w", err)
	}
	_, err = w.ThinkWriter.Write([]byte{})
	if err != nil {
		return Errorf("think writer: %w", err)
	}
	_, err = w.ToolWriter.Write([]byte{})
	if err != nil {
		return Errorf("tool writer: %w", err)
	}
	_, err = w.UsageWriter.Write([]byte{})
	if err != nil {
		return Errorf("usage writer: %w", err)
	}
	return nil
}
