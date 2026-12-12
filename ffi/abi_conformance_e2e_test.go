// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && amd64) || (windows && (amd64 || arm64))) && !goffi_static

package ffi

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestABIConformance_Generated checks goffi against the C compiler on
// generated types and signatures. For every generated struct it compares
// the size and alignment goffi computes with sizeof and _Alignof; for every
// generated function it calls through goffi and checks, byte by byte, the
// arguments the C function received and the value it returned. Padding is
// not compared: the psABI leaves it undefined.
//
// Each C compiler found for this architecture ($CC, gcc, clang, cc; the
// same compiler under two names runs once) builds the same source. The calls
// run in a child process, so a case that crashes is reported and the rest
// still run. A signature goffi refuses for a documented reason counts as
// unsupported, not as a failure: one over a platform limit
// (ErrTooManyArguments), or a callback signature NewCallback refuses
// (errABIUnsupported).
//
// The "corpus" subtest also runs every case in testdata/abi_corpus.txt:
// cases that once failed, kept so they keep being checked whatever the seed.
//
//	GOFFI_ABI_SEED=<n>|random   generator seed (default 1)
//	GOFFI_ABI_CASES=<n>         number of functions (default 400, 100 with -short)
//	GOFFI_ABI_KEEP=<dir>        write the generated C source there
//	GOFFI_ABI_REPORT=<file>     append the results by feature, in Markdown
func TestABIConformance_Generated(t *testing.T) {
	if os.Getenv("GOFFI_ABI_CHILD") != "" {
		abiChild(t)
		return
	}
	seed, n := abiParams(t)
	compilers := abiCompilers(t)
	t.Run("seed", func(t *testing.T) {
		t.Logf("seed %d, %d functions; reproduce with GOFFI_ABI_SEED=%d GOFFI_ABI_CASES=%d", seed, n, seed, n)
		abiRun(t, compilers, seed, n, nil)
	})
	t.Run("corpus", func(t *testing.T) {
		for _, e := range abiCorpus(t) {
			cases := newGenerator(e.seed).cases(e.id + 1)
			if got := cases[e.id].prototype(); got != e.proto {
				t.Errorf("abi_corpus.txt:%d: the generator changed: seed %d case %d is now\n\t%s\nfind the case again with its old commit and update the line",
					e.line, e.seed, e.id, got)
				continue
			}
			t.Run(fmt.Sprintf("seed%d_f%d", e.seed, e.id), func(t *testing.T) {
				abiRun(t, compilers, e.seed, e.id+1, []int{e.id})
			})
		}
	})
}

// abiRun generates n cases from seed and checks them, or only the cases in
// only when it is not nil, with each compiler.
func abiRun(t *testing.T, compilers []string, seed uint64, n int, only []int) {
	t.Helper()
	g := newGenerator(seed)
	cases := g.cases(n)
	if only != nil {
		var picked []genCase
		for _, id := range only {
			picked = append(picked, cases[id])
		}
		cases = picked
		// Only the structs these cases use, so the source stays small.
		used := map[*genType]bool{}
		var mark func(t *genType)
		mark = func(t *genType) {
			if t == nil || t.scalar != nil || used[t] {
				return
			}
			used[t] = true
			for _, f := range t.fields {
				mark(f.t)
			}
		}
		for _, c := range cases {
			mark(c.ret)
			for _, a := range c.args {
				mark(a)
			}
		}
		g.structs = slices.DeleteFunc(g.structs, func(t *genType) bool { return !used[t] })
	}
	dir := os.Getenv("GOFFI_ABI_KEEP")
	if dir == "" {
		dir = t.TempDir()
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "abi_gen.c")
	if err := os.WriteFile(src, []byte(g.cSource(cases)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cc := range compilers {
		t.Run(filepath.Base(cc), func(t *testing.T) {
			so := filepath.Join(dir, "libabi_"+filepath.Base(cc)+abiLibExt())
			if out, err := exec.Command(cc, abiBuildArgs(so, src)...).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", cc, err, out)
			}
			lib, err := LoadLibrary(so)
			if err != nil {
				t.Fatal(err)
			}
			// Unload it before the temporary directory is removed: Windows
			// cannot delete a loaded DLL.
			t.Cleanup(func() { _ = FreeLibrary(lib) })
			abiCheckLayouts(t, lib, g.structs)
			abiCheckCalls(t, cc, so, seed, n, cases)
		})
	}
}

type abiCorpusEntry struct {
	line  int
	seed  uint64
	id    int
	proto string
}

// abiCorpus reads testdata/abi_corpus.txt: "seed case prototype" per line,
// # for comments. The prototype shows when a change to the generator has
// moved a case, since the generator's random draws decide every case.
func abiCorpus(t *testing.T) []abiCorpusEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "abi_corpus.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []abiCorpusEntry
	for i, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, " ", 3)
		if len(f) != 3 {
			t.Fatalf("abi_corpus.txt:%d: want \"seed case prototype\"", i+1)
		}
		seed, err1 := strconv.ParseUint(f[0], 10, 64)
		id, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || id < 0 {
			t.Fatalf("abi_corpus.txt:%d: bad seed or case", i+1)
		}
		out = append(out, abiCorpusEntry{i + 1, seed, id, f[2]})
	}
	return out
}

