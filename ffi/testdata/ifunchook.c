// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// A library with a GNU indirect function: dlsym() runs its resolver, and the
// resolver calls back into Go. See TestGetSymbol_IfuncResolverMovesStack.
#define _GNU_SOURCE
#include <dlfcn.h>

static int ifunc_impl(void) { return 7; }

static void *ifunc_resolve(void) {
    void (**hook)(void) = (void (**)(void))dlsym(RTLD_DEFAULT, "goffi_ctor_hook");
    if (hook != 0 && *hook != 0) {
        (*hook)();
    }
    return (void *)ifunc_impl;
}

int ifunc_marker(void) __attribute__((ifunc("ifunc_resolve")));
