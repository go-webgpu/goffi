// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffisuite && cgo && linux && (amd64 || arm64)

// Package ffishim implements the part of libffi's API that libffi's tests
// use on top of goffi, so that the tests (internal/libffisuite) compile
// unchanged and run their calls and closures through goffi:
//
//   - ffi_prep_cif turns each ffi_type into a goffi descriptor, prepares a
//     goffi call interface, and writes goffi's struct sizes and alignments
//     back into the ffi_types, as libffi does.
//   - ffi_call calls through goffi, then widens a narrow integer result to
//     ffi_arg, as libffi's callers expect.
//   - ffi_prep_closure_loc makes a goffi callback with a Go signature built
//     from the cif, which passes its arguments to the closure's C function.
//
// It is test-only and builds only with -tags goffi_libffisuite.
package ffishim

/*
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "ffi.h"

void goffi_shim_call_fun(ffi_closure *cl, void *ret, void **args);
void goffi_shim_unsupported(const char *why);
*/
import "C"

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// prepared is goffi's side of one ffi_cif.
type prepared struct {
	cif   types.CallInterface
	args  []*types.TypeDescriptor
	ret   *types.TypeDescriptor
	ctype *C.ffi_type // the cif's rtype
}

var (
	mu   sync.Mutex
	cifs = map[*C.ffi_cif]*prepared{}
)

// errUnsupported marks a type goffi has no descriptor for.
var errUnsupported = errors.New("unsupported")

func unsupported(why string) {
	cs := C.CString(why)
	C.goffi_shim_unsupported(cs)
	C.free(unsafe.Pointer(cs))
}

var scalars = map[C.ushort]types.TypeKind{
	C.FFI_TYPE_VOID:    types.VoidType,
	C.FFI_TYPE_INT:     types.SInt32Type,
	C.FFI_TYPE_FLOAT:   types.FloatType,
	C.FFI_TYPE_DOUBLE:  types.DoubleType,
	C.FFI_TYPE_UINT8:   types.UInt8Type,
	C.FFI_TYPE_SINT8:   types.SInt8Type,
	C.FFI_TYPE_UINT16:  types.UInt16Type,
	C.FFI_TYPE_SINT16:  types.SInt16Type,
	C.FFI_TYPE_UINT32:  types.UInt32Type,
	C.FFI_TYPE_SINT32:  types.SInt32Type,
	C.FFI_TYPE_UINT64:  types.UInt64Type,
	C.FFI_TYPE_SINT64:  types.SInt64Type,
	C.FFI_TYPE_POINTER: types.PointerType,
}

// elements returns a struct ffi_type's members.
func elements(t *C.ffi_type) []*C.ffi_type {
	if t.elements == nil {
		return nil
	}
	var out []*C.ffi_type
	for p := t.elements; *p != nil; p = (**C.ffi_type)(unsafe.Add(unsafe.Pointer(p), unsafe.Sizeof(p))) {
		out = append(out, *p)
	}
	return out
}

// descriptor turns an ffi_type into a goffi descriptor with the same size
// and alignment, so goffi sees exactly what the test describes: a struct
// whose size is 0 is laid out by goffi, as by libffi, and one whose size
// and alignment the test set (an over-aligned struct, a union) is passed
// to goffi filled in by hand.
func descriptor(t *C.ffi_type, depth int) (*types.TypeDescriptor, error) {
	if t == nil {
		return nil, errors.New("nil ffi_type")
	}
	if k, ok := scalars[t._type]; ok {
		return &types.TypeDescriptor{Kind: k, Size: uintptr(t.size), Alignment: uintptr(t.alignment)}, nil
	}
	switch t._type {
	case C.FFI_TYPE_LONGDOUBLE:
		unsupported("long double")
		return nil, errUnsupported
	case C.FFI_TYPE_COMPLEX:
		unsupported("_Complex")
		return nil, errUnsupported
	case C.FFI_TYPE_STRUCT:
		if depth > 1<<16 {
			// Only a guard against a cycle in the test's types; how deep
			// a struct may nest is goffi's to decide.
			return nil, errors.New("struct nesting has a cycle")
		}
		el := elements(t)
		if len(el) == 0 {
			return nil, errors.New("struct with no members")
		}
		d := &types.TypeDescriptor{Kind: types.StructType, Size: uintptr(t.size), Alignment: uintptr(t.alignment)}
		for _, e := range el {
			m, err := descriptor(e, depth+1)
			if err != nil {
				return nil, err
			}
			if m.Kind == types.VoidType {
				return nil, errors.New("void struct member")
			}
			d.Members = append(d.Members, m)
		}
		return d, nil
	}
	return nil, fmt.Errorf("unknown ffi_type code %d", t._type)
}

