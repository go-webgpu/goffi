// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffi && cgo

package libffitest

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

var scalarDesc = [NumScalars]*types.TypeDescriptor{
	types.UInt8TypeDescriptor, types.SInt8TypeDescriptor,
	types.UInt16TypeDescriptor, types.SInt16TypeDescriptor,
	types.UInt32TypeDescriptor, types.SInt32TypeDescriptor,
	types.UInt64TypeDescriptor, types.SInt64TypeDescriptor,
	types.FloatTypeDescriptor, types.DoubleTypeDescriptor,
	types.PointerTypeDescriptor,
}

// Indices into scalarDesc that the variadic promotions use.
const (
	scalarInt32  = 5
	scalarFloat  = 8
	scalarDouble = 9
)

var scalarName = [NumScalars]string{
	"uint8_t", "int8_t", "uint16_t", "int16_t", "uint32_t", "int32_t",
	"uint64_t", "int64_t", "float", "double", "void *",
}

// reader turns fuzz bytes into choices; past the end it reads zeros.
type reader struct {
	b []byte
	i int
}

func (r *reader) next() int {
	if r.i >= len(r.b) {
		return 0
	}
	r.i++
	return int(r.b[r.i-1])
}

// node is one type of a case: the libffi type and the goffi descriptor.
type node struct {
	lf *Type
	d  *types.TypeDescriptor
}

func genType(r *reader, depth int) node {
	b := r.next() % 16
	if b < NumScalars || depth >= 2 {
		k := b % NumScalars
		return node{Scalar(k), scalarDesc[k]}
	}
	n := 1 + r.next()%5
	var lfs []*Type
	var ds []*types.TypeDescriptor
	for range n {
		m := genType(r, depth+1)
		lfs = append(lfs, m.lf)
		ds = append(ds, m.d)
	}
	return node{Struct(lfs), &types.TypeDescriptor{Kind: types.StructType, Members: ds}}
}

func cName(t *Type) string {
	if !t.IsStruct() {
		return scalarName[t.ScalarKind()]
	}
	var s []string
	for _, m := range t.Members {
		s = append(s, cName(m))
	}
	return "struct{" + strings.Join(s, "; ") + "}"
}

// leaf is a byte range of a type that holds data, not padding.
type leaf struct{ off, size uintptr }

func leaves(t *Type, base uintptr) ([]leaf, error) {
	if !t.IsStruct() {
		return []leaf{{base, t.Size()}}, nil
	}
	off, err := t.Offsets()
	if err != nil {
		return nil, err
	}
	var out []leaf
	for i, m := range t.Members {
		l, err := leaves(m, base+off[i])
		if err != nil {
			return nil, err
		}
		out = append(out, l...)
	}
	return out, nil
}

// checkLayout compares goffi's struct layout with libffi's.
func checkLayout(lf *Type, d *types.TypeDescriptor) error {
	if !lf.IsStruct() {
		return nil
	}
	if d.Size != lf.Size() || d.Alignment != lf.Align() {
		return fmt.Errorf("%s: goffi size/align %d/%d, libffi %d/%d",
			cName(lf), d.Size, d.Alignment, lf.Size(), lf.Align())
	}
	for i := range lf.Members {
		if err := checkLayout(lf.Members[i], d.Members[i]); err != nil {
			return err
		}
	}
	return nil
}

