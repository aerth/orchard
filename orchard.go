// Package orchard tiny ai agent
package orchard

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/orchardenv"
	"github.com/aerth/orchard/pkg/systemprompts"
	"gorm.io/gorm"
)

func NewDefaultWriter() mllm.W1 {
	tw := os.Stderr
	to := os.Stderr
	uo := os.Stderr
	return mllm.W1{
		Writer:      os.Stdout,
		ThinkWriter: tw,
		ToolWriter:  to,
		UsageWriter: uo,
		ThinkPre:    mllm.Defaults.ThinkPre,
		ThinkPost:   mllm.Defaults.ThinkPost,
	}
}

// New creates a orchard config, for agentic runs. Add Tools, Hooks and call Run.
func New() Config {
	e := mllm.Default()
	e.StreamWriter = NewDefaultWriter()
	if defaults.Think == nil {
		s := os.Getenv("LLM_THINK")
		if s != "" {
			defaults.Think = s
		}
	}
	defaultTools := AllTools
	if orchardenv.IsReadOnly() {
		defaultTools = nil // remove bash if read-only
	}
	if defaults.Toolbox != nil {
		defaultTools = defaults.Toolbox
	}
	x := Config{
		E:            e,
		Think:        defaults.Think,
		LimitHistory: defaults.LimitHistory,
		LimitDB:      defaults.LimitDB,
		LimitRounds:  defaults.LimitRounds,
		PromptType:   defaults.PromptType,
		Toolbox:      defaultTools,
		Hooks:        defaults.Hooks,
		UserConfig:   defaults.UserConfig,
		StateConfig:  defaults.StateConfig,
		PromptPrefix: "",
		PromptSuffix: "",
		DB:           nil,
	}
	return x
}

func (cfg Config) WithTools(tools mllm.Tools) Config {
	cfg.Toolbox = tools
	return cfg
}

// Run a new multi-turn agentic run
func (cfg Config) Run(ctx context.Context, convo mllm.ChatMessages) error {
	return runConvo(ctx, cfg, convo)
}

// Config main orchard configuration. Required is: Toolbox.
//
// create with [New].
type Config struct {
	E mllm.E // llm client, created by env LLM_HOST,LLM_MODEL,LLM_API_KEY

	DB gorm.CreateInterface[mllm.ChatMessage] `json:"-"` // Optional, get with: gorm.G[mllm.ChatMessage](db)

	Toolbox mllm.Tools // Required: Tools available (must not be empty. E.Tools must be nil)

	Think any // probably false or "low" or "none". If nil, is not sent, and will use model default.

	LimitHistory int // loop option, infinite less than 0 (default 20)
	LimitDB      int // gorm thread reader only, N latest messages loaded from db (0 = use LimitHistory)
	LimitRounds  int // loop option, infinite less than 0 (default -1)

	PromptPrefix string // post-promptfunc
	PromptSuffix string // post-promptfunc

	Hooks `json:"-"` // hooks

	systemprompts.StateConfig `json:"-"`

	UserConfig `json:"-"`
	PromptType int
}
type UserConfig struct {
	UserName string // for From in user messages
	systemprompts.PromptPackage
}

type Hooks struct {
	// ThreadReader ... if using [Create]. loads the history ONCE per [Create] run. see [NewStaticThreadReader]
	// If static, this config should not be re-used and [Create] should be called ONLY once.
	//
	// Deprecated: bring your own convo somehow
	ThreadReader func(ctx context.Context, threadID uuid.UUID) (mllm.ChatMessages, error)

	// SystemPromptFunc might even return a const string and ignore input, generally should be nil to use default.
	//
	// Wrapper pseudocode: cfg.SystemPromptFunc = func(st){cfg.DefaultSystemPrompt(st)}
	//
	// Deprecated: not stable interface, use at your own risk
	SystemPromptFunc func(int, systemprompts.StateConfig, systemprompts.PromptPackage) (string, error)

	// PreRound hook for sleeping or printing nround, MUST NOT modify convo length
	PreRound func(ctx context.Context, cfg *Config, nround int, convo mllm.ChatMessages) error

	// UI hook (for example, insert new pending message to switch [mllm.StreamHandler] to)
	PreTextHook func() error

	// Edit full Convo Hook (modifies convo permanently, for example, context compression)
	PreTextHookEditP1 func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error)

	// AfterCompress UI hook, called after PreTextHookEditP1 actually modified the convo (compression occurred).
	AfterCompress func(convo mllm.ChatMessages)

	// Edit post-truncated Convo Hook (final tweak on the exact limited convo sent to API, has no lasting effect on next-rounds)
	PreTextHookEditP2 func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error)

	// Optional: can modify or deny toolcall
	PreToolHook func(ctx context.Context, name string, args map[string]any) error
	// Optional: can modify or deny toolout before hits DB, NOT FOR UI. error ends loop.
	PostToolHook func(ctx context.Context, name string, args map[string]any, output *mllm.ChatMessage) error

	// NonTextHook is the UI hook for rendering tool outputs after running tool.
	// Error is fatal: if the UI cannot render, the loop breaks instead of running invisibly.
	NonTextHook func(mllm.Message) error

	// FinishHook runs exactly once before Run returns, on every exit path (done, round limit, error, cancellation).
	// It receives the final convo state.
	FinishHook func(fullconvo mllm.ChatMessages)
}

