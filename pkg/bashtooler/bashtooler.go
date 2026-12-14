// Package bashtooler for toolbox tools, converts a script into an Orchard Tool.
//
// The script must be either .bash or .py suffix and
// after shebang, first lines must contain Description and optionally, Params.
package bashtooler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aerth/mostly/stackerr"
)

var NewCleanEnviron = func() []string { return nil }

func Init(newcleanenv func() []string) {
	NewCleanEnviron = newcleanenv
}

func RunExecutable(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, error) {
	return RunBashScript(ctx, bytes.NewReader([]byte(filename+` "${@}"`)),
		RunParams{
			WorkingDir: wd,
			Args:       append([]string{"/dev/stdin"}, args...),
			AddEnviron: environ,
		})
}

func RunBash(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, error) {
	b, err := readFile(filename)
	if err != nil {
		return "", "", err
	}
	stdin := bytes.NewReader(b)
	return RunBashScript(ctx, stdin,
		RunParams{
			WorkingDir: wd,
			Args:       append([]string{"/dev/stdin"}, args...),
			AddEnviron: environ,
		})
}

func RunLua(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, error) {
	b, err := readFile(filename)
	if err != nil {
		return "", "", err
	}
	stdin := bytes.NewReader(b)
	return RunLuaStdin(ctx, stdin,
		RunParams{
			WorkingDir: wd,
			Args:       args,
			AddEnviron: environ,
		})
}

func RunPy(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, error) {
	b, err := readFile(filename)
	if err != nil {
		return "", "", err
	}
	stdin := bytes.NewReader(b)
	return RunPyStdin(ctx, stdin,
		RunParams{
			WorkingDir: wd,
			Args:       args,
			AddEnviron: environ,
		})
}

type RunParams struct {
	NoCombinedStderr bool
	Args             []string
	WorkingDir       string
	AddEnviron       []string
	RawOnly          bool // do not add "no content" to empty tool output
}

var EchoBash = os.Getenv("PRINT_BASH") != ""

func Debug() {
	EchoBash = true
}

var tty *os.File

// RunBashScript runs a script (stdin reader) using and returns stdout as a string
// caller must prefix args with /dev/stdin if script is stdin
//
// Non-zero exit will NOT return error, and instead added to output.
func RunBashScript(ctx context.Context, stdinReal io.Reader, params RunParams) (out string, ct string, err error) {
	var stdin io.Reader
	if stdinReal != nil {
		stdinBuf := new(bytes.Buffer)
		if _, err := io.Copy(stdinBuf, stdinReal); err != nil {
			return "", "", stackerr.Errorf("reading stdin failed: %w", err)
		}
		if len(params.Args) > 0 && params.Args[0] == "/dev/stdin" {
			if err := ValidateCommand(stdinBuf.String()); err != nil {
				return "", "", stackerr.Errorf("command validation failed: %w", err)
			}
		}
		stdin = stdinBuf
	}
	if DisableScripts {
		return "The toolcall was parsed and would have ran, but is currently disabled.", "", nil
	}
	args := params.Args
	cmd := exec.CommandContext(ctx, bashExec, args...)
	var combinedbuf bytes.Buffer // both stderr+stdout
	var output bytes.Buffer      // clean output (stdout only)
	var combined io.Writer
	if EchoBash { // live bash output (risky now with image tools)
		if tty == nil {
			f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
			if err != nil {
				return "", "", stackerr.Errorf("opening /dev/tty failed: %w", err)
			}
			tty = f
		}
		combined = io.MultiWriter(tty, &combinedbuf)
	} else {
		combined = &combinedbuf
	}
	cmd.Dir = params.WorkingDir
	cmd.Stderr = combined
	cmd.Stdout = io.MultiWriter(combined, &output)
	cmd.Stdin = stdin // the actual script, or possibly a stdin buffer
	cmd.Env = append(NewCleanEnviron(), params.AddEnviron...)
	if err := cmd.Run(); err != nil { // non-zero normal
		// not normal
		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			if combinedbuf.Len() == 0 {
				combinedbuf.WriteString("(no output)")
			}
			err = errors.Join(err, fmt.Errorf("output: %s", combinedbuf.String()))
			return strings.TrimSpace(combinedbuf.String()), "", err
		}
	}

	exitcode := cmd.ProcessState.ExitCode()
	if !params.RawOnly {
		if strings.TrimSpace(combinedbuf.String()) == "" {
			combinedbuf.WriteString("(no output)")
		}
	}
	var x string
	if exitcode != 0 {
		x = fmt.Sprintf("\nexit code: %d", exitcode)
		return strings.TrimSpace(combinedbuf.String() + x), "", nil
	}
	ct = http.DetectContentType(output.Bytes())
	if params.RawOnly || strings.HasPrefix(ct, "image/") {
		x = "" // no extra for image
	}
	if ct == "application/octet-stream" {
		ct = ""
	}
	if strings.HasPrefix(ct, "image/") {
		x = ""
	}
	if x != "" {
		x = fmt.Sprintf("\n%s", x)
	}
	if params.NoCombinedStderr {
		return strings.TrimSpace(output.String() + x), ct, nil
	}
	return strings.TrimSpace(combinedbuf.String() + x), ct, nil
}

