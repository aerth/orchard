package socommon_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/aerth/orchard/pkg/socommon"
)

func Test_peekFlag(t *testing.T) {
	real := os.Args
	t.Cleanup(func() {
		os.Args = real
	})
	tcs := []struct {
		flagname string
		want     string
		ok       bool
		args     []string
	}{
		{args: []string{"-foo", "bar"}, flagname: "-foo", want: "bar", ok: true},
		{args: []string{"-foo", "bar", "-foo", "baz"}, flagname: "-foo", want: "bar", ok: true},
		{args: []string{"-bar", "baz", "-foo", "bar"}, flagname: "-foo", want: "bar", ok: true},
		{args: []string{}, flagname: "-foo", want: "", ok: false},
	}
	for ti, tc := range tcs {
		t.Run(fmt.Sprintf("%d", ti), func(t *testing.T) {
			os.Args = tc.args
			got, ok := socommon.PeekFlag(tc.flagname)
			if tc.ok != ok {
				t.Fatalf("want ok: %v, got: %v: %s", tc.ok, ok, got)
			}
			if tc.want != got {
				t.Fatalf("want: %v, got: %v: %s", tc.want, ok, got)
			}
		})
	}
}
