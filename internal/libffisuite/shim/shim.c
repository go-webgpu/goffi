// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffisuite && linux && (amd64 || arm64)

// The C half of the libffi API on top of goffi: the type objects, the
// entry points that hand over to Go (shim.go), and closures, whose code
// is a small stub in executable memory that jumps to a goffi callback.

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>
#include "ffi.h"

ffi_type ffi_type_void = {1, 1, FFI_TYPE_VOID, NULL};
ffi_type ffi_type_uint8 = {1, 1, FFI_TYPE_UINT8, NULL};
ffi_type ffi_type_sint8 = {1, 1, FFI_TYPE_SINT8, NULL};
ffi_type ffi_type_uint16 = {2, 2, FFI_TYPE_UINT16, NULL};
ffi_type ffi_type_sint16 = {2, 2, FFI_TYPE_SINT16, NULL};
ffi_type ffi_type_uint32 = {4, 4, FFI_TYPE_UINT32, NULL};
ffi_type ffi_type_sint32 = {4, 4, FFI_TYPE_SINT32, NULL};
ffi_type ffi_type_uint64 = {8, 8, FFI_TYPE_UINT64, NULL};
ffi_type ffi_type_sint64 = {8, 8, FFI_TYPE_SINT64, NULL};
ffi_type ffi_type_float = {4, 4, FFI_TYPE_FLOAT, NULL};
ffi_type ffi_type_double = {8, 8, FFI_TYPE_DOUBLE, NULL};
ffi_type ffi_type_pointer = {8, 8, FFI_TYPE_POINTER, NULL};
ffi_type ffi_type_longdouble = {sizeof(long double), _Alignof(long double), FFI_TYPE_LONGDOUBLE, NULL};
ffi_type ffi_type_complex_float = {8, 4, FFI_TYPE_COMPLEX, NULL};
ffi_type ffi_type_complex_double = {16, 8, FFI_TYPE_COMPLEX, NULL};
ffi_type ffi_type_complex_longdouble = {2 * sizeof(long double), _Alignof(long double), FFI_TYPE_COMPLEX, NULL};

// Implemented in shim.go.
extern int goffiShimPrep(ffi_cif *cif, int nfixed);
extern void goffiShimCall(ffi_cif *cif, void *fn, void *rvalue, void **avalue);
extern uintptr_t goffiShimClosure(ffi_closure *cl);
extern int goffiShimOffsets(ffi_type *t, size_t *offsets);

static ffi_status prep(ffi_cif *cif, ffi_abi abi, unsigned nargs, ffi_type *rtype,
	ffi_type **atypes, int nfixed) {
	cif->abi = abi;
	cif->nargs = nargs;
	cif->arg_types = atypes;
	cif->rtype = rtype;
	cif->bytes = 0;
	cif->flags = 0;
	if (abi != FFI_DEFAULT_ABI)
		return FFI_BAD_ABI;
	return (ffi_status)goffiShimPrep(cif, nfixed);
}

ffi_status ffi_prep_cif(ffi_cif *cif, ffi_abi abi, unsigned int nargs,
	ffi_type *rtype, ffi_type **atypes) {
	return prep(cif, abi, nargs, rtype, atypes, -1);
}

ffi_status ffi_prep_cif_var(ffi_cif *cif, ffi_abi abi, unsigned int nfixedargs,
	unsigned int ntotalargs, ffi_type *rtype, ffi_type **atypes) {
	if (nfixedargs > ntotalargs)
		return FFI_BAD_ARGTYPE;
	// As libffi: no float or narrow integer after the "...", since C
	// promotes them.
	for (unsigned i = nfixedargs; i < ntotalargs; i++) {
		unsigned short t = atypes[i]->type;
		if (t == FFI_TYPE_FLOAT || t == FFI_TYPE_UINT8 || t == FFI_TYPE_SINT8 ||
		    t == FFI_TYPE_UINT16 || t == FFI_TYPE_SINT16)
			return FFI_BAD_ARGTYPE;
	}
	return prep(cif, abi, ntotalargs, rtype, atypes, (int)nfixedargs);
}

void ffi_call(ffi_cif *cif, void (*fn)(void), void *rvalue, void **avalue) {
	goffiShimCall(cif, (void *)fn, rvalue, avalue);
}

ffi_status ffi_get_struct_offsets(ffi_abi abi, ffi_type *t, size_t *offsets) {
	if (abi != FFI_DEFAULT_ABI)
		return FFI_BAD_ABI;
	if (t->type != FFI_TYPE_STRUCT)
		return FFI_BAD_TYPEDEF;
	return (ffi_status)goffiShimOffsets(t, offsets);
}

// Closures. ffi_closure_alloc gives each closure a page of executable
// memory for its code, which ffi_prep_closure_loc fills with a jump to the
// goffi callback made for the closure's signature.

static size_t page_size(void) { return (size_t)sysconf(_SC_PAGESIZE); }

void *ffi_closure_alloc(size_t size, void **code) {
	void *page = mmap(NULL, page_size(), PROT_READ | PROT_WRITE | PROT_EXEC,
		MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
	if (page == MAP_FAILED)
		return NULL;
	if (size < sizeof(ffi_closure))
		size = sizeof(ffi_closure);
	ffi_closure *cl = calloc(1, size);
	cl->code = page;
	if (code)
		*code = page;
	return cl;
}

void ffi_closure_free(void *p) {
	ffi_closure *cl = p;
	if (!cl)
		return;
	munmap(cl->code, page_size());
	free(cl);
}

static void write_jump(void *code, uintptr_t target) {
	unsigned char *p = code;
#if defined(__x86_64__)
	// movabs r11, target; jmp r11 (rax holds the vector register count
	// of a variadic call, so the stub must not touch it).
	p[0] = 0x49; p[1] = 0xBB;
	memcpy(p + 2, &target, 8);
	p[10] = 0x41; p[11] = 0xFF; p[12] = 0xE3;
	__builtin___clear_cache((char *)p, (char *)p + 13);
#elif defined(__aarch64__)
	// ldr x16, #8; br x16; .quad target
	uint32_t ins[2] = {0x58000050, 0xD61F0200};
	memcpy(p, ins, 8);
	memcpy(p + 8, &target, 8);
	__builtin___clear_cache((char *)p, (char *)p + 16);
#else
#error "libffi shim: unsupported architecture"
#endif
}

ffi_status ffi_prep_closure_loc(ffi_closure *cl, ffi_cif *cif,
	void (*fun)(ffi_cif *, void *, void **, void *), void *user_data,
	void *codeloc) {
	cl->cif = cif;
	cl->fun = fun;
	cl->user_data = user_data;
	uintptr_t target = goffiShimClosure(cl);
	if (!target)
		return FFI_BAD_TYPEDEF;
	write_jump(codeloc ? codeloc : cl->code, target);
	return FFI_OK;
}

void goffi_shim_call_fun(ffi_closure *cl, void *ret, void **args) {
	cl->fun(cl->cif, ret, args, cl->user_data);
}

void goffi_shim_unsupported(const char *why) {
	fflush(stdout);
	fprintf(stderr, "GOFFI-UNSUPPORTED: %s\n", why);
	fflush(stderr);
}
