// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package dl

// escapeSink makes escape's store look reachable to the compiler. It is never
// written at run time because alwaysFalse is never set.
var escapeSink struct {
	alwaysFalse bool
	p           any
}

// escape returns p and forces the value it points to onto the heap.
//
// runtime_cgocall is //go:noescape, so without this the argument blocks
// passed to the assembly wrappers would live on the goroutine stack. The C
// side writes its result through that pointer when dlopen returns, and a
// library constructor that calls back into Go (a goffi callback) can grow
// and move the goroutine stack in between: dlopen would then write the
// handle into freed stack memory. dlsym runs GNU ifunc resolvers, which can
// call back into Go the same way. Heap memory does not move.
//
// Anything the block points to (the C string) escapes with it.
func escape[T any](p *T) *T {
	if escapeSink.alwaysFalse {
		escapeSink.p = p
	}
	return p
}
