package pathutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// newTestEngine pins known folders and the clock so every fixture is deterministic.
func newTestEngine() *Engine {
	e := New()
	e.KnownFolder = func(f Folder) (string, error) {
		switch f {
		case FolderDocuments:
			return `C:\Known\Docs`, nil
		case FolderMusic:
			return `C:\Known\Music`, nil
		case FolderVideos:
			return `C:\Known\Videos`, nil
		case FolderPictures:
			return `C:\Known\Pics`, nil
		}
		return "", fmt.Errorf("unknown folder %v", f)
	}
	e.Now = func() time.Time {
		return time.Date(2024, 5, 6, 7, 8, 9, 123000000, time.Local)
	}
	return e
}

// --- Render: docs/02 § 5 order-of-operations fixtures ------------------------------------------

func TestRenderSpecSamplePath(t *testing.T) {
	e := newTestEngine()
	const input = `C:\Music\Artist\Album\Song.wav`
	// Directories for this path: ["C:", "Music", "Artist", "Album"] (drive token element 0).

	cases := []struct{ template, want string }{
		{"(p)(f)", `C:\Music\Artist\Album\Song.mp3`},
		{"(path)(f)", `C:\Music\Artist\Album\Song.mp3`},
		{"(p)(F)", `C:\Music\Artist\Album\SONG.mp3`},
		{"(p)(f).(o)", `C:\Music\Artist\Album\Song.mp3.mp3`}, // step 12: append is unconditional
		{"(p)(f).(O)", `C:\Music\Artist\Album\Song.MP3.mp3`},
		{"(p)(f).", `C:\Music\Artist\Album\Song..mp3`},
		{"(p)(f).(i)", `C:\Music\Artist\Album\Song.wav.mp3`},
		{"(p)(f).(I)", `C:\Music\Artist\Album\Song.WAV.mp3`},
		{"(p)(filename)", `C:\Music\Artist\Album\Song.mp3`},
		{"(p)(inputext)", `C:\Music\Artist\Album\wav.mp3`},
		{"(p)(outputext)", `C:\Music\Artist\Album\mp3.mp3`},
		// Ancestor indexing: (d0)=Album, (d1)=Artist, (d2)=Music, (d3)="C:" (drive token, no
		// trailing slash — the spec's documented highest-N edge).
		{"(p)(d0)\\(f)", `C:\Music\Artist\Album\Album\Song.mp3`},
		{`(d0)\(d1)\(d2)\(f)`, `Album\Artist\Music\Song.mp3`},
		{"(p)(d3)", `C:\Music\Artist\Album\C:.mp3`},
		{"(p)(D3)", `C:\Music\Artist\Album\C:.mp3`}, // "C:" uppercases to "C:"
		{"(p)(D0)", `C:\Music\Artist\Album\ALBUM.mp3`},
		// Out-of-range tokens survive verbatim (legal filename chars).
		{"(p)(f) (d9) (D4)", `C:\Music\Artist\Album\Song (d9) (D4).mp3`},
		// Case sensitivity: (F)/(f) are distinct tokens; (P) is unknown and survives.
		{"(P)(f)", `(P)Song.mp3`},
		// Counters.
		{"(p)(f) (n:i) of (n:c)", `C:\Music\Artist\Album\Song 1 of 3.mp3`},
		{"(p)(f)(n:i)(n:c)", `C:\Music\Artist\Album\Song25.mp3`}, // numberIndex=2 numberMax=5
		// Special folders (with trailing backslash from the + "\\" in legacy code).
		{"(p:d)(f)", `C:\Known\Docs\Song.mp3`},
		{"(p:documents)(f)", `C:\Known\Docs\Song.mp3`},
		{"(p:m)(f)", `C:\Known\Music\Song.mp3`},
		{"(p:v)DVD Extraction\\(f)", `C:\Known\Videos\DVD Extraction\Song.mp3`},
		{"(p:p)X\\(f)", `C:\Known\Pics\X\Song.mp3`},
		{"(p:pictures)(f)", `C:\Known\Pics\Song.mp3`},
		// Date family (spec § 5.1 step 11): '/'→'-' and ':'→"'" on the RENDERED text.
		{"(p)(f) (d:yyyy-MM-dd)", `C:\Music\Artist\Album\Song 2024-05-06.mp3`},
		{"(d:yyyy-MM-dd_HH-mm-ss)", `2024-05-06_07-08-09.mp3`},
		{"(d:HH:mm)", `07'08.mp3`}, // colon → apostrophe
		{"(d:dddd MMMM d)", `Monday May 6.mp3`},
		{"(d:yy/M/d h:mm tt)", `24-5-6 7'08 AM.mp3`},
		{"(d:fff)", `.123.mp3`},
		// Empty format = invariant general date.
		{"(d:)", `5-6-2024 7'08'09 AM.mp3`},
		// Unknown tokens are never stripped (and no (p) here — the result stays relative).
		{"(z)(f)(x)", `(z)Song(x).mp3`},
	}
	for _, c := range cases {
		got, err := e.Render(input, domain.OutputMp3, c.template, 1, 3)
		if c.template == "(p)(f)(n:i)(n:c)" {
			got, err = e.Render(input, domain.OutputMp3, c.template, 2, 5)
		}
		if err != nil {
			t.Errorf("%q: error %v", c.template, err)
			continue
		}
		if got != c.want {
			t.Errorf("render %q:\n got %q\nwant %q", c.template, got, c.want)
		}
	}
}

