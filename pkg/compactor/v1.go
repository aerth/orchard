package compactor

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"
	"testing"
	"text/template"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/ncode"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/prompts"
)

var Errorf = stackerr.Errorf

var (
	ToolEphemeral        = 10   // forget tool outputs after this many messages
	CompactToolOutputLen = 1000 // tool outputs (read_file, etc)
	CompactConvoAtLength = 0    // disabled by default, --autocompress-n flag
	CompactConvoAtTokens = 0    // autocompress, --autocompress flag
	compactionPrompt     = prompts.GetTemplate("role.compactor.txt")
)

// Flags for Compressor Flags
func Flags() {
	flag.IntVar(&ToolEphemeral, "tool-ephemeral", ToolEphemeral,
		"forget tool outputs after this many messages, 0 to disable")
	flag.IntVar(&CompactToolOutputLen, "autocompress-tool", CompactToolOutputLen,
		"compact all tool outputs that are larger than n characters (0 disable, see also --tool-ephemeral)")
	flag.IntVar(&CompactConvoAtLength, "autocompress-n", CompactConvoAtLength,
		"compress conversation after it grows to n messages (default 0 disable)")
	flag.IntVar(&CompactConvoAtTokens, "autocompress", CompactConvoAtTokens,
		"compress conversation after it grows to n tokens (default 0 disable)")
}

const CompressorName = "compressor"

func topTokens(convo mllm.ChatMessages) int {
	l := len(convo)
	for i := range convo {
		if convo[l-1-i].Usage != nil {
			if x := convo[l-1-i].Usage.TotalTokens; x != nil {
				return *x
			}
		}
	}
	slog.Warn("no usage found")
	return 0
}

type ctxkey string

var ctxkeylock = ctxkey("compactor_lock")

func V1(ctx context.Context, entireConvo mllm.ChatMessages) (mllm.ChatMessages, error) {
	if ctx.Value(ctxkeylock) != nil {
		return entireConvo, nil
	}
	ctx = context.WithValue(ctx, ctxkeylock, true)
	if CompactConvoAtLength == 0 && CompactConvoAtTokens == 0 {
		slog.Info("compression disabled")
		return entireConvo, nil
	}

	ntok := topTokens(entireConvo)
	l := len(entireConvo)
	tooManyMessages := CompactConvoAtLength != 0 && l > CompactConvoAtLength
	tooManyTokens := CompactConvoAtTokens != 0 && ntok > CompactConvoAtTokens
	if !tooManyMessages && !tooManyTokens {
		slog.Info("too small for compression", "ntok", ntok, "l", l, "atLength", CompactConvoAtLength, "atTokens", CompactConvoAtTokens)
		return entireConvo, nil
	}

	for _, v := range entireConvo.TopN(3) {
		if v.From == CompressorName { // TODO: prevent infinite some other way once we count token
			slog.Info("already compressed recently") // TODO: allow
			return entireConvo, nil
		}
	}
	upper := l - 5 // L 9 - 5 => 4
	lower := 5
	if upper < lower {
		slog.Warn("TODO: compression", "upper", upper, "lower", lower, "l", l)
		return entireConvo, nil
	}
	chunksize := 5
	if l <= chunksize {
		slog.Warn("TODO: compression", "upper", upper, "lower", lower, "l", l, "chunkSize", chunksize)
		return entireConvo, nil
	}
	var newconvo mllm.ChatMessages
	var err error
	for b := 0; b < l; b += chunksize {
		slog.Info("compressing", "b", b, "e", b+chunksize, "l", l)
		e := min(b+chunksize, l) // -1 to keep tip
		chunk := entireConvo[b:e]

		intro := fmt.Sprintf("Conversation slice [%d:%d] of %d total", b, e, l)
		if e == l {
			intro += "\n\nThis is the final compression chunk slice. Be sure to clarify the next steps for the agent to complete the task."
		}

		// do the compression for small chunk (TODO: more context..)

		chunk, err = compactChunk(ctx, b, l, intro, chunk)
		if err != nil {
			return entireConvo, Errorf("%w", err)
		}
		mllm.Slog().Debug("done compressing", "from", l, "to", len(chunk))
		if Debug || testing.Testing() {
			println(
				"\n\n-----\n\n",
				ncode.JSONString(l),
				ncode.JSONString(len(chunk)),
				ncode.JSONString(chunk),
				"\n\n-----\n\n",
			)
		}
		newconvo = append(newconvo, chunk...)
	}
	if len(newconvo) == 0 {
		slog.Info("no compression")
		return entireConvo, Errorf("could not compress")
	}
	if entireConvo.Top().MessageID != newconvo.Top().MessageID {
		slog.Warn("had to add top message")
		newconvo = append(newconvo, entireConvo.Top()) // re-add most recent to keep pattern
	}
	return newconvo, nil
}

