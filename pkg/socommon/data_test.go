package socommon_test

import (
	"testing"

	"github.com/aerth/orchard/pkg/socommon"
)

func TestIsBlobCommand(t *testing.T) {
	tests := []struct {
		name    string
		cmdline string
		want    bool
	}{
		{"A: cat binary", "cat bin/orchard-lite", true},
		{"A: head binary", "head -n 10 bin/orchard-lite", true},
		{"B: compound test && head", "test -f bin/orchard-lite && head -n 10 bin/orchard-lite", true},
		{"C: dd if=/dev/random", "dd if=/dev/random bs=8 count=1", true},
		{"C: cat /dev/urandom", "cat /dev/urandom | head -c 100", true},
		{"not blob: echo", "echo hello world", false},
		{"not blob: ls", "ls -la", false},
		{"not blob: grep text file", "grep -n foo README.md", false},
		{"not blob: git status", "git status", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := socommon.IsBlobCommand(tt.cmdline); got != tt.want {
				t.Errorf("IsBlobCommand(%q) = %v, want %v", tt.cmdline, got, tt.want)
			}
		})
	}
}

func TestIsBlobOutput(t *testing.T) {
	tests := []struct {
		name string
		b    []byte
		want bool
	}{
		{"empty", []byte(""), false},
		{"blank", []byte("   \n  "), false},
		{"text", []byte("hello world\n"), false},
		{"elf binary", []byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), true},
		{"random bytes", []byte{0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := socommon.IsBlobOutput(tt.b); got != tt.want {
				t.Errorf("IsBlobOutput() = %v, want %v", got, tt.want)
			}
		})
	}
}
