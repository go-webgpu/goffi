#!/usr/bin/env bash
set -euo pipefail

# Verify that a default CGO_ENABLED=0 goffi build runs on musl.
#
# A default binary names the glibc loader in PT_INTERP, so execve fails on
# Alpine with a misleading ENOENT about the binary itself. Its DT_NEEDED
# entries (libc.so.6, libdl.so.2, libpthread.so.0) need no rewriting: musl's
# loader treats every lib{c,pthread,rt,m,dl,util,xnet}.* name as a reserved
# alias of itself and resolves it to the musl libc object. The fix is the
# interpreter alone -- build natively on Alpine, or pass
# -ldflags="-I /lib/ld-musl-<arch>.so.1" when cross-building.
#
# This script checks the artifacts statically (interpreter and SONAME sets),
# then executes cmd/musl-probe inside an Alpine userland, picking the
# strongest mechanism available:
#
#   1. docker run alpine        (CI runners) - kernel resolves PT_INTERP
#   2. chroot into a minirootfs (root)       - kernel resolves PT_INTERP
#   3. ld-musl invoked directly (fallback)   - bypasses PT_INTERP; exercises
#                                              the musl code paths but does
#                                              NOT prove the interpreter
#
# Set GOFFI_MUSL_REQUIRE_INTERP=1 to fail unless mechanism 1 or 2 was used
# (the CI job does). The negative control -- a default build must fail to
# start in the same userland -- runs whenever the interpreter is exercised.

ALPINE_IMAGE=alpine:3.24
ROOTFS_VERSION=3.24.1
ROOTFS_URL="https://dl-cdn.alpinelinux.org/alpine/v3.24/releases/x86_64/alpine-minirootfs-${ROOTFS_VERSION}-x86_64.tar.gz"
ROOTFS_SHA256=41f73e3cf5fa919b8aa5ca6b30dc48f0da2720776d7423e2a7748211456fe081

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

export CGO_ENABLED=0

musl_interp() {
	case "$1" in
	amd64) echo /lib/ld-musl-x86_64.so.1 ;;
	arm64) echo /lib/ld-musl-aarch64.so.1 ;;
	*) echo "" ;;
	esac
}

echo "==> Building for linux/amd64 and linux/arm64 with the musl interpreter"
for arch in amd64 arm64; do
	interp=$(musl_interp "$arch")
	GOOS=linux GOARCH="$arch" go build -ldflags="-I $interp" ./...
	echo "  ok   linux/${arch} (-I $interp)"
done

echo "==> Verifying interpreter and SONAMEs (amd64 and arm64)"
go test -run TestMuslInterpArtifacts -v ./ffi

host_arch=$(uname -m)
case "$host_arch" in
x86_64) host_arch=amd64 ;;
aarch64) host_arch=arm64 ;;
esac
host_interp=$(musl_interp "$host_arch")
if [ -z "$host_interp" ]; then
	echo "SKIP runtime probe: host arch $host_arch is not amd64/arm64"
	exit 0
fi

echo "==> Building the runtime probe for ${host_arch}"
probe=$(mktemp -d)
trap 'rm -rf "$probe"' EXIT
GOOS=linux GOARCH="$host_arch" go build -ldflags="-I $host_interp" -o "$probe/musl-probe" ./cmd/musl-probe
GOOS=linux GOARCH="$host_arch" go build -o "$probe/musl-probe-default" ./cmd/musl-probe

interp_proven=0

run_in_alpine() { # $1 = binary name inside the mount, $2 = ...env args
	local bin=$1
	shift
	if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
		echo "==> docker: running $bin in ${ALPINE_IMAGE} (kernel resolves PT_INTERP)"
		docker run --rm -v "$probe:/p:ro" -e "$@" "$ALPINE_IMAGE" \
			sh -c "apk add --no-cache -q zlib >/dev/null && /p/$bin"
		return $?
	fi
	if [ "$(id -u)" = 0 ] && [ "$host_arch" = amd64 ]; then
		if [ ! -d "$probe/rootfs" ]; then
			echo "==> No docker; fetching Alpine minirootfs ${ROOTFS_VERSION}"
			curl -fsSL "$ROOTFS_URL" -o "$probe/rootfs.tar.gz"
			echo "${ROOTFS_SHA256}  $probe/rootfs.tar.gz" | sha256sum -c -
			mkdir -p "$probe/rootfs"
			tar xzf "$probe/rootfs.tar.gz" -C "$probe/rootfs"
		fi
		cp "$probe/musl-probe" "$probe/rootfs/musl-probe"
		cp "$probe/musl-probe-default" "$probe/rootfs/musl-probe-default"
		echo "==> chroot: running $bin (kernel resolves PT_INTERP)"
		local envp=""
		for e in "$@"; do envp="$envp $e"; done
		# shellcheck disable=SC2086
		chroot "$probe/rootfs" env $envp "/$bin"
		return $?
	fi
	return 2
}

set +e
run_in_alpine musl-probe GOFFI_PROBE_REQUIRE_LIBZ=1
rc=$?
set -e
if [ $rc -eq 0 ]; then
	interp_proven=1

	echo "==> Negative control: the default build must not start here"
	set +e
	run_in_alpine musl-probe-default GOFFI_PROBE_REQUIRE_LIBZ=1 >/dev/null 2>&1
	neg=$?
	set -e
	if [ $neg -eq 0 ]; then
		echo "FAIL negative control: the default (glibc-interp) build started under musl" >&2
		exit 1
	fi
	echo "  ok   default build failed to start, as expected"
elif [ $rc -eq 2 ] && [ "$host_arch" = amd64 ]; then
	echo "==> No docker and no root; running the probe through ld-musl directly"
	echo "    (bypasses PT_INTERP: exercises the code paths, not the interpreter)"
	rootfs="$probe/rootfs"
	if [ ! -d "$rootfs" ]; then
		curl -fsSL "$ROOTFS_URL" -o "$probe/rootfs.tar.gz"
		echo "${ROOTFS_SHA256}  $probe/rootfs.tar.gz" | sha256sum -c -
		mkdir -p "$rootfs"
		tar xzf "$probe/rootfs.tar.gz" -C "$rootfs"
	fi
	LD_LIBRARY_PATH="$rootfs/lib" \
		"$rootfs/lib/ld-musl-x86_64.so.1" "$probe/musl-probe"
else
	echo "FAIL runtime probe: no docker, no root (exit $rc)" >&2
	exit 1
fi

if [ "$interp_proven" != 1 ] && [ "${GOFFI_MUSL_REQUIRE_INTERP:-}" != "" ]; then
	echo "FAIL GOFFI_MUSL_REQUIRE_INTERP is set but PT_INTERP was never exercised" >&2
	exit 1
fi

echo "==> musl verification OK"
