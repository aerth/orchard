package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/socommon"
	"github.com/aerth/orchard/pkg/visions"
	"gorm.io/gorm"
)

var (
	sloglvl    slog.LevelVar
	userPrompt = "" // --prompt flag, TODO: move somewhere
)

var runmode = struct {
	WaitForBG      string
	CancelJob      uuid.UUID
	PrintBGDir     bool
	PrintModel     bool
	Compression    bool
	PrintJobs      bool
	PrintPrompt    bool
	PrintTools     bool
	VerifyTools    bool
	PrintJobOutput uuid.UUID
}{}

var logwriter io.Writer

/*
* fds:
*
*  0: stdin (prompt)
*  1: stdout (output)
*  2: stderr (default json log stream, not safe for jq)
*  3: think
*  4: tool call log
*  5: usage log
*  6: dedicated json log stream if exists
*
 */

var defaultStderr io.Writer = os.Stderr

// NORMAL_IO=1 to skip fd streams 3,4,5,6
var normalIO = os.Getenv("NORMAL_IO") != ""

func initializeWriters(thinkWriter, toolWriter, usageWriter io.Writer) (io.Writer, io.Writer, io.Writer) {
	if !normalIO {
		if thinkWriter == nil {
			if w, ok := fds.Get(3); ok && fds.Writable(3) {
				thinkWriter = w
			}
		}
		if toolWriter == nil {
			if w, ok := fds.Get(4); ok && fds.Writable(4) {
				toolWriter = w
			}
		}
		if usageWriter == nil {
			if w, ok := fds.Get(5); ok && fds.Writable(5) {
				usageWriter = w
			}
		}
	}
	if thinkWriter == nil {
		thinkWriter = defaultStderr
	}
	if toolWriter == nil {
		toolWriter = defaultStderr
	}
	if usageWriter == nil {
		usageWriter = defaultStderr
	}
	return thinkWriter, toolWriter, usageWriter
}

func getWriter(s string) (io.Writer, error) {
	switch s {
	case "0":
		return io.Discard, nil
	case "/dev/tty", "tty", "t":
		f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0o600)
		if err != nil {
			return defaultStderr, err
		}
		return f, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return defaultStderr, err
	}
	var w *os.File
	switch n {
	case 0:
	case 1:
		w = os.Stdout
	case 2:
		w = os.Stderr
	default:
		var ok bool
		w, ok = fds.Get(uintptr(n))
		if !ok {
			return defaultStderr, fmt.Errorf("fd %d was not found, did you forget to redirect it?", n)
		}
	}
	if w == nil {
		panic("w is nil")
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

// see [main]
func main2(client orchard.Config, dbflag bool, sleepDur time.Duration, checkConfigOnly, generateFlag bool) error {
	checkEmpty := os.Getenv("NO_CHECK_EMPTY") == ""
	//mllm.Defaults.KeepAlive = -1
	if !isLocal(client.E.Host.Host) && mllm.Defaults.KeepAlive == -1 {
		mllm.Defaults.KeepAlive = 0
	}
	wd, _ := os.Getwd()
	if mllm.Defaults.Thread == uuid.Nil() {
		mllm.Defaults.Thread = mllm.ThreadHasher(wd)
	}
	if os.Getenv("ORCHARD_NO_USAGE") == "" {
		mllm.DefaultOptions.StreamOptions = map[string]any{"include_usage": true}
	}

	// for orchard-io to print tool or non-generated outputs
	client.NonTextHook = func(m mllm.Message) error {
		// auto truncate tool output
		if m.Role == "tool" {
			s := m.Content
			if n := mllm.Defaults.TruncateLogToolOutChars; n > 0 {
				s = socommon.Shorten(s, n)
			}
			if mllm.Defaults.TruncateLogToolOutChars != -1 {
				slog.Debug("tool output", "name", m.ToolName, "content", s)
			}
		} else {
			slog.Info("message", "role", m.Role, "content", m.Content)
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

	var convo mllm.ChatMessages
	var err error

	// switch mode for print-and-exit things
	switch {
	case runmode.Compression:
		// proceed
		client.PreTextHookEditP2 = func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error) {
			return nil, bgjobs.ErrFinishedOK
		}
	case runmode.PrintModel:
		fmt.Println(client.E.Model)
		return nil
	case runmode.PrintTools:
		for _, t := range client.Toolbox {
			_ = json.NewEncoder(os.Stdout).Encode(t)
		}
		return nil
	case runmode.VerifyTools:
		return verifyTools(client)
	case runmode.PrintBGDir:
		fmt.Println(bgjobs.BGDir())
		return nil

	case runmode.PrintJobOutput != uuid.Nil():
		jobID := runmode.PrintJobOutput
		if err := printJobOuput(ctx, jobID); err != nil {
			return err
		}
		return nil
	case runmode.PrintJobs:
		_ = json.NewEncoder(os.Stdout).Encode(bgjobs.ListJobsFS())
		return nil
	case runmode.PrintPrompt:
		// for printPrompt we add hook function and run until it hits
		client.PreTextHookEditP2 = func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error) {
			fmt.Println(convo[0].Content)
			return nil, bgjobs.ErrFinishedOK // break generation after printing system-prompt
		}
		// print-prompt needs to proceed to just before text generation
	case runmode.CancelJob != uuid.Nil():
		// cancel via filesystem marker, works cross-process
		if err := bgjobs.CancelJob(runmode.CancelJob); err != nil {
			return err
		}
		return nil
	case runmode.WaitForBG != "":
		return bgjobs.WaitForJobs(ctx, runmode.WaitForBG)
	}
	if !checkConfigOnly {
		convo, err = readMessageStdin(ctx, &client)
		if err != nil {
			return err
		}
	}
	if !checkConfigOnly && checkEmpty && strings.TrimSpace(convo.Top().Content) == "" {
		if generateFlag || len(convo.Top().Images) == 0 {
			return Errorf("Input prompt is empty, did you forget to supply a prompt?")
		}
	}
	if checkConfigOnly {
		return client.E.ValidateConfig(false)
	}

	if ParsedFlags.globaltimeout != 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, ParsedFlags.globaltimeout, stackerr.Errorf("limit-timeout reached"))
		defer cancel()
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
		go func() {
			<-time.After(time.Second * 4)
			if input == nil {
				slog.Warn("still waiting for stdin")
			}
		}()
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

	if client.DB == nil {
		if slices.Contains(os.Args, "-db") {
			return nil, fmt.Errorf("db flag but no db env: %q", os.Getenv("ORCHARD_DB"))
		}
		//	slog.Debug("single message", "prompt", x.Content)
		if err := visions.AttachImages(&x.Message); err != nil {
			slog.Warn("could not attach image", "err", err)
		}
		return mllm.ChatMessages{x}, nil
	}
	return getMessages(ctx, client, x)
}

