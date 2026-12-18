// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// A library whose constructor calls back into Go while dlopen is running.
// See TestLoadLibrary_ConstructorCallbackMovesStack.
#define _GNU_SOURCE
#include <dlfcn.h>

__attribute__((constructor)) static void ctorhook_init(void) {
    void (**hook)(void) = (void (**)(void))dlsym(RTLD_DEFAULT, "goffi_ctor_hook");
    if (hook != 0 && *hook != 0) {
        (*hook)();
    }
}

int ctorhook_marker(void) { return 42; }
