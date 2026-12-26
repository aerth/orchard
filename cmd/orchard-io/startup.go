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
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/compression"
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/pkg/orchardyml"
	"github.com/aerth/orchard/pkg/toolboxes"
)

var version string = "v0.0.0-unknown"

func init() {
	log.SetFlags(0)
	mllm.Defaults.TruncateLogToolOutChars = 1500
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
	if w == nil {
		w = os.Stderr
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		AddSource: true,
		Level:     &sloglvl,
	})).With("instance", instanceID))
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

var instanceID string

func InstanceID() string {
	if instanceID == "" {
		panic("early")
	}
	return instanceID
}

func main() {
	currentDepth := orchardenv.Depth()
	instanceID = fmt.Sprintf("%d:%s", currentDepth, uuid.New().String()[:4]) // e.g. "instance":"1:7ea5"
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
		PrintOutputLine("orchard: depth 5 too deep, unset ORCHARD_DEPTH if you know what you are doing")
		os.Exit(1)
	}
	//
	if err := orchardyml.Load(orchard.Custom.PostToolHookCommands); err != nil {
		PrintOutputLine("Loading yml failed:", err.Error())
		os.Exit(1)
	}

	if os.Getenv("TERM") != "" {
		// only the top-level (depth 1) instance may write think output to /dev/tty,
		// background/nested subagent processes must not touch the terminal
		if orchardenv.Depth() <= 1 {
			writerConfig.ThinkWriter, _ = getWriter("t")
		}
	}
	Flags()
	withBash := os.Getenv("ORCHARD_WITH_BASH") == "1"
	flag.BoolVar(&withBash, "with-bash", withBash, "include the 'run_bash' tool allowing agent shell access")
	flag.Parse()

	if !withBash && !slices.Contains(ParsedFlags.allowedToolNames, "bash") && !slices.Contains(ParsedFlags.allowedToolNames, "run_bash") {
		orchard.AllTools = nil // rely solely on ORCHARD_TOOLS or none
	}
	if orchardenv.IsReadOnly() {
		orchard.AllTools = nil // bash is not read-only
	}

	ocfg, err := setup1(withBash)
	if err != nil {
		PrintOutputLine("Error while initializing orchard:", err.Error())
		os.Exit(1)
	}
	if err := main2(ocfg, ParsedFlags.dbflag, ParsedFlags.sleepDur, ParsedFlags.checkConfigOnly, ParsedFlags.genOnly); err != nil {
		if !errors.Is(err, bgjobs.ErrFinishedOK) {
			PrintOutputLine("Error:", fmt.Sprintf("%+v", err))
			os.Exit(1)
		}
	}
}

func PrintOutputF(s string, v ...any) {
	_, _ = fmt.Fprintf(os.Stdout, s, v...)
}

func PrintOutputLine(v ...any) {
	_, _ = fmt.Fprintln(os.Stdout, v...)
}

func setup1(withBash bool) (ocfg orchard.Config, err error) {
	//
	// POST FLAG
	//
	outputOnly := ParsedFlags.outputOnly
	envfile := ParsedFlags.eflag
	if envfile == "" {
		name := orchardenv.OrchardDir("env")
		if _, err := os.Stat(name); err == nil {
			envfile = name
		}

	}

	if logwriter == nil {
		if w, err := getWriter("6"); err == nil {
			logwriter = w
			// dedicated slog writer stream 6
			if err := json.NewEncoder(w).Encode(map[string]any{"orchard": version, "instance": instanceID}); err != nil {
				return orchard.Config{}, Errorf("%w", err)
			}
		}
	}
	initSlog(logwriter, instanceID)
	if flag.NArg() != 0 {
		flag.Usage()
		PrintOutputLine("\n\n\nFatal: no command-line arguments are allowed. To prompt, use '--prompt [prompt]' or pipe/redirect stdin.")
		PrintOutputLine("Example:\n\torchard-io <<<\"In one line, summarize this repo.\"")
		os.Exit(1)
	}

	if outputOnly {
		writerConfig.ThinkWriter = io.Discard
		writerConfig.ToolWriter = io.Discard
		writerConfig.UsageWriter = io.Discard
	}
	if err := initializeWriterConfig(&writerConfig); err != nil {
		return ocfg, Errorf("initializing writer config: %w", err)
	}

	// allow '\n' to be used in --think-pre and --think-post from shell
	writerConfig.ThinkPre = strings.ReplaceAll(writerConfig.ThinkPre, "\\n", "\n")
	writerConfig.ThinkPost = strings.ReplaceAll(writerConfig.ThinkPost, "\\n", "\n")
	// colorize think
	if os.Getenv("TERM") != "" && os.Getenv("NO_COLOR") == "" && os.Getenv("ORCHARD_NO_COLOR") == "" {
		writerConfig.ThinkPre = colors.Dim + writerConfig.ThinkPre
		writerConfig.ThinkPost += colors.Reset
		mllm.Defaults.ThinkNewline = false
	}
	if err := testWriters(writerConfig); err != nil {
		return ocfg, Errorf("stream writer test failed, refusing to proceed: %w", err)
	}

	// load the environment file
	if err := orchardenv.LoadEnv(envfile); err != nil {
		PrintOutputLine("Error loading environment file:", filepath.Base(envfile))
		return ocfg, Errorf("env file load failed: %w", err)
	}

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
	ocfg = orchard.New()
	if ocfg.UserName == "" {
		ocfg.UserName = "Bob"
	}
	ocfg.E.StreamWriter = writerConfig
	ocfg.E.Handlers = append(ocfg.E.Handlers, ocfg.E.StreamWriter.New())

	ocfg.PreTextHookEditP1 = compression.V1
	if withBash {
		ocfg.Toolbox = orchard.AllTools
	} else {
		orchard.AllTools = nil
	}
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
		ocfg.Toolbox = append(ocfg.Toolbox, box.AllTools()...)
	}
	if !noTools && len(ParsedFlags.allowedToolNames) != 0 {
		ocfg.Toolbox = slices.DeleteFunc(ocfg.Toolbox, func(v mllm.Tool) bool {
			return !slices.Contains(ParsedFlags.allowedToolNames, v.GetName())
		})
	}
	if noTools { // still parse but dont use the tools
		ocfg.Toolbox = nil
		orchard.AllTools = nil
		ocfg.E.Tools = nil
	}
	return ocfg, nil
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