// abiCompilers returns the C compilers for this architecture, each once.
// With none, the test skips, or fails when GOFFI_REQUIRE_TESTLIB=1 (CI sets
// it where the runner has a compiler for its own architecture).
func abiCompilers(t *testing.T) []string {
	t.Helper()
	var out []string
	seen := map[string]bool{}
	for _, name := range []string{os.Getenv("CC"), "gcc", "clang", "cc"} {
		if name == "" {
			continue
		}
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if triple := ccTargetTriple(path); triple != "" && !tripleMatchesGOARCH(triple) {
			t.Logf("%s targets %s, not %s", name, triple, runtime.GOARCH)
			continue
		}
		// cc is often a link to gcc; on macOS gcc and clang are both
		// Apple clang and print the same version line.
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		v, _ := exec.Command(path, "--version").Output()
		version := firstLine(string(v))
		if seen[real] || seen[version] {
			continue
		}
		seen[real], seen[version] = true, true
		out = append(out, path)
	}
	if len(out) == 0 {
		if os.Getenv("GOFFI_REQUIRE_TESTLIB") == "1" {
			t.Fatal("no C compiler for " + runtime.GOARCH)
		}
		t.Skip("no C compiler for " + runtime.GOARCH)
	}
	return out
}

func abiBuildArgs(so, src string) []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"-shared", "-O1", "-o", so, src}
	}
	return []string{"-shared", "-fPIC", "-O1", "-o", so, src}
}

func abiLibExt() string {
	switch runtime.GOOS {
	case "windows":
		return ".dll"
	case "darwin":
		return ".dylib"
	}
	return ".so"
}

func abiParams(t *testing.T) (seed uint64, n int) {
	seed, n = 1, 400
	if testing.Short() {
		n = 100
	}
	switch s := os.Getenv("GOFFI_ABI_SEED"); s {
	case "":
	case "random":
		seed = uint64(time.Now().UnixNano())
	default:
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatalf("GOFFI_ABI_SEED: %v", err)
		}
		seed = v
	}
	if s := os.Getenv("GOFFI_ABI_CASES"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			t.Fatalf("GOFFI_ABI_CASES: %q", s)
		}
		n = v
	}
	return seed, n
}

// abiOracle asks the compiled code for the layout of struct t: sizeof,
// _Alignof, and the offset and size of each scalar. It is a scalar-only
// call (pointer in, int64 out), which does not depend on what is checked.
func abiOracle(lib unsafe.Pointer, t *genType) (size, align uintptr, leaves []genLeaf, err error) {
	fn, err := GetSymbol(lib, "lay_"+t.name)
	if err != nil {
		return 0, 0, nil, err
	}
	var cif types.CallInterface
	if err = PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}); err != nil {
		return 0, 0, nil, err
	}
	buf := make([]int64, 2+2*len(t.leaves("", 0, nil))+16)
	p := unsafe.Pointer(&buf[0])
	var cnt int64
	if _, err = CallFunction(&cif, fn, unsafe.Pointer(&cnt), []unsafe.Pointer{unsafe.Pointer(&p)}); err != nil {
		return 0, 0, nil, err
	}
	if cnt < 2 || int(cnt) > len(buf) || cnt%2 != 0 {
		return 0, 0, nil, fmt.Errorf("lay_%s returned %d words", t.name, cnt)
	}
	for i := 2; i < int(cnt); i += 2 {
		leaves = append(leaves, genLeaf{off: uintptr(buf[i]), size: uintptr(buf[i+1])})
	}
	return uintptr(buf[0]), uintptr(buf[1]), leaves, nil
}