// runCase decodes one signature from data, calls a libffi closure of it
// through goffi, and returns what differs ("" when all agrees). sig is
// the C signature, for the report.
func runCase(data []byte) (sig string, problem string) {
	r := &reader{b: data}
	variadic := r.next()%8 == 0
	nargs := r.next() % 13
	if variadic && nargs == 0 {
		nargs = 1
	}
	nfixed := -1
	if variadic {
		nfixed = 1 + r.next()%nargs
	}
	var args []node
	for i := range nargs {
		a := genType(r, 0)
		if variadic && i >= nfixed && !a.lf.IsStruct() {
			// The default argument promotions: no float or narrow
			// integer reaches a variadic parameter.
			switch k := a.lf.ScalarKind(); {
			case k <= scalarInt32:
				a = node{Scalar(scalarInt32), scalarDesc[scalarInt32]}
			case k == scalarFloat:
				a = node{Scalar(scalarDouble), scalarDesc[scalarDouble]}
			}
		}
		args = append(args, a)
	}
	var ret *node
	if r.next()%14 != 0 {
		n := genType(r, 0)
		ret = &n
	}
	seed := byte(r.next())
	defer func() {
		for _, a := range args {
			a.lf.Free()
		}
		if ret != nil {
			ret.lf.Free()
		}
	}()

	var lfArgs []*Type
	var dArgs []*types.TypeDescriptor
	var names []string
	for i, a := range args {
		lfArgs = append(lfArgs, a.lf)
		dArgs = append(dArgs, a.d)
		n := cName(a.lf)
		if i == nfixed {
			n = "... " + n
		}
		names = append(names, n)
	}
	var lfRet *Type
	dRet := types.VoidTypeDescriptor
	rname := "void"
	if ret != nil {
		lfRet, dRet, rname = ret.lf, ret.d, cName(ret.lf)
	}
	sig = rname + " f(" + strings.Join(names, ", ") + ")"

	fn, err := NewFunc(nfixed, lfRet, lfArgs)
	if err != nil {
		return sig, skipPrefix + err.Error()
	}
	defer fn.Free()

	var cif types.CallInterface
	if variadic {
		err = ffi.PrepareVariadicCallInterface(&cif, types.DefaultCall, nfixed, dRet, dArgs)
	} else {
		err = ffi.PrepareCallInterface(&cif, types.DefaultCall, dRet, dArgs)
	}
	if errors.Is(err, ffi.ErrTooManyArguments) {
		// A documented platform limit (arm64 takes 56 bytes of stack
		// arguments), not a disagreement with libffi.
		return sig, limitPrefix + err.Error()
	}
	if err != nil {
		return sig, "goffi rejects it: " + err.Error()
	}
	for i := range args {
		if err := checkLayout(args[i].lf, args[i].d); err != nil {
			return sig, fmt.Sprintf("arg %d layout: %v", i, err)
		}
	}
	if ret != nil {
		if err := checkLayout(ret.lf, ret.d); err != nil {
			return sig, "result layout: " + err.Error()
		}
	}

	ins := make([][]byte, len(args))
	avalue := make([]unsafe.Pointer, len(args))
	for i, a := range args {
		words := make([]uint64, a.lf.Size()/8+2)
		in := unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), a.lf.Size())
		for k := range in {
			in[k] = seed + byte(i*31+k*7+1)
		}
		ins[i] = in
		avalue[i] = unsafe.Pointer(&words[0])
	}
	rb := RetBuf()
	for k := range rb {
		rb[k] = seed ^ byte(0xA5+k*13)
	}
	want := bytes.Clone(rb)
	rwords := make([]uint64, 80)
	out := unsafe.Slice((*byte)(unsafe.Pointer(&rwords[0])), len(rwords)*8)

	// What each argument should arrive as: a copy, so that tamper can
	// change it without changing what is sent.
	expect := make([][]byte, len(ins))
	for i, in := range ins {
		expect[i] = bytes.Clone(in)
	}
	if tamper && len(expect) > 0 && len(expect[0]) > 0 {
		expect[0][0]++
	}
	if _, err := ffi.CallFunction(&cif, fn.Code(), unsafe.Pointer(&rwords[0]), avalue); err != nil {
		return sig, "call: " + err.Error()
	}
	runtime.KeepAlive(ins)

	var errs []string
	for i, a := range args {
		got := Received(i, a.lf.Size())
		ls, err := leaves(a.lf, 0)
		if err != nil {
			return sig, err.Error()
		}
		for _, l := range ls {
			if !bytes.Equal(got[l.off:l.off+l.size], expect[i][l.off:l.off+l.size]) {
				errs = append(errs, fmt.Sprintf("arg %d (%s): got %x, want %x", i, names[i], got, expect[i]))
				break
			}
		}
	}
	if ret != nil {
		ls, err := leaves(ret.lf, 0)
		if err != nil {
			return sig, err.Error()
		}
		for _, l := range ls {
			if !bytes.Equal(out[l.off:l.off+l.size], want[l.off:l.off+l.size]) {
				n := ret.lf.Size()
				errs = append(errs, fmt.Sprintf("result: got %x, want %x", out[:n], want[:n]))
				break
			}
		}
	}
	return sig, strings.Join(errs, "; ")
}

