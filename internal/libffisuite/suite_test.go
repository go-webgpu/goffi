// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffisuite && cgo && linux && (amd64 || arm64)

// Package libffisuite runs libffi's own test suite (testdata/libffi,
// vendored unmodified) against goffi. shim/ implements libffi's API on
// top of goffi, so each test's ffi_call and closures go through goffi,
// and its checks and expected output decide whether goffi got it right.
//
//	CGO_ENABLED=1 go test -tags goffi_libffisuite -v ./internal/libffisuite
//
// GOFFI_LIBFFI_ONLY=<name>[,<name>] runs only those tests, and
// GOFFI_LIBFFI_KEEP=<dir> keeps the generated program.
package libffisuite

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// skip lists the tests that can't apply to goffi, with the reason.
var skip = map[string]string{
	"bpo_38748":              "x86-32 stdcall",
	"closure_loc_fn0":        "libffi's closure memory layout",
	"err_vector_unsupported": "libffi's vector types",
	"longjmp":                "longjmp across call frames, which Go doesn't allow",
}

type descriptorCheck struct {
	differs   bool
	assertion string
	reason    string
}

// Probe goffi directly, independently of the shim and the C test results.
// The nesting limit (#147) and void size check (#154) can land separately.
func descriptorChecks() map[string]descriptorCheck {
	void := &types.TypeDescriptor{Kind: types.VoidType, Alignment: 1}
	nested := types.UInt8TypeDescriptor
	for range 1000 { // DEEP in generic_struct_nesting.c
		nested = &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{nested}}
	}
	return map[string]descriptorCheck{
		"err_bad_size": sizeCheck(runtime.GOARCH),
		"err_bad_typedef": {
			ffi.PrepareCallInterface(&types.CallInterface{}, types.DefaultCall, void, nil) == nil,
			"ffi_prep_cif(&cif, FFI_DEFAULT_ABI, 0, &badType, arg_types) == FFI_BAD_TYPEDEF",
			"libffi rejects a void type whose size is 0; goffi ignores the size of a void result",
		},
		"generic_struct_nesting": {
			ffi.PrepareCallInterface(&types.CallInterface{}, types.DefaultCall, types.UInt8TypeDescriptor, []*types.TypeDescriptor{nested}) == nil,
			"ffi_prep_cif (&cif, ABI_NUM, 1, &ffi_type_uint8, arg_types) == FFI_BAD_TYPEDEF",
			"libffi refuses 1000 levels of struct nesting; goffi accepts them",
		},
	}
}

// err_bad_size first checks a wrapping layout. It then passes the same
// 1 GiB struct as an argument and as a result. AAPCS64 passes it indirectly,
// so goffi accepts the argument. On amd64 the argument exceeds the stack
// limit and the first difference is the result.
func sizeCheck(arch string) descriptorCheck {
	if arch == "arm64" {
		return descriptorCheck{
			true,
			"ffi_prep_cif (&cif, FFI_DEFAULT_ABI, 1, &ffi_type_void, args) == FFI_BAD_TYPEDEF",
			"goffi passes a 1 GiB struct argument indirectly on arm64",
		}
	}
	return descriptorCheck{
		true,
		"ffi_prep_cif (&cif, FFI_DEFAULT_ABI, 0, &huge, NULL) == FFI_BAD_TYPEDEF",
		"goffi accepts a 1 GiB struct result on amd64",
	}
}

// An earlier refusal can mark an unrelated failure as unsupported. Only
// accept the exact failed CHECK from the vendored test.
func (d descriptorCheck) matches(r result) bool {
	// The wrapping layout and the 1 GiB argument use identical CHECK text.
	// Require evidence that the shim already rejected the wrapping layout.
	if r.name == "err_bad_size" && r.status != statusUnsupported {
		return false
	}
	_, detail, ok := strings.Cut(r.detail, "Check failed:")
	line, _, _ := strings.Cut(strings.TrimSpace(detail), "\n")
	return ok && d.differs && (r.status == statusFail || r.status == statusUnsupported) && line == d.assertion
}

