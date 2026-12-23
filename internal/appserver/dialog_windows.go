//go:build windows

package appserver

import (
	"errors"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errDialogUnavailable = errors.New("native dialog unavailable")

var (
	comdlg32                  = windows.NewLazySystemDLL("comdlg32.dll")
	procGetSaveFileNameW      = comdlg32.NewProc("GetSaveFileNameW")
	procCommDlgExtendedError  = comdlg32.NewProc("CommDlgExtendedError")
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	procSHBrowseForFolderW    = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW  = shell32.NewProc("SHGetPathFromIDListW")
	ole32                     = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx        = ole32.NewProc("CoInitializeEx")
	procCoUninitialize        = ole32.NewProc("CoUninitialize")
	procCoTaskMemFree         = ole32.NewProc("CoTaskMemFree")
)

const (
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800

	bifReturnOnlyFSDirs = 0x00000001
	bifNewDialogStyle   = 0x00000040
	bifEditBox          = 0x00000010

	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
)

// openFileNameW matches the Win32 OPENFILENAMEW layout on 64-bit Windows.
type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

// browseInfoW matches the Win32 BROWSEINFOW layout on 64-bit Windows.
type browseInfoW struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

// encodeDoubleNullFilter formats a Win32 filter string ("Label\0*.ext\0\0").
func encodeDoubleNullFilter(label, pattern string) []uint16 {
	var out []uint16
	out = append(out, utf16.Encode([]rune(label))...)
	out = append(out, 0)
	out = append(out, utf16.Encode([]rune(pattern))...)
	out = append(out, 0, 0)
	return out
}

// SaveFileDialog opens the native Windows Save As dialog and returns the selected path.
func SaveFileDialog(defaultName, filterLabel, filterPattern string) (string, bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	fileBuf := make([]uint16, 1024)
	def := utf16.Encode([]rune(defaultName))
	if len(def) >= len(fileBuf) {
		def = def[:len(fileBuf)-1]
	}
	copy(fileBuf, def)

	filter := encodeDoubleNullFilter(filterLabel, filterPattern)
	title, _ := syscall.UTF16PtrFromString("Export Conversation")

	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		lpstrFilter: &filter[0],
		nFilterIndex: 1,
		lpstrFile:   &fileBuf[0],
		nMaxFile:    uint32(len(fileBuf)),
		lpstrTitle:  title,
		flags:       ofnOverwritePrompt | ofnPathMustExist | ofnNoChangeDir,
	}

	ret, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		code, _, _ := procCommDlgExtendedError.Call()
		if code == 0 {
			return "", true, nil
		}
		return "", false, errDialogUnavailable
	}
	return syscall.UTF16ToString(fileBuf), false, nil
}

// PickFolderDialog opens the native Windows folder browser dialog.
func PickFolderDialog(title string) (string, bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	displayBuf := make([]uint16, windows.MAX_PATH)
	titlePtr, _ := syscall.UTF16PtrFromString(title)

	bi := browseInfoW{
		pszDisplayName: &displayBuf[0],
		lpszTitle:      titlePtr,
		ulFlags:        bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox,
	}

	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", true, nil
	}
	defer procCoTaskMemFree.Call(pidl)

	pathBuf := make([]uint16, 1024)
	ok, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
	if ok == 0 {
		return "", false, errDialogUnavailable
	}
	return syscall.UTF16ToString(pathBuf), false, nil
}