// skipPrefix starts the problem of a signature libffi itself refuses, and
// limitPrefix that of one past goffi's documented stack limit for arguments.
const (
	skipPrefix  = "skip: "
	limitPrefix = "limit: "
)

// tamper makes every case with an argument wrong on purpose, to check
// that the comparison catches it.
var tamper = os.Getenv("GOFFI_LIBFFI_TAMPER") != ""

// FuzzLibffi calls libffi closures through goffi: libffi, which decodes
// the arguments by its own reading of the ABI, is the reference.
func FuzzLibffi(f *testing.F) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 64 {
		b := make([]byte, 64)
		for k := range b {
			b[k] = byte(rng.Uint32())
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		sig, p := runCase(data)
		if strings.HasPrefix(p, skipPrefix) || strings.HasPrefix(p, limitPrefix) {
			t.Skip(p)
		}
		if p != "" {
			t.Fatalf("%s\n%s", sig, p)
		}
	})
}

// TestLibffiRandom runs GOFFI_LIBFFI_CASES (default 2000) random cases
// without the fuzzer, for CI.
func TestLibffiRandom(t *testing.T) {
	n := 2000
	if s := os.Getenv("GOFFI_LIBFFI_CASES"); s != "" {
		var err error
		if n, err = strconv.Atoi(s); err != nil || n < 1 {
			t.Fatalf("GOFFI_LIBFFI_CASES=%q: want a positive number", s)
		}
	}
	rng := rand.New(rand.NewPCG(1, 3))
	fails, skips, limits, nstruct, nvar := 0, 0, 0, 0, 0
	for i := range n {
		b := make([]byte, 96)
		for k := range b {
			b[k] = byte(rng.Uint32())
		}
		sig, p := runCase(b)
		if strings.Contains(sig, "struct") {
			nstruct++
		}
		if strings.Contains(sig, "...") {
			nvar++
		}
		if strings.HasPrefix(p, skipPrefix) {
			skips++
			if skips <= 3 {
				t.Logf("case %d: %s: %s", i, sig, p)
			}
			continue
		}
		if strings.HasPrefix(p, limitPrefix) {
			limits++
			continue
		}
		if p != "" {
			fails++
			if fails <= 20 {
				t.Errorf("case %d: %s\n%s", i, sig, p)
			}
		}
	}
	t.Logf("%d cases (%d with structs, %d variadic), %d fail, %d refused by libffi, %d past goffi's stack limit",
		n, nstruct, nvar, fails, skips, limits)
}

// TestLibffiTamperCaught checks the comparison itself: with tamper on, every
// case with an argument has one wrong, and some must be reported.
func TestLibffiTamperCaught(t *testing.T) {
	saved := tamper
	tamper = true
	defer func() { tamper = saved }()
	rng := rand.New(rand.NewPCG(1, 3))
	caught := 0
	for range 50 {
		b := make([]byte, 96)
		for k := range b {
			b[k] = byte(rng.Uint32())
		}
		_, p := runCase(b)
		if p != "" && !strings.HasPrefix(p, skipPrefix) && !strings.HasPrefix(p, limitPrefix) {
			caught++
		}
	}
	if caught == 0 {
		t.Fatal("50 cases with a wrong argument, none reported")
	}
	t.Logf("%d of 50 tampered cases reported", caught)
}
