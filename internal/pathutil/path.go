package pathutil

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// The six regexes of PathHelpers.cs:14-19, transcribed verbatim into Go RE2. Go differences that
// do not change semantics here: named groups become positional (the port reads by index), and the
// patterns use no feature RE2 lacks.
//
// NOT implemented (same gaps as the legacy regex, by design — docs/02 § 5.3):
// reserved device names (CON/PRN/AUX/NUL/COM1-9/LPT1-9 pass), MAX_PATH length, trailing dot or
// trailing space rejection. PresetNode.Validate in the settings UI layers those checks on top.
var (
	// driveLetterRegex == PathHelpers.cs:14. Deliberately UN-anchored: IsDrivePrefixValid is true
	// when a drive prefix appears ANYWHERE in the string (PathHelpers.cs:21-24).
	driveLetterRegex = regexp.MustCompile(`[a-zA-Z]:\\`)

	// cdaTrackNumberRegex == PathHelpers.cs:15. Case-sensitive, matches "X:\Track01.cda".
	cdaTrackNumberRegex = regexp.MustCompile(`[a-zA-Z]:\\Track([0-9]+)\.cda`)

	// pathRegex == PathHelpers.cs:16 (IsPathValid, docs/02 § 5.3 decoding).
	pathRegex = regexp.MustCompile(`^(?:\\\\[^\\/:*?"<>|\r\n]+\\|[a-zA-Z]:\\)(?:[^\\/:*?"<>|\r\n]+\\)*[^\.\\/:*?"<>|\r\n][^\\/:*?"<>|\r\n]*$`)

	// directoryRegex == PathHelpers.cs:18. Group 1 = drive, group 2 = LAST folders capture only in
	// Go RE2 — Folders() therefore re-scans the remainder manually (see below), matching the
	// per-iteration C# capture list.
	directoryRegex = regexp.MustCompile(`^(\\\\[^\\/:*?"<>|\r\n]+\\|[A-Za-z]:\\)`)

	// dateRegex == PathHelpers.cs:19.
	dateRegex = regexp.MustCompile(`\(d:([^)]*)\)`)

	// filenameTrailingRegex documents the RightToLeft `[^\\]*` semantics of PathHelpers.cs:17:
	// GetFileName returns the trailing run of non-backslash characters (possibly empty), and
	// never treats '/' as a separator.
	filenameTrailingRegex = regexp.MustCompile(`[^\\]*$`)
)

// Engine is the domain.TemplateAPI implementation. It owns the in-process path reservation list
// that keeps parallel conversion jobs from assigning the same "(2)" slot, plus injectable clocks
// and known-folder resolution for deterministic tests.
//
// Zero value is not usable — call New().
type Engine struct {
	mu       sync.Mutex
	reserved map[string]bool

	// Now returns the timestamp for (d:<format>) rendering. Defaults to time.Now.
	Now func() time.Time
	// KnownFolder resolves documents/music/videos/pictures (Windows Shell folder, OneDrive-aware;
	// overridable for tests). nil ⇒ OS resolution with $HOME fallback.
	KnownFolder func(folder Folder) (string, error)
}

// Folder enumerates the four special folders the template tokens address.
type Folder int

const (
	FolderDocuments Folder = iota // (p:d) / (p:documents)
	FolderMusic                   // (p:m) / (p:music)
	FolderVideos                  // (p:v) / (p:videos)
	FolderPictures                // (p:p) / (p:pictures)
)

// New builds an Engine with the default OS-backed behavior.
func New() *Engine {
	return &Engine{reserved: map[string]bool{}, Now: time.Now, KnownFolder: resolveKnownFolder}
}

var _ domain.TemplateAPI = (*Engine)(nil)

// --- simple path predicates --------------------------------------------------------------------

// IsPathValid is PathHelpers.IsPathValid (PathHelpers.cs:60-63): whole-string anchored
// drive-or-UNC prefix, zero or more directory segments, then a file name whose first char is not
// '.'. See the var block above for the deliberately inherited gaps.
func (e *Engine) IsPathValid(path string) bool {
	return pathRegex.MatchString(path)
}

// IsDrivePrefixValid is PathHelpers.IsPathDriveLetterValid (PathHelpers.cs:21-24): the regex is
// un-anchored, so a drive prefix ANYWHERE in the string satisfies it.
func (e *Engine) IsDrivePrefixValid(path string) bool {
	return driveLetterRegex.MatchString(path)
}

// DrivePrefix is PathHelpers.GetPathDriveLetter (PathHelpers.cs:26-29): the FIRST match value
// ("C:\"), or "" when there is none.
func (e *Engine) DrivePrefix(path string) string {
	return driveLetterRegex.FindString(path)
}

// FileName is PathHelpers.GetFileName (PathHelpers.cs:65-70) — the trailing run of characters up
// to the last backslash (equivalent to the C# RightToLeft `[^\\]*` first match). It returns ""
// for paths ending in a backslash and NEVER treats '/' as a separator.
func (e *Engine) FileName(path string) string {
	return filenameTrailingRegex.FindString(path)
}

// Drive is PathHelpers.GetDrive (PathHelpers.cs:72-79): the drive component of directoryRegex —
// "C:\" for a drive path or "\\srv\" for UNC (server only; the legacy regex's drive alternative
// stops after the first component) — or "" when the path has no valid prefix.
func (e *Engine) Drive(path string) string {
	m := directoryRegex.FindStringSubmatch(path)
	if m == nil {
		return ""
	}
	return m[1]
}

