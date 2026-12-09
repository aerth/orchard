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
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"unsafe"
	"uuid"

	"github.com/aerth/mostly/cancellable"
	"github.com/aerth/mostly/fds"
	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard"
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

// wr setup stream-to-fd with [orchard_setup_stream]
//
// default is to discard all and use cb callback
var defaultwr = mllm.W1{
	Writer:      io.Discard,
	ThinkWriter: io.Discard,
	ToolWriter:  io.Discard,
	UsageWriter: io.Discard,
}

var errC = errors.New("cancelled from orchard_cancel")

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

var oids = [1024]I{}

type I struct {
	wr   mllm.W1
	ocfg *orchard.Config
	ctx  cancellable.Cancellable
}

var oidmu sync.Mutex

// [oids]

func getOid(oid C.int) *I {
	return &oids[oid]
}

//export orchard_setup_easy
func orchard_setup_easy(oid C.int, allowedToolsC *C.constchar) (ret C.int) {
	oidmu.Lock()
	defer oidmu.Unlock()
	in := getOid(oid)
	if in.ctx != nil {
		in.ctx.Cancel(errReplaced)
	}
	defer func() {
		println("tools", len(in.ocfg.Toolbox))
	}()
	in.ctx = cancellable.New(context.Background())
	if in.ocfg == nil {
		o := orchard.New()
		o.Toolbox = nil
		o.E.ThreadID = uuid.New()
		in.ocfg = &o
		in.wr = defaultwr
	}
	println("tools", len(in.ocfg.Toolbox))

	if allowedToolsC != nil {
		allowedTools := slices.Compact(strings.Fields(strings.ReplaceAll(C.GoString(allowedToolsC), ",", " ")))
		allowedTools = slices.DeleteFunc(allowedTools, func(v string) bool { return v == "" })
		allowAll := len(allowedTools) == 1 && allowedTools[0] == "all"
		bashOnly := len(allowedTools) == 1 && allowedTools[0] == "run_bash"
		hasbash := slices.Contains(allowedTools, "all") || slices.Contains(allowedTools, "run_bash")
		nobash := !hasbash
		if len(allowedTools) == 0 {
			in.ocfg.Toolbox = nil
			return ret
		}
		d := os.Getenv("ORCHARD_TOOLS") // TODO: other way for caller to set tool dir

		// ADD BASH
		if bashOnly {
			in.ocfg.Toolbox = orchard.AllTools
			return ret
		}
		if !nobash {
			in.ocfg.Toolbox = orchard.AllTools
		}

		// ADD TOOLBOXES
		if d == "" {
			_, err := os.Stat("../otools")
			if err == nil {
				d = "../otools"
			}
		}
		if d == "" {
			println("no toolbox dir")
			return ret
		}
		tools := loadDynamicTools(d)
		println("loaded toolbox tools:", len(tools))
		if allowAll || len(tools) == 0 {
			in.ocfg.Toolbox = append(in.ocfg.Toolbox, tools...)
			return ret
		}
		tools = slices.DeleteFunc(tools, func(v mllm.Tool) bool {
			return !slices.Contains(allowedTools, v.GetName())
		})
		in.ocfg.Toolbox = append(in.ocfg.Toolbox, tools...)
		fmt.Fprintf(os.Stderr, "filtered to %d tools: %q\n", len(tools), tools.Names())
	} else {
		println("no allowed tools")
		in.ocfg.Toolbox = nil
	}
	return ret
}

//export orchard_setup_thinking
func orchard_setup_thinking(oid C.int, thinkvalue *C.constchar, fmtthinkpre, fmtthinkpost *C.constchar) C.int {
	oidmu.Lock()
	defer oidmu.Unlock()
	in := getOid(oid)
	think := any(C.GoString(thinkvalue))
	switch think {
	case "true":
		think = true
	case "false":
		think = false
	}
	in.ocfg.Think = think
	if fmtthinkpre != nil {
		in.wr.ThinkPre = C.GoString(fmtthinkpre)
	}
	if fmtthinkpost != nil {
		in.wr.ThinkPost = C.GoString(fmtthinkpost)
	}
	return 0
}

//export orchard_setup_stream
func orchard_setup_stream(oid C.int, o, tw, tc, uo C.int) (ret C.int) {
	oidmu.Lock()
	defer oidmu.Unlock()
	in := getOid(oid)
	wr := &in.wr
	if wr.Writer == nil {
		in.wr = orchard.NewDefaultWriter()
		wr = &in.wr
	}
	if o > 0 {
		wr.Writer, _ = fds.Get(int(o))
		if wr.Writer == nil {
			ret++
		}
	}
	if tw > 0 {
		wr.ThinkWriter, _ = fds.Get(int(tw))
		if wr.ThinkWriter == nil {
			ret++
		}
	}
	if tc > 0 {
		wr.ToolWriter, _ = fds.Get(int(tc))
		if wr.ToolWriter == nil {
			ret++
		}
	}
	if uo > 0 {
		wr.UsageWriter, _ = fds.Get(int(uo))
		if wr.UsageWriter == nil {
			ret++
		}
	}
	return ret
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
			slog.Warn(string(debug.Stack()))
			slog.Warn("recovered from panic:", "r", fmt.Sprint(r))
			latestError = stackerr.Errorf("%v", r)
		}
	}()
	always := os.Getenv("ORCHARD_PRINT") == "1"
	system, user := conststr(systemMessage), conststr(userMessage)
	ctx, convo, ocfg, wr := getConvo(oid, system, user)

	if cb == nil && wr.Writer == nil && !always {
		latestError = stackerr.Errorf("no output, no callback")
		return -1
	}
	if always && wr.Writer == nil {
		wr = orchard.NewDefaultWriter()
	}
	if wr.Writer != nil {
		ocfg.E.Handlers = append(ocfg.E.Handlers, wr.New())
	} else {
		ocfg.E.Handlers = []mllm.StreamHandler{
			wr.New(), co{cb: cb}.fn,
		}
	}
	if len(ocfg.Toolbox) < 1 {
		latestError = stackerr.Errorf("no tools found")
		return -2
	}
	println("orchard run start", ctx != nil, convo != nil, wr.Writer != nil, "tools:", fmt.Sprint(ocfg.Toolbox.Names()))
	err := ocfg.Run(ctx, convo)
	if err != nil {
		latestError = stackerr.Errorf("%w", err)
		return -1
	}
	return 0
}

func getConvo(oid C.int, system, user string) (ctx context.Context, convo mllm.ChatMessages, ocfgout orchard.Config, wr mllm.W1) {
	oidmu.Lock()
	defer oidmu.Unlock()
	x := getOid(oid)
	// writer if any
	wr = x.wr
	// ensure ctx
	ctx = x.ctx
	if ctx == nil {
		panic("unconfigured (1)")
	}

	// ensure cfg
	ocfg := x.ocfg
	if ocfg == nil {
		panic("unconfigured (2)")
	}
	if system != "" {
		ocfg.PromptType = -1 // use only systemMessage
	}

	if ocfg.E.ThreadID == uuid.Nil() {
		ocfg.E.ThreadID = uuid.New()
	}
	//	var convo mllm.ChatMessages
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
	return ctx, convo, *ocfg, wr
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
