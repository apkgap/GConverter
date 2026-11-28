package mwmanager

// extract.go — selective ZIP extraction (docs/MIDDLEWARE_PLAN.md § Extraction). Only the
// manifest's basenames leave the archive; everything else (docs, fonts, resources) is skipped,
// path components are stripped (zip-slip defense) and each extracted file is hash-checked when
// the manifest pins it. Extraction lands in a temp directory first; the manager promotes files
// only after every check passed, and cleans everything up on any failure.

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// extractZip opens zipPath and copies every entry whose BASENAME matches one of want
// (case-insensitively — archives use both "bin/ffmpeg.exe" and flat shapes) into dstDir under
// its bare name. Returns the promoted-path list in manifest order. A corrupt/foreign archive
// fails with a clear error; nothing is written outside dstDir. The ctx is honored between
// entries so a cancel stops unpacking large archives early.
func extractZip(ctx context.Context, zipPath string, want []string, fileSHA map[string]string, dstDir string) ([]string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("the downloaded archive is not a valid zip file: %w", err)
	}
	defer r.Close()

	wanted := make(map[string]bool, len(want))
	for _, w := range want {
		wanted[strings.ToLower(filepath.Base(w))] = true
	}
	found := make(map[string]string, len(wanted))

	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Name))
		if !wanted[base] {
			continue
		}
		if _, dup := found[base]; dup {
			// Duplicate payload names inside one archive: first wins only if the second is
			// byte-identical is NOT checkable cheaply — fail instead, the manifest is pinned.
			return nil, fmt.Errorf("the archive carries %s twice", base)
		}
		if err := writeEntry(f, filepath.Join(dstDir, base), fileSHA[base]); err != nil {
			return nil, err
		}
		found[base] = filepath.Join(dstDir, base)
	}

	var out []string
	for _, w := range want {
		base := strings.ToLower(filepath.Base(w))
		p, ok := found[base]
		if !ok {
			return nil, fmt.Errorf("the archive does not contain %s", base)
		}
		out = append(out, p)
	}
	return out, nil
}

// writeEntry streams one archive member to dst with the size cap, the executable-mode bits and
// the optional per-file sha256 check.
func writeEntry(f *zip.File, dst string, wantSHA string) error {
	// zip-slip belt: filepath.Base above already stripped directories; assert anyway.
	if dst != filepath.Join(filepath.Dir(dst), filepath.Base(dst)) {
		return fmt.Errorf("unsafe archive entry name %q", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("cannot read %s from the archive: %w", filepath.Base(dst), err)
	}
	defer rc.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", filepath.Base(dst), err)
	}
	hasher := sha256.New()
	// The 400 MB zip cap also bounds members; add a defensive per-entry margin.
	n, err := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(rc, MaxDownloadBytes+1))
	cerr := out.Close()
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("cannot unpack %s: %w", filepath.Base(dst), err)
	}
	if cerr != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("cannot flush %s: %w", filepath.Base(dst), cerr)
	}
	if n > MaxDownloadBytes {
		_ = os.Remove(dst)
		return fmt.Errorf("%s exceeds the per-file size cap", filepath.Base(dst))
	}
	if wantSHA != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != strings.ToLower(wantSHA) {
			_ = os.Remove(dst)
			return fmt.Errorf("%s failed its sha256 check", filepath.Base(dst))
		}
	}
	return nil
}
