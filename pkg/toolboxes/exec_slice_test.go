package toolboxes_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard/pkg/toolboxes"
)

// TestExecSliceParam runs paths.bash through the real toolbox scan+exec path
// with a {"paths": ["bar","baz"]} tool call.
func TestExecSliceParam(t *testing.T) {
	t.Chdir("../../") // repo root so testdata paths resolve
	mgr, err := toolboxes.New("testdata/testtools")
	if err != nil {
		t.Skipf("testdata/testtools dir not available: %v", err)
	}
	tool := mgr.ByName("paths")
	if tool.GetName() != "paths" {
		t.Fatal("no paths tool")
	}
	t.Log("spec:", string(tool.Spec))
	caller := mllm.Message{
		Role: "assistant",
		ToolCalls: []json.RawMessage{
			json.RawMessage(`{"id":"test1","function":{"name":"paths","arguments":"{\"paths\":[\"bar\",\"baz\"]}"}}`),
		},
	}
	ctx := context.Background()
	ctx = mllm.WithCaller(ctx, caller)
	ctx = mllm.WithCallIndex(ctx, 0)
	ctx = mllm.WithClient(ctx, mllm.E{})
	execFn, ok := tool.Exec.(func(context.Context, json.RawMessage) (any, error))
	if !ok {
		t.Fatalf("unexpected Exec type %T", tool.Exec)
	}
	out, err := execFn(ctx, json.RawMessage(`{"paths":["bar","baz"]}`))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tool output:\n%v", out)
}
