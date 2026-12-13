/* SPDX-License-Identifier: MIT
 * SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors
 *
 * ffi.h: the part of libffi's public API that libffi's tests use,
 * implemented on top of goffi (shim.c, shim.go) so that the tests compile
 * unchanged. Type codes and struct layouts follow libffi's ffi.h. LP64 only.
 */
#ifndef GOFFI_LIBFFI_SHIM_H
#define GOFFI_LIBFFI_SHIM_H

#include <stddef.h>
#include <limits.h>

#ifdef __cplusplus
extern "C" {
#endif

#define FFI_TYPE_VOID       0
#define FFI_TYPE_INT        1
#define FFI_TYPE_FLOAT      2
#define FFI_TYPE_DOUBLE     3
#define FFI_TYPE_LONGDOUBLE 4
#define FFI_TYPE_UINT8      5
#define FFI_TYPE_SINT8      6
#define FFI_TYPE_UINT16     7
#define FFI_TYPE_SINT16     8
#define FFI_TYPE_UINT32     9
#define FFI_TYPE_SINT32     10
#define FFI_TYPE_UINT64     11
#define FFI_TYPE_SINT64     12
#define FFI_TYPE_STRUCT     13
#define FFI_TYPE_POINTER    14
#define FFI_TYPE_COMPLEX    15
#define FFI_TYPE_LAST       FFI_TYPE_COMPLEX

typedef unsigned long ffi_arg;
typedef signed long ffi_sarg;
#define FFI_SIZEOF_ARG 8
#define FFI_64_BIT_MAX 9223372036854775807

typedef enum ffi_abi {
	FFI_FIRST_ABI = 1,
	FFI_GOFFI,
	FFI_LAST_ABI,
	FFI_DEFAULT_ABI = FFI_GOFFI
} ffi_abi;

typedef enum {
	FFI_OK = 0,
	FFI_BAD_TYPEDEF,
	FFI_BAD_ABI,
	FFI_BAD_ARGTYPE
} ffi_status;

typedef struct _ffi_type {
	size_t size;
	unsigned short alignment;
	unsigned short type;
	struct _ffi_type **elements;
} ffi_type;

typedef struct {
	ffi_abi abi;
	unsigned nargs;
	ffi_type **arg_types;
	ffi_type *rtype;
	unsigned bytes;
	unsigned flags;
} ffi_cif;

extern ffi_type ffi_type_void;
extern ffi_type ffi_type_uint8;
extern ffi_type ffi_type_sint8;
extern ffi_type ffi_type_uint16;
extern ffi_type ffi_type_sint16;
extern ffi_type ffi_type_uint32;
extern ffi_type ffi_type_sint32;
extern ffi_type ffi_type_uint64;
extern ffi_type ffi_type_sint64;
extern ffi_type ffi_type_float;
extern ffi_type ffi_type_double;
extern ffi_type ffi_type_pointer;
extern ffi_type ffi_type_longdouble;
extern ffi_type ffi_type_complex_float;
extern ffi_type ffi_type_complex_double;
extern ffi_type ffi_type_complex_longdouble;

#define ffi_type_uchar     ffi_type_uint8
#define ffi_type_schar     ffi_type_sint8
#define ffi_type_ushort    ffi_type_uint16
#define ffi_type_sshort    ffi_type_sint16
#define ffi_type_uint      ffi_type_uint32
#define ffi_type_sint      ffi_type_sint32
#define ffi_type_ulong     ffi_type_uint64
#define ffi_type_slong     ffi_type_sint64
#define ffi_type_ulonglong ffi_type_uint64
#define ffi_type_slonglong ffi_type_sint64

#define FFI_CLOSURES 1
#define FFI_GO_CLOSURES 0
#define FFI_NATIVE_RAW_API 0
#define FFI_TRAMPOLINE_SIZE 32

typedef struct {
	void *code;
	ffi_cif *cif;
	void (*fun)(ffi_cif *, void *, void **, void *);
	void *user_data;
} ffi_closure;

ffi_status ffi_prep_cif(ffi_cif *cif, ffi_abi abi, unsigned int nargs,
	ffi_type *rtype, ffi_type **atypes);
ffi_status ffi_prep_cif_var(ffi_cif *cif, ffi_abi abi, unsigned int nfixedargs,
	unsigned int ntotalargs, ffi_type *rtype, ffi_type **atypes);
void ffi_call(ffi_cif *cif, void (*fn)(void), void *rvalue, void **avalue);
ffi_status ffi_get_struct_offsets(ffi_abi abi, ffi_type *struct_type,
	size_t *offsets);

void *ffi_closure_alloc(size_t size, void **code);
void ffi_closure_free(void *);
ffi_status ffi_prep_closure_loc(ffi_closure *, ffi_cif *,
	void (*fun)(ffi_cif *, void *, void **, void *), void *user_data,
	void *codeloc);

#define FFI_FN(f) ((void (*)(void))(f))

#ifdef __cplusplus
}
#endif

#endif
