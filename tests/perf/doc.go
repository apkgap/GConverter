// Package perf holds the real A/B benchmark harness comparing GConverter (this port)
// against the ORIGINAL File Converter 2.2.0 installed at
// "C:\Program Files\File Converter\FileConverter.exe" (docs/PERF_AB_REPORT.md).
//
// Everything here is gated: the tests skip unless FC_AB=1, so `go test ./...` stays fast
// and side-effect free (the suites launch REAL GUI processes and kill the measured tree).
// Dataset roots live under %TEMP% with Thai + spaces + parentheses names; ours runs are
// isolated via a redirected %LOCALAPPDATA% so the user's real Settings.user.xml is only
// ever READ (SHA-256 guard, asserted unchanged); the original app cannot be redirected
// (.NET SHGetFolderPath ignores the environment) and therefore runs against its installed
// user settings — exactly what a real user gets.
package perf
