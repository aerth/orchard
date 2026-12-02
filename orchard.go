// Package orchard tiny ai agent
package orchard

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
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
		ThinkPre:    mllm.DefaultThinkPre,
		ThinkPost:   mllm.DefaultThinkPost,
	}
}

// New creates a config. Add Tools, Hooks and call Run.
func New() Config {
	e := mllm.Default()
	x := Config{
		E:            e,
		Think:        defaults.Think,
		LimitHistory: defaults.LimitHistory,
		LimitRounds:  defaults.LimitRounds,
		Toolbox:      AllTools,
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
type Config struct {
	E mllm.E // llm client, created by env LLM_HOST,LLM_MODEL,LLM_API_KEY

	DB gorm.CreateInterface[mllm.ChatMessage] `json:"-"` // Optional, get with: gorm.G[mllm.ChatMessage](db)

	Toolbox mllm.Tools // Required: Tools available (must not be empty. E.Tools must be nil)

	Think any // probably false or "low" or "none". If nil, is not sent, and will use model default.

	LimitHistory int // loop option, infinite less than 0 (default 20)
	LimitRounds  int // loop option, infinite less than 0 (default -1)

	PromptPrefix string // copied from [Custom.PromptPrefix]
	PromptSuffix string // copied from [Custom.PromptSuffix]

	Hooks `json:"-"` // hooks

	StateConfig `json:"-"`

	UserConfig `json:"-"`
	PromptType int
}
type UserConfig struct {
	UserName string // for From in user messages
	PromptPackage
}

// StateConfig for sticky system prompt
type StateConfig struct {
	Role       string
	SkillNames []string
	ToolNames  []string // unstable{}.Names(ocfg.Toolbox)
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
	SystemPromptFunc func(StateConfig) (string, error)

	PreTextHook func() error // UI hook (for example, insert new pending message to switch [mllm.StreamHandler] to)

	// Edit full Convo Hook EXPERIMENTAL (for example, compaction/compression)
	PreTextHookEditP1 func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error)
	// AfterCompress is called after PreTextHookEditP1 is called, not necessarily if compression actually occured.
	AfterCompress func(convo mllm.ChatMessages)

	// Edit post-truncated Convo Hook EXPERIMENTAL (for example, compaction/compression)
	PreTextHookEditP2 func(ctx context.Context, convo mllm.ChatMessages) (mllm.ChatMessages, error)

	// Optional: can modify or deny toolcall
	PreToolHook func(ctx context.Context, name string, args map[string]any) error
	// Optional: can modify or deny toolout before DB, NOT FOR UI
	PostToolHook func(ctx context.Context, name string, args map[string]any, output *mllm.ChatMessage) error

	NonTextHook func(mllm.Message) error // UI Hook: for rendering tool outputs after running tool

	FinishHook func(fullconvo mllm.ChatMessages) // UI Hook: after [Create] is finished with all rounds
}

func (f Hooks) SystemPrompt(st StateConfig) (string, error) {
	return f.SystemPromptFunc(st)
}

var sleepBetween time.Duration // for testing

// GormThreadReader uses a sql database to read the conversation thread by threadID
//
// see [mllm.ChatMessage]
func (cfg Config) GormThreadReader(ctx context.Context, threadID uuid.UUID) (convo mllm.ChatMessages, err error) {
	if cfg.DB == nil {
		return nil, Errorf("no db")
	}
	if cfg.LimitHistory == 0 {
		cfg.LimitHistory = defaults.LimitHistory
	}
	if cfg.LimitHistory == 0 {
		cfg.LimitHistory = 100 // use limit for gorm
	}
	return unstable{}.GormThreadReader(ctx, cfg.DB, cfg.E.ThreadID, cfg.LimitHistory)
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
		return err
	}
	_ = defaults.LimitHistory
	if cfg.LimitHistory == 0 {
		return fmt.Errorf("should set history limit in Config")
	}
	if cfg.LimitRounds == 0 {
		return fmt.Errorf("should set rounds limit in Config")
	}
	return nil
}

// Create reads ThreadReader and calls [runConvo].
//
// All output is managed by using hooks for example [Config.PreTextHook]  [Config.NonTextHook]
//
// Deprecated: use [Config.Run] and bring convo
func Create(ctx context.Context, cfg Config) error {
	if err := cfg.Normalized(); err != nil {
		return err
	}
	if cfg.ThreadReader == nil && cfg.DB != nil {
		cfg.ThreadReader = cfg.GormThreadReader
	}
	if cfg.ThreadReader == nil {
		return Errorf("unconfigured threadreader or missing db")
	}
	convo, err := cfg.ThreadReader(ctx, cfg.E.ThreadID)
	if err != nil {
		return Errorf("threadreader: %w", err)
	}
	Slog().Debug("thread_reader read convo", "len", len(convo))
	return runConvo(ctx, cfg, convo)
}