func TestSizeCheck(t *testing.T) {
	const prefix = "goffi rejects the signature: type validation failed for argTypes[0] (kind=12): struct member: size exceeds 1 GiB; then Check failed: "
	const arg = "ffi_prep_cif (&cif, FFI_DEFAULT_ABI, 1, &ffi_type_void, args) == FFI_BAD_TYPEDEF"
	const ret = "ffi_prep_cif (&cif, FFI_DEFAULT_ABI, 0, &huge, NULL) == FFI_BAD_TYPEDEF"
	for _, tc := range []struct{ arch, want, other string }{
		{"arm64", arg, ret},
		{"amd64", ret, arg},
	} {
		d := sizeCheck(tc.arch)
		if !d.matches(result{"err_bad_size", statusUnsupported, prefix + tc.want}) {
			t.Errorf("%s missed expected difference", tc.arch)
		}
		if d.matches(result{"err_bad_size", statusUnsupported, prefix + tc.other}) {
			t.Errorf("%s accepted the other ABI's assertion", tc.arch)
		}
		if d.matches(result{"err_bad_size", statusFail, "Check failed: " + arg}) {
			t.Errorf("%s masked failure to reject the wrapping layout", tc.arch)
		}
	}
}

func TestDescriptorCheck(t *testing.T) {
	d := descriptorCheck{true, "expected", "known difference"}
	r := result{"test", statusFail, "exit status 2: Check failed:\nexpected\nSIGABRT"}
	if !d.matches(r) {
		t.Fatal("missed expected CHECK")
	}
	for _, detail := range []string{"timed out", "SIGABRT", "Check failed: different", "Check failed: expected extra"} {
		if d.matches(result{"test", statusFail, detail}) || d.matches(result{"test", statusUnsupported, detail}) {
			t.Errorf("masked %q", detail)
		}
	}
	d.differs = false
	if d.matches(r) {
		t.Fatal("accepted a failure after goffi started rejecting the descriptor")
	}
}

// skipPrefix skips tests for other architectures or for parts of libffi
// that goffi has no counterpart for.
var skipPrefix = []struct{ prefix, why string }{
	{"x86_", "x86-32 calling conventions"},
	{"x32", "the x32 ABI"},
	{"ppc_", "PowerPC"},
	{"mips_", "MIPS"},
	{"rv_la_", "RISC-V and LoongArch"},
	{"arm_", "32-bit ARM"},
	{"align_stdcall", "x86-32 stdcall"},
	{"closure_thiscall", "x86-32 thiscall"},
	{"raw_", "libffi's raw API"},
	{"closure_raw", "libffi's raw API"},
	{"generic_raw", "libffi's raw API"},
	{"closure_trampoline_table", "libffi's closure allocator"},
	{"closure_mmap_failure", "libffi's closure allocator"},
	{"generic_closefrom", "libffi's closure allocator"},
	{"generic_dualmap", "libffi's closure allocator"},
	{"generic_fd_shortage", "libffi's closure allocator"},
	{"generic_threads_segments", "libffi's closure allocator"},
	{"err_bad_abi", "libffi's ABI enumeration"},
	{"plan", "libffi's call-plan API"},
}

// tcase is one test: a source file, and for bhaible's two files the
// number of the case to build (DGTEST), as libffi's own harness does.
type tcase struct {
	file   string // dir/name.c, relative to testdata/libffi
	dgtest int
}

func (c tcase) name() string {
	n := strings.TrimSuffix(filepath.Base(c.file), ".c")
	if c.dgtest > 0 {
		n += fmt.Sprintf("#%d", c.dgtest)
	}
	return n
}

// bhaibleCases is how many cases each bhaible file has (bhaible.exp).
var bhaibleCases = map[string]int{"test-call.c": 81, "test-callback.c": 80}

