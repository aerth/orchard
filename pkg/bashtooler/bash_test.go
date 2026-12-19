package bashtooler_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/aerth/orchard/pkg/bashtooler"
)

func TestBashRunner(t *testing.T) {
	t.Chdir("../../")
	t.Run("should-simple-echo", func(t *testing.T) {
		ctx := t.Context()
		cmdline := "echo hello world"
		want, _, ct, err := bashtooler.RunBashScript(ctx, strings.NewReader(cmdline), bashtooler.RunParams{})
		if err != nil {
			t.Fatal(err)
		}
		if want != "hello world\n" { // echo has newline and we do not trim
			t.Errorf("got %q, want %q", want, "hello world")
		}
		if ct != "text/plain; charset=utf-8" {
			t.Errorf("got %q, want %q", ct, "text/plain; charset=utf-8")
		}
	})
	t.Run("image-content-type", func(t *testing.T) {
		path := "tmp/test_image.png"
		if _, err := os.Stat(path); err != nil {
			t.SkipNow()
			return
		}
		ctx := t.Context()
		// cat [image.png] should return image/png
		cmdline := fmt.Sprintf("cat %s", path)
		_, _, ct, err := bashtooler.RunBashScript(ctx, strings.NewReader(cmdline), bashtooler.RunParams{
			// NoCombinedStderr: true,
			// RawOnly:          true,
			WorkingDir: ".",
			Args:       nil,
		})
		if err != nil {
			t.Fatal(err)
		}
		if ct != "image/png" {
			t.Fatalf("")
		}
	})
}
