// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && amd64 && !goffi_static

package ffi

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// rm is a member of kind k with a hand-filled size and alignment.
func rm(k types.TypeKind, size, al uintptr) *types.TypeDescriptor {
	return &types.TypeDescriptor{Kind: k, Size: size, Alignment: al}
}

// rs is a struct of members m with a hand-filled size and alignment.
func rs(size, al uintptr, m ...*types.TypeDescriptor) *types.TypeDescriptor {
	return &types.TypeDescriptor{Kind: types.StructType, Size: size, Alignment: al, Members: m}
}

// rrep is n copies of m, for an array member written out element by element.
func rrep(n int, m *types.TypeDescriptor) []*types.TypeDescriptor {
	out := make([]*types.TypeDescriptor, n)
	for i := range out {
		out[i] = m
	}
	return out
}

type packedCase struct {
	name string
	td   *types.TypeDescriptor
	mem  bool // what gcc generates (MEMORY class)
}

func packedCases() []packedCase {
	c8 := rm(types.SInt8Type, 1, 1)
	i16 := rm(types.SInt16Type, 2, 1)
	i32 := rm(types.SInt32Type, 4, 1)
	i64 := rm(types.SInt64Type, 8, 1)
	f32 := rm(types.FloatType, 4, 1)
	f64 := rm(types.DoubleType, 8, 1)
	ptr := rm(types.PointerType, 8, 1)
	pii := rs(8, 1, i32, i32)
	pci := rs(5, 1, c8, i32)
	return []packedCase{
		{"p_ci", pci, true},
		{"p_cd", rs(9, 1, c8, f64), true},
		{"p_cf", rs(5, 1, c8, f32), true},
		{"p_cq", rs(9, 1, c8, i64), true},
		{"p_cs", rs(3, 1, c8, i16), true},
		{"p_ii", pii, false},
		{"p_dd", rs(16, 1, f64, f64), false},
		{"p_16", rs(16, 1, i64, i32, i16, c8, c8), false},
		{"p_17", rs(17, 1, i64, i64, c8), true},
		{"p_16u", rs(16, 1, c8, i64, i32, i16, c8), true},
		{"p_ff", rs(8, 1, f32, f32), false},
		{"p_fff", rs(12, 1, f32, f32, f32), false},
		{"p_sc", rs(3, 1, i16, c8), false},
		{"p_id", rs(12, 1, i32, f64), true},
		{"p_fd", rs(12, 1, f32, f64), true},
		{"p_ip", rs(12, 1, i32, ptr), true},
		{"p_c7", rs(8, 1, rrep(8, c8)...), false},
		{"p_cs3", rs(7, 1, c8, i16, i16, i16), true},
		{"p_f3c", rs(13, 1, f32, f32, f32, c8), false},
		{"p_ccsi", rs(8, 1, c8, c8, i16, i32), false},
		{"p_dc", rs(9, 1, f64, c8), false},
		{"p_qic", rs(13, 1, i64, i32, c8), false},
		{"n_c_pii", rs(9, 1, c8, pii), true},
		{"p_c_nii", rs(9, 1, c8, rs(8, 1, i32, i32)), true},
		{"p_i_nii", rs(12, 1, i32, rs(8, 1, i32, i32)), false},
		{"n_pci", rs(5, 1, pci), true},
		{"n_pci_i", rs(12, 4, pci, types.SInt32TypeDescriptor), true},
		{"a1_ci", rs(8, 4, types.SInt8TypeDescriptor, types.SInt32TypeDescriptor), false},
		{"t_ci", rs(5, 1, c8, i32), true},
		{"t_cd", rs(9, 1, c8, f64), true},
		{"k2_ci", rs(6, 2, c8, rm(types.SInt32Type, 4, 2)), true},
		{"k2_si", rs(6, 2, rm(types.SInt16Type, 2, 2), rm(types.SInt32Type, 4, 2)), true},
		{"k2_sd", rs(10, 2, rm(types.SInt16Type, 2, 2), rm(types.DoubleType, 8, 2)), true},
		{"k4_iq", rs(12, 4, types.SInt32TypeDescriptor, rm(types.SInt64Type, 8, 4)), true},
		{"k4_id", rs(12, 4, types.SInt32TypeDescriptor, rm(types.DoubleType, 8, 4)), true},
		{"k4_di", rs(12, 4, rm(types.DoubleType, 8, 4), types.SInt32TypeDescriptor), false},
		{"p_cii", rs(16, 1, append([]*types.TypeDescriptor{c8, i32, i32}, rrep(7, c8)...)...), true},
		{"p_ic", rs(5, 1, i32, c8), false},
		{"p_fc", rs(5, 1, f32, c8), false},
		{"p_dic", rs(13, 1, f64, i32, c8), false},
		{"d1", rs(5, 1, c8, rs(4, 1, c8, c8, c8, c8)), false},
		{"d3", rs(12, 1, i32, rs(8, 1, i32, i32)), false},
		{"d4", rs(8, 1, c8, rs(3, 1, i16, c8), rs(3, 1, i16, c8), c8), true},
		{"arr_psc", rs(6, 1, rs(3, 1, i16, c8), rs(3, 1, i16, c8)), false},
		{"d5", rs(12, 1, i16, rs(8, 1, i32, i32), i16), true},
		{"d6", rs(9, 1, c8, rs(8, 1, i32, i32)), true},
		{"d7", rs(8, 1, c8, c8, c8, c8, i32), false},
		{"d8", rs(16, 1, f32, rs(12, 1, f32, f64)), false},
	}
}

