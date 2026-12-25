package bashtooler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/socommon"
)

// RunBashScript runs a script (stdin reader) using and returns stdout as a string
// caller must prefix args with /dev/stdin if script is stdin
//
// Non-zero exit will NOT return error, and instead added to output.
//
// altout is stderr if stdout is an image
func RunBashScript(ctx context.Context, stdinReal io.Reader, params RunParams) (out string, altout, ct string, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashExec, params.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // new process group
	cc := cmd.Cancel
	cmd.Cancel = func() error {
		slog.Warn("attempting to cancel")
		if cc != nil {
			if err := cc(); err != nil {
				slog.Error("bashrunner", "err", err)
			}
		}
		return cmd.Process.Kill()
	}
	cmd.Dir = params.WorkingDir
	if stdinReal != nil {
		stdinBuf := new(bytes.Buffer)
		if _, err := io.Copy(stdinBuf, stdinReal); err != nil {
			return "", "", "", stackerr.Errorf("reading stdin failed: %w", err)
		}
		if len(params.Args) > 0 && params.Args[0] == "/dev/stdin" {
			if err := ValidateCommand(stdinBuf.String()); err != nil {
				return "", "", "", stackerr.Errorf("command validation failed: %w", err)
			}
		}
		cmd.Stdin = stdinBuf
	}
	if DisableScripts {
		return "The bash toolcall was parsed and would have ran, but is currently disabled.", "", "", nil
	}
	var combinedbuf bytes.Buffer // both stderr+stdout
	var stdout bytes.Buffer      // clean output (stdout only)
	var stderr bytes.Buffer      // clean stderr (for if stdout is image)
	cmd.Stderr = io.MultiWriter(&combinedbuf, &stderr)
	cmd.Stdout = io.MultiWriter(&combinedbuf, &stdout)
	cmd.Env = append(NewCleanEnviron(), params.AddEnviron...)
	go func() {
		<-ctx.Done()
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
		if err != nil && strings.Contains(err.Error(), "no such") {
			return
		}
		if err != nil && strings.Contains(err.Error(), "already finished") {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			return
		}
		time.Sleep(200 * time.Millisecond)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		time.Sleep(100 * time.Millisecond)
		if err := cmd.Process.Kill(); err != nil {
			slog.Error("bashrunner", "err", err)
		}
	}()

	// run it
	t1 := time.Now()
	err = cmd.Run()
	slog.Debug("bashrunner cmd finished", "d", time.Since(t1).Truncate(time.Millisecond).String(), "err", err)
	// non-zero is normal ('diff', for example)
	if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return strings.TrimSpace(combinedbuf.String()), "", "", context.Cause(ctx)
		}
		slog.Error("bashrunner", "err", err)
		// not normal exec-related error, TODO: when does this hit
		if combinedbuf.Len() == 0 {
			combinedbuf.WriteString("(no output)")
		}
		err = errors.Join(err, fmt.Errorf("output: %s", combinedbuf.String()))
		return strings.TrimSpace(combinedbuf.String()), "", "", err
	}

	// have exit code
	exitcode := cmd.ProcessState.ExitCode()
	outputBytes := stdout.Bytes()
	if !params.RawOnly {
		if strings.TrimSpace(string(outputBytes)) == "" {
			stdout.WriteString("(no output)")
		}
	}

	emptyOutput := len(bytes.TrimSpace(outputBytes)) == 0
	if !emptyOutput {
		// have ct
		ct = socommon.DetectContentType(outputBytes)
		if ct == "application/octet-stream" {
			ct = ""
		}
	}
	if ct != "" {
		slog.Debug("bash got ct", "ct", ct, "l", stdout.Len())
	}
	isImage := strings.HasPrefix(ct, "image/")
	if !params.NoCombinedStderr && !isImage {
		outputBytes = combinedbuf.Bytes()
	} else if emptyOutput {
		slog.Warn("separate outputs but stdout was empty")
		outputBytes = combinedbuf.Bytes()

	}
	var x string
	if exitcode != 0 {
		fmt.Fprintf(&stderr, "\nexit code: %d", exitcode)
	}
	if params.RawOnly || isImage {
		x = "" // no extra for image
	}
	if x != "" {
		x = fmt.Sprintf("\n%s", x)
	}
	return string(outputBytes) + x, stderr.String(), ct, nil
}

