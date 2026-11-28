//go:build !windows

package config

// The HKCU store is a Windows-only concept; on other platforms every read reports "absent" and
// every write reports ErrRegistryUnsupported so the Settings UI can degrade instead of crash.
// (The production target of this port is Windows; the stub exists so go vet/test stay
// cross-platform, matching the port's CGO_ENABLED=0 rule.)

func hkcuGetString(subkey, value string) (string, bool, error) {
	return "", false, nil
}

func hkcuSetString(subkey, value, data string) error {
	return ErrRegistryUnsupported
}

func hkcuDeleteSubkey(subkey string) error {
	return nil
}
