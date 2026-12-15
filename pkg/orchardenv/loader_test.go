package orchardenv

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEnv(t *testing.T) {
	_ = OrchardDir
	_ = getEnvFilePath
	if _, err := os.Stat(filepath.Join(OrchardDir(), "env.local")); err != nil {
		t.Skip("~/.config/orchard/env.local does not exist")
		return
	}
	tests := []struct {
		name string // description of this test case
		// Named input parameters for target function.
		envFile string
		want    string
		err     string
	}{
		{"default empty", "", filepath.Join(OrchardDir(), "env"), ""},
		{"custom word", "local", filepath.Join(OrchardDir(), "env.local"), ""},
		{"custom ext", "local.env", "", fmt.Sprintf("stat %s", OrchardDir("local.env"))},
		{"custom ext", ".env", "", fmt.Sprintf("stat %s", OrchardDir(".env"))},
		{"custom ext", ".env2", "", fmt.Sprintf("stat %s", OrchardDir(".env2"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getEnvFilePath(tt.envFile)
			wantErr := tt.err != ""
			if err != nil && !wantErr {
				t.Fatalf("got err: %+v", err)
			}
			if err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Fatalf("got err: %+v, want err: %+v", err, tt.err)
			}
			if err == nil && wantErr {
				t.Fatalf("want err: %+v", err)
			}
			if got != tt.want {
				t.Fatalf("got: %v, want: %v", got, tt.want)
			}
		})
	}
}
