package docxpdf

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func reserve(size int) ([]byte, error) {
	at, err := windows.VirtualAlloc(0, uintptr(size), windows.MEM_RESERVE, windows.PAGE_NOACCESS)
	if err != nil {
		return nil, err
	}
	return unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&at))), size), nil
}

func commit(room []byte) error {
	_, err := windows.VirtualAlloc(uintptr(unsafe.Pointer(&room[0])), uintptr(len(room)), windows.MEM_COMMIT, windows.PAGE_READWRITE)
	return err
}

func release(room []byte) {
	_ = windows.VirtualFree(uintptr(unsafe.Pointer(&room[0])), 0, windows.MEM_RELEASE)
}

// ours needs no test here: each user's cache folder is closed to the others.
func ours(string) bool { return true }

// block is for Android, see compile.
func block(int) {}