// abiCheckLayouts compares, for each struct, the model with the compiler
// (a mismatch is a bug in the generator, not in goffi) and goffi's size and
// alignment with the compiler.
func abiCheckLayouts(t *testing.T, lib unsafe.Pointer, structs []*genType) {
	t.Helper()
	bad := 0
	for _, st := range structs {
		size, align, leaves, err := abiOracle(lib, st)
		if err != nil {
			t.Fatal(err)
		}
		model := st.leaves("", 0, nil)
		same := size == st.size && align == st.align && len(model) == len(leaves)
		for i := 0; same && i < len(model); i++ {
			same = model[i].off == leaves[i].off && model[i].size == leaves[i].size
		}
		if !same {
			t.Errorf("generator: %s model {size %d align %d} differs from the compiler {size %d align %d}",
				st.name, st.size, st.align, size, align)
			continue
		}
		d := st.descriptor(st.align)
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, d, nil); err != nil {
			bad++
			t.Errorf("layout %s: goffi rejects the descriptor: %v", st.name, err)
			continue
		}
		if d.Size != size || d.Alignment != align {
			bad++
			t.Errorf("layout %s: goffi {size %d align %d}, C {size %d align %d}", st.name, d.Size, d.Alignment, size, align)
		}
	}
	t.Logf("layout: %d struct types, %d differ from C", len(structs), bad)
}

