package orchard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard/pkg/bgjobs"
	"github.com/aerth/orchard/pkg/socommon"
	"github.com/aerth/orchard/pkg/systemprompts"
	"github.com/aerth/orchard/pkg/toolboxes"
)

type odefaults struct{}

func defaultIsSticky(v mllm.ChatMessage) bool {
	if v.Role == "system" {
		return true // TODO: ephemeral system messages should be false here
	}
	if v.Role != "user" {
		return false
	}
	for _, s := range []string{"Mission:", "Objective:", "Task:", "Important:"} {
		if strings.Contains(v.Content, s) {
			return true
		}
	}
	return false
}

// IsSticky is responsible for designating a message as unforgettable (sticky)
var IsSticky = defaultIsSticky

// Generator implements [Custom.GeneratorFunc] for the default in [runConvo].
// Creates **a single message, does not run tools**. Saves to cfg.DB if exists.
//
// Returned convo does not have caller, and may be compressed
func (odefaults) Generator(ctx context.Context, cfg Config, convo mllm.ChatMessages) (mllm.ChatMessages, mllm.ChatMessage, error) {
	if cfg.DB != nil && cfg.E.ThreadID == uuid.Nil() {
		return convo, mllm.ChatMessage{}, Errorf("nil thread id found")
	} else if cfg.E.ThreadID == uuid.Nil() {
		cfg.E.ThreadID = uuid.New()
	}
	//	startLen := len(convo) // for system prompt
	sfn := systemprompts.DefaultSystemPrompt
	if cfg.SystemPromptFunc != nil {
		sfn = cfg.SystemPromptFunc
	}
	var sprompt string // new sticky system prompt each turn
	var err error

	// generate new sticky system prompt for this run
	if sfn != nil {
		cfg.ToolNames = mllm.ToolNames(cfg.Toolbox)
		sprompt, err = sfn(cfg.PromptType, cfg.StateConfig, cfg.PromptPackage)
	}
	if cfg.PromptPrefix != "" {
		sprompt = cfg.PromptPrefix + "\n" + sprompt
	}
	if cfg.PromptSuffix != "" {
		if sprompt != "" {
			sprompt += "\n"
		}
		sprompt += cfg.PromptSuffix
	}
	if err != nil {
		return convo, mllm.ChatMessage{}, Errorf("SystemPrompt: %w", err)
	}

	// compression P1 (entire convo pre-limit)
	if cfg.PreTextHookEditP1 != nil {
		if convo2, err := cfg.PreTextHookEditP1(ctx, convo); err != nil {
			return convo, mllm.ChatMessage{}, Errorf("edit hook-1: %w", err)
		} else if !slices.EqualFunc(convo, convo2, func(e1, e2 mllm.ChatMessage) bool {
			return e1.MessageID.Compare(e2.MessageID) == 0 && e1.Equal(e2.Message)
		}) {
			convo = convo2
			if cfg.AfterCompress != nil {
				cfg.AfterCompress(convo) // replace convo elsewhere if P1 doesnt
			}
		}
	}

	// PRE-system: get only the non-aux messages
	convox := slices.DeleteFunc(slices.Clone(convo), func(v mllm.ChatMessage) bool {
		return v.IsBlank() || v.Aux != nil
	})

	// PRE-system: limit history (tail)
	if cfg.LimitHistory > 0 && len(convox) > cfg.LimitHistory {
		l := len(convox)
		var sticky mllm.ChatMessages
		for _, v := range slices.All(convox[:l-cfg.LimitHistory]) {
			if v.Role == "system" || IsSticky(v) {
				sticky = append(sticky, v)
			}
		}
		convox = append(sticky, convox.TopN(cfg.LimitHistory)...)
	}

	// new slice with sticky
	if sprompt != "" {
		convox = append(mllm.ChatMessages{{Role: "system", Content: sprompt}}, convox...)
	}
	// compression P2 (preferred, only the limited convo)
	if cfg.PreTextHookEditP2 != nil {
		if convox, err = cfg.PreTextHookEditP2(ctx, convox); err != nil {
			return convo, mllm.ChatMessage{}, Errorf("edit hook-2: %w", err)
		}
	}

	// pre-text hook send signal for UI to add a new "pending" message
	if cfg.PreTextHook != nil {
		if err = cfg.PreTextHook(); err != nil {
			return convo, mllm.ChatMessage{}, Errorf("pre-text hook: %w", err)
		}
	}
	// generate a new single message. cfg.E.Handlers ([Config.E]) ([mllm.E.Handlers]) to stream to UI/stdout
	var caller *mllm.ChatMessage
	{
		e := new(cfg.E)
		chatResp := new(mllm.ChatResponse)
		e.Handlers = append([]mllm.StreamHandler{chatResp.Handler}, cfg.E.Handlers...)
		err = e.Stream(ctx, convox.ToMessages(), cfg.Think, e.Handlers...)
		if err != nil && ctx.Err() == nil {
			return convo, mllm.ChatMessage{}, Errorf("llm: %w", err) //			err)
		}
		caller = chatResp.Message.ToThreadMessage(cfg.E.From, cfg.E.ThreadID)
		caller.Message = chatResp.Message
		caller.Usage = chatResp.Usage
		if caller.Usage != nil && caller.Usage.Model == "" {
			caller.Usage.Model = chatResp.Model
		}
		caller.Timings = chatResp.Timings
		if err != nil && ctx.Err() == nil &&
			(strings.Contains(err.Error(), "Failed to parse tool call arguments as JSON") ||
				strings.Contains(err.Error(), "json.exception.parse_error.101")) {
			caller.ToolCalls = nil // malformed args broke stream, keep message without tool calls
			err = nil
		}
	}
	if caller.IsBlank() && ctx.Err() != nil {
		return convo, *caller, Errorf("llm: no message created (%v)", context.Cause(ctx))
	}
	if caller.IsBlank() {
		return convo, *caller, Errorf("llm: no message created")
	}
	if ctx.Err() != nil { // add cancellation message
		caller.Content += fmt.Sprintf("\n(this was cancelled by the user: %v", context.Cause(ctx))
		caller.ToolCalls = nil // drop partial tool calls from cancelled stream
	}
	// aftergen add db row (assistant message)
	if cfg.DB != nil {
		if caller.CreatedAt.IsZero() {
			caller.CreatedAt = time.Now()
		}
		if err := BeforeStore(*caller); err != nil {
			return convo, *caller, err
		}
		if err = cfg.DB.Create(context.WithoutCancel(ctx), caller); err != nil {
			return convo, *caller, Errorf("db: %w", err)
		}
	}
	return convo, *caller, nil
}

