// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !cgo && (darwin || freebsd || linux || netbsd) && !android && !goffi_static

package fakecgo

import (
	"testing"
	"unsafe"
)

// This is the regression test for TASK-110, the arm64 counterpart of the
// amd64 #123 fix.
//
// abi-internal.md requires the caller to reserve stack spill space for every
// register-based argument of an ABIInternal callee, and the callee writes a
// register argument to that slot when it is unoptimized or takes the
// argument's address ("This is the argument's (or receiver's) spill space and
// will be the home location if these arguments need to be spilled"). The
// trampolines are entered from C and call ABIInternal Go functions, so the
// reserved slots must stay below the C caller's SP: the C caller's frame
// begins there, and its first word is live state that the trampoline must not
// touch on its caller's behalf.
//
// The probe functions below stand in for the real callees, and the test seeds
// marker in the first word of the fake C caller's frame (callSpillProbe in
// trampolines_arm64.s). Taking the address of an argument makes the compiler
// spill it to its home slot even in an optimized build, so the probe does not
// depend on -N.

var (
	// Marker values that tell a probe callee it is called by the test, not by
	// the runtime; anything else is handed to the real function.
	spillProbeInitG        G
	spillProbeThreadStartA ThreadStart
	spillProbeSetenvArg    [2]*byte
	spillProbeUnsetenvArg  [1]*byte

	// Home-slot addresses of the probe callee's register arguments, as the
	// callee sees them.
	spillProbeHomes [2]uintptr
)

//go:nosplit
//go:norace
//go:noinline
func spillProbeInit(g *G, setg uintptr) {
	if g != &spillProbeInitG {
		x_cgo_init(g, setg)
		return
	}
	spillProbeHomes[0] = uintptr(unsafe.Pointer(&g))
	spillProbeHomes[1] = uintptr(unsafe.Pointer(&setg))
}

//go:nosplit
//go:norace
//go:noinline
func spillProbeThreadStart(arg *ThreadStart) {
	if arg != &spillProbeThreadStartA {
		x_cgo_thread_start(arg)
		return
	}
	spillProbeHomes[0] = uintptr(unsafe.Pointer(&arg))
}

//go:nosplit
//go:norace
//go:noinline
func spillProbeSetenv(arg *[2]*byte) {
	if arg != &spillProbeSetenvArg {
		x_cgo_setenv(arg)
		return
	}
	spillProbeHomes[0] = uintptr(unsafe.Pointer(&arg))
}

//go:nosplit
//go:norace
//go:noinline
func spillProbeUnsetenv(arg *[1]*byte) {
	if arg != &spillProbeUnsetenvArg {
		x_cgo_unsetenv(arg)
		return
	}
	spillProbeHomes[0] = uintptr(unsafe.Pointer(&arg))
}

// TestTrampolinesReserveSpillSlots checks that the ABIInternal-calling arm64
// trampolines reserve the spill slots of their callees' register arguments
// between their own frame and the C caller's frame.
func TestTrampolinesReserveSpillSlots(t *testing.T) {
	const (
		marker = uintptr(0x0123456789abcdef)
		setg   = uintptr(0xfedcba9876543210)
	)

	// Each subtest swaps the call target the trampoline loads at the call,
	// the same way the runtime swaps nothing: the real function is restored
	// before a concurrent runtime call could need it, and the probe callee
	// delegates anything that is not the test's marker.
	t.Run("x_cgo_init", func(t *testing.T) {
		old := x_cgo_init_call
		x_cgo_init_call = spillProbeInit
		defer func() { x_cgo_init_call = old }()

		spillProbeHomes = [2]uintptr{}
		got, sp := callSpillProbe(uintptr(unsafe.Pointer(&x_cgo_init_trampoline)),
			uintptr(unsafe.Pointer(&spillProbeInitG)), setg, marker)
		checkSpillProbe(t, "x_cgo_init", got, marker, sp, 2)

		// The Android x_cgo_init takes four register arguments (g, setg,
		// &runtime.tls_g, TLS base; go_android_arm64.go) while the Unix one
		// takes two, and the trampoline reserves four slots unconditionally.
		// On Linux only the size of that reservation is observable, so
		// require room for the first slot at entrySP+8 and four consecutive
		// slots below the C caller's SP. A two-argument frame fails here.
		entrySP := spillProbeHomes[0] - 8
		if room := sp - entrySP; room < 8+4*8 {
			t.Fatalf("x_cgo_init_trampoline reserves %d bytes at the call, want at least %d for the four register arguments of the android signature: the fourth home slot would reach the C caller's frame", room, 8+4*8)
		}
	})

	t.Run("x_cgo_thread_start", func(t *testing.T) {
		old := x_cgo_thread_start_call
		x_cgo_thread_start_call = spillProbeThreadStart
		defer func() { x_cgo_thread_start_call = old }()

		spillProbeHomes = [2]uintptr{}
		got, sp := callSpillProbe(uintptr(unsafe.Pointer(&x_cgo_thread_start_trampoline)),
			uintptr(unsafe.Pointer(&spillProbeThreadStartA)), 0, marker)
		checkSpillProbe(t, "x_cgo_thread_start", got, marker, sp, 1)
	})

	t.Run("x_cgo_setenv", func(t *testing.T) {
		old := x_cgo_setenv_call
		x_cgo_setenv_call = spillProbeSetenv
		defer func() { x_cgo_setenv_call = old }()

		spillProbeHomes = [2]uintptr{}
		got, sp := callSpillProbe(uintptr(unsafe.Pointer(&x_cgo_setenv_trampoline)),
			uintptr(unsafe.Pointer(&spillProbeSetenvArg)), 0, marker)
		checkSpillProbe(t, "x_cgo_setenv", got, marker, sp, 1)
	})

	t.Run("x_cgo_unsetenv", func(t *testing.T) {
		old := x_cgo_unsetenv_call
		x_cgo_unsetenv_call = spillProbeUnsetenv
		defer func() { x_cgo_unsetenv_call = old }()

		spillProbeHomes = [2]uintptr{}
		got, sp := callSpillProbe(uintptr(unsafe.Pointer(&x_cgo_unsetenv_trampoline)),
			uintptr(unsafe.Pointer(&spillProbeUnsetenvArg)), 0, marker)
		checkSpillProbe(t, "x_cgo_unsetenv", got, marker, sp, 1)
	})
}

// checkSpillProbe asserts that the callee's n register arguments were spilled
// to consecutive home slots and that every spilled word is below the C
// caller's SP, where the C caller's own frame begins.
func checkSpillProbe(t *testing.T, callee string, got, marker, sp uintptr, n int) {
	t.Helper()
	if got != marker {
		t.Fatalf("word at the C caller's SP = %#x after %s_trampoline, want the seeded %#x: the callee spilled a register argument into the C caller's frame (TASK-110)", got, callee, marker)
	}
	homes := spillProbeHomes[:n]
	for i, home := range homes {
		if home == 0 {
			t.Fatalf("%s: argument %d was not spilled to a home slot; the probe is not exercising the ABI", callee, i)
		}
		if i > 0 && home != homes[0]+uintptr(8*i) {
			t.Fatalf("%s: home slot of argument %d is at %#x, want %#x: the argument layout changed and this test no longer measures the spill slots", callee, i, home, homes[0]+uintptr(8*i))
		}
	}
	if last := homes[n-1]; last+8 > sp {
		t.Fatalf("%s: home slot of the last register argument is at %#x, at or above the C caller's SP %#x: the trampoline did not reserve spill space for the callee's register arguments", callee, last, sp)
	}
}