// The status of a test.
const (
	statusPass        = "pass"
	statusFail        = "fail"
	statusDiffers     = "differs"     // goffi differs from libffi by design
	statusUnsupported = "unsupported" // uses something goffi doesn't support
	statusSkip        = "skip"
	statusNoCompile   = "nocompile" // doesn't compile against the shim
)

type result struct {
	name   string
	status string // one of the status constants
	detail string
}

func TestLibffiSuite(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "internal", "libffisuite", "testdata", "libffi")
	var tests []tcase
	for _, dir := range []string{"libffi.call", "libffi.closures", "libffi.bhaible"} {
		files, _ := filepath.Glob(filepath.Join(src, dir, "*.c"))
		sort.Strings(files)
		for _, f := range files {
			file := filepath.Join(dir, filepath.Base(f))
			if dir != "libffi.bhaible" {
				tests = append(tests, tcase{file: file})
				continue
			}
			// testcases.c is included by the two test files.
			for n := 1; n <= bhaibleCases[filepath.Base(f)]; n++ {
				tests = append(tests, tcase{file: file, dgtest: n})
			}
		}
	}
	if only := os.Getenv("GOFFI_LIBFFI_ONLY"); only != "" {
		want := map[string]bool{}
		for _, n := range strings.Split(only, ",") {
			want[n] = true
		}
		var kept []tcase
		for _, tc := range tests {
			base := strings.SplitN(tc.name(), "#", 2)[0]
			if want[tc.name()] || want[base] {
				kept = append(kept, tc)
			}
		}
		if len(kept) == 0 {
			t.Fatalf("GOFFI_LIBFFI_ONLY=%q matches no test", only)
		}
		tests = kept
	}

	work := os.Getenv("GOFFI_LIBFFI_KEEP")
	if work == "" {
		work = t.TempDir()
	} else if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}

	var results []result
	var run []tcase
	for _, tc := range tests {
		if why, ok := skipReason(tc.name()); ok {
			results = append(results, result{tc.name(), statusSkip, why})
			continue
		}
		run = append(run, tc)
	}

	bin, nocompile := build(t, root, src, work, run)

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, tc := range run {
		if msg, bad := nocompile[i]; bad {
			results = append(results, result{tc.name(), statusNoCompile, msg})
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, tc tcase) {
			defer wg.Done()
			defer func() { <-sem }()
			r := runOne(bin, filepath.Join(src, tc.file), tc, i)
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
		}(i, tc)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].name < results[j].name })
	checks := descriptorChecks()
	count := map[string]int{}
	for _, r := range results {
		if d, ok := checks[r.name]; ok {
			switch {
			case d.matches(r):
				r.status = statusDiffers
				t.Logf("differs %s: %s", r.name, d.reason)
			case r.status == statusPass && d.differs:
				t.Errorf("%s unexpectedly passes (%s)", r.name, d.reason)
			case r.status == statusUnsupported:
				r.status = statusFail
			}
		}
		count[r.status]++
		switch r.status {
		case statusFail:
			t.Errorf("%s: %s", r.name, r.detail)
		case statusNoCompile:
			t.Errorf("%s doesn't compile against the shim: %s", r.name, r.detail)
		case statusUnsupported:
			t.Logf("unsupported %s: %s", r.name, r.detail)
		}
	}
	t.Logf("libffi suite: %d tests: %d pass, %d fail, %d differ from libffi by design, %d unsupported by goffi, %d skipped, %d don't compile",
		len(results), count[statusPass], count[statusFail], count[statusDiffers], count[statusUnsupported], count[statusSkip], count[statusNoCompile])
}

func skipReason(name string) (string, bool) {
	if why, ok := skip[name]; ok {
		return why, true
	}
	for _, p := range skipPrefix {
		if strings.HasPrefix(name, p.prefix) {
			return p.why, true
		}
	}
	return "", false
}

