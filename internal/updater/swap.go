package updater

// swap.go — the file-copy phase of the swap. Every payload file is copied staging→app-folder
// under a per-file backup plan: files that already exist are MOVED into the staging backup folder
// first, files that do not exist are recorded so a failure deletes them. copyTree returns a
// rollback closure that restores the application folder to its exact pre-copy state. Nothing
// outside dstDir is written, and the traversal mirrors unpackArchive: relative paths only.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type backupOp struct {
	target    string // app-folder file the payload wrote
	backup    string // staging backup copy ("" when the target did not exist before)
	hadBackup bool
}

// copyTree copies every file under srcDir into dstDir (relative layout preserved). backupDir
// holds the pre-copy snapshots (rollback state) and lives inside the staging folder. The
// returned rollback func restores the app folder; the caller removes backupDir when done.
func copyTree(ctx context.Context, srcDir, dstDir, backupDir string) (func() error, error) {
	var ops []backupOp
	rollback := func() error {
		var firstErr error
		for i := len(ops) - 1; i >= 0; i-- {
			op := ops[i]
			if op.hadBackup && op.backup != "" {
				if err := os.MkdirAll(filepath.Dir(op.target), 0o755); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				if err := os.Rename(op.backup, op.target); err != nil {
					if firstErr == nil {
						firstErr = err
					}
				}
			} else {
				if err := os.Remove(op.target); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
					firstErr = err
				}
			}
		}
		return firstErr
	}

	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return rollback, fmt.Errorf("cannot create the rollback backup folder: %w", err)
	}

	var rels []string
	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(srcDir, path)
		if rerr != nil {
			return rerr
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return rollback, fmt.Errorf("the staged payload folder is unreadable: %w", err)
	}
	if len(rels) == 0 {
		return rollback, errors.New("the staged payload folder is empty")
	}

	for i, rel := range rels {
		if err := ctx.Err(); err != nil {
			return rollback, err
		}
		src := filepath.Join(srcDir, filepath.FromSlash(rel))
		target := filepath.Join(dstDir, filepath.FromSlash(rel))
		// containment belt: the payload path must stay inside the app folder
		if !strings.HasPrefix(strings.ToLower(target), strings.ToLower(dstDir)+string(filepath.Separator)) {
			return rollback, fmt.Errorf("payload file %q would land outside the application folder", rel)
		}
		mode := os.FileMode(0o644)
		if fi, serr := os.Stat(src); serr == nil {
			mode = fi.Mode().Perm()
		}
		op := backupOp{target: target}
		if _, serr := os.Stat(target); serr == nil {
			op.backup = filepath.Join(backupDir, fmt.Sprintf("%03d-%s", i, filepath.Base(rel)))
			if rerr := os.Rename(target, op.backup); rerr != nil {
				return rollback, fmt.Errorf("cannot set aside %s (is another GConverter instance running?): %w", rel, rerr)
			}
			op.hadBackup = true
		}
		ops = append(ops, op)
		if err := copyFile(src, target, mode); err != nil {
			return rollback, err
		}
	}
	return rollback, nil
}

// copyFile streams one payload file into place (temp file + rename so a half-written target
// never masquerades as the old version, and a locked destination fails BEFORE anything moved).
func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", filepath.Dir(dst), err)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", src, err)
	}
	defer in.Close()
	tmp := dst + ".gconverter-new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", dst, err)
	}
	buf := make([]byte, 256*1024)
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot copy %s: %w", filepath.Base(dst), err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot flush %s: %w", filepath.Base(dst), err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot place %s: %w", filepath.Base(dst), err)
	}
	return nil
}
