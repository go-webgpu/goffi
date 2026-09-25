#!/bin/sh
# SPDX-License-Identifier: MIT
# SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors
#
# test-netbsd-vm.sh — run goffi's test suite on a real NetBSD system.
#
# CI runs this inside a NetBSD VM (vmactions/netbsd-vm, see the test-netbsd
# job in .github/workflows/ci.yml). Cross-compiling for NetBSD proves the code
# builds; only running it proves the call path, callbacks, dlopen and
# internal/fakecgo work against NetBSD's libc and rtld. The first run is also
# what settles that environ/__progname/__ps_strings need no dynamic export.
#
# Requires Go in /usr/local/go and the base system C compiler (cc).
#
# Scope: the CGO_ENABLED=0 suite is the contract and runs first; the
# CGO_ENABLED=1 suite runs next (NetBSD ships the dlopen family in libc, and
# goffi's cgo mode has its own limitations on Linux only). NetBSD race
# coverage is not claimed yet; the race detector stays covered by the Linux
# cgo=1 legs.

set -eu

PATH=/usr/local/go/bin:$PATH
export PATH

# The C-backed end-to-end tests build ffi/testdata/structtest.c with $CC
# (default gcc, which the base system does not ship). Use the system compiler
# and fail, instead of skipping, if the library cannot be built.
CC=cc
GOFFI_REQUIRE_TESTLIB=1
export CC GOFFI_REQUIRE_TESTLIB

echo "=> system"
uname -a
go version
cc --version
go env GOOS GOARCH CC

failed=""

echo "=> go test CGO_ENABLED=0"
CGO_ENABLED=0 go test -count=1 ./... || failed="$failed cgo0"

echo "=> go test CGO_ENABLED=1"
CGO_ENABLED=1 go test -count=1 ./... || failed="$failed cgo1"

if [ -n "$failed" ]; then
	echo "FAILED legs:$failed"
	exit 1
fi
echo "=> NetBSD VM tests OK"