// build writes a Go program holding every test, each test's main renamed
// libffi_test_<i>, and builds it. Tests that don't compile against the
// shim are left out and returned with their first error.
func build(t *testing.T, root, src, work string, tests []tcase) (string, map[int]string) {
	t.Helper()
	// The shim goes into the program's main package with the tests: the
	// internal linker needs every C symbol the tests use defined in the
	// package that uses it.
	shimSrc := filepath.Join(root, "internal", "libffisuite", "shim")
	incDst := filepath.Join(work, "include")
	if err := os.MkdirAll(incDst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"shim.go", "shim.c", "ffi.h", "fficonfig.h"} {
		b, err := os.ReadFile(filepath.Join(shimSrc, f))
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasSuffix(f, ".h"):
			mustWrite(t, filepath.Join(incDst, f), b)
		case f == "shim.go":
			b = bytes.Replace(b, []byte("\npackage ffishim\n"), []byte("\npackage main\n"), 1)
			mustWrite(t, filepath.Join(work, f), b)
		default:
			mustWrite(t, filepath.Join(work, f), b)
		}
	}
	mustWrite(t, filepath.Join(work, "go.mod"), []byte(fmt.Sprintf(
		"module libffisuite\n\ngo 1.25\n\nrequire github.com/go-webgpu/goffi v0.0.0\n\nreplace github.com/go-webgpu/goffi => %q\n", root)))

	cc := os.Getenv("CC")
	if cc == "" {
		cc = "cc"
	}
	nocompile := map[int]string{}
	var ok []int
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, tc := range tests {
		w := wrapper(src, tc, i)
		path := filepath.Join(work, fmt.Sprintf("t%03d.c", i))
		mustWrite(t, path, []byte(w))
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, tc tcase, path string) {
			defer wg.Done()
			defer func() { <-sem }()
			obj := path + ".o"
			cmd := exec.Command(cc, "-c", "-w", "-I", incDst, "-o", obj, path)
			out, err := cmd.CombinedOutput()
			var renames string
			if err == nil {
				renames, err = localize(obj, i)
			}
			_ = os.Remove(obj)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				nocompile[i] = firstError(string(out) + err.Error())
				_ = os.Remove(path)
				return
			}
			// The tests go into one program, where two of them may define
			// the same global symbol: give each test's globals its own name.
			mustWrite(t, path, []byte(renames+wrapper(src, tc, i)))
			ok = append(ok, i)
		}(i, tc, path)
	}
	wg.Wait()
	sort.Ints(ok)

	var decl, cases strings.Builder
	for _, i := range ok {
		fmt.Fprintf(&decl, "extern int libffi_test_%d(void);\n", i)
		fmt.Fprintf(&cases, "\tcase %d: return ((mainfn)libffi_test_%d)(1, argv);\n", i, i)
	}
	main := fmt.Sprintf(`package main

/*
#cgo CFLAGS: -I${SRCDIR}/include -w
#include <stdio.h>
// Each test's main takes (void) or (argc, argv); call it as the latter.
typedef int (*mainfn)(int, char **);
%s
static int run(int i) {
	static char *argv[] = {"test", 0};
	// Unbuffered, so a failed CHECK's message survives its abort().
	setvbuf(stdout, NULL, _IONBF, 0);
	switch (i) {
%s	}
	return 99;
}
static void flush(void) { fflush(stdout); }
*/
import "C"

import (
	"os"
	"strconv"
)

func main() {
	i, _ := strconv.Atoi(os.Args[1])
	rc := C.run(C.int(i))
	C.flush()
	os.Exit(int(rc))
}
`, decl.String(), cases.String())
	mustWrite(t, filepath.Join(work, "main.go"), []byte(main))

	bin := filepath.Join(work, "suite")
	// goffi can't be linked with the external linker yet (#72).
	cmd := exec.Command("go", "build", "-tags", "goffi_libffisuite", "-ldflags=-linkmode=internal", "-o", bin, ".")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "GOWORK=off", "GOFLAGS=-mod=mod -buildvcs=false")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the suite: %v\n%s", err, out)
	}
	return bin, nocompile
}

