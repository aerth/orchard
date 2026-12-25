package orchardenv

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/aerth/mostly/godotenv"
	"github.com/aerth/mostly/stackerr"
)

var perm = "write"

func IsReadOnly() bool {
	// ORCHARD_PERM env is the default; if not set, default to "write"
	defaultPerm := "write"
	if v := os.Getenv("ORCHARD_PERM"); v != "" {
		switch v {
		case "read", "write":
			perm = v
			defaultPerm = v
		}
	}
	if v := perm; v == "" {
		perm = defaultPerm
	}
	return perm == "read"
}

func SetReadOnly() {
	perm = "read"
}

// OrchardDir returns the path to the orchard directory
func OrchardDir(paths ...string) string {
	if d := os.Getenv("ORCHARD_HOME"); d != "" {
		return filepath.Join(d, filepath.Join(paths...))
	}
	xd := os.Getenv("XDG_CONFIG_HOME")
	if xd == "" {
		xd = filepath.Join(os.Getenv("HOME"), ".config")
	}
	xd = filepath.Join(xd, "orchard")
	if len(paths) == 0 {
		return xd
	}
	return filepath.Join(xd, filepath.Join(paths...))
}

// LoadEnv loads the env file at boot
//
// If path is absolute, or path exists, is used.
// If no path separator and no file extension, use ~/.config/orchard/env.{word}
// If no path separator, and extension/dot,  use ~/.config/orchard/{word}
func LoadEnv(envFile string) error {
	slog.Debug("getEnvFilePath", "envFile", envFile)
	envFilePath, err := getEnvFilePath(envFile)
	if err != nil {
		return stackerr.Errorf("%w", err)
	}
	if strings.TrimSpace(envFilePath) == "" {
		return nil
	}
	if err := godotenv.Load(envFilePath); err != nil {
		if envFile != "" || !errors.Is(err, os.ErrNotExist) {
			return stackerr.Errorf("loading env (%q) : %+v", envFile, err)
		}
	}
	return nil
}

func getEnvFilePath(envFile string) (path string, err error) {
	basename := "env"
	if envFile == "none" { // '-e none' flag or ORCHARD_ENV=none shell
		return
	}
	word := envFile
	isCustom := envFile != ""
	if envFile == "" {
		envFile = filepath.Join(OrchardDir(), basename) // default
	}
	// exists or absolute path
	_, err = os.Stat(envFile)
	if err == nil {
		return envFile, nil
	}
	if !isCustom && errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if !strings.Contains(envFile, ".") {
		// is env.foo
		envFile = filepath.Join(OrchardDir(), basename+"."+word)
	} else {
		// is .env or foo.env
		envFile = filepath.Join(OrchardDir(), envFile)
	}
	if _, err := os.Stat(envFile); err != nil {
		return "", stackerr.Errorf("%w", err)
	}
	return envFile, nil
}
