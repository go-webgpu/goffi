// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffi && cgo

// Package libffitest checks goffi against libffi. It is test-only, needs
// cgo and libffi, and builds only with -tags goffi_libffi.
package libffitest

/*
#cgo pkg-config: libffi
#include <ffi.h>
#include <stdlib.h>
#include <string.h>

// Own copies of libffi's scalar types: libffi goes by the type code, and
// the test has to link with the internal linker (goffi issue #72), which
// cannot relocate pointers to libffi's ffi_type_* data symbols.
static ffi_type scalars[] = {
	{1, 1, FFI_TYPE_UINT8, NULL}, {1, 1, FFI_TYPE_SINT8, NULL},
	{2, 2, FFI_TYPE_UINT16, NULL}, {2, 2, FFI_TYPE_SINT16, NULL},
	{4, 4, FFI_TYPE_UINT32, NULL}, {4, 4, FFI_TYPE_SINT32, NULL},
	{8, 8, FFI_TYPE_UINT64, NULL}, {8, 8, FFI_TYPE_SINT64, NULL},
	{4, 4, FFI_TYPE_FLOAT, NULL}, {8, 8, FFI_TYPE_DOUBLE, NULL},
	{sizeof(void *), sizeof(void *), FFI_TYPE_POINTER, NULL},
};
static ffi_type lf_void_type = {1, 1, FFI_TYPE_VOID, NULL};
static ffi_type *lf_scalar(int k) { return &scalars[k]; }
static ffi_type *lf_void(void) { return &lf_void_type; }

static ffi_type *lf_struct(int n) {
	ffi_type *t = calloc(1, sizeof(ffi_type));
	t->type = FFI_TYPE_STRUCT;
	t->elements = calloc(n + 1, sizeof(ffi_type *));
	return t;
}
static void lf_set(ffi_type *t, int i, ffi_type *e) { t->elements[i] = e; }
static void lf_free_struct(ffi_type *t) { free(t->elements); free(t); }
static size_t lf_size(ffi_type *t) { return t->size; }
static size_t lf_align(ffi_type *t) { return t->alignment; }
static int lf_offsets(ffi_type *t, size_t *off) {
	return ffi_get_struct_offsets(FFI_DEFAULT_ABI, t, off);
}

// What the closure received, and what it returns.
static unsigned char lf_rec[4096];
static size_t lf_recoff[64];
static unsigned char lf_ret[512];

static int lf_isint(ffi_type *t, int *sign) {
	switch (t->type) {
	case FFI_TYPE_UINT8: case FFI_TYPE_UINT16: case FFI_TYPE_UINT32:
		*sign = 0; return 1;
	case FFI_TYPE_SINT8: case FFI_TYPE_SINT16: case FFI_TYPE_SINT32:
		*sign = 1; return 1;
	}
	return 0;
}

static void lf_handler(ffi_cif *cif, void *ret, void **args, void *ud) {
	(void)ud;
	size_t off = 0;
	for (unsigned i = 0; i < cif->nargs; i++) {
		size_t n = cif->arg_types[i]->size;
		lf_recoff[i] = off;
		if (off + n <= sizeof lf_rec) memcpy(lf_rec + off, args[i], n);
		off += n;
	}
	ffi_type *r = cif->rtype;
	int sign;
	if (r->type == FFI_TYPE_VOID) return;
	if (lf_isint(r, &sign)) {
		// libffi wants a narrow integer result widened to ffi_arg.
		ffi_sarg v = 0;
		switch (r->size) {
		case 1: v = sign ? (ffi_sarg)*(signed char *)lf_ret : (ffi_sarg)*(unsigned char *)lf_ret; break;
		case 2: v = sign ? (ffi_sarg)*(short *)lf_ret : (ffi_sarg)*(unsigned short *)lf_ret; break;
		case 4: v = sign ? (ffi_sarg)*(int *)lf_ret : (ffi_sarg)*(unsigned int *)lf_ret; break;
		}
		*(ffi_sarg *)ret = v;
		return;
	}
	memcpy(ret, lf_ret, r->size);
}

typedef struct { ffi_cif cif; ffi_closure *cl; void *code; } lf_fn;

static int lf_make(lf_fn *f, int nfixed, int nargs, ffi_type *rt, ffi_type **at) {
	ffi_status s = nfixed >= 0
		? ffi_prep_cif_var(&f->cif, FFI_DEFAULT_ABI, nfixed, nargs, rt, at)
		: ffi_prep_cif(&f->cif, FFI_DEFAULT_ABI, nargs, rt, at);
	if (s != FFI_OK) return 1;
	f->cl = ffi_closure_alloc(sizeof(ffi_closure), &f->code);
	if (!f->cl) return 2;
	if (ffi_prep_closure_loc(f->cl, &f->cif, lf_handler, NULL, f->code) != FFI_OK) {
		ffi_closure_free(f->cl);
		return 3;
	}
	return 0;
}
static void lf_unmake(lf_fn *f) { ffi_closure_free(f->cl); }
static void *lf_rec_at(int i) { return lf_rec + lf_recoff[i]; }
static void *lf_retbuf(void) { return lf_ret; }
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// ScalarKinds are the scalar types both goffi and libffi describe, in the
// order of the C scalars table.
const NumScalars = 11

// Type is one C type, built for libffi; the test builds the goffi
// descriptor for it in parallel.
type Type struct {
	ft      *C.ffi_type
	scalar  int // -1 for a struct
	Members []*Type
	owned   bool
}

// Scalar returns the libffi type of scalar k (0..NumScalars-1).
func Scalar(k int) *Type { return &Type{ft: C.lf_scalar(C.int(k)), scalar: k} }

// Struct returns a libffi struct of the given members. Free releases it.
func Struct(members []*Type) *Type {
	t := &Type{ft: C.lf_struct(C.int(len(members))), scalar: -1, Members: members, owned: true}
	for i, m := range members {
		C.lf_set(t.ft, C.int(i), m.ft)
	}
	return t
}

// IsStruct reports whether t is a struct.
func (t *Type) IsStruct() bool { return t.scalar < 0 }

// ScalarKind is t's scalar index, -1 for a struct.
func (t *Type) ScalarKind() int { return t.scalar }

// Size and Align are libffi's, valid after a Func using t was made.
func (t *Type) Size() uintptr  { return uintptr(C.lf_size(t.ft)) }
func (t *Type) Align() uintptr { return uintptr(C.lf_align(t.ft)) }

// Offsets are libffi's member offsets, valid after a Func using t was made.
func (t *Type) Offsets() ([]uintptr, error) {
	off := make([]C.size_t, len(t.Members))
	if len(off) == 0 {
		return nil, nil
	}
	if rc := C.lf_offsets(t.ft, &off[0]); rc != C.FFI_OK {
		return nil, fmt.Errorf("ffi_get_struct_offsets: %d", int(rc))
	}
	out := make([]uintptr, len(off))
	for i, o := range off {
		out[i] = uintptr(o)
	}
	return out, nil
}

// Free releases t and the structs inside it.
func (t *Type) Free() {
	for _, m := range t.Members {
		m.Free()
	}
	if t.owned {
		C.lf_free_struct(t.ft)
		t.owned = false
	}
}

// Func is a libffi closure of one signature: it records the arguments it
// receives and returns the bytes put in RetBuf.
type Func struct {
	f     *C.lf_fn
	atype *C.ffi_type
	at    **C.ffi_type
}

// NewFunc makes a closure. nfixed < 0 means not variadic. ret nil is void.
func NewFunc(nfixed int, ret *Type, args []*Type) (*Func, error) {
	f := (*C.lf_fn)(C.calloc(1, C.size_t(unsafe.Sizeof(C.lf_fn{}))))
	n := len(args)
	at := (**C.ffi_type)(C.calloc(C.size_t(n+1), C.size_t(unsafe.Sizeof((*C.ffi_type)(nil)))))
	as := unsafe.Slice(at, n+1)
	for i, a := range args {
		as[i] = a.ft
	}
	rt := C.lf_void()
	if ret != nil {
		rt = ret.ft
	}
	if rc := C.lf_make(f, C.int(nfixed), C.int(n), rt, at); rc != 0 {
		C.free(unsafe.Pointer(at))
		C.free(unsafe.Pointer(f))
		return nil, fmt.Errorf("libffi refuses the signature (%d)", int(rc))
	}
	return &Func{f: f, at: at}, nil
}

// Code is the closure's entry point, for goffi to call.
func (f *Func) Code() unsafe.Pointer { return f.f.code }

// Received returns the bytes argument i arrived with (size n).
func Received(i int, n uintptr) []byte {
	return C.GoBytes(C.lf_rec_at(C.int(i)), C.int(n))
}

// RetBuf is where the closure takes its result from.
func RetBuf() []byte { return unsafe.Slice((*byte)(C.lf_retbuf()), 512) }

// Free releases the closure.
func (f *Func) Free() {
	C.lf_unmake(f.f)
	C.free(unsafe.Pointer(f.at))
	C.free(unsafe.Pointer(f.f))
}