// abiCheckCalls runs the call checks in child processes, restarting after a
// crash with the next case, and reports the results by feature.
func abiCheckCalls(t *testing.T, cc, so string, seed uint64, n int, cases []genCase) {
	t.Helper()
	byID := map[int]genCase{}
	ids := make([]string, len(cases))
	for i, c := range cases {
		byID[c.id] = c
		ids[i] = strconv.Itoa(c.id)
	}
	failed := map[int]string{}
	unsupported := map[int]bool{}
	reasons := map[string]int{}
	for from := 0; from <= cases[len(cases)-1].id; {
		cmd := exec.Command(os.Args[0], "-test.run=^TestABIConformance_Generated$", "-test.count=1")
		cmd.Env = append(os.Environ(),
			"GOFFI_ABI_CHILD="+so,
			"GOFFI_ABI_SEED="+strconv.FormatUint(seed, 10),
			"GOFFI_ABI_CASES="+strconv.Itoa(n),
			"GOFFI_ABI_ONLY="+strings.Join(ids, ","),
			"GOFFI_ABI_FROM="+strconv.Itoa(from))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, _ := cmd.Output()
		started, done := -1, false
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			f := strings.SplitN(sc.Text(), " ", 4)
			if len(f) < 2 || f[0] != "abi:" {
				continue
			}
			switch f[1] {
			case "start":
				started, _ = strconv.Atoi(f[2])
			case "ok":
				started = -1
			case "unsupported":
				id, _ := strconv.Atoi(f[2])
				unsupported[id] = true
				if len(f) > 3 {
					reasons[abiReason(f[3])]++
				}
				started = -1
			case "fail":
				id, _ := strconv.Atoi(f[2])
				failed[id] = f[3]
				started = -1
			case "done":
				done = true
			}
		}
		if done {
			break
		}
		if started < 0 {
			t.Fatalf("child stopped outside a call:\n%s", tail(stderr.String(), 20))
		}
		failed[started] = "crashed: " + firstLine(stderr.String())
		from = started + 1
	}

	bad := make([]int, 0, len(failed))
	for id := range failed {
		bad = append(bad, id)
	}
	slices.Sort(bad)
	for i, id := range bad {
		if i == 25 {
			t.Errorf("... and %d more", len(bad)-i)
			break
		}
		t.Errorf("seed %d case %d: %s\n\t%s", seed, id, byID[id].prototype(), failed[id])
	}

	// By feature: the start of a conformance table.
	type tally struct{ n, bad, unsup int }
	byFeature := map[string]*tally{}
	for _, c := range cases {
		for _, f := range c.features() {
			if byFeature[f] == nil {
				byFeature[f] = &tally{}
			}
			byFeature[f].n++
			if _, ok := failed[c.id]; ok {
				byFeature[f].bad++
			}
			if unsupported[c.id] {
				byFeature[f].unsup++
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "calls: %d functions, %d fail, %d unsupported (a documented goffi limit)\n",
		len(cases), len(failed), len(unsupported))
	for r, n := range reasons {
		fmt.Fprintf(&b, "\tunsupported: %d × %s\n", n, r)
	}
	names := make([]string, 0, len(byFeature))
	for f := range byFeature {
		names = append(names, f)
	}
	slices.Sort(names)
	for _, f := range names {
		fmt.Fprintf(&b, "\t%-22s %4d cases %4d fail %4d unsupported\n", f, byFeature[f].n, byFeature[f].bad, byFeature[f].unsup)
	}
	t.Log(b.String())

	// GOFFI_ABI_REPORT=<file> appends the same table in Markdown, for
	// docs/ABI_CONFORMANCE.md: for a whole seed's cases, not for each corpus
	// case, which runs alone.
	if path := os.Getenv("GOFFI_ABI_REPORT"); path != "" && len(cases) == n {
		v, _ := exec.Command(cc, "--version").Output()
		var m strings.Builder
		fmt.Fprintf(&m, "\n#### %s/%s, %s\n\nSeed %d, %d functions: %d fail, %d unsupported.\n\n",
			runtime.GOOS, runtime.GOARCH, firstLine(string(v)), seed, len(cases), len(failed), len(unsupported))
		m.WriteString("| Feature | Cases | Fail | Unsupported |\n|---|---:|---:|---:|\n")
		for _, f := range names {
			fmt.Fprintf(&m, "| %s | %d | %d | %d |\n", f, byFeature[f].n, byFeature[f].bad, byFeature[f].unsup)
		}
		reasonList := slices.Sorted(maps.Keys(reasons))
		for _, r := range reasonList {
			fmt.Fprintf(&m, "\nUnsupported: %d × `%s`\n", reasons[r], r)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = f.WriteString(m.String())
			f.Close()
		}
		if err != nil {
			t.Errorf("GOFFI_ABI_REPORT: %v", err)
		}
	}
}

// abiChild runs the call checks for the cases in GOFFI_ABI_ONLY from case
// GOFFI_ABI_FROM on and prints one line per case to stdout, "start" before
// each call so a crash can be placed.
func abiChild(t *testing.T) {
	seed, n := abiParams(t)
	from, _ := strconv.Atoi(os.Getenv("GOFFI_ABI_FROM"))
	only := map[int]bool{}
	for _, f := range strings.Split(os.Getenv("GOFFI_ABI_ONLY"), ",") {
		id, err := strconv.Atoi(f)
		if err != nil {
			t.Fatalf("GOFFI_ABI_ONLY: %v", err)
		}
		only[id] = true
	}
	g := newGenerator(seed)
	cases := g.cases(n)
	lib, err := LoadLibrary(os.Getenv("GOFFI_ABI_CHILD"))
	if err != nil {
		t.Fatal(err)
	}
	oracle := map[*genType][]genLeaf{}
	leavesOf := func(a *genType) []genLeaf {
		if a.scalar != nil {
			return []genLeaf{{size: a.size}}
		}
		if l, ok := oracle[a]; ok {
			return l
		}
		_, _, l, err := abiOracle(lib, a)
		if err != nil {
			t.Fatal(err)
		}
		oracle[a] = l
		return l
	}
	for _, c := range cases {
		if c.id < from || !only[c.id] {
			continue
		}
		fmt.Printf("abi: start %d\n", c.id)
		call := abiCall
		if c.kind == callbackCall {
			call = abiCallback
		}
		switch msg, err := call(lib, c, leavesOf); {
		case errors.Is(err, ErrTooManyArguments), errors.Is(err, errABIUnsupported):
			fmt.Printf("abi: unsupported %d %v\n", c.id, err)
		case err != nil:
			fmt.Printf("abi: fail %d %v\n", c.id, err)
		case msg != "":
			fmt.Printf("abi: fail %d %s\n", c.id, msg)
		default:
			fmt.Printf("abi: ok %d\n", c.id)
		}
	}
	fmt.Println("abi: done")
}

// errABIUnsupported marks a case goffi documents as unsupported on this
// platform, such as a callback signature it refuses.
var errABIUnsupported = errors.New("unsupported")

// abiCall calls case c through goffi and returns "" when every argument
// arrived and the result came back, or what differed; err is set when goffi
// refused the signature or the call.
func abiCall(lib unsafe.Pointer, c genCase, leavesOf func(*genType) []genLeaf) (string, error) {
	// On Windows arm64 MSVC's va_arg reads a struct aligned to more than 8
	// bytes from a 16-byte aligned slot and clang's __builtin_va_arg does
	// not, so the C compiler alone decides where it is read. goffi follows
	// MSVC.
	if c.kind == variadicCall && runtime.GOOS == "windows" && runtime.GOARCH == "arm64" {
		for _, a := range c.args[c.nfixed:] {
			if a.scalar == nil && a.align > 8 {
				return "", fmt.Errorf("%w: an over-aligned struct after \"...\" (Windows arm64 C compilers read it from different slots)",
					errABIUnsupported)
			}
		}
	}
	fn, err := GetSymbol(lib, c.fn())
	if err != nil {
		return "", err
	}
	argTypes := make([]*types.TypeDescriptor, 0, len(c.args)+1)
	if c.kind == variadicCall {
		argTypes = append(argTypes, types.PointerTypeDescriptor)
	}
	for _, a := range c.args {
		argTypes = append(argTypes, a.descriptor(a.natAlign()))
	}
	if c.kind != variadicCall {
		argTypes = append(argTypes, types.PointerTypeDescriptor)
	}
	ret := types.VoidTypeDescriptor
	if c.ret != nil {
		ret = c.ret.descriptor(c.ret.natAlign())
	}
	var cif types.CallInterface
	if c.kind == variadicCall {
		err = PrepareVariadicCallInterface(&cif, types.DefaultCall, 1+c.nfixed, ret, argTypes)
	} else {
		err = PrepareCallInterface(&cif, types.DefaultCall, ret, argTypes)
	}
	if err != nil {
		return "", fmt.Errorf("goffi rejects the signature: %w", err)
	}

	// Arguments: a byte pattern per argument, in 8-byte aligned memory with
	// room to spare, since goffi loads whole eightbytes.
	avalue := make([]unsafe.Pointer, 0, len(argTypes))
	var op unsafe.Pointer
	if c.kind == variadicCall {
		avalue = append(avalue, unsafe.Pointer(&op))
	}
	ins := make([][]byte, len(c.args))
	var total uintptr
	for i, a := range c.args {
		words := make([]uint64, a.size/8+2)
		in := unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), a.size)
		for k := range in {
			in[k] = byte(0x40 + i*17 + k*5)
		}
		if a.isBool() {
			in[0] &= 1
		}
		ins[i] = in
		avalue = append(avalue, unsafe.Pointer(&words[0]))
		total += a.size
	}
	out := bytes.Repeat([]byte{0xEE}, int(total)+4*len(c.args)+64)
	op = unsafe.Pointer(&out[0])
	if c.kind != variadicCall {
		avalue = append(avalue, unsafe.Pointer(&op))
	}

	retWords := make([]uint64, 16)
	if c.ret != nil {
		retWords = make([]uint64, c.ret.size/8+16)
	}
	rb := unsafe.Slice((*byte)(unsafe.Pointer(&retWords[0])), len(retWords)*8)
	for k := range rb {
		rb[k] = 0xEE
	}

	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&retWords[0]), avalue); err != nil {
		return "", fmt.Errorf("call: %w", err)
	}
	runtime.KeepAlive(ins)

	var errs []string
	var off uintptr
	for i, a := range c.args {
		got := out[off : off+a.size]
		for _, l := range leavesOf(a) {
			if !bytes.Equal(got[l.off:l.off+l.size], ins[i][l.off:l.off+l.size]) {
				errs = append(errs, fmt.Sprintf("arg %d (%s): got %x, want %x", i, a.cName(), got, ins[i]))
				break
			}
		}
		off += a.size
	}
	for i, a := range c.args[:c.nfixed] {
		if !a.narrow() {
			continue
		}
		var w uint32
		switch a.scalar.c {
		case "int8_t":
			w = uint32(int32(int8(ins[i][0])))
		case "uint8_t", "_Bool":
			w = uint32(ins[i][0])
		case "int16_t":
			w = uint32(int32(int16(binary.LittleEndian.Uint16(ins[i]))))
		case "uint16_t":
			w = uint32(binary.LittleEndian.Uint16(ins[i]))
		}
		if got := binary.LittleEndian.Uint32(out[off:]); got != w {
			errs = append(errs, fmt.Sprintf("arg %d (%s): the callee read %#x as 32 bits, want %#x (not widened)", i, a.cName(), got, w))
		}
		off += 4
	}
	if c.ret != nil {
		want := abiPattern(c.ret, c.retSeed())
		got := rb[:c.ret.size]
		for _, l := range leavesOf(c.ret) {
			if !bytes.Equal(got[l.off:l.off+l.size], want[l.off:l.off+l.size]) {
				errs = append(errs, fmt.Sprintf("result (%s): got %x, want %x", c.ret.cName(), got, want))
				break
			}
		}
		if c.ret.scalar == nil && !allBytes(rb[c.ret.size:], 0xEE) {
			errs = append(errs, fmt.Sprintf("result (%s): goffi wrote past its %d bytes", c.ret.cName(), c.ret.size))
		}
	}
	return strings.Join(errs, "; "), nil
}