var Debug = testing.Testing() || os.Getenv("DEBUG_COMPRESSOR") == "1"

func KeepMessageTool(k *K) mllm.Tool {
	return mllm.Tool{
		Spec: mllm.Spec(`{
  "name": "keep_message",
  "description": "prevents a message from being deleted and ensures it is retained in the history",
  "parameters": {
    "type": "object",
    "properties": {
      "id": {
        "type": "string",
        "description": "the unique identifier of the message to be kept, may be comma separated list, or 'ALL'"
      }
    },
    "required": [
      "id"
    ]
  }
}`),
		Exec: k.keepExec,
	}
}

type K struct {
	keepers   map[string]bool
	convo     mllm.ChatMessages
	keepersmu sync.Mutex
}

func (k *K) keep(d string) {
	k.keepers[d] = true
}

func (k *K) Keepers() mllm.ChatMessages {
	slice := k.Slice()
	if len(slice) == 0 {
		return nil
	}
	k.keepersmu.Lock()
	defer k.keepersmu.Unlock()
	if slices.Contains(slice, "all") {
		return k.convo
	}
	convo := slices.DeleteFunc(slices.Clone(k.convo), func(v mllm.ChatMessage) bool {
		return !slices.ContainsFunc(slice, func(id string) bool {
			return v.MessageID.String() == id || v.Role == "user" || v.Role == "system"
		})
	})
	return convo
}

func (k *K) Slice() []string {
	k.keepersmu.Lock()
	defer k.keepersmu.Unlock()
	return slices.Collect(maps.Keys(k.keepers))
}

func (k *K) keepExec(ctx context.Context, args map[string]any) (any, error) {
	arg, ok := args["id"].(string)
	if !ok || arg == "" {
		return "Need 'id parameter for keep message", nil
	}
	k.keepersmu.Lock()
	defer k.keepersmu.Unlock()
	slog.Info("compressor wants to keep", "arg", arg)
	k.keep(arg)
	msg := k.Slice()
	return fmt.Sprintf("Currently keeping: %q", msg), nil
}

type templateData struct {
	e       mllm.E
	Toolbox mllm.Tools
}

func (t templateData) HasTool(name string) bool {
	for _, v := range t.Toolbox {
		if v.GetName() == name {
			return true
		}
	}
	return false
}

func makeCompressionTemplate(tpl *template.Template, data templateData) string {
	var buf bytes.Buffer
	err := tpl.Execute(&buf, data)
	if err != nil {
		panic(err.Error())
	}
	return buf.String()
}

func compactChunk(ctx context.Context, i, l int, intro string, chunk mllm.ChatMessages, handlers ...mllm.StreamHandler) (mllm.ChatMessages, error) {
	if len(chunk) == 0 {
		slog.Warn("compactChunk given empty chunk", "i", i, "l", l, "intro", intro)
		return nil, nil
	}
	slog.Info("compactChunk", "intro", intro, "len", len(chunk))
	cfg, ok := orchard.CtxConfig(ctx)
	if !ok {
		var llm2 mllm.E
		if lm, ok := mllm.CtxClient(ctx); ok {
			llm2 = lm
		} else {
			llm2 = mllm.Default()
		}
		cfg.E = llm2
	}
	//cfg.E = llm2
	for i := range chunk { // should work anyways
		if chunk[i].MessageID == uuid.Nil() {
			chunk[i].MessageID = uuid.New()
			slog.Warn("had to create a MessageID for", "role", chunk[i].Role, "at", i)
		}
	}
	threadID := chunk.Top().Thread
	slog.Info("compacting chunk", "size", len(chunk), "intro", intro)
	keeper := &K{keepers: map[string]bool{}, convo: slices.Clone(chunk)}
	for i := range chunk {
		if chunk[i].Role == "system" || chunk[i].Role == "user" {
			keeper.keep(chunk[i].MessageID.String())
		}
	}
	tools := mllm.Tools{KeepMessageTool(keeper)}
	//cfg.E.Tools = tools.ToMarshalers()
	cfg.Toolbox = tools
	cfg.E.Handlers = append(cfg.E.Handlers, handlers...)
	//cfg.E.StreamWriter = mllm.W1{Writer: io.Discard}
	compressionConvo := mllm.ChatMessages{
		{Role: "system", Content: makeCompressionTemplate(compactionPrompt, templateData{e: cfg.E, Toolbox: tools})},
		{Role: "user", Content: intro + "\n" + FormatConvo(i, l, chunk, keeper.Slice())},
	}
	if testing.Testing() {
		println(compressionConvo.Top().Content)
	}
	hasTools := true
	cfg.Think = false
	var outputConvo mllm.ChatMessages
	for i := 0; i < 10 && hasTools; i++ {
		// GENERATE
		var got mllm.ChatResponse
		err := cfg.Run(ctx, compressionConvo)
		if err != nil {
			slog.Error("could not run compaction", "err", err)
			return chunk, err // return full convo
		}
		if got.Message.Content == "" {
			slog.Warn("no compression message", "got", got)
			return chunk, nil
		}
		compressionConvo = append(compressionConvo, *got.Message.ToChatMessage(CompressorName))
		hasTools = len(got.Message.ToolCalls) != 0
		for i := range got.Message.ToolCalls {

			/// TODO: self-healing after errors

			var call mllm.Call[map[string]any]
			err = json.Unmarshal(got.Message.ToolCalls[i], &call)
			if err != nil {
				return chunk, Errorf("unmarshal JSON tool call %d: %w", i, err)
			}
			out, err := keeper.keepExec(ctx, call.Function.Arguments)
			if err != nil {
				return chunk, Errorf("keepExec: %w", err)
			}
			toolout := mllm.ReplyTool(call, out)
			compressionConvo = append(compressionConvo, *toolout.ToChatMessage(CompressorName))
			if fn := cfg.NonTextHook; fn != nil {
				err = fn(toolout)
				if err != nil {
					return chunk, Errorf("NonTextHook: %w", err)
				}
			}
		}
	}
	got := compressionConvo.Top() // top is the summary
	compressorMessage := *got.ToThreadMessage(CompressorName, threadID)
	compressorMessage.Content += " [compressed]"
	return append(outputConvo, compressorMessage), nil
	// got.Role = "assistant" // TODO: ??
	// got.Content = "[compressor]\n" + got.Content
	// chunk = append(keeper.Keepers(),
	// return chunk, nil
}