// Layouts where gcc 16 and clang 22 generate different conventions (value: clang's MEMORY).
var packedClangDiffers = map[string]bool{
	"d1":      true, // over-aligned inner struct at an unaligned offset, scalars aligned: gcc REG, clang MEMORY
	"d3":      true, // same with an 8-aligned inner struct at offset 4
	"arr_psc": true, // array of packed {int16, char}: second int16 at offset 3: gcc REG, clang MEMORY
}

func goffiSret(t *testing.T, td *types.TypeDescriptor) bool {
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, td, nil); err != nil {
		t.Fatal(err)
	}
	return cif.Flags&types.ReturnViaPointer != 0
}

// packedLibs builds testdata/packed_matrix.c with gcc and with clang (or loads
// libpacked_{gcc,clang}.so from GOFFI_PACKED_LIBDIR) and skips when either is missing.
func packedLibs(t *testing.T) map[string]unsafe.Pointer {
	dir := os.Getenv("GOFFI_PACKED_LIBDIR")
	libs := map[string]unsafe.Pointer{}
	for _, cc := range []string{"gcc", "clang"} {
		so := filepath.Join(dir, "libpacked_"+cc+".so")
		if dir == "" {
			if _, err := exec.LookPath(cc); err != nil {
				t.Skipf("%s not installed", cc)
			}
			so = filepath.Join(t.TempDir(), "libpacked_"+cc+".so")
			if out, err := exec.Command(cc, "-shared", "-fPIC", "-O1", "-o", so,
				filepath.Join("testdata", "packed_matrix.c")).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", cc, err, out)
			}
		}
		l, err := LoadLibrary(so)
		if err != nil {
			t.Fatal(err)
		}
		libs[cc] = l
	}
	return libs
}

func pattern(n uintptr, seed int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(seed + i*3)
	}
	return b
}

