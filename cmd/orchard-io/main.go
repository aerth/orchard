package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/aerth/mostly/fds"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/compactor"
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/pkg/orchardyml"
	"github.com/aerth/orchard/pkg/toolboxes"
	"github.com/aerth/orchard/pkg/visions"
	"gorm.io/gorm"
)

var (
	sloglvl    slog.LevelVar
	userPrompt = "" // --prompt flag, TODO: move somewhere
)

func main() {
	if os.Getenv("ORCHARD_DEPTH") == "5" {
		fmt.Println("orchard: depth 5 too deep, unset ORCHARD_DEPTH if you know what you are doing")
		os.Exit(1)
	}
	sloglvl.Set(slog.LevelInfo)
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		AddSource: false,
		Level:     &sloglvl,
	})).With("orchard", uuid.New().String()[:8]))
	customSystemPrompt := ""
	suffix := ""
	dbflag := false
	genOnly := false
	var thinkWriter io.Writer = os.Stderr // text stream. will break '2> >(jq)' unless --think-fd 3
	var toolWriter io.Writer = os.Stderr  // json
	var usageWriter io.Writer = os.Stderr
	var envfile string
	mllm.Defaults.From = "Orchard"
	//
	if err := orchardyml.Load(); err != nil {
		println(err.Error())
		os.Exit(1)
	}
	mllm.Flags()
	var checkConfigOnly bool
	flag.BoolVar(&checkConfigOnly, "check-config", checkConfigOnly, "check config/env and exit without action")
	compactor.Flags()
	orchard.Flags(&sloglvl)
	//
	var allowedToolNames []string
	sleepDur := time.Second * 2
	flag.DurationVar(&sleepDur, "toolslow", sleepDur, "sleep duration after tool response is created. set 0 to make quick. or 1s 2s 3s etc")
	flag.StringVar(&userPrompt, "prompt", userPrompt, "prompt to use instead of reading stdin, may be a filepath if begins with / or ./ to read file")
	var nollm bool
	flag.BoolVar(&nollm, "print-system", nollm, "print the request and exit before performing it")
	flag.BoolVar(&genOnly, "generate", genOnly, "generate completion, no tool")
	addToolWhitelist := func(toolName string) error {
		toolName = strings.ReplaceAll(toolName, ",", " ")
		allowedToolNames = append(allowedToolNames, strings.Fields(toolName)...)
		slog.Info("allowed tools", "tools", allowedToolNames)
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
	var ok bool
	if thinkWriter == nil && !mllm.Defaults.HideThink {
		if thinkWriter, ok = fds.Get(3); !ok {
			thinkWriter = os.Stderr
		}
	}
	if toolWriter == nil && !mllm.Defaults.HideToolCalls {
		if toolWriter, ok = fds.Get(4); !ok {
			toolWriter = os.Stderr
		}
	}
	if usageWriter == nil && !mllm.Defaults.HideUsageStats {
		if usageWriter, ok = fds.Get(5); !ok {
			usageWriter = os.Stderr
		}
	}
	orchard.Slog = mllm.Slog // get -q -v flags
	if flag.NArg() != 0 {

		flag.Usage()
		os.Exit(1)
	}

	if mllm.Defaults.ThinkPre != "" && os.Getenv("TERM") != "" && os.Getenv("NO_COLOR") == "" {
		mllm.Defaults.ThinkPre = colors.Dim + mllm.Defaults.ThinkPre
		mllm.Defaults.ThinkPost += colors.Reset
		mllm.Defaults.ThinkNewline = false
	}
	mllm.Defaults.TruncateLogToolOutChars = 500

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
		client.PromptType = 2
		client.Suffix = customSystemPrompt
		// still has tools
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
	slog.Info("all tools found", "tools", client.Toolbox.Names())
	if err := main2(client, dbflag, sleepDur, checkConfigOnly, genOnly); err != nil {
		fmt.Println("Error:", err)
		log.Fatalf("fatal: %+v", err)
	}
}

func getWriter(s string) (io.Writer, error) {
	var w io.Writer
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil, err
	}
	switch n {
	case 0:
		w = io.Discard
	case 1:
		w = os.Stdout
	case 2:
		w = os.Stderr
	default:
		var ok bool
		w, ok = fds.Get(uintptr(n))
		if !ok {
			return nil, fmt.Errorf("fd %d not found", n)
		}
	}
	return w, nil
}

var Errorf = stackerr.Errorf

func isLocal(s string) bool {
	if net.ParseIP(s).String() == s {
		return true
	}
	if strings.Contains(s, ".home.arpa") {
		return true
	}
	if strings.Contains(s, "localhost") {
		return true
	}
	return false
}