/* OLD:
slog.Info("begin compaction", "size", len(convo))
t1 := time.Now()
defer func() { slog.Info("end compaction", "d", time.Since(t1).String()) }()
startAt := 0
if convo[0].Role == "system" {
	// skip system message if used as P2
	startAt = 1
}
llm2 := mllm.Default()
llm2.Tools = nil // compactor needs no tools
got, err := llm2.Get(ctx, mllm.Messages{
	{Role: "system", Content: compactionPrompt},
	{Role: "user", Content: FormatConvo(convo[startAt:])},
}, false)
if err != nil {
	slog.Error("could not run compaction", "err", err)
	return convo, nil // return full convo
}
if got.Message.Content == "" {
	slog.Warn("no compression message", "got", got)
	return convo, nil
}
// keep 0,1,2 add compaction
convo = append(convo[:lower], *got.Message.ToThreadMessage("compactor", thread))
slog.Info("COMPACTED", "compacted", convo.Top().Content)
time.Sleep(time.Second * 2)
return convo, nil*/
//}

// FormatConvo is for the compression routine
var FormatConvo = formatConvo

// formatConvo for the compression routine
func formatConvo(at, l int, chatMessages mllm.ChatMessages, keepers []string) string {
	buf := new(bytes.Buffer)
	w := io.Writer(buf)
	if testing.Testing() {
		w = io.MultiWriter(buf, os.Stderr)
	}

	for i, m := range chatMessages {
		if m.MessageID == uuid.Nil() {
			panic("convo must have messageId")
		}
		x := "Marked for deletion"
		keeping := slices.Contains(keepers, m.MessageID.String())
		if keeping && m.Role == "system" { // should be
			continue
		}
		if keeping {
			x = "Keeping this message, do not include in summary"
		}
		_, _ = fmt.Fprintf(w, "\n---\nID=%s (%s)\n", m.MessageID, x)
		if m.Role == "tool" {
			if ToolEphemeral != 0 && l-1-(at+i) > ToolEphemeral {
				m.Content = "(tool output as vanished)"
			} else if CompactToolOutputLen != 0 && len(m.Content) > CompactToolOutputLen && !keeping {
				m.Content = "(tool output omitted for compaction process, do not keep)"
			}
			_, _ = fmt.Fprintf(w, "%s (%s): %s\n", m.Role, m.ToolName, m.Content)
			continue
		}
		if len(m.ToolCalls) != 0 {
			toolCalls, _ := json.Marshal(m.ToolCalls)
			_, _ = fmt.Fprintf(w, "%s tool_call: %s %s\n", m.Role, m.Content, string(toolCalls))
			continue
		}
		_, _ = fmt.Fprintf(w, "%s: %s\n", m.Role, m.Content)
	}
	return buf.String()
}
