# Go Runtime Port for VMware ESXi 7.0 Userworld

**An educational exploration of running Go natively on ESXi hosts**

> **Disclaimer**: This is a personal educational project for learning about language runtime internals. It is NOT production-ready, officially endorsed, or intended for real-world use. Use at your own risk for learning purposes only.

---

## Overview

This project patches the Go 1.23 runtime to run natively as a VMware ESXi 7.0 Userworld daemon. It explores how Go's assumptions about Linux behave on ESXi's minimal POSIX layer, requiring custom solutions for memory allocation and network I/O.

The goal is purely educational: understanding language runtime internals through the constraints of a specialized platform.

---

## Motivation

### Learning Goal
Understand how language runtimes work by porting them to constrained platforms. ESXi Userworld provides a POSIX-like environment with strict resource limits and limited syscall support, forcing explicit handling of assumptions that "just work" on standard Linux.

### Technical Curiosity
Test whether Go's Linux runtime model can adapt to ESXi's userworld environment. This involves discovering which syscalls are actually available, how memory accounting differs, and whether async I/O primitives work as documented.

### Educational Value
This is not for production. It's an exploratory project to deepen understanding of:
- Go runtime initialization and memory management
- Network I/O backend implementation (netpoll)
- Platform-specific runtime adaptations
- Cross-compilation and toolchain patching

---

## What is ESXi Userworld?

ESXi Userworld is VMware ESXi's POSIX-compatible application layer for host daemons. Key characteristics:

- **Statically-linked binaries**: No dynamic libraries, everything compiled into a single executable
- **glibc-based environment**: Uses VMware's glibc 2.17 with ESXi-specific patches
- **Strict resource constraints**:
  - Heap limits in tens of MB (not gigabytes)
  - 24 KB stack limit per thread
  - Immediate memory accounting (no lazy overcommit)
- **Limited syscall support**: POSIX subset with documented restrictions
- **Used for native VMware daemons**: vsanmgmtd, hostd extensions, and other system services

This makes it an ideal test bed for understanding runtime assumptions.

---

## Technical Challenges

### 1. Memory Allocator Failure

**Problem**: Go's default memory allocator assumes a 48-bit address space (256 TB), reserving 512 MB just for internal metadata structures.

**Manifestation**: Runtime crashes during initialization with:
```
runtime: mmap reserve failed: addr=0x0 size=536870912 err=28
fatal error: failed to reserve page summary memory
```

**Root Cause**: ESXi expects heap limits in tens of MB, but Go's allocator tries to reserve hundreds of MB before any user code runs. ESXi's immediate memory accounting (no overcommit) causes `mmap()` to fail immediately.

### 2. Network I/O Backend

**Problem**: Go's standard netpoll implementation uses `epoll` for async I/O, but ESXi's documentation was ambiguous about epoll support.

**Initial Uncertainty**: Would we need to implement a custom polling mechanism? Fall back to blocking I/O? Create a completely new netpoll backend?

**Discovery**: Through empirical testing, we discovered:
- `epoll` and `eventfd` ARE supported on ESXi (documented in vSphere API Reference)
- Both are implemented as direct syscalls with Linux numbering
- `EPOLLET` (edge-triggered) behavior is FD-type-dependent
- Level-triggered mode works reliably across all FD types

### 3. Runtime Memory Model

**Problem**: Go assumes Linux's lazy memory overcommit model, where large virtual address reservations don't immediately consume resources.

**ESXi Reality**: Memory is accounted immediately. A 512 MB virtual reservation requires 512 MB of available resources at allocation time, even if never accessed.

**Impact**: Standard Go runtime initialization patterns fail on ESXi's resource-constrained environment.

---

## Implementation Approach

### 1. Memory Allocator Fix

Modified `runtime/malloc.go` to reduce Go's address space assumptions:

- **Reduced `heapAddrBits`** from 48 to 40 bits (1 TB → 1 GB address space)
- **Set `arenaBaseOffset=0`** for ESXi compatibility
- **Result**: Metadata overhead reduced from 512 MB to ~8 MB

This aligns with ESXi's expectations while still providing sufficient heap space for typical daemon workloads.