// Folders is PathHelpers.GetDirectories (PathHelpers.cs:81-96): every segment between the drive
// and the final name — each captured WITHOUT its trailing backslash. `[^\\]*` is a star, so
// EMPTY segments (double backslashes, the tail right after the drive) ARE yielded, exactly like
// the legacy enumeration. No valid drive prefix ⇒ nil.
func (e *Engine) Folders(path string) []string {
	drive := e.Drive(path)
	if drive == "" {
		return nil
	}
	rest := path[len(drive):]
	var out []string
	for {
		i := strings.IndexByte(rest, '\\')
		if i < 0 {
			// The trailing run is the file name — not yielded.
			return out
		}
		out = append(out, rest[:i])
		rest = rest[i+1:]
	}
}

// CreateFolders is PathHelpers.CreateFolders (PathHelpers.cs:113-140): rebuilds the path
// drive-first, walking every Folders segment and creating each missing prefix. Returns nil when
// every prefix exists or was created (legacy also returned true then).
func (e *Engine) CreateFolders(filePath string) error {
	var b strings.Builder
	drive := e.Drive(filePath)
	if drive != "" {
		b.WriteString(drive)
	}
	for _, folder := range e.Folders(filePath) {
		b.WriteString(folder)
		b.WriteByte('\\')
		p := b.String()
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			continue
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			return fmt.Errorf("can't create directories for path %s: %w", filePath, err)
		}
	}
	return nil
}

// --- unique path with in-process reservations ---------------------------------------------------

// UniquePath is PathHelpers.GenerateUniquePath (PathHelpers.cs:98-111) hardened for concurrency:
// the legacy loop (File.Exists || blacklist, " (2)" " (3)" …, extension preserved, ordinal
// case-sensitive blacklist comparison, directories never block) is evaluated under a mutex AND
// against an in-process reservation set, so 500 simultaneously prepared jobs in one process can
// never receive the same output slot. The chosen path is reserved before returning.
//
// Blacklist entries are compared verbatim (case-SENSITIVE `==`, C# string equality, docs/02
// § 5.2). Filesystem probing uses File.Exists semantics: a DIRECTORY with the same name does NOT
// force the counter.
func (e *Engine) UniquePath(path string, blacklist ...string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reserved == nil {
		e.reserved = map[string]bool{}
	}

	baseExtension := dotNetGetExtension(path)
	basePath := path[:len(path)-len(baseExtension)]
	index := 2
	for {
		if !fileExistsOnly(path) && !containsOrdinal(blacklist, path) && !e.reserved[path] {
			e.reserved[path] = true
			return path, nil
		}
		path = fmt.Sprintf("%s (%d)%s", basePath, index, baseExtension)
		index++
	}
}

// ReleaseReservation forgets a previously returned path (used on job failure/cancel cleanup).
func (e *Engine) ReleaseReservation(path string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.reserved, path)
}

// ResetReservations clears the whole reservation set (batch boundary in tests).
func (e *Engine) ResetReservations() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reserved = map[string]bool{}
}

// Reserved reports whether a path is currently reserved (read-only inspection for tests/UI).
func (e *Engine) Reserved(path string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reserved[path]
}

func containsOrdinal(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// fileExistsOnly reproduces System.IO.File.Exists: true for FILES only — directories return
// false (docs/02 § 5.2: "a directory with the same name does not block the path").
func fileExistsOnly(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// dotNetGetExtension reproduces System.IO.Path.GetExtension for the backslash world of this
// port: the suffix from the LAST dot inside the FILE NAME portion (after the last '\'), "" when
// the file name carries no dot. "archive.tar.gz" ⇒ ".gz" (backward scan hits the last dot),
// ".bashrc" ⇒ ".bashrc" (its only dot), "file." ⇒ ".".
func dotNetGetExtension(path string) string {
	name := path
	if i := strings.LastIndexByte(path, '\\'); i >= 0 {
		name = path[i+1:]
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

// --- CD drive and CDA track helpers -------------------------------------------------------------

// OnCD is PathHelpers.IsOnCDDrive (PathHelpers.cs:31-51): take the first drive-letter match,
// compare its letter with the machine's CD-ROM drives. No drive prefix ⇒ false; UNC ⇒ false.
// The legacy ordinal case-SENSITIVE letter comparison is preserved (GetDriveType is keyed by the
// exact letter). This gates ConversionFlags.CdDriveExtraction (docs/01 § 5.5).
func (e *Engine) OnCD(path string) bool {
	pathDriveLetter := e.DrivePrefix(path)
	if pathDriveLetter == "" {
		return false
	}
	return isCDDrive(pathDriveLetter[0])
}

// CDATrackNumber is PathHelpers.GetCDATrackNumber (PathHelpers.cs:53-58): first
// "X:\Track<digits>.cda" match, decimal parse of group 1. Legacy assumed a match (no match made
// int.Parse("") throw a FormatException) — the Go port returns that failure as an error instead.
func (e *Engine) CDATrackNumber(path string) (int, error) {
	m := cdaTrackNumberRegex.FindStringSubmatch(path)
	if m == nil {
		return 0, fmt.Errorf("input path %q is not a CDA track path", path)
	}
	n := 0
	for _, r := range m[1] {
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// Category is the pathutil face of domain.CategoryOf (docs/02 § 2.4 extension categories), kept
// here because GenerateOutputFilePath consumers in Worker B resolve categories through the same
// helper the template engine uses.
func Category(extension string) string { return domain.CategoryOf(extension) }