func TestRenderEmptyTemplateFastPath(t *testing.T) {
	e := newTestEngine()
	got, err := e.Render(`C:\Music\Song.wav`, domain.OutputWebp, "", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := `C:\Music\Song.webp`; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestRenderEmptyInputGuard(t *testing.T) {
	e := newTestEngine()
	_, err := e.Render("", domain.OutputMp3, "(p)(f)", 1, 1)
	if !errors.Is(err, domain.ErrInvalidInputPathArg) {
		t.Fatalf("expected legacy in-band error text as error, got %v", err)
	}
	if err.Error() != "Invalid input file path (argument 0)." {
		t.Errorf("message not verbatim: %q", err.Error())
	}
}

func TestRenderExtensionlessInputCrashParity(t *testing.T) {
	// C#: "".Substring(1) throws ArgumentOutOfRangeException (PathHelpers.cs:149) → job init fails.
	e := newTestEngine()
	if _, err := e.Render(`C:\Music\Song`, domain.OutputMp3, "(p)(f)", 1, 1); err == nil {
		t.Fatal("extensionless input must fail like the legacy crash")
	}
}

func TestRenderDotFileQuirk(t *testing.T) {
	// ".bashrc": dotNetGetExtension returns the whole ".bashrc" (no leading-dot special case in
	// .NET), so the stem is `C:\me\`… and Path.GetDirectoryName(`C:\me\`) = `C:\me`; the (p) token
	// then carries the trailing-separator fix-up. fileName = "" (name portion emptied).
	e := newTestEngine()
	got, err := e.Render(`C:\me\.bashrc`, domain.OutputPng, "(p)(f)", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := `C:\me\.png`; got != want {
		t.Errorf("dot-file arithmetic: got %q want %q", got, want)
	}
}

func TestRenderTokenInjectionFromFolderNames(t *testing.T) {
	// Progressive replacement means a folder literally named "(f)" leaks its token text into the
	// result AFTER step b — but (p)/(path) were replaced in step a, so parentDirectory text is
	// scanned by the LATER replacements. Faithful C# behavior, pinned here.
	e := newTestEngine()
	got, err := e.Render(`C:\Music\(f)\Song.wav`, domain.OutputMp3, "(p)(f)", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	// step a inserts `C:\Music\(f)\` then step b replaces every "(f)" — including the injected
	// one — with the stem "Song".
	if want := `C:\Music\Song\Song.mp3`; got != want {
		t.Errorf("injection order:\n got %q\nwant %q", got, want)
	}
}

func TestRenderUncLeadingEmptySegments(t *testing.T) {
	e := newTestEngine()
	// `\\srv\share\dir\file.wav` → directories ["","","srv","share","dir"]
	// (d0)=dir (d1)=share (d2)=srv (d3)="" (d4)=""
	got, err := e.Render(`\\srv\share\dir\file.wav`, domain.OutputMp4, "(d0)|(d1)|(d2)|(d3)|(d4)|$ (p)(f)", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	// (p) = `\\srv\share\dir\` ; fileName = "file" ; (d3) and (d4) are the two empty segments.
	if want := `dir|share|srv|||$ \\srv\share\dir\file.mp4`; got != want {
		t.Errorf("unc tokens:\n got %q\nwant %q", got, want)
	}
	if !strings.HasPrefix(e.Drive(`\\srv\share\dir\file.wav`), `\\srv\`) {
		t.Errorf("GetDrive UNC = server-only capture per legacy regex: %q", e.Drive(`\\srv\share\dir\file.wav`))
	}
}

func TestRenderUnicodeFixtures(t *testing.T) {
	e := newTestEngine()
	// Thai, CJK, emoji, spaces and parentheses must survive the token engine untouched.
	input := `D:\ภาษาไทย\日本語\😀 (1)\เพลง (live).flac`
	got, err := e.Render(input, domain.OutputMp3, "(p)(f) (d0) (n:i)", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := `D:\ภาษาไทย\日本語\😀 (1)\เพลง (live) 😀 (1) 1.mp3`
	if got != want {
		t.Errorf("unicode:\n got %q\nwant %q", got, want)
	}
	if !e.IsPathValid(input) {
		t.Errorf("Thai/CJK/emoji path must satisfy the legacy regex")
	}
	if !e.IsPathValid(`C:\a b (1)\😀.mp3`) {
		t.Errorf("paren-space-emoji filename must be valid")
	}
}

// --- IsPathValid verbatim regex semantics -------------------------------------------------------

func TestIsPathValid(t *testing.T) {
	valid := []string{
		`C:\a.txt`, `C:\a\b\c.txt`, `Z:\x`, `c:\lower-drive-accepted.txt`,
		`\\srv\share\file.txt`, `\\srv\file.txt`,
		`C:\CON.txt`, `C:\COM1.log`, // NO reserved-name check — documented legacy gap
		`C:\a b\c (1).png`,
		`C:\éè\xñ.pdf`, `C:\ภาษาไทย\ไฟล์.mp3`, `C:\😀\x.png`,
	}
	invalid := []string{
		``, `relative\x.txt`, `C:/mixed/sep.txt`, // no forward slashes
		`C:\.hidden.txt`, // filename may not start with '.'
		`C:\\double.txt`, // empty directory segment (consecutive separators)
		`C:\a\`,          // empty filename
		`C:\bad*char.txt`, `C:\bad?q.txt`, `C:\bad:col.txt`, `C:\bad<.txt`,
		`C:\bad>.txt`, `C:\bad|.txt`,
		`\single\backslash\unc.txt`,              // UNC needs the \\ prefix
		`C:` + strings.Repeat("x", 300) + `.txt`, // no MAX_PATH check — VALID? it has no illegal
	}
	// the 300-char path IS valid per the legacy regex (no length check) — move it to the other
	// bucket: the entry above asserts invalid, so keep the long path in a separate check.
	invalid = invalid[:len(invalid)-1]
	for _, p := range valid {
		if !e0.IsPathValid(p) {
			t.Errorf("want valid: %q", p)
		}
	}
	for _, p := range invalid {
		if e0.IsPathValid(p) {
			t.Errorf("want invalid: %q", p)
		}
	}
	// Explicitly documented: NO 260-char check (docs/02 § 5.3).
	if !e0.IsPathValid(`C:\` + strings.Repeat("x", 300) + `.txt`) {
		t.Errorf("long path must pass the legacy regex (no MAX_PATH)")
	}
	// Explicitly documented: no trailing-dot/space rejection.
	if !e0.IsPathValid(`C:\trail.txt `) {
		t.Errorf("trailing space must pass (legacy gap)")
	}
}

var e0 = New() // default engine, used for pure predicate checks

func TestDrivePrefixAndFolderHelpers(t *testing.T) {
	if !e0.IsDrivePrefixValid(`junk C:\mid path`) {
		t.Errorf("un-anchored drive prefix search must match anywhere")
	}
	if e0.IsDrivePrefixValid(`\\srv\share`) {
		t.Errorf("UNC has no drive letter match")
	}
	if got := e0.DrivePrefix(`x:\a\y:\b`); got != `x:\` {
		t.Errorf("first match wins: %q", got)
	}
	if got := e0.DrivePrefix(`nope`); got != "" {
		t.Errorf("no match: %q", got)
	}

	if got := e0.FileName(`C:\a\b\c.txt`); got != `c.txt` {
		t.Errorf("FileName: %q", got)
	}
	if got := e0.FileName(`C:\a\b\`); got != `` {
		t.Errorf("FileName trailing sep: %q", got)
	}
	if got := e0.FileName(`only/name.txt`); got != `only/name.txt` {
		t.Errorf("FileName must NOT treat / as separator: %q", got)
	}

	if got := e0.Drive(`C:\a\b`); got != `C:\` {
		t.Errorf("Drive: %q", got)
	}
	if got := e0.Drive(`relative`); got != "" {
		t.Errorf("Drive none: %q", got)
	}

	// Folders yields empty segments for double separators, matching the legacy star captures.
	f := e0.Folders(`C:\Music\\Album\Song.wav`)
	if want := []string{"Music", "", "Album"}; len(f) != len(want) {
		t.Errorf("folders: %v want %v", f, want)
	} else {
		for i := range f {
			if f[i] != want[i] {
				t.Errorf("folders: %v want %v", f, want)
				break
			}
		}
	}
	if got := e0.Folders(`C:\Song.wav`); len(got) != 0 {
		t.Errorf("no folders: %v", got)
	}
	if got := e0.Folders(`nope`); got != nil {
		t.Errorf("invalid drive ⇒ nil: %v", got)
	}
}

// --- UniquePath ---------------------------------------------------------------------------------

func TestUniquePathBasicAndBlacklist(t *testing.T) {
	dir := t.TempDir()
	e := New()

	// Free path returns as-is (loop condition checked first).
	p := filepath.Join(dir, "out.mp3")
	got, err := e.UniquePath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != p {
		t.Errorf("free path changed: %q", got)
	}
	// Second call collides with the reservation, not the filesystem — " (2)" start.
	got2, err := e.UniquePath(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "out (2).mp3"); got2 != want {
		t.Errorf("got %q want %q", got2, want)
	}

	// Existing FILE forces the counter (without touching reservations — fresh engine).
	e2 := New()
	real := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(real, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = e2.UniquePath(real)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "exists (2).txt"); got != want {
		t.Errorf("file exists: %q", got)
	}

	// A DIRECTORY with the same name does NOT block (docs/02 § 5.2).
	e3 := New()
	subDir := filepath.Join(dir, "folder")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = e3.UniquePath(subDir)
	if err != nil {
		t.Fatal(err)
	}
	if got != subDir {
		t.Errorf("directory must not force the counter: %q", got)
	}

	// Blacklist is ordinal case-SENSITIVE: "OUT.TXT" does not match "out.txt"? It must NOT
	// collide (C# == is ordinal), so path returns unchanged when only a case-variant is listed.
	e4 := New()
	got, err = e4.UniquePath(filepath.Join(dir, "case.TXT"), filepath.Join(dir, "case.TXT"))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "case (2).TXT") {
		t.Errorf("blacklisted path not skipped: %q", got)
	}
	e5 := New()
	got, err = e5.UniquePath(filepath.Join(dir, "case.TXT"), filepath.Join(dir, "case.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "case.TXT") {
		t.Errorf("blacklist compare must be case-sensitive: %q", got)
	}
}

func TestUniquePathExtensionSemantics(t *testing.T) {
	// No-extension paths: the suffix appends to the WHOLE path (legacy diagnostics-folder case).
	dir := t.TempDir()
	e := New()
	folder := filepath.Join(dir, "Diagnostics-1h2m3s")
	got, err := e.UniquePath(folder)
	if err != nil {
		t.Fatal(err)
	}
	if got != folder {
		t.Fatalf("free no-ext path: %q", got)
	}
	got, _ = e.UniquePath(folder)
	if want := filepath.Join(dir, "Diagnostics-1h2m3s (2)"); got != want {
		t.Errorf("no-ext suffix: %q want %q", got, want)
	}
	// Multi-dot: extension is the LAST dot run (dotNetGetExtension rule).
	e2 := New()
	file := filepath.Join(dir, "archive.tar.gz")
	if got, err := e2.UniquePath(file); err != nil || got != file {
		t.Errorf("multi dot free: %q %v", got, err)
	}
	got, _ = e2.UniquePath(file)
	if want := filepath.Join(dir, "archive.tar (2).gz"); got != want {
		t.Errorf("multi-dot split: %q want %q", got, want)
	}
}

// The core anti-collision guarantee: 500 goroutines reserving the same base path in one
func TestUniquePathConcurrent500(t *testing.T) {
	// The core anti-collision guarantee: 500 goroutines reserving the same base path in one
	// process must produce 500 DISTINCT paths, starting at " (2)" after the first free slot.
	e := New()
	dir := t.TempDir()
	base := filepath.Join(dir, "result.png")
	const n = 500
	results := make([]string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := e.UniquePath(base)
			if err != nil {
				t.Errorf("job %d: %v", i, err)
				p = ""
			}
			results[i] = p
		}(i)
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, p := range results {
		if p == "" {
			t.Fatalf("job %d empty", i)
		}
		if seen[p] {
			t.Fatalf("collision at %q (job %d)", p, i)
		}
		seen[p] = true
	}
	if !seen[base] {
		t.Errorf("first job must get the un-suffixed path")
	}
	if !seen[filepath.Join(dir, "result (2).png")] {
		t.Errorf("counter must start at (2): %v", results[:5])
	}
}

// --- CreateFolders ------------------------------------------------------------------------------

func TestCreateFolders(t *testing.T) {
	if os.PathSeparator != '\\' {
		t.Skip("legacy walker is Windows-drive-path based")
	}
	base := t.TempDir()
	e := New()
	target := filepath.Join(base, `Level1\Level2\File.dat`)
	// Normalize to backslash form for the legacy walker.
	target = strings.ReplaceAll(target, `/`, `\`)
	if err := e.CreateFolders(target); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(base, "Level1", "Level2")); err != nil || !st.IsDir() {
		t.Fatalf("folders not created: %v", err)
	}
	// Idempotent (legacy returns true when nothing to create).
	if err := e.CreateFolders(target); err != nil {
		t.Errorf("second pass: %v", err)
	}
	// File with no folder segment beyond the drive root:
	if err := e.CreateFolders(`C:\fileonly.dat`); err != nil {
		t.Logf("system drive probe: %v", err)
	}
}

// --- CD helpers ---------------------------------------------------------------------------------

func TestCDHelpers(t *testing.T) {
	// Track number (pure regex + parse).
	if n, err := e0.CDATrackNumber(`D:\Track07.cda`); err != nil || n != 7 {
		t.Errorf("track 07: %d %v", n, err)
	}
	if n, err := e0.CDATrackNumber(`d:\Track99.cda`); err != nil || n != 99 {
		t.Errorf("track 99: %d %v", n, err)
	}
	if _, err := e0.CDATrackNumber(`D:\Track7.CDA`); err == nil {
		t.Errorf("uppercase .CDA must not match (case-sensitive regex)")
	}
	if _, err := e0.CDATrackNumber(`D:\notrack.wav`); err == nil {
		t.Errorf("no match must error (legacy FormatException path)")
	}
	// OnCD: this machine has no guaranteed CD drive; a path with no drive letter is always false.
	if e0.OnCD(`relative\file.cda`) {
		t.Errorf("no drive prefix must be false")
	}
	if e0.OnCD(`\\srv\share\file.cda`) {
		t.Errorf("UNC must be false")
	}
	// A real drive letter probes GetDriveType — no panic either way.
	_ = e0.OnCD(`C:\Windows\System32`)
}

// --- Category passthrough -----------------------------------------------------------------------

func TestCategoryDelegatesToDomain(t *testing.T) {
	if Category("mp3") != domain.CategoryAudio || Category("png") != domain.CategoryImage ||
		Category("whatever") != domain.CategoryMisc {
		t.Errorf("Category must mirror domain.CategoryOf exactly")
	}
}