### 2. Netpoll Backend Implementation

Implemented an `epoll`-based netpoll backend for ESXi:

- **Uses `epoll_create1`, `epoll_ctl`, `epoll_wait`** (standard Linux epoll API)
- **Uses `eventfd` for wakeup** instead of pipes (more reliable on ESXi)
- **Level-triggered mode** for robustness (avoids FD-type-specific edge cases)
- **Omits `EPOLLRDHUP`** flag (not supported on ESXi)

This stays close to Go's standard Linux netpoll implementation while accounting for ESXi's documented limitations.

### 3. Build Strategy

Created a new `GOOS=esx` target with full platform support:

- **New GOOS target**: Complete `esx` target with 40+ platform-specific files
- **Build tags**: Files use `//go:build esx` for conditional compilation
- **Syscall tables**: Full ESX syscall definitions in `syscall/syscall_esx.go`
- **Runtime support**: ESX-specific runtime in `runtime/os_esx.go`, `runtime/netpoll_esx.go`
- **Toolchain**: Uses VMware's ESXi gcc6 with glibc 2.17
- **Static linking**: Against ESXi libc for userworld compatibility

This provides proper platform abstraction while maintaining Go's standard build system.

---

## Project Status

### What Works

✅ **Runtime initialization and memory allocation**
- Binary starts successfully
- Memory allocator operates within ESXi constraints
- Goroutine creation and scheduling work

✅ **TCP networking**
- Listen, accept, read, write operations
- Non-blocking I/O with epoll
- Multiple concurrent connections

✅ **Goroutines and channels**
- Communication between goroutines
- Channel send/receive
- Basic concurrency primitives

✅ **Simple echo server/client test**
- Server listens on TCP port
- Client connects and sends data
- Server echoes back, client verifies
- Test passes reliably

### Known Limitations

⚠️ **Advanced futex operations**: ESXi only supports `FUTEX_WAIT` and `FUTEX_WAKE`. More complex operations like `FUTEX_REQUEUE` are unavailable.

⚠️ **Signal handling edge cases**: ESXi doesn't support `SA_RESTART`, so syscalls may return `EINTR` more frequently.

⚠️ **Large heap allocations**: Allocations >1 GB are untested. ESXi's memory constraints make this impractical for most use cases.

⚠️ **Advanced Go features**: cgo, reflection, advanced concurrency patterns, and profiling are minimally tested.

⚠️ **Production readiness**: This is an educational experiment, not a production-ready platform.

---

## Quick Start

### Prerequisites

- ESXi 7.0 host with SSH access
- Linux development machine
- VMware ESXi toolchain (gcc6 with glibc 2.17)

### Build Toolchain

```bash
# From the src/ directory, build the Go toolchain
cd src
./make.bash

# The toolchain binaries will be in ../bin/
# Use ../bin/go to compile Go programs for ESXi
```

### Build and Test Programs

```bash
# Build a Go program for ESXi
GOOS=esx GOARCH=amd64 CGO_ENABLED=0 ../bin/go build -o myprogram main.go

# Copy to ESXi host
scp myprogram root@esxi-host:/tmp/

# Run on ESXi
ssh root@esxi-host /tmp/myprogram
```

The modified runtime will handle memory allocation and networking automatically.

---

## Architecture & Key Files

| Path | Description |
|------|-------------|
| `src/` | Go source tree root |
| `src/runtime/malloc.go` | Memory allocator modifications (heapAddrBits, arenaBaseOffset) |
| `src/runtime/netpoll_epoll.go` | ESXi epoll-based netpoll implementation |
| `src/runtime/os_linux.go` | Runtime OS interface and initialization |
| `src/runtime/mpagealloc*.go` | Page allocator internals (uses reduced heapAddrBits) |
| `src/syscall/` | Syscall definitions used by runtime |
| `src/make.bash` | Build script for Go toolchain |
| `bin/` | Compiled Go toolchain binaries (after build) |
| `README.orig.md` | Original upstream Go README (preserved) |

---

## Technical Deep Dive

### Memory Allocator Changes

The core change is in `src/runtime/malloc.go`:

