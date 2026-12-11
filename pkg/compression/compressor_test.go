package compression_test

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/compression"
)

//nogo:embed test.convo.big.json
//var testconvo string

func TestCompression(t *testing.T) {
	t.Chdir("../../")
	if os.Getenv("ORCHARD_TEST_COMPRESSION") == "" {
		t.SkipNow()
		return
	}
	cfg := orchard.Config{
		E: mllm.Default(),
		//	mllm.Tools: nil,
	}
	if err := cfg.E.ValidateConfig(false); err != nil {
		t.Skip(err)
		return
	}
	var convo mllm.ChatMessages
	testconvo, err := os.ReadFile("testdata/mock/test.convo.big.json")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.Skip("skipping compression test: testdata/mock/test.convo.big.json not found")
			return
		}
		t.Fatal(err)
		return
	}
	err = json.Unmarshal([]byte(testconvo), &convo)
	if err != nil {
		t.Fatal(err)
	}
	mllm.Defaults.KeepAlive = 0
	t.Run(fmt.Sprintf("should-immediately-compact-%d", len(convo)), func(t *testing.T) {
		ctx := t.Context()
		compression.CompactConvoAtLength = 10
		compression.ToolEphemeral = 0
		cfg.PreTextHookEditP1 = compression.V1
		ctx = mllm.WithClient(ctx, cfg.E)
		l := len(convo)
		ntoken1 := 0
		if u := convo.TopRole("assistant").Usage; u != nil && u.TotalTokens != nil {
			ntoken1 = *u.TotalTokens
		}
		got, err := compression.V1(ctx, convo)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		ntoken2 := 0
		if u := got.TopRole("assistant").Usage; u != nil && u.TotalTokens != nil {
			ntoken2 = *u.TotalTokens // not accurate
		}
		slog.Info("compressed", "l", l, "newlen", len(got), "was", ntoken1, "tokens", ntoken2)

		if len(got) >= len(convo) {
			t.Fatal(fmt.Errorf("did not compress (%d >= %d", len(got), len(convo)))
		}
		//	println("got", len(got))
		//	for i, v := range got {
		//		fmt.Println(i, v.Role, v.Content)
		//	}
		b, err := json.MarshalIndent(got, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile("tmp/convo.tmp.json", b, 0o644)
	})
}
