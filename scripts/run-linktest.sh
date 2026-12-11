#!/bin/sh
# SPDX-License-Identifier: MIT
# SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors
#
# run-linktest.sh — check that goffi links and works next to other code that
# calls C (#72), in every link mode the Go toolchain offers.
#
# testdata/linktest is a separate module (it depends on ebitengine/purego,
# goffi does not). The program calls getpid through goffi, purego and an
# ordinary cgo package, and checks goffi's errno capture.
#
#   CGO_ENABLED=1, default link mode   the cgo package and purego make cmd/link
#                                      use the external linker
#   CGO_ENABLED=1, -linkmode=external  explicit external linking: goffi with
#                                      the cgo package and purego, goffi with
#                                      the cgo package alone, and goffi with
#                                      purego alone
#   CGO_ENABLED=1, -buildmode=c-shared and c-archive (link only; both modes
#                                      always link externally)
#   CGO_ENABLED=0, -tags nofakecgo     the documented workaround for goffi +
#                                      purego without cgo (#22)
#
# On Linux the CGO_ENABLED=1 steps build with -tags goffi_cgo_dl: goffi's
# default profile reaches dlopen through dynamic-import stubs that only the
# internal linker resolves, and the tag swaps them for a cgo bridge. Two more
# steps there pin each profile's link mode with the goffi-only program: a
# default CGO_ENABLED=1 build links internally, and a goffi_cgo_dl one
# externally.
#
# Every step runs even if an earlier one fails; the script fails at the end.
# Run from the repository root. Needs a C compiler ($CC, default cc/gcc).

set -u

cd "$(dirname "$0")/../testdata/linktest" || exit 1

out=${TMPDIR:-/tmp}/goffi-linktest.$$
mkdir -p "$out" || exit 1
trap 'rm -rf "$out"' EXIT

failed=""

step() {
	name=$1
	shift
	echo "=> linktest: $name"
	if "$@"; then
		echo "   ok: $name"
	else
		echo "   FAIL: $name"
		failed="$failed [$name]"
	fi
}

# tags joins build tags into one -tags flag, skipping empty ones.
tags() {
	list=""
	for tag in "$@"; do
		[ -n "$tag" ] && list="${list:+$list,}$tag"
	done
	echo "-tags=$list"
}

# links_goffi_only builds the goffi-only program with CGO_ENABLED=1 under the
# build tag in $1 (empty for the default profile), checks that cmd/link used
# the link mode in $2 (internal or external), and runs it. cmd/link -v logs a
# "host link:" line only when it hands the link to the external linker.
links_goffi_only() {
	log="$out/goffionly-$2.log"
	if ! CGO_ENABLED=1 go build -buildvcs=false "$(tags "$1")" -ldflags=-v -o "$out/goffionly-$2" ./goffionly >"$log" 2>&1; then
		cat "$log"
		return 1
	fi
	if grep -q 'host link' "$log"; then
		linked=external
	else
		linked=internal
	fi
	if [ "$linked" != "$2" ]; then
		echo "   linked $linked, want $2"
		return 1
	fi
	"$out/goffionly-$2"
}

# purego's fakecgo, like goffi's, needs -std on FreeBSD with CGO_ENABLED=0.
nocgo_gcflags=""
if [ "$(go env GOOS)" = freebsd ]; then
	nocgo_gcflags="-gcflags=github.com/ebitengine/purego/internal/fakecgo=-std"
fi

bridge=""
if [ "$(go env GOOS)" = linux ]; then
	bridge=goffi_cgo_dl
fi

go version
go env GOOS GOARCH CC

if [ "$(go env GOOS)" = linux ]; then
	step "cgo=1 default profile, goffi only: links internally" links_goffi_only "" internal
	step "cgo=1 -tags goffi_cgo_dl, goffi only: links externally" links_goffi_only goffi_cgo_dl external
fi
step "cgo=1 default link, goffi + cgo package + purego" env CGO_ENABLED=1 go run "$(tags "$bridge")" .
step "cgo=1 -linkmode=external, goffi + cgo package + purego" env CGO_ENABLED=1 go run "$(tags "$bridge")" -ldflags=-linkmode=external .
step "cgo=1 -linkmode=external, goffi + cgo package" env CGO_ENABLED=1 go run "$(tags "$bridge" linktest_no_purego)" -ldflags=-linkmode=external .
step "cgo=1 -linkmode=external, goffi + purego" env CGO_ENABLED=1 go run "$(tags "$bridge" linktest_no_cpkg)" -ldflags=-linkmode=external .
step "cgo=1 -buildmode=c-shared" env CGO_ENABLED=1 go build -buildvcs=false "$(tags "$bridge")" -buildmode=c-shared -o "$out/liblinktest.so" ./clib
step "cgo=1 -buildmode=c-archive" env CGO_ENABLED=1 go build -buildvcs=false "$(tags "$bridge")" -buildmode=c-archive -o "$out/liblinktest.a" ./clib
step "cgo=0 -tags nofakecgo (#22)" env CGO_ENABLED=0 go run -tags nofakecgo $nocgo_gcflags .

if [ -n "$failed" ]; then
	echo "linktest FAIL:$failed"
	exit 1
fi
echo "linktest PASS: all link modes"
