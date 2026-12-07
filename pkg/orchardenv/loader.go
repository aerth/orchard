package orchardenv

import (
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/aerth/mostly/godotenv"
)

func LoadEnv(envFile string) {
	basename := "env"
	if envFile == "none" { // -e flag
		return
	}
	// -e foo => ~/.config/orchard/env.foo
	if base := filepath.Base(envFile); base == envFile {
		// its a base name such as 'dev' or 'testing' , becomes 'env.dev' or 'env.testing'
		basename = "env." + base
		envFile = ""
	}

	// resolve in usual places TODO: stat these in outsideworld package
	if envFile == "" {
		if _, ok := os.LookupEnv("XDG_CONFIG_HOME"); ok {
			envFile = os.ExpandEnv("${XDG_CONFIG_HOME}/orchard/" + basename)
		} else if _, ok := os.LookupEnv("HOME"); ok {
			envFile = os.ExpandEnv("${HOME}/.config/orchard/" + basename)
		} else if _, err := os.Stat("/etc/orchard/" + basename); err == nil {
			envFile = os.ExpandEnv("/etc/orchard/" + basename)
		}
	}
	// -e ./foo or -e /foo
	if envFile != "" && envFile != "none" {
		if err := godotenv.Load(envFile); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Fatalf("dot env: %+v", err)
			}
		} else {
			slog.Debug("loaded env file")
		}
	}
}
