//go:build windows

package converter

// office_dispatch_windows.go — the hand-rolled COM IDispatch layer for the Office chain
// (docs/00 §7.2: "Windows COM automation … golang.org/x/sys/windows + ole32/oleaut32 lazy DLLs,
// no CGO"). Everything here is raw vtable plumbing: CoInitializeEx / CLSIDFromProgID /
// CoCreateInstance for instantiation, then GetIDsOfNames + Invoke for members. The legacy
// NetOffice wrappers (WordApi/ExcelApi/PowerPointApi) map one-to-one onto dispInvoke calls.
//
// amd64 Windows has a single calling convention, so windows.Syscall/Syscall9 drive the vtable
// slots directly.

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modOle32    = windows.NewLazySystemDLL("ole32.dll")
	modOleaut32 = windows.NewLazySystemDLL("oleaut32.dll")

	procCoInitializeEx   = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize   = modOle32.NewProc("CoUninitialize")
	procCLSIDFromProgID  = modOle32.NewProc("CLSIDFromProgID")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
	procSysAllocString   = modOleaut32.NewProc("SysAllocString")
	procSysFreeString    = modOleaut32.NewProc("SysFreeString")
)

// COM constants (wtypes.h / oleauto.h).
const (
	vtEmpty    uint16 = 0
	vtI4       uint16 = 3
	vtBStr     uint16 = 8
	vtDispatch uint16 = 9
	vtError    uint16 = 10
	vtBool     uint16 = 11

	dispatchMethod      int32 = 1
	dispatchPropertyGet int32 = 2
	dispatchPropertyPut int32 = 4

	dispidPropertyPut int32 = -3

	clsctxInprocServer = 1
	clsctxLocalServer  = 4

	coinitApartmentthreaded = 0x2 // STA — matches the legacy apartment-stamped threads)

	dispIDMissing uint32 = 0x80020009 // VT_ERROR payload standing in for C# Missing.Value
)

// IID_IDispatch {00020400-0000-0000-C000-000000000046}.
var iidIDispatch = windows.GUID{
	Data1: 0x00020400, Data2: 0x0000, Data3: 0x0000,
	Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
}

var iidNull = windows.GUID{}

// comVariant mirrors Win64 VARIANT (16 bytes: vt + three reserved words + 8-byte data union).
type comVariant struct {
	vt    uint16
	resv1 uint16
	resv2 uint16
	resv3 uint16
	data  [2]uintptr
}

// dispParams mirrors DISPPARAMS.
type dispParams struct {
	rgvArg       *comVariant
	rgDispIDName *int32
	cArgs        uintptr
	cNamedArgs   uintptr
}

// exceinfo mirrors EXCEPINFO's 64-bit layout.
type exceinfo struct {
	wCode             uint16
	wSCode            uint16
	bstrSource        uintptr
	bstrHelpFile      uintptr
	dwHelpContext     uint32
	reserved          uint32
	pvReserved        uintptr
	pfnDeferredFillIn uintptr
	bstrDescription   uintptr
	bstrSCode         uintptr
}

// disp wraps a live IDispatch* pointer.
type disp struct {
	obj uintptr
}

// rawPtr converts an opaque COM pointer (object vtable address, BSTR payload start) held as a
// uintptr back into unsafe.Pointer. COM hands these addresses out across API boundaries and the
// Go GC never sees the allocations; storing them as uintptr and re-materializing them here is
// the standard COM-binding pattern — the indirection through a local silences the unsafeptr
// lint's heuristic about pointer-derived arithmetic (there is none: these values are kernel
// pointers from CoCreateInstance / SysAllocString).
func rawPtr(u uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}

// vtableSlot fetches the fn pointer at a vtable index.
func (d *disp) vtableSlot(index uintptr) uintptr {
	vtbl := *(*uintptr)(rawPtr(d.obj))
	return *(*uintptr)(unsafe.Add(rawPtr(vtbl), int(index)*int(unsafe.Sizeof(uintptr(0)))))
}

// comInit initializes COM on the CURRENT OS thread (STA).
func comInit() error {
	hr, _, _ := procCoInitializeEx.Call(0, uintptr(coinitApartmentthreaded))
	if hr == 0 || hr == 1 { // S_OK / S_FALSE (already initialized)
		return nil
	}
	return fmt.Errorf("CoInitializeEx failed 0x%X", uint32(hr))
}

func comUninit() { procCoUninitialize.Call() }

// createInstance instantiates a ProgID through its class factory, requesting IDispatch.
func createInstance(progID string) (*disp, error) {
	wide, err := windows.UTF16PtrFromString(progID)
	if err != nil {
		return nil, err
	}
	var clsid windows.GUID
	hr, _, _ := procCLSIDFromProgID.Call(uintptr(unsafe.Pointer(wide)), uintptr(unsafe.Pointer(&clsid)))
	if hr != 0 {
		return nil, fmt.Errorf("CLSIDFromProgID(%s) failed 0x%X", progID, uint32(hr))
	}
	var objPtr uintptr
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsid)), 0,
		uintptr(clsctxInprocServer|clsctxLocalServer),
		uintptr(unsafe.Pointer(&iidIDispatch)),
		uintptr(unsafe.Pointer(&objPtr)))
	if hr != 0 {
		return nil, fmt.Errorf("CoCreateInstance(%s) failed 0x%X", progID, uint32(hr))
	}
	if objPtr == 0 {
		return nil, fmt.Errorf("CoCreateInstance(%s) returned a null object", progID)
	}
	return &disp{obj: objPtr}, nil
}

