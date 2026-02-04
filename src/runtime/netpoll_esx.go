// Copyright 2013 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build esx

package runtime

import (
	"internal/runtime/atomic"
	"internal/runtime/syscall"
	"unsafe"
)

var (
	epfd           int32        = -1 // epoll descriptor
	netpollEventFd uintptr           // eventfd for netpollBreak
	netpollWakeSig atomic.Uint32     // deduplicate netpollBreak calls
)

func netpollinit() {
	var errno uintptr

	// Create epoll instance
	epfd, errno = syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if errno != 0 {
		println("runtime: epoll_create1 failed with errno", errno)
		throw("runtime: netpollinit failed")
	}

	// Create eventfd for netpollBreak
	r, errno := syscall.Eventfd(0, syscall.EFD_CLOEXEC|syscall.EFD_NONBLOCK)
	if errno != 0 {
		println("runtime: eventfd failed with errno", errno)
		throw("runtime: netpollinit failed")
	}
	netpollEventFd = uintptr(r)

	// Register eventfd in epoll (level-triggered mode)
	var ev syscall.EpollEvent
	ev.Events = syscall.EPOLLIN
	*(**uintptr)(unsafe.Pointer(&ev.Data)) = &netpollEventFd
	errno = syscall.EpollCtl(epfd, _EPOLL_CTL_ADD, int32(netpollEventFd), &ev)
	if errno != 0 {
		println("runtime: epoll_ctl failed with errno", errno)
		throw("runtime: netpollinit failed")
	}
}

func netpollIsPollDescriptor(fd uintptr) bool {
	return fd == uintptr(epfd) || fd == netpollEventFd
}

func netpollopen(fd uintptr, pd *pollDesc) uintptr {
	var ev syscall.EpollEvent
	// Register for both read and write readiness in level-triggered mode
	// Note: ESXi doesn't support EPOLLRDHUP, so we omit it
	ev.Events = _EPOLLIN | _EPOLLOUT | _EPOLLHUP | _EPOLLERR
	// Pack pollDesc pointer and sequence number into event data
	tp := taggedPointerPack(unsafe.Pointer(pd), pd.fdseq.Load())
	*(*taggedPointer)(unsafe.Pointer(&ev.Data)) = tp
	return syscall.EpollCtl(epfd, _EPOLL_CTL_ADD, int32(fd), &ev)
}

func netpollclose(fd uintptr) uintptr {
	var ev syscall.EpollEvent
	return syscall.EpollCtl(epfd, _EPOLL_CTL_DEL, int32(fd), &ev)
}

func netpollarm(pd *pollDesc, mode int) {
	// Level-triggered mode doesn't need explicit re-arming
	// FD stays ready until drained to EAGAIN
}

func netpollBreak() {
	// Use CAS to deduplicate concurrent wakeups
	if !netpollWakeSig.CompareAndSwap(0, 1) {
		return
	}

	// Write to eventfd to wake the poller
	var one uint64 = 1
	for {
		n := write(netpollEventFd, noescape(unsafe.Pointer(&one)), int32(unsafe.Sizeof(one)))
		if n == int32(unsafe.Sizeof(one)) {
			return
		}
		if n < 0 {
			en := -n
			if en == _EINTR {
				continue
			}
			if en == _EAGAIN {
				// eventfd already signaled, wakeup pending
				return
			}
			println("runtime: netpollBreak write failed with errno", en)
			throw("runtime: netpollBreak failed")
		}
	}
}

func netpoll(delay int64) (gList, int32) {
	// Convert delay to milliseconds for epoll_wait
	var waitms int32
	if delay < 0 {
		waitms = -1 // block indefinitely
	} else if delay == 0 {
		waitms = 0 // non-blocking
	} else if delay < 1e6 {
		waitms = 1 // at least 1ms
	} else {
		// nanoseconds to milliseconds
		waitms = int32(delay / 1e6)
		if waitms > 1e9 {
			// cap at ~1 billion ms to prevent overflow
			waitms = 1e9
		}
	}

	var events [128]syscall.EpollEvent
retry:
	n, errno := syscall.EpollWait(epfd, events[:], int32(len(events)), waitms)
	if errno != 0 {
		// Error from epoll_wait
		if errno == _EINTR {
			// Interrupted by signal
			if waitms > 0 {
				// For blocking waits, retry
				goto retry
			}
			// For timed waits, return immediately
			return gList{}, 0
		}
		println("runtime: epoll_wait failed with errno", errno)
		throw("runtime: netpoll failed")
	}

	// Process events
	var toRun gList
	delta := int32(0)
	for i := 0; i < int(n); i++ {
		ev := &events[i]

		// Check if this is the eventfd wakeup
		epdptr := *(**uintptr)(unsafe.Pointer(&ev.Data))
		if epdptr == &netpollEventFd {
			// Drain the eventfd
			var buf uint64
			for {
				nread := read(int32(netpollEventFd), noescape(unsafe.Pointer(&buf)), int32(unsafe.Sizeof(buf)))
				if nread == int32(unsafe.Sizeof(buf)) {
					break
				}
				if nread < 0 {
					en := -nread
					if en == _EINTR {
						continue
					}
					if en == _EAGAIN {
						break
					}
					println("runtime: eventfd read failed with errno", en)
					throw("runtime: netpoll failed")
				}
			}
			// Reset wake signal
			netpollWakeSig.Store(0)
			continue
		}

		// Unpack pollDesc pointer and validate sequence
		tp := *(*taggedPointer)(unsafe.Pointer(&ev.Data))
		pd := (*pollDesc)(tp.pointer())
		tag := tp.tag()

		// Check if this FD has been closed and reused
		if pd.fdseq.Load() != tag {
			// Stale event, skip it
			continue
		}

		// Calculate mode bits
		var mode int32
		if ev.Events&(_EPOLLIN|_EPOLLHUP|_EPOLLERR) != 0 {
			mode += 'r'
		}
		if ev.Events&(_EPOLLOUT|_EPOLLHUP|_EPOLLERR) != 0 {
			mode += 'w'
		}

		if mode != 0 {
			pd.setEventErr(ev.Events&_EPOLLERR != 0, tag)
			delta += netpollready(&toRun, pd, mode)
		}
	}

	return toRun, delta
}