func BeforeStore(cm mllm.ChatMessage) error {
	if cm.MessageID == uuid.Nil() {
		return fmt.Errorf("missing MessageID")
	}
	if cm.Thread == uuid.Nil() {
		return fmt.Errorf("missing Thread")
	}
	if cm.CreatedAt.IsZero() {
		slog.Warn("using auto created_at", "role", cm.Role, "id", cm.MessageID)
	}
	return nil
}

var ErrNoRunner = errors.New("no runner")

// DefaultSystemPrompt function for [Create] if not provided in [Config.SystemPrompt]
//
// A minimal default is provided that should be sufficient for basic testing.

// ToolRunner implements [ToolRunnerFunc] for the default in [runConvo].
//
// NOTE: runs PreToolHook and PostToolHook and finally NonTextHook
//
// TODO: simplify further: move hooks out of this replacable function. hook args prevent moving the hooks outside of this func for now [Create]
func (odefaults) ToolRunner(ctxIn context.Context, cfg Config, caller0 mllm.ChatMessage, index int) (mllm.ChatMessages, error) {
	//slog.Info("we are running tools", "index", index)
	if len(caller0.ToolCalls) <= index {
		return nil, Errorf("out of range %d:%d", index, len(caller0.ToolCalls))
	}
	v := caller0.ToolCalls[index]
	//caller.ToolCalls = []json.RawMessage{v}
	var call mllm.Call[json.RawMessage]
	err := json.Unmarshal(v, &call)
	if err != nil {
		return nil, Errorf("json decode call: %w", err)
	}

	/* mllm call stack, used by native tools */
	runnerCtx := ctxIn
	runnerCtx = mllm.WithClient(runnerCtx, cfg.E)
	runnerCtx = mllm.WithCaller(runnerCtx, caller0.Message)
	runnerCtx = mllm.WithCallIndex(runnerCtx, index)
	runnerCtx = mllm.WithCall(runnerCtx, call)

	// create jobID that may be used elsewhere (e.g. background jobs)
	jobID := uuid.New()
	runnerCtx = bgjobs.WithJobID(runnerCtx, jobID)

	/* orchard config (convo is already in ctx) */
	runnerCtx = WithConfig(runnerCtx, cfg)

	args := call.Function.ArgsToMap()
	// PreToolHook might bail early (if args combo is forbidden, etc)
	if cfg.PreToolHook != nil {
		if err := cfg.PreToolHook(runnerCtx, call.Function.Name, args); err != nil {
			return nil, Errorf("%w", err)
		}
	}

	// call it
	var out any
	runner := cfg.Toolbox
	if runner == nil {
		return nil, Errorf("%w", ErrNoRunner)
	}

	_ = toolboxes.Options.ToolDirEnv
	// either a native tool or a dynamic tool script [toolboxes.StaticExecFuncFS.ExecV1]
	slog.Debug("running tool", "name", call.Function.Name)

	// this runner.Run is [mllm.Tools.Run] (find tool by name and run it's exec func),
	out, err = runner.Run(runnerCtx, call.Function.Name, args)
	if err != nil {
		Slog().Error("tool run", "err", err, "name", call.Function.Name)
		out = Errorf("tool runner: %w", err)
	}

	// prepare toolout message (call id, etc)
	toolout := call.ReplyTool(out).ToThreadMessage(cfg.E.From, cfg.E.ThreadID)

	// prevent binary blobs (ELF dumps, /dev/random, etc) from entering the convo.
	// this covers all tool types (go, bash, scripts) since it detects on output bytes.
	// images are attached by pkg/visions (see [AttachImages]) and pass through here.
	if socommon.IsBlobOutput([]byte(toolout.Content)) {
		slog.Info("tool output blob detected, replacing", "tool", call.Function.Name, "ct", socommon.DetectContentType([]byte(toolout.Content)))
		toolout.Content = "(binary tool output suppressed: not text)"
	}

	if cfg.PostToolHook != nil {
		// PostToolHook might cancel/deny/modify tool output
		if err := cfg.PostToolHook(runnerCtx, call.Function.Name, args, toolout); err != nil {
			return nil, Errorf("%w", err)
		}
	}

	// get new ptr
	tooloutputs := mllm.ChatMessages{*toolout}
	toolout = &tooloutputs[len(tooloutputs)-1]

	// send toolout to db
	if cfg.DB != nil {
		if err := BeforeStore(*toolout); err != nil {
			return tooloutputs, Errorf("BeforeStore: %w", err)
		}
		if err := cfg.DB.Create(runnerCtx, toolout); err != nil {
			return tooloutputs, Errorf("db: %w", err)
		}
	}
	// send toolout to ui
	if cfg.NonTextHook != nil {
		if err := cfg.NonTextHook(toolout.Message); err != nil {
			return tooloutputs, Errorf("nontext hook: %w", err)
		}
	}
	return tooloutputs, nil
}

var (
	cfgctxk   ctxkey = "orchardcfg"
	convoctxk ctxkey = "orchardconvo"
)

type ctxkey string

func CtxConfig(ctx context.Context) (Config, bool) {
	cfg, ok := ctx.Value(cfgctxk).(Config)
	return cfg, ok
}

func WithConfig(ctx2 context.Context, cfg Config) context.Context {
	return context.WithValue(ctx2, cfgctxk, cfg)
}

func CtxConvo(ctx context.Context) (mllm.ChatMessages, bool) {
	convo, ok := ctx.Value(convoctxk).(mllm.ChatMessages)
	return convo, ok
}

func WithConvo(ctx2 context.Context, convo mllm.ChatMessages) context.Context {
	return context.WithValue(ctx2, convoctxk, convo)
}