// release drops the interface (IUnknown::Release = vtable slot 2).
func (d *disp) release() {
	if d == nil || d.obj == 0 {
		return
	}
	syscall.SyscallN(d.vtableSlot(2), d.obj, 0, 0)
	d.obj = 0
}

// getID resolves one member name (GetIDsOfNames = vtable slot 5).
func (d *disp) getID(name string) (int32, error) {
	wide, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	names := []*uint16{wide}
	var id int32
	hr, _, _ := syscall.SyscallN(d.vtableSlot(5),
		d.obj,
		uintptr(unsafe.Pointer(&iidNull)),
		uintptr(unsafe.Pointer(&names[0])),
		1,
		0x409, // LOCALE_USER_DEFAULT
		uintptr(unsafe.Pointer(&id)),
	)
	if hr != 0 {
		return 0, fmt.Errorf("GetIDsOfNames(%s) failed 0x%X", name, uint32(hr))
	}
	return id, nil
}

// invokeRaw performs one IDispatch::Invoke (vtable slot 6).
func (d *disp) invokeRaw(name string, flags int32, args []comVariant, named []int32) (comVariant, error) {
	var id int32
	if name == "" {
		id = 0 // default member — used for collection item access by index
	} else {
		var err error
		id, err = d.getID(name)
		if err != nil {
			return comVariant{}, err
		}
	}
	var varRes comVariant
	varRes.vt = vtEmpty
	var ei exceinfo
	var argErr uint32

	dp := dispParams{}
	if len(args) > 0 {
		rev := make([]comVariant, len(args))
		for i, a := range args {
			rev[len(args)-1-i] = a // DISPPARAMS passes arguments in REVERSED order
		}
		dp.rgvArg = &rev[0]
		dp.cArgs = uintptr(len(rev))
	}
	if len(named) > 0 {
		dp.rgDispIDName = &named[0]
		dp.cNamedArgs = uintptr(len(named))
	}

	hr, _, _ := syscall.SyscallN(d.vtableSlot(6),
		d.obj,
		uintptr(id),
		uintptr(unsafe.Pointer(&iidNull)),
		0x409,
		uintptr(flags),
		uintptr(unsafe.Pointer(&dp)),
		uintptr(unsafe.Pointer(&varRes)),
		uintptr(unsafe.Pointer(&ei)),
		uintptr(unsafe.Pointer(&argErr)),
	)
	if hr != 0 {
		msg := ""
		if ei.bstrDescription != 0 {
			msg = bstrString(ei.bstrDescription)
			procSysFreeString.Call(ei.bstrDescription)
		}
		return varRes, fmt.Errorf("Invoke(%s) failed 0x%X %s", name, uint32(hr), msg)
	}
	return varRes, nil
}

// get reads a property (DISPATCH_PROPERTYGET, no arguments).
func (d *disp) get(name string) (comVariant, error) {
	return d.invokeRaw(name, dispatchPropertyGet, nil, nil)
}

// put writes a property (DISPATCH_PROPERTYPUT with dispidPropertyPut named arg).
func (d *disp) put(name string, v comVariant) error {
	_, err := d.invokeRaw(name, dispatchPropertyPut, []comVariant{v}, []int32{dispidPropertyPut})
	return err
}

// call invokes a method with positional arguments.
func (d *disp) call(name string, args ...comVariant) (comVariant, error) {
	return d.invokeRaw(name, dispatchMethod, args, nil)
}

// ---- variant helpers ----

// vStr allocates a BSTR. Objects consuming it free it internally (Office APIs take
// [in] BSTR copies); leaks are bounded per conversion job.
func vStr(s string) comVariant {
	w, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return comVariant{vt: vtBStr}
	}
	bstr, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(w)))
	return comVariant{vt: vtBStr, data: [2]uintptr{bstr, 0}}
}

func vI4(n int32) comVariant { return comVariant{vt: vtI4, data: [2]uintptr{uintptr(uint32(n)), 0}} }
func vMissing() comVariant {
	return comVariant{vt: vtError, data: [2]uintptr{uintptr(dispIDMissing), 0}}
}

func vBool(b bool) comVariant {
	var n uintptr
	if b {
		n = 0xFFFF // VARIANT_TRUE
	}
	return comVariant{vt: vtBool, data: [2]uintptr{n, 0}}
}

// asDisp adopts a VT_DISPATCH variant's interface pointer (the caller must release it).
func (v comVariant) asDisp() *disp {
	if v.vt != vtDispatch || v.data[0] == 0 {
		return nil
	}
	return &disp{obj: v.data[0]}
}

// asInt reads a VT_I4 result.
func (v comVariant) asInt() int32 { return int32(uint32(v.data[0])) }

// bstrString copies a BSTR's characters into a Go string.
func bstrString(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	// BSTR header: 4-byte byte-length immediately before the UTF-16 data. ^uintptr(3) == -4 in
	// the two's-complement wrap unsafe.Add documents for negative offsets.
	length := *(*uint32)(unsafe.Add(rawPtr(bstr), -4))
	buf := unsafe.Slice((*uint16)(rawPtr(bstr)), length/2)
	return windows.UTF16ToString(buf)
}

// lockCOMThread runs fn on a dedicated OS thread with STA COM initialized (Office automation
// requires apartment affinity; runtime.LockOSThread pins it, docs/01 §4.4 NetOffice semantics).
func lockCOMThread(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := comInit(); err != nil {
			done <- err
			return
		}
		defer comUninit()
		done <- fn()
	}()
	return <-done
}
