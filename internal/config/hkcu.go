package config

import (
	"errors"
	"strings"
)

// hkcuDefaultSubkey is THIS app's own settings/paths key since the GConverter rebrand
// (Path + DisplayPresetIcons are written/read here). The legacy key
// `Software\FileConverter` (Installer/Product.wxs:168-172 wrote Path there; the legacy
// FileConverterExtension read it) is NEVER written by this program; cmd/shell-launcher may only
// READ its Path as a last-resort install locator. Tests override Options.HKCUSubkey.
const hkcuDefaultSubkey = `Software\GConverter`

// ErrRegistryUnsupported is returned by the HKCU accessors on non-Windows platforms (the shell
// integration itself is Windows-only; the store degrades gracefully).
var ErrRegistryUnsupported = errors.New("the Windows registry is not available on this platform")

// HKCUString reads a value from HKCU\<subkey> with the legacy `as string` nuance (open issue #6):
// the HKCU\Software\GConverter values are only ever consumed as strings; a missing key, a
// missing value, or a non-REG_SZ type all read as "absent" — never as an error. ok=false means
// absent; the caller substitutes its default exactly like `GetValue(name) as string` + null checks
// (FileConverterExtension/PathHelpers.cs:47-58, FileConverterExtension.cs:45-62).
func (s *Store) HKCUString(valueName string) (value string, ok bool, err error) {
	return hkcuGetString(s.opts.HKCUSubkey, valueName)
}

// SetHKCUString creates (if needed) the subkey and writes a REG_SZ value. This is an addition over
// the legacy app (nothing in the C# source wrote these values; the MSI wrote Path) and it is what
// lets Worker C's Register and the Settings UI persist state.
func (s *Store) SetHKCUString(valueName, value string) error {
	return hkcuSetString(s.opts.HKCUSubkey, valueName, value)
}

// InstallPath is the HKCU\Software\GConverter "Path" value (full path to the installed
// executable; the port writes it itself where the legacy MSI wrote into the old
// Software\FileConverter key). "", false when absent.
func (s *Store) InstallPath() (string, bool, error) {
	return s.HKCUString("Path")
}

// SetInstallPath writes the "Path" value (the Go port can register itself without a full MSI).
func (s *Store) SetInstallPath(path string) error {
	return s.SetHKCUString("Path", path)
}

// DisplayPresetIcons reproduces the extension property (FileConverterExtension.cs:45-62) with the
// PROGRESS open-issue #6 correction: a missing HKCU subkey is NOT the legacy exception path — it
// reads as false. Value absent, non-string, or unparseable ⇒ false. C# bool.TryParse trims and
// ignores case, which is reproduced here.
func (s *Store) DisplayPresetIcons() bool {
	raw, ok, err := s.HKCUString("DisplayPresetIcons")
	if err != nil {
		s.loge("Can't retrieve file converter registry entry.")
		return false
	}
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true":
		return true
	default:
		return false
	}
}

// SetDisplayPresetIcons is the writer the legacy codebase never had (Ambiguity 2, docs/02
// Appendix A): it persists the Settings-UI toggle as REG_SZ "True"/"False" — the exact spellings
// both the legacy reader (bool.TryParse) and DisplayPresetIcons() above accept.
func (s *Store) SetDisplayPresetIcons(on bool) error {
	v := "False"
	if on {
		v = "True"
	}
	return s.SetHKCUString("DisplayPresetIcons", v)
}

// ParseLegacyBool exposes the C# bool.TryParse semantics used above (exported for Worker C's
// shell-menu copy of the same rule).
func ParseLegacyBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true":
		return true
	default:
		return false
	}
}
