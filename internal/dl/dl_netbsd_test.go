// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build netbsd

package dl

import "testing"

// TestRTLDConstants pins NetBSD's <dlfcn.h> values. RTLD_LOCAL differs from
// FreeBSD and Linux (0x200 vs 0), and purego carries the wrong 0; this test
// runs in the NetBSD VM job, so a drift fails against the real header's
// values instead of silently changing dlopen behaviour.
func TestRTLDConstants(t *testing.T) {
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"RTLD_LAZY", RTLD_LAZY, 0x00000001},
		{"RTLD_NOW", RTLD_NOW, 0x00000002},
		{"RTLD_GLOBAL", RTLD_GLOBAL, 0x00000100},
		{"RTLD_LOCAL", RTLD_LOCAL, 0x00000200},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %#x, want %#x (NetBSD <dlfcn.h>)", c.name, c.got, c.want)
		}
	}
}
