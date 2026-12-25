package compression_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard"
	"github.com/aerth/orchard/pkg/compression"
	"github.com/aerth/orchard/pkg/orchardenv"
)

//nogo:embed test.convo.big.json
//var testconvo string

func TestCompression(t *testing.T) {
	t.Chdir("../../")
	if os.Getenv("ORCHARD_TEST_COMPRESSION") == "" {
		t.Skip("skipping compressiong test: env missing: ORCHARD_TEST_COMPRESSION")
		return
	}
	if err := orchardenv.LoadEnv(""); err != nil {
		t.Fatal(err)
	}
	cfg := orchard.Config{
		E: mllm.Default(),
		//	mllm.Tools: nil,
	}
	cfg.E.Tools = nil
	cfg.Toolbox = []mllm.Tool{}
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
	for i := range convo {
		if convo[i].MessageID == uuid.Nil() {
			convo[i].MessageID = uuid.New()
		}
	}
	mllm.Defaults.KeepAlive = 0
	t.Run(fmt.Sprintf("should-immediately-compact-%d", len(convo)), func(t *testing.T) {
		ctx := t.Context()
		compression.CompactConvoAtLength = 10
		orchard.ToolEphemeral = 0
		cfg.PreTextHookEditP1 = compression.V1
		ctx = mllm.WithClient(ctx, cfg.E)
		l := len(convo)
		ntoken1 := 0
		if u := convo.TopRole("assistant").Usage; u != nil && u.TotalTokens != nil {
			ntoken1 = *u.TotalTokens
		} else {
			ntoken1 = countTokens(convo) // not accurate
		}
		ctx, cancel := context.WithTimeout(ctx, time.Second*60)
		got, err := compression.V1(ctx, convo)
		cancel()
		if err != nil {
			t.Fatalf("%+v", err)
		}
		ntoken2 := 0
		if u := got.TopRole("assistant").Usage; u != nil && u.TotalTokens != nil {
			ntoken2 = *u.TotalTokens // not accurate
		} else {
			ntoken2 = countTokens(got)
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

func countTokens(convo mllm.ChatMessages) int {
	var nchar int
	for _, v := range convo {
		nchar += len(v.Content)
		nchar += len(v.Reasoning)
		for _, call := range v.ToolCalls {
			nchar += len(call)
		}
	}
	ntokens := nchar / 4
	return ntokens
}
