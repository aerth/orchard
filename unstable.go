package orchard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"slices"
	"strings"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard/pkg/bashtooler"
	"github.com/aerth/orchard/pkg/builtintools"
	"github.com/aerth/orchard/pkg/orchardenv"
	"gorm.io/gorm"
)

type unstable struct{}

/*

// ThreadReaderFunc function is the way to load the history, at beginning of each [Create]
type ThreadReaderFunc = func(ctx context.Context, threadID uuid.UUID) (mllm.ChatMessages, error)

var (
	_ ThreadReaderFunc = (Config{}.GormThreadReader)
	_ ThreadReaderFunc = (Config{}.ThreadReader)
	//_ PromptFunc   = (Config{}.SystemPromptFunc)
)
*/
// type PromptFunc = func(input *CustomPromptInput) (systemPrompt string, err error) // sticky system prompt
//func (odefaults) PromptFunc(input *CustomPromptInput) (string, error) {
//	return sysprompt(input)
//}

func (unstable) Names(tools mllm.Tools) []string {
	//_ = tools.Names // TODO: mllm.Tools.Names
	names := make([]string, len(tools))
	for i := range tools {
		names[i] = tools[i].GetName()
	}
	return names
}

func (unstable) GormThreadReader(ctx context.Context, db gorm.CreateInterface[mllm.ChatMessage], threadID uuid.UUID, limit int) (mllm.ChatMessages, error) {
	if db == nil {
		return nil, Errorf("no db")
	}
	if ctx == nil {
		panic("nil ctx")
	}
	convo, err := db.
		Where("thread = ?", threadID.String()).
		Order("created_at desc").Limit(limit).
		Find(ctx)
	if err != nil {
		return nil, Errorf("db: thread %s, %w", threadID, err)
	}
	convo = slices.DeleteFunc(convo, func(v mllm.ChatMessage) bool {
		return v.IsBlank() || v.Aux != nil // only llm here
	})
	if len(convo) == 0 {
		slog.Info("welcome to new conversation", "thread", threadID.String(), "convo", len(convo)) // cant return error here
	}
	slices.Reverse(convo)
	return convo, nil
}

/*
// SystemPrompter maker. Might contain current time, current working directory, etc.
type SystemPrompter interface {
	SystemPrompt() (string, error)
}
type SystemPromptFunc = func() (string, error)
var _ SystemPromptFunc = funcConfig{}.SystemPromptFunc
*/

func (odefaults) PostToolHook(ctx context.Context, cfg Config, convo mllm.ChatMessages, cmd string) (mllm.ChatMessages, error) {
	if ctx.Err() != nil {
		return convo, context.Cause(ctx)
	}
	slog.Debug("running post-tool hook", "cmd", cmd, "after_tool", convo.TopRole("tool").ToolName)
	// make a fake run_bash tool call
	callID := fmt.Sprintf("call_%08x", rand.Intn(0x1000000))
	call := mllm.Call[map[string]any]{
		ID:    callID,
		Index: 0,
		Type:  "function",
		Function: mllm.Function[map[string]any]{
			Name: builtintools.BashToolName, // TODO: this will confuse agent if run_bash tool is not really available
			Arguments: map[string]any{
				"cmdline": cmd,
			},
		},
	}.ToRaw() // ToRaw for double-encode
	hooktoolenv := orchardenv.OKENVA()
	{ // get extended hook env available
		at := convo.TopRoleIndex("assistant")
		if at < 0 {
			return convo, fmt.Errorf("not enough messages woops")
		}
		top2 := convo[at:]
		caller := top2[0]
		if len(caller.ToolCalls) == 0 {
			return convo, fmt.Errorf("didnt find calls, woops: %q from %v", top2.Roles(), caller)
		}
		toolcall := caller.ToolCalls[0] // TODO: multi, might need change sig
		var realcall mllm.Call[json.RawMessage]
		if err := json.Unmarshal(toolcall, &realcall); err != nil {
			return convo, err
		}
		toolname := realcall.Function.Name
		toolargs := string(realcall.Function.Arguments)
		hooktoolenv = append(hooktoolenv, "TOOL_NAME="+toolname, "TOOL_ARGS="+toolargs) // TODO: more env
	}
	// run the post-tool hook command in bash
	bashout, _, _, err := bashtooler.RunBashScript(ctx, bytes.NewReader([]byte(cmd)),
		bashtooler.RunParams{
			WorkingDir: ".",
			Args:       []string{"/dev/stdin"},
			AddEnviron: hooktoolenv,
			RawOnly:    true, // empty = skip adding to convo
		},
	)
	if err != nil { // not a non-zero exit
		return convo, fmt.Errorf("post-tool hook %q: %w", cmd, err)
	}
	if len(strings.TrimSpace(bashout)) == 0 {
		Slog().Debug("toolhook no output ✅")
		return convo, nil // minify
	}
	// post-toolhook add assistant-tool combo for parser
	js, _ := json.Marshal(string(call.Function.Arguments))
	call.Function.Arguments = js // double-encode args for /v1/ endpoint
	callstring := call.ToJSON()

	// TODO: here change to user role if no run_bash tool
	convo = append(convo,
		*mllm.Message{Role: "assistant", ToolCalls: []json.RawMessage{callstring}}.
			ToThreadMessage("auto", cfg.E.ThreadID),
		*mllm.ReplyTool(call, bashout).
			ToThreadMessage("auto", cfg.E.ThreadID),
	)
	if cfg.NonTextHook != nil { // TODO: use pretext hook and streamhandler? need test with TUI
		if err := cfg.NonTextHook(convo[len(convo)-2].Message); err != nil {
			return convo, err
		}
	}
	if cfg.NonTextHook != nil {
		if err := cfg.NonTextHook(convo[len(convo)-1].Message); err != nil {
			return convo, err
		}
	}
	Slog().Info("added toolhook outputs", "top", convo.TopN(2))
	return convo, nil
}
