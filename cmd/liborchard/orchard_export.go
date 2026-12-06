////go:build

package main

// #include <stdlib.h>
// typedef const char constchar;
import "C"

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"github.com/aerth/mostly/cancellable"
	"github.com/aerth/mostly/fds"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/builtintools"
	"github.com/aerth/orchard/pkg/toolboxes"
)

func main() { // this main is for testing only
	flag.Parse()
	if flag.NArg() != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s %q %q\n\n", os.Args[0], "You are a ...", "Hi!")
		os.Exit(1)
	}
	s := C.CString(flag.Arg(0))
	u := C.CString(flag.Arg(1))
	n := orchard_easy(0, s, u, func(c, t *C.char, doneok C.int) C.int {
		fmt.Printf("%s%s", C.GoString(c), C.GoString(t))
		return 0
	})
	if n != 0 {
		println("error:", C.GoString(orcharderr()))
	}
}

var latestError error

// orcharderr shows latest error, caller must free()
//
//export orcharderr
func orcharderr() *C.char {
	if latestError == nil {
		return nil
	}
	return C.CString(latestError.Error())
}

// orchardtrace shows more info about the error, caller must free()
//
//export orchardtrace
func orchardtrace() *C.char {
	if latestError == nil {
		return nil
	}
	return C.CString(fmt.Sprintf("%+v", latestError))
}

var threadID = "" // TODO: config

// wr setup stream-to-fd with [orchard_setup_stream]
//
// default is to discard all and use cb callback
var defaultwr = mllm.W1{
	Writer:      io.Discard,
	ThinkWriter: io.Discard,
	ToolWriter:  io.Discard,
	UsageWriter: io.Discard,
}

var oids = [1024]struct {
	wr   mllm.W1
	ocfg *orchard.Config
	ctx  cancellable.Cancellable
}{}
var oidmu sync.Mutex

var (
	errC = errors.New("cancelled from orchard_cancel")
	cfg  = struct {
		allowedTools []string // default none here
		tools        mllm.Tools
		think        any
	}{}
)

//export orchard_cancel
func orchard_cancel(oid C.int) {
	ctx := oids[oid].ctx
	if ctx != nil {
		ctx.Cancel(errC)
	}
}

// once
func loadDynamicTools(dir string) mllm.Tools {
	box, err := toolboxes.NewToolboxFS(dir)
	if err != nil {
		slog.Error("toolbox load", "err", err)
		os.Exit(1)
	}
	return box.AllTools()
}

//export orchard_setup_easy
func orchard_setup_easy(oid C.int, allowedToolsC *C.constchar) C.int {
	oidmu.Lock()
	defer oidmu.Unlock()
	if allowedToolsC != nil {
		allowedTools := slices.Compact(strings.Fields(strings.ReplaceAll(C.GoString(allowedToolsC), ",", " ")))
		allowedTools = slices.DeleteFunc(allowedTools, func(v string) bool { return v == "" })
		if len(allowedTools) == 1 && allowedTools[0] == "run_bash" {
			// ok
		} else if len(allowedTools) != 0 {
			if d := os.Getenv("ORCHARD_TOOLS"); d != "" { // TODO: other way for caller
				tools := loadDynamicTools(d)
				if len(tools) == 0 {
					println("no tools")
				} else {
					println("loaded tools:", len(tools))
					tools = slices.DeleteFunc(tools, func(v mllm.Tool) bool {
						return !slices.Contains(allowedTools, v.GetName())
					})
					fmt.Fprintf(os.Stderr, "filtered to %d tools: %q\n", len(tools), tools.Names())
				}
				if oids[oid].ocfg == nil {
					o := orchard.New()
					oids[oid].ocfg = &o
				}
				oids[oid].ocfg.Toolbox = tools
			}
			//} else {
			//	fmt.Println("weird", allowedTools)
		}
	}
	return 0
}

