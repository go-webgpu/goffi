// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && (amd64 || arm64)

package ffi

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// muslReservedSONAME encodes musl's reserved-name rule (ldso/dynlink.c,
// "Catch and block attempts to reload the implementation itself"): a name
// that starts with "lib" followed by one of these entries and a dot is
// resolved to the musl libc object itself. The emitted DT_NEEDED set must
// stay inside this rule, or a default goffi binary stops starting on musl.
var muslReservedSONAME = regexp.MustCompile(`^lib(c|pthread|rt|m|dl|util|xnet)\.`)

var (
	glibcInterp = map[string]string{
		"amd64": "/lib64/ld-linux-x86-64.so.2",
		"arm64": "/lib/ld-linux-aarch64.so.1",
	}
	muslInterp = map[string]string{
		"amd64": "/lib/ld-musl-x86_64.so.1",
		"arm64": "/lib/ld-musl-aarch64.so.1",
	}
)

// TestMuslInterpArtifacts pins the link-time facts the musl story rests on:
// with no flags the binary names the glibc interpreter (the negative control:
// if that ever stops being true the musl case proves nothing), with
// -ldflags=-I it names the musl loader, the DT_NEEDED set satisfies musl's
// reserved-name rule, and no Darwin-only import leaks into the Linux binary.
func TestMuslInterpArtifacts(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		arch := arch
		t.Run(arch, func(t *testing.T) {
			dir := t.TempDir()
			def := buildProbe(t, dir, arch, "probe-default", "")
			if got := interpOf(t, def); got != glibcInterp[arch] {
				t.Fatalf("default build PT_INTERP = %q, want the glibc loader %q", got, glibcInterp[arch])
			}
			musl := buildProbe(t, dir, arch, "probe-musl", "-I "+muslInterp[arch])
			if got := interpOf(t, musl); got != muslInterp[arch] {
				t.Fatalf("musl build PT_INTERP = %q, want %q", got, muslInterp[arch])
			}

			f, err := elf.Open(musl)
			if err != nil {
				t.Fatalf("open %s: %v", musl, err)
			}
			defer func() { _ = f.Close() }()

			libs, err := f.ImportedLibraries()
			if err != nil {
				t.Fatalf("imported libraries: %v", err)
			}
			if len(libs) == 0 {
				t.Fatal("no DT_NEEDED entries: the binary is not dynamically linked, the test proves nothing")
			}
			for _, lib := range libs {
				if !muslReservedSONAME.MatchString(lib) {
					t.Errorf("DT_NEEDED %q is outside musl's reserved families; a musl loader will not find it", lib)
				}
			}

			syms, err := f.DynamicSymbols()
			if err != nil {
				t.Fatalf("dynamic symbols: %v", err)
			}
			for _, sym := range syms {
				// Darwin-only imports must stay dead on Linux; musl has no
				// pthread_get_stacksize_np and would abort at startup.
				if strings.Contains(sym.Name, "pthread_get_stacksize_np") {
					t.Errorf("Darwin-only import %q is referenced by the Linux binary", sym.Name)
				}
			}
		})
	}
}

func buildProbe(t *testing.T, dir, arch, name, ldflags string) string {
	t.Helper()
	out := filepath.Join(dir, name)
	args := []string{"build", "-o", out}
	if ldflags != "" {
		args = append(args, "-ldflags="+ldflags)
	}
	args = append(args, "github.com/go-webgpu/goffi/cmd/musl-probe")
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(),
		"GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if outp, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, outp)
	}
	return out
}

func interpOf(t *testing.T, path string) string {
	t.Helper()
	f, err := elf.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	sec := f.Section(".interp")
	if sec == nil {
		t.Fatalf("%s has no .interp section", path)
	}
	data, err := sec.Data()
	if err != nil {
		t.Fatalf("read .interp: %v", err)
	}
	return strings.TrimRight(string(data), "\x00")
}