// probeMem asks the compiled code itself, through scalar-only calls, whether
// ret_X takes a hidden pointer and whether take_X reads its struct from the stack.
func probeMem(t *testing.T, lib unsafe.Pointer, name string, size uintptr) (retMem, argMem bool) {
	i64 := types.SInt64TypeDescriptor
	p := types.PointerTypeDescriptor
	fn, err := GetSymbol(lib, "ret_"+name)
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err = PrepareCallInterface(&cif, types.DefaultCall, i64, []*types.TypeDescriptor{p, i64}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	bp := unsafe.Pointer(&buf[0])
	seed := int64(0x51)
	var r int64
	// If REG class, rdi (a pointer) is taken as the seed: harmless.
	if _, err = CallFunction(&cif, fn, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&bp), unsafe.Pointer(&seed)}); err != nil {
		t.Fatal(err)
	}
	retMem = bytes.Equal(buf[:size], pattern(size, 0x51))

	fn, err = GetSymbol(lib, "take_"+name)
	if err != nil {
		t.Fatal(err)
	}
	// MEMORY: a=rdi b=rsi out=rdx, struct in the first stack words.
	at := []*types.TypeDescriptor{i64, i64, p, i64, i64, i64, i64, i64, i64}
	var cif2 types.CallInterface
	if err := PrepareCallInterface(&cif2, types.DefaultCall, i64, at); err != nil {
		t.Fatal(err)
	}
	out := make([]byte, 64)
	op := unsafe.Pointer(&out[0])
	a, b := int64(7), int64(8)
	var w [3]int64
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&w)), 24), pattern(24, 0x33))
	// For a REG-class struct, rsi/rdx would be struct words and b/out come from
	// later registers: out would be 0 for one-eightbyte structs -> crash. So
	// pass a valid pointer in every later GPR.
	args := []unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&b), unsafe.Pointer(&op),
		unsafe.Pointer(&op), unsafe.Pointer(&op), unsafe.Pointer(&op),
		unsafe.Pointer(&w[0]), unsafe.Pointer(&w[1]), unsafe.Pointer(&w[2])}
	if _, err := CallFunction(&cif2, fn, unsafe.Pointer(&r), args); err != nil {
		t.Fatal(err)
	}
	argMem = r == 7008 && bytes.Equal(out[:size], pattern(size, 0x33))
	return
}

