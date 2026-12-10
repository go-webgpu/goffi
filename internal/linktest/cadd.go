// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && (amd64 || arm64)

package main

// static int goffi_linktest_add(int a, int b) { return a + b; }
import "C"

import "runtime"

const isFreeBSD = runtime.GOOS == "freebsd"

func cAdd(a, b int) int { return int(C.goffi_linktest_add(C.int(a), C.int(b))) }