// abiGoType is the Go type laid out as C lays out t (natural structs only);
// a pointer is a uintptr, since the patterns are not valid pointers.
func abiGoType(t *genType) reflect.Type {
	if t.scalar != nil {
		switch t.scalar.c {
		case "int8_t":
			return reflect.TypeFor[int8]()
		case "uint8_t":
			return reflect.TypeFor[uint8]()
		case "int16_t":
			return reflect.TypeFor[int16]()
		case "uint16_t":
			return reflect.TypeFor[uint16]()
		case "int32_t":
			return reflect.TypeFor[int32]()
		case "uint32_t":
			return reflect.TypeFor[uint32]()
		case "int64_t":
			return reflect.TypeFor[int64]()
		case "uint64_t":
			return reflect.TypeFor[uint64]()
		case "float":
			return reflect.TypeFor[float32]()
		case "double":
			return reflect.TypeFor[float64]()
		case "_Bool":
			return reflect.TypeFor[bool]()
		}
		return reflect.TypeFor[uintptr]()
	}
	fields := make([]reflect.StructField, len(t.fields))
	for i, f := range t.fields {
		ft := abiGoType(f.t)
		if f.count > 0 {
			ft = reflect.ArrayOf(f.count, ft)
		}
		fields[i] = reflect.StructField{Name: fmt.Sprintf("F%d", i), Type: ft}
	}
	return reflect.StructOf(fields)
}

