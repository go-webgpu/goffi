// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_libffisuite && cgo && linux && (amd64 || arm64)

package libffisuite

import (
	"os"
	"path/filepath"
	"testing"
)

// The dg-output patterns below are from the vendored tests.
func TestTclUnescape(t *testing.T) {
	tests := []struct{ in, want string }{
		{`\nres: 139 248 10 255`, "\nres: 139 248 10 255"},
		{`\\-2122.12: \\-2122.12`, `\-2122.12: \-2122.12`}, // a regexp escape survives
		{`\nres: \-2122.120117`, "\nres: -2122.120117"},    // \- is just -
		{`a\tb\r`, "a\tb\r"},
		{`ends in \`, `ends in \`},
	}
	for _, tt := range tests {
		if got := tclUnescape(tt.in); got != tt.want {
			t.Errorf("tclUnescape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExpectedJoinsDgOutput(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "t.c")
	if err := os.WriteFile(src, []byte(`/* { dg-output "1 2" } */
/* { dg-output "\nres: \\-3.5" } */
`), 0o644); err != nil {
		t.Fatal(err)
	}
	re, err := expected(src)
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("1 2\nres: -3.5\n") {
		t.Errorf("%q does not match the output", re)
	}
	if re.MatchString("1 2\nres: 3.5\n") {
		t.Errorf("%q matches output without the minus sign", re)
	}

	none := filepath.Join(dir, "none.c")
	if err := os.WriteFile(none, []byte("int main(void) { return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if re, err := expected(none); re != nil || err != nil {
		t.Errorf("no dg-output: got %v, %v; want nil, nil", re, err)
	}
}
