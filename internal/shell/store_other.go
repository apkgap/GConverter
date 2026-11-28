//go:build !windows

package shell

import "errors"

// The registry installer is Windows-only (this is a Windows shell product). The package still
// builds elsewhere so verbs.go / entries.go / the in-memory Store tests run anywhere; every
// real-hive operation fails fast with the platform error.

func defaultStoreBase() string { return "Software" }

// processIsAdmin: no Windows token semantics off-windows.
func processIsAdmin() bool { return false }

type unsupportedStore struct{}

// NewRegistryStore refuses on unsupported platforms.
func NewRegistryStore(_ string) (Store, error) { return &unsupportedStore{}, nil }

// NewRegistryStoreAt mirrors NewRegistryStore for test wiring symmetry.
func NewRegistryStoreAt(_ string) (Store, error) { return &unsupportedStore{}, nil }

var errPlatform = errors.New("shell registry store requires windows")

func (unsupportedStore) Ensure(Root, string) error { return errPlatform }
func (unsupportedStore) SetString(Root, string, string, string) error {
	return errPlatform
}
func (unsupportedStore) SetDWORD(Root, string, string, uint32) error {
	return errPlatform
}
func notifyExplorerMenuChanged(Store)                                  {}
func processEnsureMultiSelectLimit(Store)                              {}
func (unsupportedStore) GetString(Root, string, string) (string, bool) { return "", false }
func (unsupportedStore) Has(Root, string) bool                         { return false }
func (unsupportedStore) SubKeys(Root, string) []string                 { return nil }
func (unsupportedStore) ValueNames(Root, string) []string              { return nil }
func (unsupportedStore) DeleteTree(Root, string) error                 { return errPlatform }
func (unsupportedStore) DeleteValue(Root, string, string) error        { return errPlatform }
func (unsupportedStore) MachineAvailable() bool                        { return false }
