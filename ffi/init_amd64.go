//go:build amd64 && (linux || darwin || freebsd || netbsd || windows) && !(android && amd64)

package ffi

import _ "github.com/go-webgpu/goffi/internal/arch/amd64"
