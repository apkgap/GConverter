package shell

import (
	"errors"
	"fmt"
	"strings"
)

// Root selects which registry hive family a write targets.
type Root int

const (
	// User = HKCU (always available, no elevation needed).
	User Root = iota
	// Machine = HKLM (only touched when the process is elevated).
	Machine
)

func (r Root) String() string {
	if r == Machine {
		return "HKLM"
	}
	return "HKCU"
}

// Store is the minimal registry surface the installer needs. Two implementations exist:
// registryStore (real HKCU/HKLM via golang.org/x/sys/windows/registry, Windows only) and
// memStore (in-memory, used by the verb-tree and uninstall tests, and as the dry-run backend).
type Store interface {
	// Ensure creates the key if missing.
	Ensure(root Root, rel string) error
	// SetString creates/opens the key and writes a REG_SZ value ("(Default)" when name == "").
	SetString(root Root, rel, name, value string) error
	// SetDWORD creates/opens the key and writes a REG_DWORD value.
	SetDWORD(root Root, rel, name string, value uint32) error
	// GetString returns the value and whether it was present.
	GetString(root Root, rel, name string) (string, bool)
	// Has reports key existence.
	Has(root Root, rel string) bool
	// SubKeys lists child key names.
	SubKeys(root Root, rel string) []string
	// ValueNames lists value names of a key.
	ValueNames(root Root, rel string) []string
	// DeleteTree removes a key and everything below it.
	DeleteTree(root Root, rel string) error
	// DeleteValue removes one value.
	DeleteValue(root Root, rel, name string) error
	// MachineAvailable reports whether HKLM writes are possible (elevated process).
	MachineAvailable() bool
}

// ErrNotRegistered is returned by operations that require an existing registration.
var ErrNotRegistered = errors.New("shell context menu is not registered")

// WriteError marks failures of the registry write itself — the class of error that corresponds
// to the legacy coded 0x05 regasm site (Helpers.cs:136/168). ipc.IsRegistryWriteError detects it
// through the IsRegistryWrite marker, so internal/shell never imports internal/ipc (sibling
// worker packages stay decoupled; both are joined at the app boundary).
type WriteError struct {
	Inner error
	Op    string
	Path  string
}

func (e *WriteError) Error() string {
	return fmt.Sprintf("registry %s failed for %s: %v", e.Op, e.Path, e.Inner)
}

func (e *WriteError) Unwrap() error { return e.Inner }

// IsRegistryWrite satisfies ipc.RegistryWriteMarker.
func (e *WriteError) IsRegistryWrite() bool { return true }

// PreconditionError covers the legacy UNCODED LogError paths of Helpers.RegisterShellExtension
// ("needs administrator privileges", "does not exists") — they surface to the caller but never
// touch FirstErrorCode.
type PreconditionError struct{ Msg string }

func (e *PreconditionError) Error() string { return e.Msg }

// newWriteError wraps a store failure as a coded-0x05-class error.
func newWriteError(op, path string, err error) error {
	if err == nil {
		return nil
	}
	return &WriteError{Inner: err, Op: op, Path: path}
}

// ---------------------------------------------------------------------------
// path safety — the installer may only ever write/delete UNDER its owned roots
// ---------------------------------------------------------------------------

// assertManagedPath is the write guard: refuse to create or set (DeleteValue falls under the same
// strict rule) anything outside the exact subtrees this installer owns:
//
//	Classes\<RootClass>\shell\GConverter               (+ anything below it)
//	GConverter                                         (the app Path-value key, values only)
//
// Deletions additionally accept the PRE-rebrand Classes\<RootClass>\shell\FileConverter verb tree
// (assertManagedDeletionPath) — nothing else. The legacy app key, COM CLSIDs and shellex handler
// keys stay permanently out of reach.
func assertManagedPath(rel string) error {
	return assertPathShape(rel, false)
}

// assertManagedDeletionPath is Unregister's guard: the owned write shapes plus the legacy
// shell\FileConverter VERB tree (migration courtesy cleanup of this app's own pre-rebrand
// registration — callers must still prove the tree references our binaries before deleting it).
func assertManagedDeletionPath(rel string) error {
	return assertPathShape(rel, true)
}

func assertPathShape(rel string, legacyMenuOK bool) error {
	rel = strings.TrimSuffix(rel, "\\")
	if rel == "" {
		return fmt.Errorf("refusing to operate on the store base itself")
	}
	parts := strings.Split(rel, "\\")
	if len(parts) >= 4 && strings.EqualFold(parts[0], "Classes") {
		class := parts[1]
		managed := false
		for _, c := range RootClasses {
			if c == class && strings.EqualFold(parts[2], "shell") {
				if strings.EqualFold(parts[3], MenuKeyName) {
					managed = true
				} else if legacyMenuOK && strings.EqualFold(parts[3], LegacyMenuKeyName) {
					managed = true
				}
			}
		}
		if managed {
			return nil
		}
	}
	if strings.EqualFold(rel, appKeyRel()) {
		return nil
	}
	return fmt.Errorf("path %q is outside the GConverter shell-managed subtree", rel)
}

