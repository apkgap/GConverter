// Package pathutil is the filename-template engine and path toolbox of GConverter — the Go port
// of File Converter 2.2.0 — the faithful re-implementation of
// Application/FileConverter/PathHelpers.cs (219 lines,
// docs/02 § 5) behind the frozen domain.TemplateAPI interface.
//
// It covers: all 24 token forms (21 fixed literals + (dN)/(DN) ancestor indexing + the
// (d:<format>) date family), case-sensitive ordinal replacement semantics, the
// GenerateUniquePath collision loop (with an in-process reservation list so parallel engine jobs
// never pick the same slot), IsPathValid verbatim regex parity (documented: NO reserved-name
// check, NO MAX_PATH check — same gaps as the legacy regex), CreateFolders, GetFileName/GetDrive/
// GetDirectories/GetExtensionCategory helpers, IsOnCDDrive (Windows GetDriveType) and
// GetCDATrackNumber.
//
// The completely different FileConverterExtension/PathHelpers.cs (a config-location resolver)
// lives in internal/config/store.go per docs/02 § 5.7 — there is no duplicate template engine.
package pathutil
