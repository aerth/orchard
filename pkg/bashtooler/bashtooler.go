// Package bashtooler for running scripts (bash/python/lua/javascript)
//
// Used by toolboxes package to run dynamic toolbox tools.
package bashtooler

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/aerth/mostly/stackerr"
)

var NewCleanEnviron = func() []string { return nil }

func Init(newcleanenv func() []string) {
	NewCleanEnviron = newcleanenv
}

func RunExecutable(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, string, error) {
	return RunBashScript(ctx, bytes.NewReader([]byte(filename+` "${@}"`)),
		RunParams{
			WorkingDir: wd,
			Args:       append([]string{"/dev/stdin"}, args...),
			AddEnviron: environ,
		})
}

func RunBash(ctx context.Context, wd string, environ []string, readFile func(string) ([]byte, error), filename string, args ...string) (string, string, string, error) {
	b, err := readFile(filename)
	if err != nil {
		return "", "", "", err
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
	if strings.Contains(command, "-no-preserve-root") {
		return stackerr.Errorf("Script denied. No removing files.")
	}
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

var (
	otoolsdir string
	EchoLua   = false
)
