//go:build !cgo

package main

import (
	"log/slog"

	"github.com/aerth/mostly/mllm"
	"gorm.io/gorm"
)

func opendb(v string) gorm.CreateInterface[mllm.ChatMessage] {
	slog.Warn("This build has no CGO/sqlite, persistence is disabled")
	return nil
}

func closedb() {}
