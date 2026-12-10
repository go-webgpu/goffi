//go:build amd64 && (linux || darwin || freebsd || windows) && !(android && amd64)

package ffi

import _ "github.com/go-webgpu/goffi/internal/arch/amd64"
