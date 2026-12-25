// Package compression ...
package compression

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"text/template"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/ncode"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/prompts"
)

var Errorf = stackerr.Errorf

var (
	CompactToolOutputLen = 1000 // tool outputs (read_file, etc)
	CompactConvoAtLength = 0    // disabled by default, --autocompress-n flag
	CompactConvoAtTokens = 0    // autocompress, --autocompress flag
	compactionPrompt     = prompts.GetTemplate("role.compactor.txt")
)

// Flags for Compressor Flags
func Flags() {
	flag.IntVar(&CompactToolOutputLen, "autocompress-tool", CompactToolOutputLen,
		"compact all tool outputs that are larger than n characters (0 disable, see also --tool-ephemeral)")
	flag.IntVar(&CompactConvoAtLength, "autocompress-n", CompactConvoAtLength,
		"compress conversation after it grows to n messages (default 0 disable)")
	flag.IntVar(&CompactConvoAtTokens, "autocompress", CompactConvoAtTokens,
		"compress conversation after it grows to n tokens (default 0 disable)")
	flag.IntVar(&ChunkSize, "compression-chunk", ChunkSize,
		"number of messages compressed per chunk (default 20)")
}

const CompressorName = "compressor"

// ChunkSize is the number of conversation messages compressed per chunk.
// Can be changed at runtime; all uses within this package reference it.
var ChunkSize = 20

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

func isCompressed(convo mllm.ChatMessages) bool {
	l := len(convo)
	for i := range convo {
		if convo[l-1-i].From == CompressorName {
			return true
		}
	}
	return false
}

func V1(ctx context.Context, entireConvo mllm.ChatMessages) (mllm.ChatMessages, error) {
	// prevent recursive compression
	if ctx.Value(ctxkeylock) != nil {
		return entireConvo, nil
	}
	ctx = context.WithValue(ctx, ctxkeylock, true)

	// compression disabled
	if CompactConvoAtLength == 0 && CompactConvoAtTokens == 0 {
		//	slog.Debug("compression disabled")
		return entireConvo, nil
	}
	// quick check
	if len(entireConvo) < 2 {
		return entireConvo, nil
	}

	return V2(ctx, entireConvo, CompactConvoAtLength, CompactConvoAtTokens)
}

func V2(ctx context.Context, entireConvo mllm.ChatMessages, atLen int, atTok int) (mllm.ChatMessages, error) {
	ctx = context.WithValue(ctx, ctxkeylock, true)

	// compression disabled
	if atLen == 0 && atTok == 0 {
		//	slog.Debug("compression disabled")
		return entireConvo, nil
	}

	// quick check
	if len(entireConvo) < 2 {
		return entireConvo, nil
	}

	ntok := topTokens(entireConvo)
	l := len(entireConvo)
	tooManyMessages := atLen != 0 && l > atLen
	tooManyTokens := atTok != 0 && ntok > atTok
	if !tooManyMessages && !tooManyTokens {
		slog.Info("too small for compression", "ntok", ntok, "l", l, "atLength", atLen, "atTokens", atTok)
		return entireConvo, nil
	}

	if isCompressed(entireConvo.TopN(5)) {
		slog.Info("already compressed recently") // TODO: allow
		return entireConvo, nil
	}
	chunksize := ChunkSize
	var newconvo mllm.ChatMessages
	var err error
	skipTop := 3
	latest3 := entireConvo.TopN(3)
	// compress everything except the trailing skipTop messages (kept verbatim as latest3)
	// iterate forward so no leading remainder or trailing gap is dropped.
	compressUntil := l - skipTop
	for b := 0; b < compressUntil; b += chunksize {
		e := min(b+chunksize, compressUntil)
		slog.Info("compressing", "b", b, "e", e, "l", l)
		chunk := entireConvo[b:e]

		intro := fmt.Sprintf("Conversation slice [%d:%d] of %d total", b, e, l)
		if e == compressUntil {
			intro += "\n\nThis is the final compression chunk slice. Be sure to clarify the next steps for the agent to complete the task."
		}

		chunk, err = compactChunk(ctx, b, l, intro, chunk)
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				return entireConvo, err // self-heal: context cancelled, give up cleanly
			}
			// self-healing: compression failed mid-chunk, keep the original chunk
			// so history is preserved instead of being lost or corrupted.
			slog.Warn("compression failed for chunk, keeping original", "b", b, "err", err)
			newconvo = append(newconvo, chunk...)
			continue
		}
		mllm.Slog().Debug("done compressing", "from", l, "to", len(chunk))
		if Debug {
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
		slog.Info("compression came back empty, should delete thread instead")
		return entireConvo, Errorf("could not compress")
	}
	newconvo = append(newconvo, latest3...)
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