// abiCallback calls f<id> of a callbackCall through goffi with a Go
// callback, which records the bytes of each argument it receives and
// returns the result pattern; f<id> stores the result in out.
func abiCallback(lib unsafe.Pointer, c genCase, leavesOf func(*genType) []genLeaf) (msg string, err error) {
	fn, err := GetSymbol(lib, c.fn())
	if err != nil {
		return "", err
	}
	in := make([]reflect.Type, len(c.args))
	for i, a := range c.args {
		in[i] = abiGoType(a)
		if in[i].Size() != a.size || uintptr(in[i].Align()) != a.align {
			return "", fmt.Errorf("generator: Go type of arg %d is {size %d align %d}, C {size %d align %d}",
				i, in[i].Size(), in[i].Align(), a.size, a.align)
		}
	}
	var outT []reflect.Type
	if c.ret != nil {
		outT = []reflect.Type{abiGoType(c.ret)}
	}
	got := make([][]byte, len(c.args))
	calls := 0
	cb := reflect.MakeFunc(reflect.FuncOf(in, outT, false), func(args []reflect.Value) []reflect.Value {
		calls++
		for i, v := range args {
			p := reflect.New(v.Type())
			p.Elem().Set(v)
			got[i] = bytes.Clone(unsafe.Slice((*byte)(p.UnsafePointer()), v.Type().Size()))
		}
		if c.ret == nil {
			return nil
		}
		r := reflect.New(outT[0])
		copy(unsafe.Slice((*byte)(r.UnsafePointer()), outT[0].Size()), abiPattern(c.ret, c.retSeed()))
		return []reflect.Value{r.Elem()}
	})
	var ptr uintptr
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%w: NewCallback: %v", errABIUnsupported, r)
			}
		}()
		ptr = NewCallback(cb.Interface())
	}()
	if err != nil {
		return "", err
	}

	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor}); err != nil {
		return "", err
	}
	outLen := 64
	if c.ret != nil {
		outLen = max(outLen, int(c.ret.size)+16)
	}
	out := bytes.Repeat([]byte{0xEE}, outLen)
	op := unsafe.Pointer(&out[0])
	if _, err := CallFunction(&cif, fn, nil, []unsafe.Pointer{unsafe.Pointer(&ptr), unsafe.Pointer(&op)}); err != nil {
		return "", fmt.Errorf("call: %w", err)
	}
	if calls != 1 {
		return fmt.Sprintf("callback ran %d times", calls), nil
	}
	var errs []string
	for i, a := range c.args {
		want := abiPattern(a, c.argSeed(i))
		for _, l := range leavesOf(a) {
			if !bytes.Equal(got[i][l.off:l.off+l.size], want[l.off:l.off+l.size]) {
				errs = append(errs, fmt.Sprintf("callback arg %d (%s): got %x, want %x", i, a.cName(), got[i], want))
				break
			}
		}
	}
	if c.ret != nil {
		// Padding is the C caller's to copy or not, as for arguments.
		want := abiPattern(c.ret, c.retSeed())
		for _, l := range leavesOf(c.ret) {
			if !bytes.Equal(out[l.off:l.off+l.size], want[l.off:l.off+l.size]) {
				errs = append(errs, fmt.Sprintf("callback result (%s): C got %x, want %x", c.ret.cName(), out[:c.ret.size], want))
				break
			}
		}
	}
	return strings.Join(errs, "; "), nil
}

