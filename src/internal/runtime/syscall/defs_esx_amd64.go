// Copyright 2022 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syscall

const (
	SYS_CLOSE    = 3
	SYS_MPROTECT = 10
	SYS_FCNTL    = 72
	SYS_PRCTL    = 157
	// ESX doesn't support epoll, so we skip epoll syscall numbers
	SYS_EVENTFD2 = 290
	SYS_OPENAT   = 257
	SYS_PREAD64  = 17
	SYS_READ     = 0

	EFD_NONBLOCK = 0x800

	O_LARGEFILE = 0x0
)

// EpollEvent is not used on ESX, but we need to define it
// to satisfy imports that reference it.
type EpollEvent struct {
	Events uint32
	Data   [8]byte // unaligned uintptr
}
