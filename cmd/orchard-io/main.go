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

	"github.com/aerth/mostly/godotenv"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/compactor"
	"github.com/aerth/orchard/pkg/orchardyml"
	"github.com/aerth/orchard/pkg/toolboxes"
	"github.com/aerth/orchard/pkg/visions"
	"gorm.io/gorm"
)

var sloglvl slog.LevelVar

func main() {
	sloglvl.Set(slog.LevelInfo)
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		AddSource: false,
		Level:     &sloglvl,
	})))
	customSystemPrompt := ""
	suffix := ""
	dbflag := false
	var thinkWriter io.Writer //= os.Stderr // text stream. will break '2> >(jq)' unless --think-fd 3
	var toolWriter io.Writer  //= os.Stderr // json
	var usageWriter io.Writer
	var envfile string
	mllm.DefaultFrom = "Orchard"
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
	var nollm bool
	flag.BoolVar(&nollm, "print-system", nollm, "print the request and exit before performing it")
	flag.StringVar(&customSystemPrompt, "system", customSystemPrompt, "for example, orchard-io -system 'explain this file, plaintext paragraph, no markdown' < README.md")
	addToolWhitelist := func(toolName string) error {
		toolName = strings.ReplaceAll(toolName, ",", " ")
		allowedToolNames = append(allowedToolNames, strings.Fields(toolName)...)
		return nil
	}
	flag.Func("tool", "add one or comma/space-separated list of tools to be allowed (whitelisted). may be used multiple times.", addToolWhitelist)
	flag.BoolVar(&dbflag, "db", dbflag, "this program explicity requires this db flag before using sqlite database if $ORCHARD_DB env is set")
	flag.BoolFunc("no-bash", "remove bash tool, only use toolboxes, alternatively select whitelist with -tool foo -tool bar -tool foo,bar", func(s string) error {
		orchard.AllTools = nil
		return nil
	})
	flag.BoolVar(&mllm.ThinkNewline, "think-newline", mllm.ThinkNewline, "add newline after think. since this is auto with think-fd flag, use --think-newline=false *after* that flag in the command line to disable")
	flag.StringVar(&envfile, "e", envfile, "use a different environment file instead of ~/.config/orchard/env")
	flag.Func("tool-fd", "useful with --no-run, to print json object for tool calls and outputs. for 4: ( 4>&2 2> >(jq -C . 1>&2))", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		switch n {
		case 0:
			toolWriter = io.Discard
		case 1:
			toolWriter = os.Stdout
		case 2:
			toolWriter = os.Stderr
		default:
			f := os.NewFile(uintptr(n), "tool-stream")
			toolWriter = f
		}
		return nil
	})
	flag.Func("think-fd", "for separating think and content streams example for 3: ( 3>&2 2> >(jq -Cc . 1>&2))", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		f := os.NewFile(uintptr(n), "think_stream")
		thinkWriter = f
		mllm.ThinkNewline = true
		return nil
	})
	// TODO: better control for output
	flag.BoolFunc("qqq", "disable slog, hide thinking/toolcalls/toolouts, only printing content to stdout", func(s string) error {
		mllm.HideThink = true
		mllm.HideToolCalls = true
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
		mllm.HideThink = true
		mllm.HideToolCalls = true
		sloglvl.Set(slog.LevelWarn)
		return nil
	})
	flag.Parse()
	if thinkWriter == nil {
		thinkWriter = getThinkOut()
	}
	if toolWriter == nil {
		toolWriter = getToolCallOut()
	}
	if !mllm.HideUsageStats {
		usageWriter = getUsageOut()
	}
	orchard.Slog = mllm.Slog // get -q -v flags
	if flag.NArg() != 0 {

		flag.Usage()
		os.Exit(1)
	}

	if os.Getenv("TERM") != "" && os.Getenv("NO_COLOR") == "" {
		mllm.DefaultThinkPre = colors.Dim + mllm.DefaultThinkPre
		mllm.DefaultThinkPost += colors.Reset
		mllm.ThinkNewline = false
	}
	mllm.TruncateLogToolOutChars = 500

	if envfile == "" {
		envfile = "${XDG_CONFIG_HOME}/orchard/env"
		if _, ok := os.LookupEnv("XDG_CONFIG_HOME"); !ok {
			envfile = "${HOME}/.config/orchard/env"
		}
	}
	if envfile != "none" {
		if err := godotenv.Load(os.ExpandEnv(envfile)); err != nil {
			println("error loading env", err.Error())
		}
	}
	client := orchard.New()
	if client.UserName == "" {
		client.UserName = "Bob"
	}
	client.E.StreamWriter = mllm.W1{
		Writer:      os.Stdout,
		UsageWriter: usageWriter,
		ThinkWriter: thinkWriter,
		ToolWriter:  toolWriter,
		ThinkPost:   mllm.DefaultThinkPost,
		ThinkPre:    mllm.DefaultThinkPre,
	}
	client.E.Handlers = append(client.E.Handlers, client.E.StreamWriter.New())
	client.Toolbox = orchard.AllTools
	if customSystemPrompt != "" {
		client.PromptType = 2
		client.Suffix = customSystemPrompt
	}
	if suffix != "" {
		client.Suffix = suffix + "\n" + client.Suffix
	}

	if dir := os.Getenv("ORCHARD_TOOLS"); dir != "" {
		if strings.HasPrefix(dir, "~/") {
			dir = strings.Replace(dir, "~/", os.ExpandEnv("$HOME")+"/", 1) // TODO: more tilde + expand env elsewhere
		}
		dir = os.ExpandEnv(dir)
		if _, err := os.Stat(filepath.Join(dir, "toolboxes")); err == nil {
			dir = filepath.Join(dir, "toolboxes")
		}
		box, err := toolboxes.NewToolboxFS(dir)
		if err != nil {
			slog.Error("toolbox load", "err", err)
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
		if slices.Contains(allowedToolNames, "none") {
			client.Toolbox = nil
			orchard.AllTools = nil
			client.E.Tools = nil
		}
	}
	if err := main2(client, dbflag, sleepDur, checkConfigOnly); err != nil {
		fmt.Println("Error:", err)
		log.Fatalf("fatal: %+v", err)
	}
}

