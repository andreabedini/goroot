// Copyright 2024 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build esx

package runtime

// ESXi doesn't have vDSO, so we set the clock symbol to 0
// which causes nanotime1 to use the regular syscall path.
var vdsoClockgettimeSym uintptr = 0

func vdsoauxv(tag, val uintptr) {
}
