package visions

import (
	"log/slog"
	"os"
	"strings"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard/pkg/rege"
	"github.com/aerth/orchard/pkg/socommon"
)

var NoImages = os.Getenv("NO_IMAGE_ATTACH") != ""

// AttachImages scans text and adds images based on bracketed image path pattern
//
// Example: "No, the button is still weird looking. [/path/to/screenshot.png] see?"
func AttachImages(m *mllm.Message) error {
	if NoImages {
		return nil
	}
	v := m.Content
	paths := rege.FindImagePaths(v)
	if len(paths) == 0 {
		// handle raw image input stdin
		if ct := socommon.DetectContentType([]byte(m.Content)); strings.HasPrefix(ct, "image/") {
			slog.Debug("detected image", "content_type", ct, "size", len(m.Content))
			b := []byte(m.Content)
			m.Content = attached // must clear or reset
			m.Images = append(m.Images, b)
		}
		//	slog.Debug("no images found")
		return nil
	}
	return AttachImagesPaths(paths, m)
}

var attached = "" // can set with -X flag

func AttachImagesPaths(paths []string, m *mllm.Message) error {
	if NoImages {
		return nil
	}
	for _, v := range paths {
		b, err := os.ReadFile(v)
		if err != nil {
			slog.Warn("ignoring attach image", "err", err)
			//go global.SendFunc(stackerr.Errorf("%w", err))
			return nil

			//return stackerr.Errorf("read image file for attachment: %v", err) // TODO: might be foo.png false positive
		}
		m.Images = append(m.Images, b)
		slog.Info("found image")
	}
	return nil
}
