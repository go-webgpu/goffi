#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors
#
# bench-callbacks.sh — compare goffi's callback benchmarks between two
# commits, fairly: both test binaries are built first, then run in turns
# (old, new, old, new, ...) so that a change in machine load lands on both,
# and the results go through benchstat.
#
# Usage:
#   scripts/bench-callbacks.sh OLD [NEW]
#
# OLD and NEW are commits; NEW defaults to the working tree. Both must
# contain the benchmarks matched by BENCH (ffi/callback_bench_test.go).
#
# Environment:
#   BENCH      benchmark pattern            (default: CallbackFrom)
#   BENCHTIME  -test.benchtime per run      (default: 1000000x)
#   COUNT      runs per commit              (default: 8)
#   CPU        pin every run to this CPU with taskset, e.g. CPU=4
#              (default: not pinned; pinning steadies single-thread results)
#   CGO        CGO_ENABLED for the builds   (default: 0)
#
# Needs a C compiler (the benchmarks call back from testdata/structtest.c)
# and benchstat on PATH (go install golang.org/x/perf/cmd/benchstat@latest);
# without benchstat the raw results are left in the output directory.

set -euo pipefail

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
	sed -n '/^# Usage:/,/^# Needs/p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
fi

OLD="$1"
NEW="${2:-}"
BENCH="${BENCH:-CallbackFrom}"
BENCHTIME="${BENCHTIME:-1000000x}"
COUNT="${COUNT:-8}"
CGO="${CGO:-0}"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$(mktemp -d)"
WORK="$(mktemp -d)"
cleanup() {
	for wt in "${WORK}"/old "${WORK}"/new; do
		[ -d "${wt}" ] && git -C "${ROOT}" worktree remove --force "${wt}" >/dev/null 2>&1 || true
	done
	rm -rf "${WORK}"
}
trap cleanup EXIT

# checkout NAME REF: a detached worktree of REF, or the working tree itself
# when REF is empty. Prints its directory.
checkout() {
	if [ -z "$2" ]; then
		echo "${ROOT}"
		return
	fi
	git -C "${ROOT}" worktree add --detach "${WORK}/$1" "$2" >/dev/null 2>&1 ||
		{ echo "bench-callbacks: cannot check out $2" >&2; exit 1; }
	echo "${WORK}/$1"
}

OLD_DIR="$(checkout old "${OLD}")"
NEW_DIR="$(checkout new "${NEW}")"

for side in old new; do
	dir="${OLD_DIR}"
	[ "${side}" = new ] && dir="${NEW_DIR}"
	echo "building ${side} ($(git -C "${dir}" rev-parse --short HEAD)$([ "${dir}" = "${ROOT}" ] && echo ' + working tree'))"
	(cd "${dir}" && CGO_ENABLED="${CGO}" go test -c -o "${OUT}/${side}.test" ./ffi)
done

PIN=()
if [ -n "${CPU:-}" ]; then
	PIN=(taskset -c "${CPU}")
fi

for round in $(seq "${COUNT}"); do
	echo "round ${round}/${COUNT}"
	for side in old new; do
		dir="${OLD_DIR}"
		[ "${side}" = new ] && dir="${NEW_DIR}"
		# From ffi/, where the tests find testdata/structtest.c.
		(cd "${dir}/ffi" && GOFFI_REQUIRE_TESTLIB=1 "${PIN[@]}" "${OUT}/${side}.test" \
			-test.run '^$' -test.bench "${BENCH}" -test.benchtime "${BENCHTIME}" \
			-test.benchmem) | grep -E '^(Benchmark|goos|goarch|pkg|cpu)' >>"${OUT}/${side}.txt"
	done
done

if command -v benchstat >/dev/null 2>&1; then
	(cd "${OUT}" && benchstat old.txt new.txt)
else
	echo "benchstat not found; raw results:"
fi
echo "results: ${OUT}/old.txt ${OUT}/new.txt"
