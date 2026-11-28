package converter

import (
	"os"
	"path/filepath"
	"strings"
)

// trimPathToName is Path.GetFileName (legacy templates embed the bare file name in temp paths:
// palette + intermediate PNG naming, docs/01 §4.2/§4.3).
func trimPathToName(p string) string { return filepath.Base(p) }

// fileExtOf is Path.GetExtension without the dot, lowercased — used by the declared-gap error
// text which quotes the extension name ("Unsupported input format 'xcf' in this build").
func fileExtOf(p string) string { return strings.ToLower(strings.TrimPrefix(filepath.Ext(p), ".")) }

// pathWithoutExt is Path.GetFileNameWithoutExtension applied to a full path, returning dir + stem.
func pathWithoutExt(p string) (dir string, stem string) {
	d, f := filepath.Split(p)
	return d, strings.TrimSuffix(f, filepath.Ext(f))
}

// osRemove is the single file-delete seam (keeps error handling uniform and testable).
func osRemove(p string) error { return os.Remove(p) }

// readFile is the file-read seam used by the container stages.
func readFile(p string) ([]byte, error) { return os.ReadFile(p) }

// writeFileAtomic writes through a sibling temp file and renames, so a crash mid-write can
// never leave a half-written product at the slot path (engine cleanup deletes the *.partwrite
// sibling on failure; the rename itself is atomic on NTFS within one volume).
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".partwrite"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// copyFileContent is used by the Office chain to move the COM-exported PDF into place when the
// export target is already the final slot (Word→Pdf writes straight to the output path).
func fileCopy(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}