//export orchard_setup_thinking
func orchard_setup_thinking(oid C.int, thinkvalue *C.constchar, fmtthinkpre, fmtthinkpost *C.constchar) C.int {
	oidmu.Lock()
	defer oidmu.Unlock()
	think := any(C.GoString(thinkvalue))
	switch think {
	case "true":
		think = true
	case "false":
		think = false
	}
	cfg.think = think
	if fmtthinkpre != nil {
		oids[oid].wr.ThinkPre = C.GoString(fmtthinkpre)
	}
	if fmtthinkpost != nil {
		oids[oid].wr.ThinkPost = C.GoString(fmtthinkpost)
	}
	return 0
}

//export orchard_setup_stream
func orchard_setup_stream(oid C.int, o, tw, tc, uo C.int) C.int {
	oidmu.Lock()
	defer oidmu.Unlock()
	wr := &oids[oid].wr
	if wr == nil {
		wr = &mllm.W1{}
		oids[oid].wr = orchard.NewDefaultWriter()
	}
	if o > 0 {
		wr.Writer, _ = fds.Get(int(o))
	}
	if tw > 0 {
		wr.ThinkWriter, _ = fds.Get(int(tw))
	}
	if tc > 0 {
		wr.ToolWriter, _ = fds.Get(int(tc))
	}
	if uo > 0 {
		wr.UsageWriter, _ = fds.Get(int(uo))
	}
	return 0
}

var errReplaced = errors.New("replaced by other run")

// orchard_easy returns the latest message content. must free() if not null.
//
// if null, an error exists for orcharderr()
//
//export orchard_easy
func orchard_easy(oid C.int, systemMessage, userMessage *C.constchar, cb func(c, t *C.char, doneok C.int) C.int) C.int {
	defer func() {
		if r := recover(); r != nil {
			println(fmt.Sprint(r))
		}
	}()

	oidmu.Lock()
	oidmu.Unlock()
	x := oids[oid]
	if x.ctx != nil {
		x.ctx.Cancel(errReplaced)
	}
	x.ctx = cancellable.New(context.Background())
	oids[oid] = x
	if !slices.Contains(cfg.allowedTools, builtintools.BashToolName) {
		orchard.AllTools = nil
	}
	ocfg := oids[oid].ocfg
	if ocfg == nil {
		o := orchard.New()
		ocfg = &o
	}
	if systemMessage != nil {
		ocfg.PromptType = -1 // use only systemMessage
	}
	ocfg.PreToolHook = func(ctx context.Context, name string, args map[string]any) error {
		if slices.Contains(cfg.allowedTools, name) {
			return nil
		}
		return stackerr.Errorf("tool not found")
	}
	ocfg.E.ThreadID = mllm.ThreadHasher(threadID)
	ocfg.Toolbox = append(orchard.AllTools, cfg.tools...)
	wr := x.wr
	if cb == nil && wr.Writer != nil {
		ocfg.E.Handlers = []mllm.StreamHandler{wr.New()}
	} else {
		ocfg.E.Handlers = []mllm.StreamHandler{
			wr.New(), co{cb: cb}.fn,
		}
	}

	user, system := conststr(systemMessage), conststr(userMessage)
	var convo mllm.ChatMessages
	if system != "" {
		convo = mllm.ChatMessages{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		}
	} else {
		convo = mllm.ChatMessages{
			{Role: "user", Content: user},
		}
	}

	err := ocfg.Run(x.ctx, convo)
	if err != nil {
		latestError = err
		return -1
	}
	return 0
}

func conststr(cs *C.constchar) string {
	if cs == nil {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(cs)))
}

type co struct {
	cb func(c, t *C.char, doneok C.int) C.int
}

func (co co) fn(cr mllm.ChatResponse) error {
	if co.cb == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			println(fmt.Sprint(r))
		}
	}()
	// NOTE: this is called *very* rapidly!
	n := 0
	if cr.Done {
		n = 1
	}
	c1, c2, c3 := C.CString(cr.Message.Content),
		C.CString(cr.Message.Reasoning),
		C.int(n)
	defer func() { // defer in case cb panic
		C.free(unsafe.Pointer(c1))
		C.free(unsafe.Pointer(c2))
	}()
	if n := co.cb(c1, c2, c3); n != 0 {
		return stackerr.Errorf("error")
	}
	return nil
}
