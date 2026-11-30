package updater

// extract.go — path-traversal-guarded full-archive extraction into the STAGING folder
// (docs/UPDATE_FLOW.md § Verification). The release zip carries one common root folder
// (GConverter-<ver>-win64/); its first path component is stripped so the payload lands flat in
// the unpack directory. Entries with absolute paths, drive letters, ".." segments or symlink-ish
// tricks are rejected outright — the swap step later copies ONLY files from this unpack directory
// into the application folder, so a hostile archive can never write anywhere else.

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxPerFileBytes bounds a single member (the archive cap); maxTotalUnpackedBytes bounds the whole
// unpack (zip-bomb guard: 600 MB ≈ 2× the current real payload growth runway).
const (
	maxPerFileBytes       int64 = MaxDownloadBytes
	maxTotalUnpackedBytes int64 = 600 << 20
)

// unpackStats reports what extraction produced.
type unpackStats struct {
	Files []string // relative (post-root-strip) paths, archive order
	Bytes int64
}

// unpackArchive extracts zipPath into dstDir (created here, replaced when it existed). The
// release-root strip is computed from the archive itself: when EVERY file entry sits under one
// common first directory (the GConverter-<ver>-win64/ convention), that component is dropped; a
// flat archive keeps its layout. The function fails atomically — ANY rejection removes the whole
// directory.
func unpackArchive(ctx context.Context, zipPath, dstDir string) (unpackStats, error) {
	var stats unpackStats
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return stats, fmt.Errorf("the downloaded archive is not a valid zip file: %w", err)
	}
	defer r.Close()

	// pass 1 — validate every member; remember the raw paths.
	type member struct {
		f   *zip.File
		raw string // validated slash path relative to the archive root
	}
	var members []member
	firstSeg := ""
	uniform := true
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		if f.FileInfo().IsDir() {
			continue // directory members (incl. the release root folder) carry no payload
		}
		rel, err := safeEntryPath(f.Name)
		if err != nil {
			return stats, err
		}
		if int64(f.UncompressedSize64) > maxPerFileBytes {
			return stats, fmt.Errorf("%s exceeds the per-file size cap", rel)
		}
		members = append(members, member{f: f, raw: rel})
		if i := strings.Index(rel, "/"); i > 0 {
			if firstSeg == "" {
				firstSeg = rel[:i]
			} else if rel[:i] != firstSeg {
				uniform = false // mixed top-level layout: no single release root
			}
		} else {
			uniform = false // a flat entry means the archive has no release root folder
		}
	}
	if len(members) == 0 {
		return stats, fmt.Errorf("the archive contains no files")
	}
	if uniform && firstSeg != "" {
		for i := range members {
			members[i].raw = strings.TrimPrefix(members[i].raw, firstSeg+"/")
		}
	}

	if err := os.RemoveAll(dstDir); err != nil {
		return stats, fmt.Errorf("cannot reset the unpack folder: %w", err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return stats, fmt.Errorf("cannot create the unpack folder: %w", err)
	}
	cleaned := func() { _ = os.RemoveAll(dstDir) }

	// pass 2 — write the validated members.
	seen := map[string]bool{}
	var total int64
	for _, m := range members {
		if err := ctx.Err(); err != nil {
			cleaned()
			return stats, err
		}
		if m.raw == "" {
			cleaned()
			return stats, fmt.Errorf("archive entry %q has no payload path", m.f.Name)
		}
		key := strings.ToLower(m.raw)
		if seen[key] {
			cleaned()
			return stats, fmt.Errorf("the archive carries %s twice", m.raw)
		}
		seen[key] = true
		dst := filepath.Join(dstDir, filepath.FromSlash(m.raw))
		if err := writeEntry(m.f, dst, &total); err != nil {
			cleaned()
			return stats, err
		}
		stats.Files = append(stats.Files, m.raw)
		stats.Bytes = total
	}
	if len(stats.Files) == 0 {
		cleaned()
		return stats, fmt.Errorf("the archive contains no files")
	}
	return stats, nil
}

// safeEntryPath validates one zip member name and returns its slash path relative to the archive
// root (the release-root strip happens in unpackArchive once the common root is known). Anything
// absolute, drive-qualified or containing ".." is refused.
func safeEntryPath(name string) (string, error) {
	p := strings.ReplaceAll(name, "\\", "/")
	if p == "" {
		return "", fmt.Errorf("empty archive entry name")
	}
	if strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("absolute archive entry %q", name)
	}
	if len(p) >= 2 && p[1] == ':' { // drive-letter entry ("C:/...")
		return "", fmt.Errorf("drive-qualified archive entry %q", name)
	}
	segments := strings.Split(p, "/")
	for _, s := range segments {
		if s == ".." {
			return "", fmt.Errorf("archive entry escapes the folder: %q", name)
		}
	}
	// drop empty/"." leading segments ("./x" style names); trailing-slash artefacts of directory
	// members never reach here because callers skip IsDir entries first
	for len(segments) > 1 && (segments[0] == "" || segments[0] == ".") {
		segments = segments[1:]
	}
	out := strings.Join(segments, "/")
	if out == "" || out == "." {
		return "", fmt.Errorf("archive entry has no payload path: %q", name)
	}
	// belt: re-resolve against a fake root and refuse anything landing outside it
	probe := filepath.Join(string(filepath.Separator), "root", filepath.FromSlash(out))
	if !strings.HasPrefix(probe, filepath.Join(string(filepath.Separator), "root")+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry escapes the folder: %q", name)
	}
	return out, nil
}

// writeEntry streams one member under the caps. Mode bits: regular files only (executables keep
// 0o755 from the archive header when set, everything else 0o644).
func writeEntry(f *zip.File, dst string, total *int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", filepath.Dir(dst), err)
	}
	mode := os.FileMode(0o644)
	if f.Mode().IsRegular() && f.Mode()&0o111 != 0 {
		mode = 0o755
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("cannot read %s from the archive: %w", f.Name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", dst, err)
	}
	buf := make([]byte, 256*1024)
	var written int64
	streamErr := func() error {
		for {
			nr, rerr := rc.Read(buf)
			if nr > 0 {
				if _, werr := out.Write(buf[:nr]); werr != nil {
					return fmt.Errorf("cannot write %s: %w", dst, werr)
				}
				written += int64(nr)
				*total += int64(nr)
				if written > maxPerFileBytes {
					return fmt.Errorf("%s exceeds the per-file size cap", filepath.Base(dst))
				}
				if *total > maxTotalUnpackedBytes {
					return fmt.Errorf("the archive unpacks beyond the total size cap")
				}
			}
			if rerr == io.EOF {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	}()
	cerr := out.Close()
	if streamErr != nil || cerr != nil {
		_ = os.Remove(dst)
		if streamErr != nil {
			return fmt.Errorf("cannot unpack %s: %w", filepath.Base(dst), streamErr)
		}
		return fmt.Errorf("cannot flush %s: %w", filepath.Base(dst), cerr)
	}
	return nil
}
