//go:build !cgo

package main

import (
	"fmt"

	"github.com/aerth/mostly/mllm"
	"gorm.io/gorm"
)

func opendb(string) gorm.CreateInterface[mllm.ChatMessage] {
	return fmt.Errorf("this build has no cgo/sqlite")
}

func closedb() {}