// DangerPattern holds a regex and its human-readable rejection reason.
type DangerPattern struct {
	regex  *regexp.Regexp
	reason string
}

const bashExec = "/bin/bash"

var (
	pipeExecRe      = regexp.MustCompile(`\b(?:curl|wget)\b.*\|\s*(?:bash|sh|zsh|dash)\b`)
	operatorSplitRe = regexp.MustCompile(`\s*(?:&&|\|\||;)\s*`)

	dangerPatterns = []DangerPattern{
		{
			regex:  regexp.MustCompile(`\brm\s+.*-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\s+[/~*]|\brm\s+.*-[a-zA-Z]*f[a-zA-Z]*r[a-zA-Z]*\s+[/~*]`),
			reason: "Recursive forced deletion of root, home, or wildcard paths",
		},
		{regex: regexp.MustCompile(`\bmkfs\b`), reason: "Filesystem formatting"},
		{regex: regexp.MustCompile(`\bdd\s+.*\bif=`), reason: "Raw disk image write"},
		{regex: regexp.MustCompile(`>\s*/dev/sd[a-z]`), reason: "Device overwrite"},
		{regex: regexp.MustCompile(`\bsudo\b`), reason: "Privilege escalation via sudo"},
		{regex: regexp.MustCompile(`\bsu\s+-`), reason: "User switching via su"},
		{regex: regexp.MustCompile(`\bchmod\s+.*-[a-zA-Z]*R.*\b777\b.*\s+/`), reason: "Recursive world-writable permission on root"},
		{regex: regexp.MustCompile(`\bchown\s+.*-[a-zA-Z]*R`), reason: "Recursive ownership change"},
		{regex: regexp.MustCompile(`\beval\b`), reason: "Arbitrary code evaluation"},
		{regex: regexp.MustCompile(`\bexec\b`), reason: "Process replacement via exec"},
		{regex: regexp.MustCompile(`:\(\)\s*\{\s*.*:\|:.*\s*\}`), reason: "Fork bomb"}, // Simplified slightly for standard Go RE2 matching
		{regex: regexp.MustCompile(`\bgit\s+push\s+.*--force\b`), reason: "Force push"},
		{regex: regexp.MustCompile(`\bgit\s+reset\s+--hard\b`), reason: "Hard reset"},
		{regex: regexp.MustCompile(`\bgit\s+clean\s+.*-[a-zA-Z]*f`), reason: "Force clean"},
		{regex: regexp.MustCompile(`\bshutdown\b`), reason: "System shutdown"},
		{regex: regexp.MustCompile(`\breboot\b`), reason: "System reboot"},
		{regex: regexp.MustCompile(`\bhalt\b`), reason: "System halt"},
		{regex: regexp.MustCompile(`\bkill\s+.*-9\s+1\b`), reason: "Killing init process"},
	}
)

// ValidateCommand checks strings against dangerous patterns.
func ValidateCommand(command string) error {
	if pipeExecRe.MatchString(command) {
		return stackerr.Errorf("Script denied, reason: do not pipe curl to bash. Always prefer to inspect scripts.")
	}
	segments := operatorSplitRe.Split(command, -1)
	for _, segment := range segments {
		trimmed := strings.TrimSpace(segment)
		if trimmed == "" {
			continue
		}
		for _, pattern := range dangerPatterns {
			if pattern.regex.MatchString(trimmed) {
				return stackerr.Errorf("Script denied, reason: %s", pattern.reason)
			}
		}
	}
	return nil
}

var (
	EchoPython     = false
	DisableScripts = os.Getenv("NO_SCRIPTS") != ""
)
var otoolsdir string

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
		return "The toolcall was parsed and would have ran, but is currently disabled.", "", nil
	}
	cmd := exec.CommandContext(ctx, abs, args...)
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
	ct := http.DetectContentType(out.Bytes())
	if params.NoCombinedStderr || strings.HasPrefix(ct, "image/") {
		return strings.TrimSpace(out.String()), ct, nil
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
		return "The toolcall was parsed and would have ran, but is currently disabled.", ct, nil
	}
	cmd := exec.CommandContext(ctx, luaExe, args...)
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
	ct = http.DetectContentType(out.Bytes())
	if strings.HasPrefix(ct, "image/") {
		return out.String(), ct, nil // no stderr
	}
	return strings.TrimSpace(buf.String()), ct, nil
}

var EchoLua = false