var colors = struct {
	Reset string
	Dim   string
}{
	Reset: "\033[0m",
	Dim:   "\033[2m",
	/*Red:         "\033[31m",
	Green:       "\033[32m",
	Yellow:      "\033[33m",
	Blue:        "\033[34m",
	Magenta:     "\033[35m",
	Cyan:        "\033[36m",
	White:       "\033[37m",
	BlueBold:    "\033[34;1m",
	MagentaBold: "\033[35;1m",
	RedBold:     "\033[31;1m",
	YellowBold:  "\033[33;1m",*/
}

func main2(client orchard.Config, dbflag bool, sleepDur time.Duration, checkConfigOnly, generateFlag bool) error {
	mllm.Defaults.KeepAlive = -1
	if !isLocal(client.E.Host.Host) {
		mllm.Defaults.KeepAlive = 0
	}
	wd, _ := os.Getwd()
	if mllm.Defaults.Thread == uuid.Nil() {
		mllm.Defaults.Thread = mllm.ThreadHasher(wd)
	}
	if os.Getenv("NO_USAGE") == "" {
		mllm.DefaultOptions.StreamOptions = map[string]any{"include_usage": true}
	}
	client.PreTextHookEditP1 = compactor.V1
	client.NonTextHook = func(m mllm.Message) error {
		if n := mllm.Defaults.TruncateLogToolOutChars; n != 0 {
			s := m.Content
			l := len(s)
			if n > 3 && l > n {
				s = s[:n-3] + "..."
			}
			// ugly, but , does not break 2> >(jq -c)
			slog.Info("tool output", "name", m.ToolName, "content", s)
		}
		if sleepDur != 0 {
			time.Sleep(sleepDur)
		}
		return nil
	}
	if dbfile := os.Getenv("ORCHARD_DB"); dbfile != "" && dbflag {
		if strings.HasPrefix(dbfile, "~/") {
			dbfile = strings.Replace(dbfile, "~/", os.ExpandEnv("$HOME")+"/", 1)
		}
		dbfile = os.ExpandEnv(dbfile)
		client.DB = opendb(dbfile)
		if client.DB == nil {
			return Errorf("no db opened")
		}
		defer closedb()
	}
	ctx := context.Background()
	//threadID := uuid.MustParse("7e0330fc-bb4a-48d7-aae5-bd666db0734a")

	if client.E.ThreadID == uuid.Nil() {
		client.E.ThreadID = mllm.Defaults.Thread
	}
	if client.E.ThreadID == uuid.Nil() {
		panic("no thread")
	}
	if client.E.ThreadID == uuid.Nil() {
		return Errorf("no thread id")
	}

	var convo mllm.ChatMessages
	var err error

	if !checkConfigOnly {
		convo, err = readMessageStdin(ctx, &client)
		if err != nil {
			return err
		}
	}

	if generateFlag {
		// generate completion
		err = client.E.GenerateText(ctx, convo.Top().Content)
	} else {
		// orchard run
		err = client.Run(ctx, convo)
	}
	if err != nil {
		return err
	}
	return nil
}

// using db maybe, get single message from stdin.
//
// attaches image if found
func readMessageStdin(ctx context.Context, client *orchard.Config) (mllm.ChatMessages, error) {
	if client.E.ThreadID == uuid.Nil() {
		return nil, Errorf("no thread")
	}
	var err error
	var input []byte
	if userPrompt != "" {
		input = []byte(userPrompt)
		if filepath.IsAbs(userPrompt) || strings.HasPrefix(userPrompt, "./") {
			input, err = os.ReadFile(userPrompt)
		}
	} else {
		input, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return nil, err
	}
	x := mllm.ChatMessage{
		Role:      "user",
		Content:   string(input),
		MessageID: uuid.New(),
		CreatedAt: time.Now(),
		Thread:    client.E.ThreadID,
		From:      client.UserName,
	}

	if client.DB != nil {
		// get previous
		var a mllm.ChatMessages
		a, err = client.GormThreadReader(ctx, client.E.ThreadID)
		if err != nil {
			return nil, err
		}
		if len(a) != 0 {
			slog.Info("thread from db", "len", len(a), "roles_5", a.TopN(5).Roles())
		}
		// store user message
		if err := orchard.BeforeStore(x); err != nil {
			return nil, err
		}
		if err := client.DB.Create(ctx, &x); err != nil {
			return nil, err
		}
		if err := visions.AttachImages(x.Content, &x.Message); err != nil {
			slog.Warn("could not attach image", "err", err)
		}
		return append(a, x), nil
	} else if slices.Contains(os.Args, "-db") {
		return nil, fmt.Errorf("db flag but no db env: %q", os.Getenv("ORCHARD_DB"))
	}
	//	slog.Debug("single message", "prompt", x.Content)
	if err := visions.AttachImages(x.Content, &x.Message); err != nil {
		slog.Warn("could not attach image", "err", err)
	}
	return mllm.ChatMessages{x}, nil
}

func closeDB2(db *gorm.DB) {
	s, err := db.DB()
	if s != nil {
		err = s.Close()
	}
	if err != nil {
		slog.Error("cant close db", "err", err)
	} else {
		slog.Info("closed db nicely")
	}
}
