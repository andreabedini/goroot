//go:build esx

package runtime

import (
	"internal/goarch"
	"unsafe"
)

func initSecureMode() {
	secureMode = true
}

func isSecureMode() bool {
	return secureMode
}

var secureMode bool

const (
	_AT_PAGESZ = 6
	_AT_SECURE = 23
)

func sysargs(argc int32, argv **byte) {
	n := argc + 1
	for ; *(*uintptr)(unsafe.Pointer(uintptr(unsafe.Pointer(argv)) + uintptr(n)*goarch.PtrSize)) != 0; n++ {
	}
	n++
	auxvp := (*[1 << 28]uintptr)(unsafe.Pointer(uintptr(unsafe.Pointer(argv)) + uintptr(n)*goarch.PtrSize))
	for i := 0; auxvp[i] != 0; i += 2 {
		tag, val := auxvp[i], auxvp[i+1]
		switch tag {
		case _AT_PAGESZ:
			physPageSize = val
		case _AT_SECURE:
			secureMode = val == 1
		}
	}
}