```go
// heapAddrBits is reduced from 48 to 40 for ESXi
// This limits max heap to ~1 GB but reduces metadata from 512 MB to ~8 MB
const heapAddrBits = 40  // ESXi: reduced from 48
const arenaBaseOffset = 0  // ESXi: no offset needed
```

This single change makes Go's memory allocator compatible with ESXi's immediate accounting model.

### Netpoll Design

Key discoveries about ESXi's epoll implementation:

1. **Epoll is supported**: Documented in vSphere API Reference section 2.4
2. **Implemented as direct syscall**: Uses Linux syscall number 0x0D5 (213)
3. **Eventfd works**: Can be used for reliable wakeup signals
4. **EPOLLET is FD-type-dependent**: Works on sockets, unreliable on pipes
5. **Level-triggered is robust**: Works consistently across all FD types

We chose level-triggered epoll with eventfd for maximum reliability.

### Build Process

The build uses VMware's official ESXi toolchain:

```bash
# Compiler path
$ESX_TOOLCHAIN/usr/bin/x86_64-vmk-linux-gnu-gcc

# Sysroot
$ESX_GLIBC_2_17/sysroot

# Link flags
-static -static-libgcc -nostdlib
```

This produces statically-linked binaries compatible with ESXi Userworld.

---

## Lessons Learned

### Runtime Assumptions Matter

Go assumes:
- Large virtual address space is cheap (48-bit)
- Memory overcommit is available
- Epoll semantics are Linux-identical

ESXi challenges all of these. Successful porting requires understanding and adapting these assumptions.

### Documentation vs Reality

ESXi's documentation didn't clearly state epoll support, but empirical testing revealed it's fully functional. Sometimes you have to test to discover ground truth.

### Minimal Patches Are Better

By reducing `heapAddrBits` rather than rewriting the allocator, we achieved compatibility with minimal code changes. Simple solutions are easier to maintain and debug.

### Static Linking Simplifies Deployment

ESXi's requirement for static binaries actually simplifies deployment: one binary, no dependencies, no library version conflicts.

---

## Future Work

### Potential Improvements

- **Validate futex usage**: Audit Go runtime for unsupported futex operations
- **Test larger programs**: Beyond simple echo servers
- **Optimize stack sizes**: Reduce goroutine stack overhead
- **Profile memory usage**: Detailed analysis of runtime overhead
- **Test cgo**: Validate C interop if needed
- **Advanced networking**: vsock, TLS, HTTP servers

### Known Research Questions

- Do all goroutine scheduler paths work correctly?
- How does GC perform under ESXi's memory constraints?
- Are there signal handling edge cases we haven't encountered?
- What happens with high connection counts?

---

## Disclaimer

**This project is:**
- ✗ NOT production-ready
- ✗ NOT officially endorsed by VMware or the Go team
- ✗ NOT supported or maintained for real-world use
- ✗ NOT guaranteed to work on all ESXi versions
- ✓ An educational exploration of runtime internals
- ✓ A learning tool for understanding platform constraints
- ✓ Experimental and provided as-is

**Use at your own risk for learning purposes only.**

If you break your ESXi host, corrupt data, or cause problems, you own the consequences. This is a personal education project, nothing more.

---

## References

### Documentation

- **VMware vSphere API Reference (Userworld)**: Section 2.4 documents supported syscalls including epoll
- **VMware Host Extensions Development Guide**: Memory constraints and best practices
- **VMware Daemon SDK for ESXi 7.0**: Official Userworld daemon development guide
- **Go Runtime Source**: `src/runtime/malloc.go`, `src/runtime/netpoll*.go`, `src/syscall/`

### Original Go README

The original upstream Go README is preserved as [`README.orig.md`](./README.orig.md).

---

## Contributing

This is a personal learning project and is not actively seeking contributions. However, if you're exploring similar runtime porting challenges, feel free to learn from this work and adapt it for your own educational purposes.

---

## License

The original Go source code is licensed under the BSD-style license found in the LICENSE file.

Modifications for ESXi compatibility (this project) are provided as-is for educational purposes.

---

**Happy runtime hacking!** 🔧