// localize returns #defines that rename every global symbol the object
// defines, except the test's main, to a name of its own.
func localize(obj string, i int) (string, error) {
	out, err := exec.Command("nm", "-g", "--defined-only", obj).Output()
	if err != nil {
		return "", fmt.Errorf("nm: %w", err)
	}
	var b strings.Builder
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 3 {
			continue
		}
		sym := f[2]
		if sym == fmt.Sprintf("libffi_test_%d", i) {
			continue
		}
		fmt.Fprintf(&b, "#define %s %s__t%d\n", sym, sym, i)
	}
	return b.String(), nil
}

func wrapper(src string, tc tcase, i int) string {
	w := fmt.Sprintf("#define main libffi_test_%d\n#include %q\n", i, filepath.Join(src, tc.file))
	if tc.dgtest > 0 {
		w = fmt.Sprintf("#define DGTEST %d\n", tc.dgtest) + w
	}
	return w
}

func mustWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func firstError(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if i := strings.Index(l, "error"); i >= 0 {
			return strings.TrimSpace(l[i:])
		}
	}
	return strings.TrimSpace(out)
}

// runOne runs one test in its own process and checks its exit status and
// its output against the test's dg-output patterns.
func runOne(bin, path string, tc tcase, i int) result {
	name := tc.name()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, fmt.Sprint(i))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := stdout.String()
	// The shim notes each type or signature goffi can't take. It matters
	// only if the test then fails: some tests expect the refusal.
	unsupported := regexp.MustCompile(`GOFFI-UNSUPPORTED: (.*)`).FindStringSubmatch(stderr.String())
	fail := func(detail string) result {
		if unsupported != nil {
			// Say which check failed too: it may not be the refusal.
			check := ""
			if i := strings.Index(out, "Check failed"); i >= 0 {
				check = strings.Join(strings.Fields(out[i:min(len(out), i+200)]), " ")
			}
			return result{name, statusUnsupported, unsupported[1] + "; then " + check}
		}
		return result{name, statusFail, detail}
	}
	tail := func() string {
		// The test's own output, then the first lines of stderr: after a
		// crash that is the signal, before the Go runtime's traceback.
		s := strings.TrimSpace(out)
		if len(s) > 800 {
			s = "..." + s[len(s)-800:]
		}
		errLines := strings.SplitN(strings.TrimSpace(stderr.String()), "\n", 4)
		if len(errLines) > 3 {
			errLines = errLines[:3]
		}
		return strings.TrimSpace(s + "\n" + strings.Join(errLines, "\n"))
	}
	if ctx.Err() != nil {
		return fail("timed out")
	}
	if err != nil {
		return fail(fmt.Sprintf("%v: %s", err, tail()))
	}
	// A bhaible case compares the direct call with the one through goffi
	// itself, and aborts if they differ.
	if tc.dgtest > 0 {
		return result{name, statusPass, ""}
	}
	re, err := expected(path)
	if err != nil {
		return result{name, statusFail, "reading dg-output: " + err.Error()}
	}
	if re != nil && !re.MatchString(out) {
		return fail(fmt.Sprintf("output doesn't match %q:\n%s", re.String(), tail()))
	}
	return result{name, statusPass, ""}
}

var dgOutput = regexp.MustCompile(`dg-output\s+"((?:[^"\\]|\\.)*)"`)

// expected joins a test's dg-output patterns into one regexp, as DejaGnu
// does: each is a Tcl string (backslash escapes) holding a Tcl regexp.
func expected(path string) (*regexp.Regexp, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pat strings.Builder
	for _, m := range dgOutput.FindAllStringSubmatch(string(b), -1) {
		pat.WriteString(tclUnescape(m[1]))
	}
	if pat.Len() == 0 {
		return nil, nil
	}
	return regexp.Compile("(?s)" + pat.String())
}

// tclUnescape replaces the backslash escapes of a Tcl double-quoted string:
// \n, \t and \r, and a backslash before any other character stands for
// that character.
func tclUnescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 == len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