// writeBack stores goffi's struct layout in the ffi_types, as libffi's
// ffi_prep_cif fills in size and alignment.
func writeBack(t *C.ffi_type, d *types.TypeDescriptor) {
	if t._type != C.FFI_TYPE_STRUCT {
		return
	}
	t.size = C.size_t(d.Size)
	t.alignment = C.ushort(d.Alignment)
	for i, e := range elements(t) {
		writeBack(e, d.Members[i])
	}
}

//export goffiShimPrep
func goffiShimPrep(cif *C.ffi_cif, nfixed C.int) C.int {
	n := int(cif.nargs)
	var at []*C.ffi_type
	if n > 0 {
		at = unsafe.Slice(cif.arg_types, n)
	}
	p := &prepared{ctype: cif.rtype}
	var err error
	if p.ret, err = descriptor(cif.rtype, 0); err != nil {
		return C.FFI_BAD_TYPEDEF
	}
	for _, t := range at {
		d, derr := descriptor(t, 0)
		if derr != nil {
			return C.FFI_BAD_TYPEDEF
		}
		if d.Kind == types.VoidType {
			return C.FFI_BAD_TYPEDEF
		}
		p.args = append(p.args, d)
	}
	if nfixed >= 0 {
		err = ffi.PrepareVariadicCallInterface(&p.cif, types.DefaultCall, int(nfixed), p.ret, p.args)
	} else {
		err = ffi.PrepareCallInterface(&p.cif, types.DefaultCall, p.ret, p.args)
	}
	if err != nil {
		unsupported("goffi rejects the signature: " + err.Error())
		return C.FFI_BAD_TYPEDEF
	}
	writeBack(cif.rtype, p.ret)
	for i, t := range at {
		writeBack(t, p.args[i])
	}
	mu.Lock()
	cifs[cif] = p
	mu.Unlock()
	return C.FFI_OK
}

func lookup(cif *C.ffi_cif) *prepared {
	mu.Lock()
	defer mu.Unlock()
	p := cifs[cif]
	if p == nil {
		panic("libffi shim: cif was not prepared")
	}
	return p
}

// narrowInts are the integer results libffi widens to ffi_arg, and
// whether they are signed.
var narrowInts = map[C.ushort]bool{
	C.FFI_TYPE_UINT8: false, C.FFI_TYPE_SINT8: true,
	C.FFI_TYPE_UINT16: false, C.FFI_TYPE_SINT16: true,
	C.FFI_TYPE_UINT32: false, C.FFI_TYPE_SINT32: true, C.FFI_TYPE_INT: true,
}

//export goffiShimCall
func goffiShimCall(cif *C.ffi_cif, fn, rvalue unsafe.Pointer, avalue *unsafe.Pointer) {
	p := lookup(cif)
	var av []unsafe.Pointer
	if n := len(p.args); n > 0 {
		av = unsafe.Slice(avalue, n)
	}
	buf := make([]uint64, p.ret.Size/8+4)
	if _, err := ffi.CallFunction(&p.cif, fn, unsafe.Pointer(&buf[0]), av); err != nil {
		panic("libffi shim: goffi call: " + err.Error())
	}
	if rvalue == nil || p.ret.Kind == types.VoidType {
		return
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8)
	if signed, ok := narrowInts[p.ctype._type]; ok {
		var v int64
		switch p.ret.Size {
		case 1:
			if signed {
				v = int64(int8(b[0]))
			} else {
				v = int64(b[0])
			}
		case 2:
			u := uint16(b[0]) | uint16(b[1])<<8
			if signed {
				v = int64(int16(u))
			} else {
				v = int64(u)
			}
		case 4:
			u := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
			if signed {
				v = int64(int32(u))
			} else {
				v = int64(u)
			}
		}
		*(*int64)(rvalue) = v
		return
	}
	C.memcpy(rvalue, unsafe.Pointer(&buf[0]), C.size_t(p.ret.Size))
}