// runConvo runs the main orchard loop, using cfg [Config.Normalized] until a final message (one with no tool calls) is generated.
//
// All output is managed by using Hooks, for example [Config.PreTextHook]  [Config.NonTextHook]
func runConvo(ctx context.Context, cfg Config, convo mllm.ChatMessages) error {
	if len(cfg.E.Handlers) == 0 {
		return fmt.Errorf("need at least one StreamHandler configured to view/capture output")
	}
	if err := cfg.Normalized(); err != nil {
		return err
	}
	if len(cfg.Toolbox) != 0 {
		cfg.E.Tools = cfg.Toolbox.ToJSON()
	}
	//startLen := len(convo) // for system prompt
	var err error
	Slog().Debug("starting orchard loop", "max", cfg.LimitRounds, "max_history", cfg.LimitHistory, "think", cfg.Think, "at", len(convo))
	t1 := time.Now()
	for nround := 0; cfg.LimitRounds < 0 || nround <= cfg.LimitRounds; nround++ {
		// sleep
		if nround != 0 && sleepBetween != 0 {
			Slog().Debug("sleep", "dur", sleepBetween.String(), "round", nround, "roles", convo.Roles(), "at", len(convo))
			select {
			case <-time.After(sleepBetween):
				// ok
			case <-ctx.Done():
				if cfg.FinishHook != nil {
					cfg.FinishHook(convo)
				}
				return context.Cause(ctx)
			}
		}
		// generate
		Slog().Debug("generating", "round", nround, "roles", convo.Roles(), "at", len(convo), "since", time.Since(t1).String())
		if convo.Top().Role == "assistant" {
			return Errorf("top is assistant")
		}
		if len(convo) == 0 {
			if cfg.FinishHook != nil {
				cfg.FinishHook(convo)
			}
			return Errorf("threadreader: no convo for thread %s", cfg.E.ThreadID)
		}
		var caller mllm.ChatMessage
		t2 := time.Now()
		// generate, running all [mllm.StreamHandler] funcs
		// see [odefaults.Generator] for default implementation
		convo, caller, err = Custom.GeneratorFunc(ctx, cfg, convo)
		if err != nil {
			if cfg.FinishHook != nil {
				cfg.FinishHook(convo) // no caller at top
			}
			return Errorf("%w", err)
		}
		convo = append(convo, caller)
		Slog().Debug("stream complete", "convo_size", len(convo), "top_id", convo.Top().MessageID, "d", time.Since(t2), "since", time.Since(t1).String())

		// NORMAL DONE EXIT
		//
		// caller can nudge to return to work, that is out of scope for this loop
		if len(caller.ToolCalls) == 0 || NoRunner || (cfg.LimitRounds > 0 && nround >= cfg.LimitRounds) {
			if cfg.FinishHook != nil {
				cfg.FinishHook(convo) // with caller at top
			}
			return nil
		}
		// RUN TOOLS
		calls := caller.ToolCalls
		if mllm.DebugLLM {
			Slog().Info("running tools", "calls", len(calls), "convo_size", len(convo), "top", convo.Top())
		}
		for index := range calls { // might be multiple calls in one message
			var toolouts mllm.ChatMessages
			// add convo to toolrunner context
			ctx2 := WithConvo(ctx, slices.Clone(convo))
			// run the tool call
			toolouts, err = Custom.ToolRunnerFunc(ctx2, cfg, caller, index)
			convo = append(convo, toolouts...)
			Slog().Debug(fmt.Sprintf("tool call %d/%d complete, convo is now", index+1, len(calls)),
				"size", len(convo), "top_id", convo.Top().MessageID)
			if err != nil {
				if cfg.FinishHook != nil {
					cfg.FinishHook(convo)
				}
				return stackerr.Errorf("%w", err)
			}
			name := convo.Top().ToolName
			cmd, hasToolHook := Custom.PostToolHookCommands[name]
			if !hasToolHook && index == len(calls)-1 { // TODO: skip multi hook with multi tool call?
				cmd, hasToolHook = Custom.PostToolHookCommands["*"]
			}
			if hasToolHook { // run linter/etc
				convo, err = Custom.PostToolHookFunc(ctx, cfg, convo, cmd) // TODO: ctx2 here?
				if err != nil {
					if cfg.FinishHook != nil {
						cfg.FinishHook(convo)
					}
					return stackerr.Errorf("%w", err)
				}
			}
		}

	}

	// LIMIT WAS REACHED, YIELD
	if cfg.FinishHook != nil {
		cfg.FinishHook(convo)
	}
	return nil
}
