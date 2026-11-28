//go:build tools

// Package tools pins the module dependencies that the Phase-2 workers are contractually required
// to import (docs/00 § 1, § 4, § 7, § 8, § 11; CRUSH.md § 1.4). `go mod tidy` reads imports from
// files excluded by build tags, so go.mod and go.sum stay complete for Workers A-D before any of
// their packages exist. This file is never compiled by `go build ./...` or `go test ./...`.
package tools

import (
	// Wails v2 runtime + the exact options packages main.go (Worker C) binds with (§ 8).
	_ "github.com/wailsapp/wails/v2"
	_ "github.com/wailsapp/wails/v2/pkg/options"
	_ "github.com/wailsapp/wails/v2/pkg/options/assetserver"
	_ "github.com/wailsapp/wails/v2/pkg/options/windows"
	_ "github.com/wailsapp/wails/v2/pkg/runtime"

	// Windows syscalls for COM automation, Job Objects, CF_HDROP (§ 4, § 7.2, § 11).
	_ "golang.org/x/sys/windows"

	// Pure-Go image helpers named by the locked pipeline table (§ 7.2): webp is decode-only,
	// which is exactly why WebP encode goes through ffmpeg instead.
	_ "golang.org/x/image/webp"
)