var sleepBetween time.Duration // for testing

// GormThreadReader uses a sql database to read the conversation thread by threadID
//
// see [mllm.ChatMessage]
func (cfg Config) GormThreadReader(ctx context.Context, threadID uuid.UUID) (convo mllm.ChatMessages, err error) {
	if cfg.DB == nil {
		return nil, Errorf("no db")
	}
	if ctx == nil {
		panic("no ctx")
	}
	if threadID == uuid.Nil() {
		return nil, Errorf("no threadID")
	}
	limit := cfg.LimitDB
	if limit == 0 {
		limit = cfg.LimitHistory // NOTE: use limit only for gorm
	}
	if limit == 0 {
		limit = defaults.LimitHistory
	}
	if limit == 0 {
		limit = 100 // NOTE: use limit only for gorm
	}
	got, err := unstable{}.GormThreadReader(ctx, cfg.DB, cfg.E.ThreadID, limit)
	if err != nil {
		return got, stackerr.Errorf("%w", err)
	}
	return got, nil
}

// Normalized config using var.go's [defaults] and [Custom]
func (cfg *Config) Normalized() error {
	if cfg.E.Tools != nil {
		return Errorf("tool spec should be nil")
	}
	if len(cfg.Toolbox) == 0 && !testing.Testing() && (cfg.E.Tools != nil) {
		return Errorf("toolbox missing")
	}
	if err := cfg.E.ValidateConfig(cfg.Think); err != nil {
		return Errorf("%w", err)
	}
	if testing.Testing() {
		return nil // skip log warnings for testing
	}
	if cfg.LimitHistory == 0 {
		slog.Warn("should set history limit in Config (--limit-history flag")
	}
	if cfg.LimitRounds == 0 {
		slog.Warn("should set rounds limit in Config (--limit-rounds flag")
	}
	return nil
}