// goType is the Go type a goffi callback receives or returns for d.
func goType(d *types.TypeDescriptor) reflect.Type {
	switch d.Kind {
	case types.UInt8Type:
		return reflect.TypeFor[uint8]()
	case types.SInt8Type:
		return reflect.TypeFor[int8]()
	case types.UInt16Type:
		return reflect.TypeFor[uint16]()
	case types.SInt16Type:
		return reflect.TypeFor[int16]()
	case types.UInt32Type:
		return reflect.TypeFor[uint32]()
	case types.SInt32Type, types.IntType:
		return reflect.TypeFor[int32]()
	case types.UInt64Type:
		return reflect.TypeFor[uint64]()
	case types.SInt64Type:
		return reflect.TypeFor[int64]()
	case types.FloatType:
		return reflect.TypeFor[float32]()
	case types.DoubleType:
		return reflect.TypeFor[float64]()
	case types.PointerType:
		return reflect.TypeFor[uintptr]()
	case types.StructType:
		var fields []reflect.StructField
		for i, m := range d.Members {
			fields = append(fields, reflect.StructField{Name: fmt.Sprintf("F%d", i), Type: goType(m)})
		}
		return reflect.StructOf(fields)
	}
	panic(fmt.Sprintf("libffi shim: no Go type for kind %d", d.Kind))
}

//export goffiShimClosure
func goffiShimClosure(cl *C.ffi_closure) (code C.uintptr_t) {
	p := lookup(cl.cif)
	var in, out []reflect.Type
	for _, a := range p.args {
		in = append(in, goType(a))
	}
	if p.ret.Kind != types.VoidType {
		out = append(out, goType(p.ret))
	}
	if p.ret.Kind == types.StructType && (out[0].Size() != p.ret.Size || uintptr(out[0].Align()) != p.ret.Alignment) {
		unsupported(fmt.Sprintf("a closure returning a struct laid out by hand (size %d, alignment %d): goffi's NewCallback takes Go types, which can't express it", p.ret.Size, p.ret.Alignment))
		return 0
	}
	for i, a := range p.args {
		if a.Kind == types.StructType && (in[i].Size() != a.Size || uintptr(in[i].Align()) != a.Alignment) {
			unsupported(fmt.Sprintf("a closure with a struct argument laid out by hand (size %d, alignment %d): goffi's NewCallback takes Go types, which can't express it", a.Size, a.Alignment))
			return 0
		}
	}
	ft := reflect.FuncOf(in, out, false)
	retSize := uintptr(8)
	if p.ret.Size > retSize {
		retSize = p.ret.Size
	}
	fn := reflect.MakeFunc(ft, func(args []reflect.Value) []reflect.Value {
		argv := (*[1 << 20]unsafe.Pointer)(C.calloc(C.size_t(len(args)+1), C.size_t(unsafe.Sizeof(uintptr(0)))))
		for i, a := range args {
			size := a.Type().Size()
			mem := C.calloc(1, C.size_t(size+8))
			v := reflect.New(a.Type())
			v.Elem().Set(a)
			C.memcpy(mem, v.UnsafePointer(), C.size_t(size))
			argv[i] = mem
		}
		ret := C.calloc(1, C.size_t(retSize+16))
		C.goffi_shim_call_fun(cl, ret, &argv[0])
		var res []reflect.Value
		if len(out) == 1 {
			v := reflect.New(out[0])
			C.memcpy(v.UnsafePointer(), ret, C.size_t(out[0].Size()))
			res = append(res, v.Elem())
		}
		for i := range args {
			C.free(argv[i])
		}
		C.free(unsafe.Pointer(argv))
		C.free(ret)
		return res
	})
	defer func() {
		if r := recover(); r != nil {
			unsupported(fmt.Sprint("goffi's NewCallback refuses the closure: ", r))
			code = 0
		}
	}()
	return C.uintptr_t(ffi.NewCallback(fn.Interface()))
}

//export goffiShimOffsets
func goffiShimOffsets(t *C.ffi_type, offsets *C.size_t) C.int {
	d, err := descriptor(t, 0)
	if err != nil {
		return C.FFI_BAD_TYPEDEF
	}
	// Lay the struct out through goffi, as an argument of a dummy cif.
	var cif types.CallInterface
	if err := ffi.PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{d}); err != nil {
		return C.FFI_BAD_TYPEDEF
	}
	writeBack(t, d)
	if offsets == nil {
		return C.FFI_OK
	}
	// goffi doesn't expose member offsets; place each member at its
	// alignment after the previous one, which is what goffi's sizes say.
	off := unsafe.Slice(offsets, len(d.Members))
	var o uintptr
	for i, m := range d.Members {
		o = (o + m.Alignment - 1) &^ (m.Alignment - 1)
		off[i] = C.size_t(o)
		o += m.Size
	}
	return C.FFI_OK
}
