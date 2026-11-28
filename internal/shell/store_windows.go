//go:build windows

package shell

import (
	"errors"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// defaultStoreBase is the production registry base: all installer paths hang below
// HKCU\Software (per-user HKEX = the Software\Classes view of HKCR) and HKLM\Software.
func defaultStoreBase() string { return "Software" }

// registryStore implements Store over golang.org/x/sys/windows/registry.
type registryStore struct {
	base    string
	hklmOK  bool
	hklmErr error
}

var shChangeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

func notifyExplorerMenuChanged(store Store) {
	reg, ok := store.(*registryStore)
	if !ok || reg.base != defaultStoreBase() {
		return
	}
	const (
		shcneAssocChanged = 0x08000000
		shcnfFlushNoWait  = 0x2000
	)
	shChangeNotify.Call(shcneAssocChanged, shcnfFlushNoWait, 0, 0)
}

// NewRegistryStore opens the hive handles. HKLM is probed with KEY_ALL_ACCESS: opening it
// non-elevated fails (UAC write-filter), which is exactly the MachineAvailable() gate that makes
// the installer write machine-wide cascade ONLY when elevated (docs/03 § 1.2 admin path).
func NewRegistryStore(base string) (Store, error) {
	if base == "" {
		return nil, errors.New("shell: empty registry base")
	}
	s := &registryStore{base: base}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, base, registry.ALL_ACCESS)
	if err != nil {
		s.hklmOK = false
		s.hklmErr = err
	} else {
		s.hklmOK = true
		_ = key.Close()
	}
	return s, nil
}

// NewRegistryStoreAt builds a test store rooted at a TEMP key below HKCU (e.g.
// "Software\\file-converter-go-tests\\run-42"). HKLM stays unavailable so machine-side behaviour
// is exercised through the in-memory store instead of the real machine hive.
func NewRegistryStoreAt(base string) (Store, error) {
	s, err := NewRegistryStore(base)
	if err != nil {
		return nil, err
	}
	rs := s.(*registryStore)
	rs.hklmOK = false
	rs.hklmErr = errors.New("disabled for test root")
	return rs, nil
}

func (s *registryStore) MachineAvailable() bool { return s.hklmOK }

