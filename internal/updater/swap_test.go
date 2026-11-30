package updater

// swap_test.go — extraction layout rules, entry-name safety, and the copyTree backup/rollback
// contract, each exercised directly against temp folders.

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTempZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "payload.zip")
	if err := os.WriteFile(path, buildZip(t, files), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSafeEntryPath(t *testing.T) {
	ok := map[string]string{
		"gconverter.exe":                        "gconverter.exe",
		"GConverter-2.2.2-win64/gconverter.exe": "GConverter-2.2.2-win64/gconverter.exe",
		"./x/y.txt":                             "x/y.txt",
		"...":                                   "...", // legitimate (odd) filename
	}
	for in, want := range ok {
		got, err := safeEntryPath(in)
		if err != nil || got != want {
			t.Fatalf("safeEntryPath(%q) = %q, %v; want %q, nil", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/abs/path", "C:/Windows/x", "..\\evil.txt", "a/../../b", "/"} {
		if got, err := safeEntryPath(bad); err == nil {
			t.Fatalf("safeEntryPath(%q) must reject, got %q", bad, got)
		}
	}
}

func TestUnpackStripsCommonRootAndKeepsFlatLayouts(t *testing.T) {
	// nested release with the conventional root folder + a subdirectory
	root := filepath.Join(t.TempDir(), "unpacked")
	nested := writeTempZip(t, map[string][]byte{
		"GConverter-2.2.2-win64/gconverter.exe": []byte("exe"),
		"GConverter-2.2.2-win64/sub/note.txt":   []byte("note"),
		"GConverter-2.2.2-win64/":               nil, // directory member, skipped
	})
	stats, err := unpackArchive(context.Background(), nested, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Files) != 2 {
		t.Fatalf("files: %+v", stats.Files)
	}
	if _, err := os.Stat(filepath.Join(root, "gconverter.exe")); err != nil {
		t.Fatal("root folder not stripped")
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "note.txt")); err != nil {
		t.Fatal("nested payload path not preserved")
	}

	// flat archive (no root folder) keeps its layout untouched
	flat := writeTempZip(t, map[string][]byte{"gconverter.exe": []byte("exe"), "README.md": []byte("r")})
	root2 := filepath.Join(t.TempDir(), "unpacked2")
	stats, err = unpackArchive(context.Background(), flat, root2)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Files) != 2 {
		t.Fatalf("flat layout mangled: %+v", stats.Files)
	}
	if _, err := os.Stat(filepath.Join(root2, "gconverter.exe")); err != nil {
		t.Fatal("flat entry missing")
	}
	if _, err := os.Stat(filepath.Join(root2, "README.md")); err != nil {
		t.Fatal("flat entry missing")
	}
}

func TestUnpackMixedRootsKeepPathsAndDuplicatesReject(t *testing.T) {
	// two different top folders → no common release root → paths stay exactly as archived
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create("GConverter-2.2.2-win64/gconverter.exe")
	_, _ = w1.Write([]byte("one"))
	w2, _ := zw.Create("Tools-2.2.2-win64/gconverter.exe")
	_, _ = w2.Write([]byte("two"))
	_ = zw.Close()
	p := filepath.Join(t.TempDir(), "mixed.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "unpacked")
	stats, err := unpackArchive(context.Background(), p, root)
	if err != nil {
		t.Fatalf("mixed-root archive must extract unchanged: %v", err)
	}
	if len(stats.Files) != 2 {
		t.Fatalf("want 2 files, got %+v", stats.Files)
	}

	// the SAME archived name twice is a hostile repack — rejected
	var dup bytes.Buffer
	zw = zip.NewWriter(&dup)
	d1, _ := zw.Create("GConverter-2.2.2-win64/gconverter.exe")
	_, _ = d1.Write([]byte("one"))
	d2, _ := zw.Create("GConverter-2.2.2-win64/gconverter.exe")
	_, _ = d2.Write([]byte("two"))
	_ = zw.Close()
	p2 := filepath.Join(t.TempDir(), "dup.zip")
	if err := os.WriteFile(p2, dup.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := unpackArchive(context.Background(), p2, filepath.Join(t.TempDir(), "unpacked2")); err == nil ||
		!strings.Contains(err.Error(), "twice") {
		t.Fatalf("duplicate payload names must be rejected, got %v", err)
	}
}

func TestCopyTreeBackupAndRollback(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	backup := t.TempDir()

	mustMkdir := func(dir string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustMkdir(filepath.Join(src, "sub"))
	mustWrite(filepath.Join(src, "a-new.txt"), "NEW-A")
	mustWrite(filepath.Join(src, "b.txt"), "NEW-B")
	mustWrite(filepath.Join(src, "sub", "c.txt"), "NEW-C")
	mustWrite(filepath.Join(dst, "b.txt"), "OLD-B")

	rollback, err := copyTree(context.Background(), src, dst, backup)
	if err != nil {
		t.Fatalf("copyTree: %v", err)
	}
	if string(mustRead(t, filepath.Join(dst, "b.txt"))) != "NEW-B" {
		t.Fatal("overwrite failed")
	}
	if string(mustRead(t, filepath.Join(dst, "a-new.txt"))) != "NEW-A" {
		t.Fatal("new file failed")
	}
	if string(mustRead(t, filepath.Join(dst, "sub", "c.txt"))) != "NEW-C" {
		t.Fatal("nested file failed")
	}

	// rollback restores the overwritten file and deletes the fresh ones
	if err := rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if string(mustRead(t, filepath.Join(dst, "b.txt"))) != "OLD-B" {
		t.Fatal("rollback did not restore b.txt")
	}
	if fileExists(filepath.Join(dst, "a-new.txt")) || fileExists(filepath.Join(dst, "sub", "c.txt")) {
		t.Fatal("rollback must delete files that did not exist before")
	}
}

func TestCopyTreeEmptySrcFails(t *testing.T) {
	src := t.TempDir()
	_, err := copyTree(context.Background(), src, t.TempDir(), filepath.Join(t.TempDir(), "backup"))
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty payload must fail cleanly, got %v", err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}