// abiPattern is the value of t that fill(p, size, seed) writes in C: seed,
// seed+7, seed+14, ... A _Bool holds seed&1 instead.
func abiPattern(t *genType, seed byte) []byte {
	b := make([]byte, t.size)
	for k := range b {
		b[k] = seed + byte(k*7)
	}
	if t.isBool() {
		b[0] = seed & 1
	}
	return b
}

// features names what case c exercises, to count failures by feature.
func (c genCase) features() []string {
	set := map[string]bool{}
	var walk func(t *genType)
	walk = func(t *genType) {
		switch t.pack {
		case 1:
			set["packed"] = true
		case 2, 4:
			set["#pragma pack"] = true
		}
		if t.capped {
			set["capped descriptor"] = true
		}
		if t.over > 0 {
			set["aligned(16) struct"] = true
		}
		for _, f := range t.fields {
			switch {
			case f.t.scalar == nil:
				set["nested struct"] = true
				walk(f.t)
			case f.flat:
				set["flat array member"] = true
			case f.count > 0:
				set["array member"] = true
			}
			if f.t.scalar != nil && (f.t.scalar.c == "float" || f.t.scalar.c == "double") {
				set["float member"] = true
			}
		}
	}
	switch c.kind {
	case variadicCall:
		set["variadic"] = true
	case callbackCall:
		set["callback"] = true
		if c.ret != nil && c.ret.scalar == nil {
			set["callback struct result"] = true
		}
	}
	for i, a := range c.args {
		if a.scalar == nil {
			set["struct arg"] = true
			if a.size > 16 {
				set["struct arg > 16 B"] = true
			}
			switch {
			case c.kind == callbackCall:
				set["callback struct arg"] = true
			case i >= c.nfixed:
				set["variadic struct arg"] = true
			}
			walk(a)
		}
		if a.narrow() && c.kind != callbackCall {
			set["narrow int arg"] = true
		}
		if a.isBool() {
			set["_Bool arg"] = true
		}
	}
	if len(c.args)+1 > 6 {
		set["more than 6 args"] = true
	}
	switch {
	case c.ret == nil:
		set["void result"] = true
	case c.ret.scalar != nil:
		set["scalar result"] = true
		if c.ret.isBool() {
			set["_Bool result"] = true
		}
	default:
		set["struct result"] = true
		if c.ret.size > 16 {
			set["struct result > 16 B"] = true
		}
		walk(c.ret)
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	return out
}

// abiReason is an unsupported case's error without its numbers, so that
// cases refused for the same reason are counted together.
func abiReason(s string) string {
	s = strings.TrimPrefix(s, "unsupported: ")
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '#'
		}
		return r
	}, s)
	if len(s) > 90 {
		s = s[:90] + "..."
	}
	return s
}

func allBytes(b []byte, v byte) bool {
	for _, x := range b {
		if x != v {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			return l
		}
	}
	return "(no output)"
}

func tail(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(l[max(0, len(l)-n):], "\n")
}