// TestPackedStructs_MatchGCCAndClang asks gcc and clang whether each packed
// struct goes in memory or in registers, as argument and result, and checks
// that goffi passes and returns it the same way.
func TestPackedStructs_MatchGCCAndClang(t *testing.T) {
	libs := packedLibs(t)
	i64 := types.SInt64TypeDescriptor
	f64 := types.DoubleTypeDescriptor
	p := types.PointerTypeDescriptor
	for _, cc := range []string{"gcc", "clang"} {
		lib := libs[cc]
		for ci, c := range packedCases() {
			name := fmt.Sprintf("%s/%s#%d", cc, c.name, ci)
			sym := func(s string) unsafe.Pointer {
				fn, err := GetSymbol(lib, s+c.name)
				if err != nil {
					t.Fatal(err)
				}
				return fn
			}
			// sizeof sanity
			var cs types.CallInterface
			if err := PrepareCallInterface(&cs, types.DefaultCall, i64, nil); err != nil {
				t.Fatal(err)
			}
			var sz int64
			if _, err := CallFunction(&cs, sym("sizeof_"), unsafe.Pointer(&sz), nil); err != nil {
				t.Fatalf("%s: sizeof: %v", name, err)
			}
			if uintptr(sz) != c.td.Size {
				t.Fatalf("%s: C sizeof %d, descriptor %d", name, sz, c.td.Size)
			}
			retMem, argMem := probeMem(t, lib, c.name, c.td.Size)
			want := c.mem
			if v, ok := packedClangDiffers[c.name]; ok && cc == "clang" {
				want = v
			}
			if retMem != want || argMem != want {
				t.Errorf("%s: compiler says retMem=%v argMem=%v, table expects %v", name, retMem, argMem, want)
				continue
			}
			if _, ok := packedClangDiffers[c.name]; ok {
				// gcc and clang disagree: goffi can match only one. Record which.
				t.Logf("%s: compiler MEMORY=%v; goffi sret=%v", name, want, goffiSret(t, c.td))
				if goffiSret(t, c.td) != want {
					continue // calling would use the wrong convention
				}
			}
			size := c.td.Size
			in := pattern(size, 0x40)
			// take
			{
				var cif types.CallInterface
				if err := PrepareCallInterface(&cif, types.DefaultCall, i64, []*types.TypeDescriptor{i64, c.td, i64, p}); err != nil {
					t.Errorf("%s: prepare: %v", name, err)
					continue
				}
				out := make([]byte, 64)
				op := unsafe.Pointer(&out[0])
				a, b := int64(7), int64(8)
				var r int64
				if _, err := CallFunction(&cif, sym("take_"), unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&in[0]), unsafe.Pointer(&b), unsafe.Pointer(&op)}); err != nil {
					t.Errorf("%s take: %v", name, err)
					continue
				}
				if r != 7008 || !bytes.Equal(out[:size], in) {
					t.Errorf("%s take: r=%d out=%x want %x (compiler mem=%v)", name, r, out[:size], in, argMem)
				}
			}
			// take7
			{
				var cif types.CallInterface
				at := []*types.TypeDescriptor{i64, i64, i64, i64, i64, i64, c.td, i64, p}
				if err := PrepareCallInterface(&cif, types.DefaultCall, i64, at); err != nil {
					t.Fatal(err)
				}
				out := make([]byte, 64)
				op := unsafe.Pointer(&out[0])
				one, b := int64(1), int64(8)
				o := unsafe.Pointer(&one)
				var r int64
				if _, err := CallFunction(&cif, sym("take7_"), unsafe.Pointer(&r), []unsafe.Pointer{o, o, o, o, o, o, unsafe.Pointer(&in[0]), unsafe.Pointer(&b), unsafe.Pointer(&op)}); err != nil {
					t.Errorf("%s take7: %v", name, err)
					continue
				}
				if r != 8006 || !bytes.Equal(out[:size], in) {
					t.Errorf("%s take7: r=%d out=%x want %x", name, r, out[:size], in)
				}
			}
			// takef
			{
				var cif types.CallInterface
				if err := PrepareCallInterface(&cif, types.DefaultCall, f64, []*types.TypeDescriptor{f64, c.td, f64, p}); err != nil {
					t.Fatal(err)
				}
				out := make([]byte, 64)
				op := unsafe.Pointer(&out[0])
				x, y := 7.0, 8.0
				var r float64
				if _, err := CallFunction(&cif, sym("takef_"), unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&x), unsafe.Pointer(&in[0]), unsafe.Pointer(&y), unsafe.Pointer(&op)}); err != nil {
					t.Errorf("%s takef: %v", name, err)
					continue
				}
				if r != 7008 || !bytes.Equal(out[:size], in) {
					t.Errorf("%s takef: r=%v out=%x want %x", name, r, out[:size], in)
				}
			}
			// ret (guard bytes after the struct must stay untouched)
			{
				var cif types.CallInterface
				if err := PrepareCallInterface(&cif, types.DefaultCall, c.td, []*types.TypeDescriptor{i64}); err != nil {
					t.Fatal(err)
				}
				out := bytes.Repeat([]byte{0xEE}, 64)
				seed := int64(0x21)
				if _, err := CallFunction(&cif, sym("ret_"), unsafe.Pointer(&out[0]), []unsafe.Pointer{unsafe.Pointer(&seed)}); err != nil {
					t.Errorf("%s ret: %v", name, err)
					continue
				}
				if !bytes.Equal(out[:size], pattern(size, 0x21)) {
					t.Errorf("%s ret: %x want %x (compiler mem=%v)", name, out[:size], pattern(size, 0x21), retMem)
				}
				if !bytes.Equal(out[size:], bytes.Repeat([]byte{0xEE}, 64-int(size))) {
					t.Errorf("%s ret: wrote past the %d-byte result: %x", name, size, out[:24])
				}
			}
		}
	}
}