// RunPyStdin runs a script (stdin reader) using a specific venv python path and returns stdout as a string
func RunPyStdin(ctx context.Context, stdin io.Reader, params RunParams) (string, string, error) {
	args := params.Args
	args = append([]string{"-"}, args...)
	// otools/.venv/bin/python
	const python3Executable = ".venv/bin/python3"
	if otoolsdir == "" {
		otoolsdir = os.Getenv("ORCHARD_TOOLS")
	}
	abs, err := os.Readlink(filepath.Join(otoolsdir, python3Executable))
	if err != nil {
		slog.Warn("uhoh ", "err", err)
		return "", "", fmt.Errorf("finding python failed: %w", err)
	}
	if DisableScripts {
		return "The python toolcall was parsed and would have ran, but is currently disabled.", "", nil
	}
	cmd := exec.CommandContext(ctx, abs, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // new process group
	var buf bytes.Buffer
	if params.WorkingDir == "" {
		params.WorkingDir = "."
	}
	var mw io.Writer = &buf
	if EchoPython {
		mw = io.MultiWriter(log.Writer(), &buf)
	}
	var out bytes.Buffer
	output := io.MultiWriter(&out, mw)
	cmd.Dir = params.WorkingDir
	cmd.Stderr = mw
	cmd.Stdout = output
	cmd.Stdin = stdin
	cmd.Env = append(NewCleanEnviron(), params.AddEnviron...)
	if err := cmd.Run(); err != nil {
		//		wd, _ := os.Getwd()
		if errors.Is(err, context.Canceled) {
			return strings.TrimSpace(buf.String()) + " (canceled)", "", err
		}
		slog.Error(fmt.Sprintf("got err running cmd from %s: %s", params.WorkingDir, buf.String()))
		err = errors.Join(err, fmt.Errorf("%s", buf.String()))
		return strings.TrimSpace(buf.String()), "", err
	}
	if EchoPython {
		println(buf.String())
	}
	ct := socommon.DetectContentType(out.Bytes())
	if params.NoCombinedStderr || strings.HasPrefix(ct, "image/") {
		return out.String(), ct, nil
	}
	return strings.TrimSpace(buf.String()), ct, nil
}

// RunLuaStdin runs a script (stdin reader) using a specific venv python path and returns stdout as a string
func RunLuaStdin(ctx context.Context, stdin io.Reader, params RunParams) (string, string, error) {
	ct := ""
	args := params.Args
	args = append([]string{"-"}, args...)
	// otools/.venv/bin/python
	const luaExe = "lua"
	if DisableScripts {
		return "The lua toolcall was parsed and would have ran, but is currently disabled.", ct, nil
	}
	cmd := exec.CommandContext(ctx, luaExe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // new process group
	var buf bytes.Buffer
	if params.WorkingDir == "" {
		params.WorkingDir = "."
	}
	var mw io.Writer = &buf
	if EchoLua {
		mw = io.MultiWriter(log.Writer(), &buf)
	}
	var out bytes.Buffer
	output := io.MultiWriter(mw, &out)
	cmd.Dir = params.WorkingDir
	cmd.Stderr = mw
	cmd.Stdout = output
	cmd.Stdin = stdin
	cmd.Env = append(NewCleanEnviron(), params.AddEnviron...)
	if err := cmd.Run(); err != nil {
		//		wd, _ := os.Getwd()
		if errors.Is(err, context.Canceled) {
			return strings.TrimSpace(buf.String()) + " (canceled)", ct, err
		}
		slog.Error(fmt.Sprintf("got err running cmd from %s: %s", params.WorkingDir, buf.String()))
		err = errors.Join(err, fmt.Errorf("%s", buf.String()))
		return strings.TrimSpace(buf.String()), ct, err
	}
	if EchoLua {
		println(buf.String())
	}
	ct = socommon.DetectContentType(out.Bytes())
	if strings.HasPrefix(ct, "image/") {
		return out.String(), ct, nil // no stderr
	}
	return strings.TrimSpace(buf.String()), ct, nil
}
