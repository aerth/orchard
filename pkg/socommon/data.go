package socommon

import (
	"net/http"
	"regexp"
	"strings"
)

func DetectContentType(b []byte) string {
	typ := http.DetectContentType(b)
	if typ == "application/octet-stream" {
		typ = ""
	}
	return typ
}

// command regexes match each segment of a shell command line. Segments are
// split on &&, ||, ;, | so compound command lines like
// "test -f x && head -n 10 x" are detected too.
var (
	segRe = regexp.MustCompile(`&&|\|\||[;|]`)

	// A: readers that dump file contents to stdout
	// (cat, head, tail, xxd, od, hexdump, strings, base64, ...)
	anyReadRe = regexp.MustCompile(`^\s*(?:cat|head|tail|xxd|od|hexdump|strings|base64)\b`)
	ddReadRe  = regexp.MustCompile(`^\s*dd\s+.*\bif\s*=\s*\S+`)

	// C: /dev reads (dd if=/dev/random, cat /dev/urandom, ...)
	devReadRe = regexp.MustCompile(`\bif\s*=\s*/dev/|\b(?:cat|head|dd)\b[^\n]*\s/dev/`)
)

// IsBlobCommand reports whether a shell command line is likely reading a
// blob (binary file, raw device, random data) and dumping it to stdout.
//
// Examples: "cat bin/orchard-lite", "test -f bin/x && head -n 10 bin/x",
// "dd if=/dev/random bs=8 count=1".
func IsBlobCommand(cmdline string) bool {
	if cmdline == "" {
		return false
	}
	for _, seg := range segRe.Split(cmdline, -1) {
		s := strings.TrimSpace(seg)
		if s == "" {
			continue
		}
		if anyReadRe.MatchString(s) || ddReadRe.MatchString(s) || devReadRe.MatchString(s) {
			return true
		}
	}
	return false
}

// IsBlobOutput reports whether tool output looks like a binary blob rather
// than text (images included; images are attached separately by pkg/visions).
// Empty or blank output is not a blob.
//
// Note: [DetectContentType] maps application/octet-stream to "", so the blob
// check uses raw http.DetectContentType: anything that is not text is a blob.
func IsBlobOutput(b []byte) bool {
	if len(strings.TrimSpace(string(b))) == 0 {
		return false
	}
	return !strings.HasPrefix(http.DetectContentType(b), "text/")
}
