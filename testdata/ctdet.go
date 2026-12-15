//go:build ignore

// ctdet for: cat tmp/test_image.png | go run ./testdata/ctdet.go
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
)

func main() {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		println(err.Error())
		os.Exit(1)
	}
	ct := http.DetectContentType(b)
	fmt.Println(ct)
}
