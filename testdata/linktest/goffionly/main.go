// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux || darwin || freebsd

// Command goffionly calls the C library through goffi with no other code that
// calls C, so the link mode cmd/link picks for it is the one goffi's own
// profile asks for. scripts/run-linktest.sh checks that a default Linux
// CGO_ENABLED=1 build links internally, and a -tags goffi_cgo_dl one
// externally.
package main

import (
	"fmt"
	"os"
	"syscall"

	"linktest/goffiprobe"
)

func main() {
	want := int32(os.Getpid())
	pid, err := goffiprobe.Getpid()
	if err != nil || pid != want {
		fmt.Printf("goffionly: FAIL: getpid = %d, err %v; want %d\n", pid, err, want)
		os.Exit(1)
	}
	ret, errno, err := goffiprobe.CloseInvalidErrno()
	if err != nil || ret != -1 || errno != syscall.EBADF {
		fmt.Printf("goffionly: FAIL: close(-1) = %d, errno %d (%v), err %v; want -1, EBADF\n", ret, int(errno), errno, err)
		os.Exit(1)
	}
	fmt.Println("goffionly: PASS")
}