// managedClassRoots lists the three class roots for one pass.
func managedClassRoots() []string {
	out := make([]string, 0, len(RootClasses))
	for _, c := range RootClasses {
		out = append(out, classRootRel(c))
	}
	return out
}

// ---------------------------------------------------------------------------
// in-memory store (dry runs + tests)
// ---------------------------------------------------------------------------

type memStore struct {
	keys    map[string]map[string]string // fullKey(root|rel, normalised) -> values
	machine bool
}

// NewMemStore returns an empty in-memory Store for dry runs and unit tests.
func NewMemStore() Store {
	return &memStore{keys: map[string]map[string]string{}, machine: true}
}

// NewUserOnlyMemStore returns an in-memory Store whose HKLM is unavailable (non-elevated run).
func NewUserOnlyMemStore() Store {
	return &memStore{keys: map[string]map[string]string{}, machine: false}
}

func memFull(root Root, rel string) string {
	rel = strings.TrimSuffix(rel, "\\")
	prefix := "HKCU\\"
	if root == Machine {
		prefix = "HKLM\\"
	}
	return prefix + strings.ToLower(rel)
}

// ensureAncestors materialises the parent-key entries for rel, mirroring the real registry
// where creating a deep key implicitly creates every intermediate key. Without it, Has/SubKeys
// on the mem store would disagree with the live hive for cascades written as leaf entries
// (e.g. root\shell existing only as a path prefix), and probes like IsRegistered would see
// nothing.
func (m *memStore) ensureAncestors(root Root, rel string) {
	parts := strings.Split(memFull(root, rel), "\\")
	for i := 2; i < len(parts); i++ { // parts[0] is the hive prefix (hkcu/hklm)
		anc := strings.Join(parts[:i], "\\")
		if m.keys[anc] == nil {
			m.keys[anc] = map[string]string{}
		}
	}
}

func (m *memStore) Ensure(root Root, rel string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	m.ensureAncestors(root, rel)
	full := memFull(root, rel)
	if m.keys[full] == nil {
		m.keys[full] = map[string]string{}
	}
	return nil
}

func (m *memStore) SetString(root Root, rel, name, value string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	if root == Machine && !m.machine {
		return &WriteError{Inner: errors.New("HKLM not available"), Op: "set", Path: rel}
	}
	m.ensureAncestors(root, rel)
	full := memFull(root, rel)
	if m.keys[full] == nil {
		m.keys[full] = map[string]string{}
	}
	m.keys[full][name] = value
	return nil
}

func (m *memStore) SetDWORD(root Root, rel, name string, value uint32) error {
	return m.SetString(root, rel, name, fmt.Sprintf("dword:%08x", value))
}

func (m *memStore) GetString(root Root, rel, name string) (string, bool) {
	v, ok := m.keys[memFull(root, rel)][name]
	return v, ok
}

func (m *memStore) Has(root Root, rel string) bool {
	_, ok := m.keys[memFull(root, rel)]
	return ok
}

func (m *memStore) SubKeys(root Root, rel string) []string {
	prefix := memFull(root, rel) + "\\"
	var out []string
	for k := range m.keys {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if !strings.Contains(rest, "\\") {
				out = append(out, rest)
			}
		}
	}
	return out
}

func (m *memStore) ValueNames(root Root, rel string) []string {
	var out []string
	for n := range m.keys[memFull(root, rel)] {
		out = append(out, n)
	}
	return out
}

func (m *memStore) DeleteTree(root Root, rel string) error {
	if err := assertManagedDeletionPath(rel); err != nil {
		return err
	}
	prefix := memFull(root, rel)
	for k := range m.keys {
		if k == prefix || strings.HasPrefix(k, prefix+"\\") {
			delete(m.keys, k)
		}
	}
	return nil
}

func (m *memStore) DeleteValue(root Root, rel, name string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	delete(m.keys[memFull(root, rel)], name)
	return nil
}

func (m *memStore) MachineAvailable() bool { return m.machine }

// Dump renders "ROOT\rel|name=value" lines (sorted-ish, stable) for assertions/debugging.
func (m *memStore) Dump() []string {
	var out []string
	for k, vals := range m.keys {
		for n, v := range vals {
			out = append(out, fmt.Sprintf("%s|%s=%s", k, n, v))
		}
	}
	return out
}
