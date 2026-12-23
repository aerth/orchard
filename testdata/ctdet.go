//go:build ignore

// ctdet for: cat tmp/test_image.png | go run ./testdata/ctdet.go
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/aerth/orchard/pkg/socommon"
)

func main() {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		println(err.Error())
		os.Exit(1)
	}
	ct := socommon.DetectContentType(b)
	fmt.Println(ct)
}
