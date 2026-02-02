//go:build esx

package runtime

import "unsafe"

// This is exported via linkname to assembly in runtime/cgo.
//
//go:linkname _cgo_sigaction _cgo_sigaction
var _cgo_sigaction unsafe.Pointer