func getMessages(ctx context.Context, client *orchard.Config, newusermsg mllm.ChatMessage) (convo mllm.ChatMessages, err error) {
	// -db flag was used, load previous convo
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
	if err := orchard.BeforeStore(newusermsg); err != nil {
		return nil, err
	}
	if err := client.DB.Create(ctx, &newusermsg); err != nil {
		return nil, err
	}
	if err := visions.AttachImages(&newusermsg.Message); err != nil {
		slog.Warn("could not attach image", "err", err)
	}
	// after image attach, use --prompt-prefix and --prompt-prefix flags
	if ParsedFlags.promptPre != "" {
		if newusermsg.Content != "" {
			newusermsg.Content = ParsedFlags.promptPre + " " + newusermsg.Content
		} else {
			newusermsg.Content = ParsedFlags.promptPre + newusermsg.Content
		}
	}
	if ParsedFlags.promptPost != "" {
		if newusermsg.Content != "" {
			newusermsg.Content += " "
		}
		newusermsg.Content = newusermsg.Content + ParsedFlags.promptPost
	}
	return append(a, newusermsg), nil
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

func printJobOuput(_ context.Context, jobID uuid.UUID) error {
	jobdir := filepath.Join(bgjobs.BGDir(), jobID.String())
	if _, err := os.Stat(jobdir); err != nil {
		fmt.Printf("Error: job directory not found: %v\n", err)
		return nil
	}
	{
		startedFile := filepath.Join(jobdir, "started.txt")
		if _, err := os.Stat(startedFile); err != nil {
			fmt.Printf("Error: started.txt file not found. Job may not have started yet.")
			fmt.Println("Try tail log file if it exists in job dir:", jobdir)
			return nil
		}
	}
	output, err := os.ReadFile(filepath.Join(jobdir, "output.txt"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Printf("Error: could not read output.txt file: %v\n", err)
		fmt.Println("Try tail log file if it exists in job dir:", jobdir)
	}
	if err != nil {
		fmt.Println("Error: job is no longer running, but no output was found.")
		fmt.Println("Try tail log file if it exists in job dir:", jobdir)
	}
	fmt.Println(string(output))
	return nil
}
