// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && !linktest_no_purego

package main

import (
	"github.com/ebitengine/purego"

	"linktest/goffiprobe"
)

func init() { puregoGetpid = getpidThroughPurego }

// getpidThroughPurego returns getpid() called through purego.
func getpidThroughPurego() (int32, error) {
	lib, err := purego.Dlopen(goffiprobe.LibC(), purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, err
	}
	var getpid func() int32
	purego.RegisterLibFunc(&getpid, lib, "getpid")
	return getpid(), nil
}
