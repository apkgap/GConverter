//go:build !windows

package main

// Development-time fallbacks (the shipping target is windows/amd64; the root build gate for this
// deliverable runs on Windows). The locale probe reports "unknown" so detection settles on "en",
// and Office is assumed present so the extension matrix carries no false error strings.

func systemLocaleName() string { return "" }

func officeInstalled(_ string) bool { return true }
