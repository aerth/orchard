package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/compactor"
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/pkg/orchardyml"
	"github.com/aerth/orchard/pkg/toolboxes"
)

func main() {
	currentdepth, _ := strconv.Atoi(os.Getenv("ORCHARD_DEPTH"))
	currentdepth = max(currentdepth, 1)
	customSystemPrompt := ""
	instanceID := fmt.Sprintf("%d:%s", currentdepth, uuid.New().String()[:4]) // e.g. "instance":"1:7ea5"

	// dedicated json log stream 6
	logwriter = os.Stderr
	if w, ok := getWriter("6"); ok == nil {
		println("going 6")
		logwriter = w
	} else {
		println("going 2")
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(logwriter, &slog.HandlerOptions{
		AddSource: false,
		Level:     &sloglvl,
	})).With("instance", instanceID))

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
	outputOnly := false
	flag.BoolVar(&outputOnly, "output-only", false, "only print output, no think/usage/tool calls")
	flag.BoolVar(&runmode.PrintBGDir, "print-bgdir", false, "print the background job directory and exit")
	flag.BoolVar(&runmode.PrintModel, "print-model", false, "print the model name and exit")
	flag.BoolVar(&runmode.PrintJobs, "print-jobs", false, "print the current jobs and exit")
	flag.Func("bgdir", "directory for background jobs", bgjobs.SetBgDir)
	flag.StringVar(&runmode.WaitForBG, "wait-for-job", "", "wait for background jobs to finish, use 'all' or a uuid")
	mllm.Defaults.TruncateLogToolOutChars = 500
	toolboxes.BackgroundToolWrapFunc = bgjobs.BgwrapV1
	if os.Getenv("ORCHARD_DEPTH") == "5" {
		fmt.Println("orchard: depth 5 too deep, unset ORCHARD_DEPTH if you know what you are doing")
		os.Exit(1)
	}
	sloglvl.Set(slog.LevelInfo)
	suffix := ""
	dbflag := false
	genOnly := false
	var thinkWriter io.Writer // os.Stderr // text stream. will break '2> >(jq)' unless --think-fd 3
	var toolWriter io.Writer  //= os.Stderr  // json
	var usageWriter io.Writer //= os.Stderr
	var envfile string = os.Getenv("ORCHARD_ENV")
	mllm.Defaults.From = "Orchard"
	//
	if err := orchardyml.Load(); err != nil {
		println(err.Error())
		os.Exit(1)
	}
	mllm.Flags()
	var checkConfigOnly bool
	var allowedToolNames []string
	flag.BoolVar(&checkConfigOnly, "check-config", checkConfigOnly, "check config/env and exit without action")
	flag.BoolFunc("dumb", "enable dumb mode, no tools, no loop", func(s string) error {
		orchard.AllTools = nil
		os.Setenv("ORCHARD_TOOLS", "")
		allowedToolNames = []string{"none"}
		orchard.GetDefaults().LimitRounds = 1
		return nil
	})
	flag.IntVar(&orchard.GetDefaults().PromptType, "mode", orchard.GetDefaults().PromptType, "if --mode 2 is used, default system prompt is not used.")
	compactor.Flags()
	orchard.Flags(&sloglvl)
	//
	sleepDur := time.Second * 2
	flag.DurationVar(&sleepDur, "toolslow", sleepDur, "sleep duration after tool response is created. set 0 to make quick. or 1s 2s 3s etc")
	flag.StringVar(&userPrompt, "prompt", userPrompt, "prompt to use instead of reading stdin, may be a filepath if begins with / or ./ to read file")
	var nollm bool
	flag.BoolVar(&nollm, "print-system", nollm, "print the request and exit before performing it")
	flag.BoolVar(&genOnly, "generate", genOnly, "generate completion, no tool")
	addToolWhitelist := func(toolName string) error {
		if slices.Contains(allowedToolNames, toolName) {
			return nil
		}
		toolName = strings.ReplaceAll(toolName, ",", " ")
		allowedToolNames = append(allowedToolNames, strings.Fields(toolName)...)
		return nil
	}
	flag.Func("tool", "whitelist add one or comma/space-separated list of tools to be allowed. may be used multiple times.", addToolWhitelist)
	flag.BoolVar(&dbflag, "db", dbflag, "this program explicity requires this (boolean) '-db' flag before using $ORCHARD_DB sqlite database if env is set")
	flag.BoolFunc("no-bash", "remove bash tool, only use toolboxes, alternatively select whitelist with -tool foo -tool bar -tool foo,bar", func(s string) error {
		orchard.AllTools = nil
		return nil
	})
	flag.BoolVar(&mllm.Defaults.ThinkNewline, "think-newline", mllm.Defaults.ThinkNewline, "add newline after think. since this is auto with think-fd flag, use --think-newline=false *after* that flag in the command line to disable")

	// allow user to set all 4 streams easily with --fd-streams 3,4,5
	flag.Func("fd-streams", "set fd for think,toolcall,usage", func(s string) error {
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
				thinkWriter, err = getWriter(n)
				if err != nil {
					thinkWriter = os.Stderr
				}
			case 1: // tool
				toolWriter, err = getWriter(n)
				if err != nil {
					toolWriter = os.Stderr
				}
			case 2: // usage
				usageWriter, err = getWriter(n)
				if err != nil {
					usageWriter = os.Stderr
				}
			default:
				return Errorf("too many fd-streams")
			}
		}
		return nil
	})

	flag.StringVar(&envfile, "e", envfile, "use a different environment file instead of ~/.config/orchard/env")
	flag.Func("fd-tool", "useful with --no-run, to print json object for tool calls and outputs. for 4: ( 4>&2 2> >(jq -C . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return err
		}
		toolWriter = w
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
		thinkWriter = w
		return nil
	})
	flag.Func("fd-usage", "for separating usage stats stream example for 5: ( 5>&2 2> >(jq -C . 1>&2))", func(s string) error {
		w, err := getWriter(s)
		if err != nil {
			return err
		}
		usageWriter = w
		return nil
	})
	flag.StringVar(&mllm.Defaults.ThinkPre, "think-pre", mllm.Defaults.ThinkPre, "prefix for think output")
	flag.StringVar(&mllm.Defaults.ThinkPost, "think-post", mllm.Defaults.ThinkPost, "postfix for think output")

	flag.BoolFunc("think-plain", "same as --think-pre \"\" --think-post \"\"", func(s string) error {
		mllm.Defaults.ThinkPre = ""
		mllm.Defaults.ThinkPost = ""
		return nil
	})
	flag.BoolFunc("no-tools", "same as --tool none", func(s string) error {
		orchard.AllTools = nil
		return nil
	})
	//flag.StringVar(&customSystemPrompt, "system-prompt", customSystemPrompt, "same as '--system' flag")
	flag.StringVar(&customSystemPrompt, "system", customSystemPrompt, "for example, orchard-io -system 'explain this file, plaintext paragraph, no markdown' < README.md")

	// TODO: better control for output
	flag.BoolFunc("qqq", "disable slog, hide thinking/toolcalls/toolouts, only printing content to stdout", func(s string) error {
		mllm.Defaults.HideThink = true
		mllm.Defaults.HideToolCalls = true
		sloglvl.Set(slog.LevelWarn)
		def := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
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
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		println("\n\n\nFatal: no command-line arguments are allowed. To prompt, use '--prompt [prompt]' or pipe/redirect stdin.")
		println("Example:\n\torchard-io <<<\"In one line, summarize this repo.\"")
		os.Exit(1)
	}
	orchard.Slog = mllm.Slog // get -q -v flags
	if outputOnly {
		thinkWriter = io.Discard
		toolWriter = io.Discard
		usageWriter = io.Discard
	} else {
		thinkWriter, toolWriter, usageWriter = initializeWriters(thinkWriter, toolWriter, usageWriter)
	}

	if mllm.Defaults.ThinkPre != "" && os.Getenv("TERM") != "" && os.Getenv("NO_COLOR") == "" {
		mllm.Defaults.ThinkPre = colors.Dim + mllm.Defaults.ThinkPre
		mllm.Defaults.ThinkPost += colors.Reset
		mllm.Defaults.ThinkNewline = false
	}

	// load the environment file
	orchardenv.LoadEnv(envfile)

	client := orchard.New()
	if client.UserName == "" {
		client.UserName = "Bob"
	}
	client.E.StreamWriter = mllm.W1{
		Writer:      os.Stdout,
		UsageWriter: usageWriter,
		ThinkWriter: thinkWriter,
		ToolWriter:  toolWriter,
		ThinkPost:   mllm.Defaults.ThinkPost,
		ThinkPre:    mllm.Defaults.ThinkPre,
	}
	client.E.Handlers = append(client.E.Handlers, client.E.StreamWriter.New())
	client.Toolbox = orchard.AllTools
	if customSystemPrompt != "" {
		if client.PromptType == 0 {
			client.PromptType = 2
		}
		client.PromptSuffix = customSystemPrompt
	}

	// prompt type
	if client.PromptType != 0 {
		if client.Persona == "" { // HACK: blank canvas for: {"messages":[{"role":"system","content":"\nYou are a pirate"},{"role":"user","content":"hi\n"}]}
			client.Persona = " "
		}
		if client.Prefix == "" {
			client.Prefix = " "
		}
	}

	if suffix != "" {
		client.Suffix = suffix + "\n" + client.Suffix
	}
	otools2 := os.Getenv("ORCHARD_TOOLS")
	if otools := otools2; otools != "" {
		if strings.HasPrefix(otools, "~/") {
			otools = strings.Replace(otools, "~/", os.ExpandEnv("$HOME")+"/", 1) // TODO: more tilde + expand env elsewhere
		}
		otools = os.ExpandEnv(otools)
		if _, err := os.Stat(filepath.Join(otools, "toolboxes")); err == nil {
			otools = filepath.Join(otools, "toolboxes")
		}
		box, err := toolboxes.NewToolboxFS(otools)
		if err != nil {
			slog.Error("toolbox load", "err", fmt.Sprintf("%+v", err)) // TODO: slog stackerr auto slog trace is broken?
			os.Exit(1)
		}
		client.Toolbox = box.AllTools()
		client.Toolbox = append(client.Toolbox, orchard.AllTools...) // always bash tool here
		//	for _, v := range client.Toolbox {
		//		println("TOOL AVAILABLE:", v.GetName())
		//	}
	}
	if len(allowedToolNames) != 0 {
		client.Toolbox = slices.DeleteFunc(client.Toolbox, func(v mllm.Tool) bool {
			return !slices.Contains(allowedToolNames, v.GetName())
		})
	}
	if slices.Contains(allowedToolNames, "none") {
		client.Toolbox = nil
		orchard.AllTools = nil
		client.E.Tools = nil
	}
	slog.Debug("all tools found", "tools", client.Toolbox.Names())
	if err := main2(client, dbflag, sleepDur, checkConfigOnly, genOnly); err != nil {
		fmt.Println("Error:", err)
		log.Fatalf("fatal: %+v", err)
	}
}