func alwaysKeep(v mllm.ChatMessage) bool {
	return v.Role == "user" || v.Role == "system"
}

func (k *K) KeepersOnly(convo mllm.ChatMessages) mllm.ChatMessages {
	keepIDs := k.Slice()
	if len(keepIDs) == 0 {
		return nil
	}
	if slices.Contains(keepIDs, "ALL") || slices.Contains(keepIDs, "all") {
		return convo
	}
	convo = slices.DeleteFunc(slices.Clone(convo), func(v mllm.ChatMessage) bool {
		if alwaysKeep(v) {
			return false
		}
		return !slices.Contains(keepIDs, v.MessageID.String())
	})
	return convo
}

func (k *K) Slice() []string {
	k.keepersmu.Lock()
	defer k.keepersmu.Unlock()
	return k.getSlice()
}

func (k *K) getSlice() []string {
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
	msg := k.getSlice()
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

// compactChunk should be goroutine-safe, may omit,keep,or summarize messages
//
// returns 1 to 5 messages
func compactChunk(ctx context.Context, chunkIndex, totalConvoBigLen int, intro string, chunk mllm.ChatMessages, handlers ...mllm.StreamHandler) (mllm.ChatMessages, error) {
	slog := slog.With("chunk_index", chunkIndex, "omodule", "compression")
	if len(chunk) == 0 {
		slog.Warn("compactChunk given empty chunk", "i", chunkIndex, "l", totalConvoBigLen, "intro", intro)
		return nil, nil
	}
	if isCompressed(chunk) {
		return chunk, nil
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

	// clean up configg for compression
	cfg.DB = nil
	cfg.AfterCompress = nil
	cfg.PreTextHookEditP1 = nil
	cfg.PreTextHookEditP2 = nil
	keeper := &K{keepers: map[string]bool{}, convo: slices.Clone(chunk)}
	tools := mllm.Tools{KeepMessageTool(keeper)}
	cfg.Toolbox = tools
	threadID := chunk.Top().Thread
	cfg.E.ThreadID = threadID
	cfg.E.Handlers = append(cfg.E.Handlers, handlers...)

	for i := range chunk { // should work anyways
		if chunk[i].MessageID == uuid.Nil() {
			chunk[i].MessageID = uuid.New()
			slog.Warn("had to create a MessageID for", "role", chunk[i].Role, "at", i)
		}
	}
	slog.Info("compacting chunk", "size", len(chunk), "intro", intro)
	for i := range chunk {
		if chunk[i].Role == "system" || chunk[i].Role == "user" {
			keeper.keep(chunk[i].MessageID.String())
		}
	}
	//cfg.E.Tools = tools.ToMarshalers()
	//cfg.E.StreamWriter = mllm.W1{Writer: io.Discard}
	compressionConvo := mllm.ChatMessages{
		{Role: "system", Content: makeCompressionTemplate(compactionPrompt, templateData{e: cfg.E, Toolbox: tools})},
		{Role: "user", Content: intro + "\n" + FormatConvo(chunkIndex, totalConvoBigLen, chunk, keeper.Slice())},
	}
	cfg.Think = false
	if len(cfg.E.Handlers) == 0 {
		cfg.E.Handlers = append(cfg.E.Handlers, mllm.Print)
	}
	for range 4 { // GENERATE, bounded tool loop (self-heals on errors)
		var got mllm.ChatResponse
		err := cfg.Run(ctx, compressionConvo)
		if err != nil {
			slog.Error("could not run compaction", "err", err)
			return chunk, err // return full convo
		}
		compressionConvo = append(compressionConvo, *got.Message.ToChatMessage(CompressorName))
		// check if we have a summary (non-empty content, no tool calls)
		hasSummary := got.Message.Content != "" && len(got.Message.ToolCalls) == 0
		hasTools := len(got.Message.ToolCalls) != 0
		if hasSummary {
			break
		}
		if !hasTools {
			break
		}
		// tool calls were made (e.g. keep_message): process them and continue
		// the loop so the model produces a final summary without tool calls
		for _, tc := range got.Message.ToolCalls {
			var call mllm.Call[map[string]any]
			err = json.Unmarshal(tc, &call)
			if err != nil {
				slog.Warn("compaction: unmarshal tool call", "err", err)
				continue // self-heal: skip malformed tool call, keep summary
			}
			out, err := keeper.keepExec(ctx, call.Function.Arguments)
			if err != nil {
				slog.Warn("compaction: keep message", "err", err)
				continue // self-heal: keep going with what we have
			}
			if testing.Testing() {
				time.Sleep(time.Second)
			}
			toolout := mllm.ReplyTool(call, out.(string)) // keepExec gives string, meant only for compressor.
			compressionConvo = append(compressionConvo, *toolout.ToChatMessage(CompressorName))
			if fn := cfg.NonTextHook; fn != nil {
				if err := fn(toolout); err != nil {
					slog.Warn("compaction: nontext hook", "err", err)
				}
			}
		}
	}
	compressionConvo = slices.DeleteFunc(compressionConvo,
		func(v mllm.ChatMessage) bool {
			return v.From == CompressorName && v.Content == "" // remove empty compressor messages (and residual tool calls)
		})
	for i := range compressionConvo {
		compressionConvo[i].ToolCalls = nil // remove keep_message calls
	}
	if len(compressionConvo) == 0 {
		return chunk, nil
	}
	// find the final summary: last non-empty compressor message without tool calls
	var summary *mllm.ChatMessage
	for i := len(compressionConvo) - 1; i >= 0; i-- {
		m := compressionConvo[i]
		if m.From == CompressorName && m.Content != "" {
			summary = &compressionConvo[i]
			break
		}
	}
	if summary == nil {
		slog.Warn("compressor never produced a summary, keeping original chunk", "len", len(compressionConvo))
		return chunk, nil // self-heal: return uncompressed chunk
	}

	isAll := slices.ContainsFunc(keeper.getSlice(), func(s string) bool { return strings.EqualFold(s, "all") })
	if isAll {
		return chunk, nil
	}
	return append(keeper.KeepersOnly(chunk), *summary), nil
}

// FormatConvo is for the compression routine, formats a small slice of messages into a single string
//
// ALL messages MUST have a MessageID
var (
	FormatConvo       = formatConvo
	prefixForMessage1 = "Marked for deletion"
	prefixForMessage2 = "Keeping this message, should not be included in compression summary"
)
var debugTesting = os.Getenv("ORCHARD_DEBUG_COMPRESSION") == "1"

// formatConvo for the compression routine
func formatConvo(at, l int, chatMessages mllm.ChatMessages, keepers []string) string {
	buf := new(bytes.Buffer)
	w := io.Writer(buf)
	if debugTesting && testing.Testing() {
		w = io.MultiWriter(buf, os.Stderr)
	}

	for i, m := range chatMessages {
		_ = i
		if m.MessageID == uuid.Nil() {
			panic("convo must have messageId")
		}
		x := prefixForMessage1
		keeping := slices.Contains(keepers, m.MessageID.String())
		if keeping && m.Role == "system" { // should be
			continue
		}
		if keeping {
			x = prefixForMessage2
		}
		//fromTop := l - 1 - (at + i)
		if m.Role == "tool" {
			//		if ToolEphemeral != 0 && fromTop > ToolEphemeral {
			//			m.Content = "(omited for brevity)"
			//		} else if fromTop > 3 && CompactToolOutputLen > 0 && len(m.Content) > CompactToolOutputLen && !keeping {
			//			m.Content = socommon.Shorten(m.Content, CompactToolOutputLen)
			//		}
			_, _ = fmt.Fprintf(w, "\n---\nID=%s (%s)\n", m.MessageID, x)
			_, _ = fmt.Fprintf(w, "%s (%s): %s\n", m.Role, m.ToolName, m.Content)
			continue
		}
		_, _ = fmt.Fprintf(w, "\n---\nID=%s (%s)\n", m.MessageID, x)
		if len(m.ToolCalls) != 0 {
			toolCalls, _ := json.Marshal(m.ToolCalls)
			_, _ = fmt.Fprintf(w, "%s tool_call: %s %s\n", m.Role, m.Content, string(toolCalls))
			continue
		}
		_, _ = fmt.Fprintf(w, "%s: %s\n", m.Role, m.Content)
	}
	return buf.String()
}