func (s *registryStore) open(root registry.Key, rel string, access uint32) (registry.Key, error) {
	return registry.OpenKey(root, s.base+`\`+rel, access)
}

func (s *registryStore) create(root registry.Key, rel string) (registry.Key, error) {
	k, _, err := registry.CreateKey(root, s.base+`\`+rel, registry.ALL_ACCESS|registry.WOW64_64KEY)
	return k, err
}

func (s *registryStore) rootKey(root Root) (registry.Key, error) {
	if root == Machine {
		if !s.hklmOK {
			return 0, &WriteError{Inner: s.hklmErr, Op: "open-hklm", Path: s.base}
		}
		return registry.LOCAL_MACHINE, nil
	}
	return registry.CURRENT_USER, nil
}

func (s *registryStore) Ensure(root Root, rel string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	rk, err := s.rootKey(root)
	if err != nil {
		return err
	}
	k, err := s.create(rk, rel)
	if err != nil {
		return &WriteError{Inner: err, Op: "create", Path: rel}
	}
	return k.Close()
}

func (s *registryStore) SetString(root Root, rel, name, value string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	rk, err := s.rootKey(root)
	if err != nil {
		return err
	}
	k, err := s.create(rk, rel)
	if err != nil {
		return &WriteError{Inner: err, Op: "create", Path: rel}
	}
	defer k.Close()
	if err := k.SetStringValue(name, value); err != nil {
		return &WriteError{Inner: err, Op: "set", Path: rel + "\\" + name}
	}
	return nil
}

func (s *registryStore) SetDWORD(root Root, rel, name string, value uint32) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	rk, err := s.rootKey(root)
	if err != nil {
		return err
	}
	k, err := s.create(rk, rel)
	if err != nil {
		return &WriteError{Inner: err, Op: "create", Path: rel}
	}
	defer k.Close()
	if err := k.SetDWordValue(name, value); err != nil {
		return &WriteError{Inner: err, Op: "set-dword", Path: rel + "\\" + name}
	}
	return nil
}

// processEnsureMultiSelectLimit raises Windows Explorer's 15-file context-menu suppression cap
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\MultipleInvokePromptMinimum) to 4096
// ONLY when operating against the real production user hive (never during isolated test runs).
func processEnsureMultiSelectLimit(store Store) {
	rs, ok := store.(*registryStore)
	if !ok || rs.base != defaultStoreBase() {
		return
	}
	const explorerKey = `Software\Microsoft\Windows\CurrentVersion\Explorer`
	const valueName = "MultipleInvokePromptMinimum"
	const targetMin = uint64(4096)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, explorerKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if cur, _, gerr := k.GetIntegerValue(valueName); gerr == nil && cur >= targetMin {
		return
	}
	_ = k.SetDWordValue(valueName, uint32(targetMin))
}

func (s *registryStore) GetString(root Root, rel, name string) (string, bool) {
	rk, err := s.rootKey(root)
	if err != nil {
		return "", false
	}
	k, err := s.open(rk, rel, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return "", false
	}
	return v, true
}

func (s *registryStore) Has(root Root, rel string) bool {
	rk, err := s.rootKey(root)
	if err != nil {
		return false
	}
	k, err := s.open(rk, rel, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

func (s *registryStore) SubKeys(root Root, rel string) []string {
	rk, err := s.rootKey(root)
	if err != nil {
		return nil
	}
	k, err := s.open(rk, rel, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	return names
}

func (s *registryStore) ValueNames(root Root, rel string) []string {
	rk, err := s.rootKey(root)
	if err != nil {
		return nil
	}
	k, err := s.open(rk, rel, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	return names
}

func (s *registryStore) DeleteTree(root Root, rel string) error {
	if err := assertManagedDeletionPath(rel); err != nil {
		return err
	}
	rk, err := s.rootKey(root)
	if err != nil {
		return err
	}
	base, err := registry.OpenKey(rk, s.base, registry.ALL_ACCESS)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil // nothing registered under our base at all
		}
		return &WriteError{Inner: err, Op: "open-base", Path: s.base}
	}
	defer base.Close()
	// RegDeleteKey on a key WITH subkeys is not reliably transitive (this machine answered
	// ERROR_ACCESS_DENIED for the \shell\GConverter cascade), so delete children
	// depth-first ourselves.
	if err := deleteTreeRecursive(base, rel); err != nil {
		return &WriteError{Inner: err, Op: "delete-tree", Path: rel}
	}
	return nil
}

// deleteTreeRecursive removes rel and everything below it under parent.
func deleteTreeRecursive(parent registry.Key, rel string) error {
	child, err := registry.OpenKey(parent, rel, registry.ALL_ACCESS)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	names, err := child.ReadSubKeyNames(-1)
	if err != nil {
		child.Close()
		return err
	}
	for _, n := range names {
		if err := deleteTreeRecursive(child, n); err != nil {
			child.Close()
			return err
		}
	}
	child.Close()
	if err := registry.DeleteKey(parent, rel); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (s *registryStore) DeleteValue(root Root, rel, name string) error {
	if err := assertManagedPath(rel); err != nil {
		return err
	}
	rk, err := s.rootKey(root)
	if err != nil {
		return err
	}
	k, err := s.open(rk, rel, registry.ALL_ACCESS|registry.WOW64_64KEY)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return &WriteError{Inner: err, Op: "open", Path: rel}
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return &WriteError{Inner: err, Op: "delete-value", Path: rel + "\\" + name}
	}
	return nil
}

// processIsAdmin reproduces WindowsPrincipal.IsInRole(Administrator) for the current token:
// built-in Administrators alias SID (NT Authority, RID 0x220) membership via x/sys/windows.
func processIsAdmin() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	auth := windows.SECURITY_NT_AUTHORITY // copy: AllocateAndInitializeSid needs an address
	var admins *windows.SID
	if err := windows.AllocateAndInitializeSid(&auth, 2,
		windows.DOMAIN_ALIAS_RID_ADMINS, 0, 0, 0, 0, 0, 0, 0, &admins); err != nil {
		return false
	}
	defer windows.FreeSid(admins)
	ok, err := token.IsMember(admins)
	return err == nil && ok
}