func defaultPreround(ctx context.Context, cfg *Config, nround int, convo mllm.ChatMessages) error {
	if nround != 0 && sleepBetween != 0 {
		Slog().Debug("sleep", "dur", sleepBetween.String(), "round", nround, "roles", convo.Roles(), "at", len(convo))
		select {
		case <-time.After(sleepBetween):
			// ok
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}

var trimThinking = os.Getenv("ORCHARD_TRIM_THINK") == "1"

// runConvo runs the main orchard loop, using cfg [Config.Normalized] until a final message (one with no tool calls) is generated.
//
// All output is managed by using Hooks, for example [Config.PreTextHook]  [Config.NonTextHook]
func runConvo(ctx context.Context, cfg Config, convo mllm.ChatMessages) (err error) {
	convo = slices.Clone(convo) // clone before ephemeral in-place mutations
	// FinishHook is guaranteed to run exactly once before runConvo returns, on every exit path.
	if cfg.FinishHook != nil {
		defer func() { cfg.FinishHook(convo) }()
	}
	if len(cfg.E.Handlers) == 0 && !cfg.E.StreamWriter.IsEmpty() {
		cfg.E.Handlers = append(cfg.E.Handlers, cfg.E.StreamWriter.New())
	}
	if len(cfg.E.Handlers) == 0 {
		slog.Info("trace", "x", debug.Stack())
		return Errorf("need at least one StreamHandler configured to view/capture output, add orchard.Print, or use orchard.NewHandlerOut")
	}
	if err := cfg.Normalized(); err != nil {
		return err
	}
	if len(cfg.Toolbox) != 0 {
		cfg.E.Tools = cfg.Toolbox.ToJSON()
	} else {
		cfg.E.Tools = nil
	}
	Slog().Debug("starting orchard loop", "max", cfg.LimitRounds, "max_history", cfg.LimitHistory, "think", cfg.Think, "at", len(convo))
	t1 := time.Now()
	if cfg.PreRound == nil {
		cfg.PreRound = defaultPreround
	}
	if trimThinking {
		l := len(convo)
		for i := range convo {
			if i < l-3 {
				convo[i].Reasoning = ""
			}
		}
	}

	if ToolEphemeral > 0 {
		l := len(convo)
		for i := range convo {
			if i > l-ToolEphemeral {
				break
			}
			if convo[i].Role == "tool" {
				convo[i].Content = "(tool output was garbage collected)"
			}
		}
	}
	for nround := 0; cfg.LimitRounds < 0 || nround <= cfg.LimitRounds; nround++ {
		if err := cfg.PreRound(ctx, &cfg, nround, convo); err != nil {
			return Errorf("%w", err)
		}
		// generate
		Slog().Debug("generating", "round", nround, "roles", convo.Roles(), "at", len(convo), "since", time.Since(t1).String())
		if len(convo) == 0 {
			return Errorf("threadreader: no convo for thread %s", cfg.E.ThreadID)
		}
		if convo.Top().Role == "assistant" {
			return Errorf("top is assistant")
		}
		var caller mllm.ChatMessage
		t2 := time.Now()
		if ctx.Err() != nil {
			return context.Cause(ctx) //
		}
		// generate, running all [mllm.StreamHandler] funcs
		// see [odefaults.Generator] for default implementation
		convo, caller, err = Custom.GeneratorFunc(ctx, cfg, convo)
		if err != nil {
			return Errorf("%w", err)
		}
		if ctx.Err() != nil {
			return context.Cause(ctx) //
		}
		convo = append(convo, caller)
		Slog().Debug("stream complete", "convo_size", len(convo),
			"top_id", convo.Top().MessageID,
			"d", time.Since(t2).String(), "started_run", time.Since(t1).String())

		// NORMAL DONE EXIT
		//
		// caller can nudge to return to work, that is out of scope for this loop
		if len(caller.ToolCalls) == 0 || NoRunner {
			return nil
		}
		// RUN TOOLS
		calls := caller.ToolCalls
		if mllm.Defaults.DebugLLM {
			Slog().Info("running tools", "calls", len(calls), "convo_size", len(convo), "top", convo.Top())
		}
		for index := range calls { // might be multiple calls in one message
			if ctx.Err() != nil {
				return context.Cause(ctx) //
			}
			var toolouts mllm.ChatMessages
			// add convo to toolrunner context
			ctx2 := WithConvo(ctx, slices.Clone(convo))
			// run the tool call
			toolouts, err = Custom.ToolRunnerFunc(ctx2, cfg, caller, index)
			convo = append(convo, toolouts...)
			name := toolouts.Top().ToolName
			Slog().Debug(fmt.Sprintf("tool call %d/%d complete, convo is now", index+1, len(calls)),
				"size", len(convo), "top_id", convo.Top().MessageID, "tool", name)
			if err != nil {
				return stackerr.Errorf("%w", err)
			}
			if ctx.Err() != nil {
				return context.Cause(ctx) //
			}
			cmd, hasToolHook := Custom.PostToolHookCommands[name]
			if !hasToolHook && index == len(calls)-1 { // TODO: skip multi hook with multi tool call?
				cmd, hasToolHook = Custom.PostToolHookCommands["*"]
			}
			if hasToolHook { // run linter/etc
				if ctx.Err() != nil {
					return context.Cause(ctx) //
				}
				convo, err = Custom.PostToolHookFunc(ctx, cfg, convo, cmd) // TODO: ctx2 here?
				if err != nil {
					return stackerr.Errorf("%w", err)
				}
			}
		}

	}

	// LIMIT WAS REACHED, YIELD
	return nil
}
