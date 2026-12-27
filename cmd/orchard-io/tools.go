package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/toolboxes"
)

// verifyTools exits based on tools health. prints errors only.
//
// orchard.yml is already loaded by the caller, errors surface via orchard.Custom.PostToolHookCommands.
func verifyTools(client orchard.Config) error {
	var errs []error
	// toolhooks are optional (orchard.yml may not exist)
	// ORCHARD_TOOLS toolboxes
	if dir := os.Getenv("ORCHARD_TOOLS"); dir != "" {
		if _, err := loadToolbox(dir); err != nil {
			errs = append(errs, fmt.Errorf("ORCHARD_TOOLS %q: %w", dir, err))
		}
	}
	// tools must be loadable
	tools := append(append(mllm.Tools{}, client.Toolbox...), orchard.AllTools...)
	if len(tools) == 0 {
		errs = append(errs, errors.New("no tools available"))
	}
	for _, t := range tools {
		if t.GetName() == "" {
			errs = append(errs, fmt.Errorf("tool with empty name (spec: %q)", string(t.Spec)))
		}
		if t.Exec == nil {
			errs = append(errs, fmt.Errorf("tool %q has no exec func", t.GetName()))
		}
	}
	if len(errs) == 0 {
		return nil
	}
	for _, err := range errs {
		fmt.Fprintln(os.Stderr, err)
	}
	return errors.New("tools verification failed")
}

func loadToolbox(dir string) (n int, err error) {
	box, err := toolboxes.NewToolboxFS(dir)
	if err != nil {
		return 0, err
	}
	return len(box.AllTools()), nil
}
