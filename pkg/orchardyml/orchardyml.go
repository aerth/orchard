// Package orchardyml to parse orchard.yml in the project directory
package orchardyml

import (
	"bytes"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"

	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/socommon"
	"github.com/goccy/go-yaml"
)

type Y struct {
	ToolHooks map[string]string   `yaml:"toolhooks"` // may contain $TOOL_NAME $TOOL_ARGS
	Env       map[string]string   `yaml:"env"`
	Args      map[string][]string `yaml:"args"` // basefile arg 0 command=>args maybe orchard-tui specific
}

func (y Y) ToYAML() string {
	b, err := yaml.Marshal(y)
	if err != nil {
		panic(err.Error())
	}
	return string(b)
}

var orchardymlfile = "orchard.yml"

func Flag(s string) error {
	// noop: unused, we parse before flag.Parse
	orchardymlfile = s
	return nil
}

func LocateParse() (Y, error) {
	name := orchardymlfile
	chdir, _ := socommon.PeekFlag("-C")
	if n, ok := socommon.PeekFlag("-c"); ok {
		name = n
	}
	if !filepath.IsAbs(name) && chdir != "" {
		var err error
		name, err = resolvePath(chdir, name)
		if err != nil {
			return Y{}, err
		}
	}
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return Y{}, err
	}
	if err != nil {
		//	slog.Error("could not read config file", "err", err)
		return Y{}, stackerr.Errorf("read: %w", err)
	}
	y, err := Parse(b)
	if err != nil {
		//	slog.Error("could not parse after locating", "err", err)
		return y, stackerr.Errorf("parse: %w", err)
	}
	return y, nil
}

func resolvePath(arg, name string) (string, error) {
	if st, err := os.Stat(arg); err == nil && !st.IsDir() {
		return arg, nil
	}
	if arg != "" {
		return filepath.Join(arg, name), nil
	}
	return name, nil
}

func Parse(b []byte) (Y, error) {
	y := Y{
		ToolHooks: map[string]string{},
		Env:       map[string]string{},
		Args:      map[string][]string{},
	}
	dec := yaml.NewDecoder(bytes.NewReader(b), yaml.DisallowUnknownField(), yaml.Strict(), yaml.AllowFieldPrefixes("x_"))
	err := dec.Decode(&y)
	if err != nil {
		slog.Error("found error", "err", err)
	}

	_, hasAll := y.ToolHooks["all"]
	_, hasStar := y.ToolHooks["*"]
	if hasAll && hasStar {
		return y, ErrHasAll
	}
	if hasAll {
		y.ToolHooks["*"] = y.ToolHooks["all"]
		delete(y.ToolHooks, "all")
	}
	return y, err
}

var ErrHasAll = errors.New("err has all")

// Load ./orchard.yml for project-specific env/args/hooks
//
// Load should be called *before* the first Flag() function,  way before flag.Parse
//
// Modifies os.Args, env, and tool-hooks.
func Load(outHooks map[string]string) error {
	if os.Getenv("NO_CONFIG") != "" {
		return nil
	}
	if cfgfile := os.Getenv("ORCHARD_CONFIG"); cfgfile == "none" {
		return nil
	} else if cfgfile != "" {
		orchardymlfile = cfgfile
	}
	yopt, err := LocateParse()

	if errors.Is(err, os.ErrNotExist) && orchardymlfile == "orchard.yml" {
		return nil
	}
	if err != nil {
		return err
	}
	//	println("found", len(yopt.ToolHooks), "hooks")
	//	for k, v := range yopt.ToolHooks {
	//		println(k+":", v)
	//	}
	if outHooks != nil {
		maps.Copy(outHooks, yopt.ToolHooks)
	}

	got, k := yopt.Args["all"]
	if k {
		os.Args = append(os.Args, got...)
	}
	//os.Args = append(os.Args, yopt.Args...)
	exe, err := os.Executable()
	if err == nil {
		got, k := yopt.Args[filepath.Base(exe)]
		if k {
			os.Args = append(os.Args, got...)
		}
	}
	for k, v := range yopt.Env {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	//fmt.Printf("args: %q", os.Args)
	//time.Sleep(time.Second * 10)
	return nil
}