func getUsageOut() io.Writer {
	return tryFd(5, "fd-5-usage", os.Stderr)
}

func getToolCallOut() io.Writer {
	return tryFd(4, "fd-4-toolcalls", os.Stderr)
}

func getThinkOut() io.Writer {
	return tryFd(3, "fd-3-think", os.Stderr)
}

func tryFd(fd int, name string, fallbackWriter io.Writer) io.Writer {
	f := os.NewFile(uintptr(fd), name)
	if f != nil {
		if _, err := f.Stat(); err == nil { // user command line has 3> in it
			//slog.Info("opened stream", "fd", fd, "name", name)
			return f
		}
		_ = f.Close()
	}
	return fallbackWriter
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

func main2(client orchard.Config, dbflag bool, sleepDur time.Duration, checkConfigOnly bool) error {
	mllm.DefaultKeepAlive = -1
	if !isLocal(client.E.Host.Host) {
		mllm.DefaultKeepAlive = 0
	}
	wd, _ := os.Getwd()
	if mllm.DefaultThread == uuid.Nil() {
		mllm.DefaultThread = mllm.ThreadHasher(wd)
	}
	if os.Getenv("NO_USAGE") == "" {
		mllm.DefaultOptions.StreamOptions = map[string]any{"include_usage": true}
	}
	client.PreTextHookEditP1 = compactor.V1
	client.NonTextHook = func(m mllm.Message) error {
		if n := mllm.TruncateLogToolOutChars; n != 0 {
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
		client.E.ThreadID = mllm.DefaultThread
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

	// orchard run
	err = client.Run(ctx, convo)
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
	input, err := io.ReadAll(os.Stdin)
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
