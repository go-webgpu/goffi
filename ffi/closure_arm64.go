// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && arm64

package ffi

import (
	"errors"
	"reflect"
	"runtime"
	"unsafe"

	archarm64 "github.com/go-webgpu/goffi/internal/arch/arm64"
	"github.com/go-webgpu/goffi/types"
)

// closure is a callback decoded from a CallInterface: one made by NewClosure,
// or a NewCallback whose signature has a struct (reflectClosure).
type closure struct {
	cif types.CallInterface
	fn  ClosureFunc
}

// NewClosure returns a C function pointer whose arguments and result are
// described by cif, a CallInterface prepared with PrepareCallInterface (or
// PrepareCallInterfaceVariadic), and that calls fn. It is the counterpart of
// libffi's ffi_prep_closure_loc, and of NewCallback for signatures Go types
// can't express: structs filled in by hand, such as packed or over-aligned
// ones, or a signature only known at run time.
//
// The descriptors in cif must not change afterwards. Like NewCallback's, the
// function pointer is valid for the rest of the program, and NewClosure and
// NewCallback share their limit of 2000.
//
// NewClosure is implemented on Unix amd64 and arm64; elsewhere it returns
// ErrClosureUnsupported.
func NewClosure(cif *types.CallInterface, fn ClosureFunc) (uintptr, error) {
	if cif == nil || cif.ReturnType == nil {
		return 0, &InvalidCallInterfaceError{Field: "cif", Reason: "not prepared (use PrepareCallInterface)", Index: -1}
	}
	if fn == nil {
		return 0, &InvalidCallInterfaceError{Field: "fn", Reason: "closure function is nil", Index: -1}
	}
	if cif.Convention != types.UnixCallingConvention {
		return 0, &CallingConventionError{Convention: int(cif.Convention), Platform: runtime.GOOS + "/" + runtime.GOARCH,
			Reason: "closures use the AAPCS64 convention"}
	}
	p := archarm64.NewArgPlacer(cif, runtime.GOOS)
	for i, t := range cif.ArgTypes {
		if t == nil || t.Kind == types.VoidType {
			return 0, &InvalidCallInterfaceError{Field: "ArgTypes", Reason: "not prepared (use PrepareCallInterface)", Index: i}
		}
		if _, err := p.Next(i); err != nil {
			return 0, &InvalidCallInterfaceError{Field: "ArgTypes", Reason: err.Error(), Index: i}
		}
	}

	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()
	if callbacks.count >= maxCallbacks {
		return 0, ErrCallbackLimit
	}
	idx := callbacks.count
	callbacks.closures[idx] = &closure{cif: *cif, fn: fn}
	callbacks.count++
	return trampolineEntryAddr(idx), nil
}

// closureWrap decodes the arguments of a closure from the argument block
// (D0-D7, X0-X7, then the caller's stack arguments) with the placement the
// call path uses, calls its function, and puts the result in X0 and X1, V0
// to V3, or the caller's buffer.
func closureWrap(a *callbackArgs, c *closure) {
	const nRegs = 8
	frame := (*[2 * nRegs]uintptr)(a.args)
	stack := unsafe.Add(a.args, 2*nRegs*8)
	p := archarm64.NewArgPlacer(&c.cif, runtime.GOOS)

	rt := c.cif.ReturnType
	hfa, elem, inMemory := archarm64.ReturnLayout(rt)
	var ret unsafe.Pointer
	if inMemory {
		// The function writes the result straight to the caller's buffer.
		ret = *(*unsafe.Pointer)(unsafe.Pointer(&a.sret)) // go.dev/issue/58625
	} else {
		// 32 bytes holds the largest result that comes back in registers,
		// an HFA of four doubles; anything larger uses the caller's buffer.
		ret = alignedBuf(32, 16)
	}

	args := make([]unsafe.Pointer, len(c.cif.ArgTypes))
	for i, t := range c.cif.ArgTypes {
		loc, err := p.Next(i)
		if err != nil {
			panic("ffi: closure argument " + err.Error()) // NewClosure checked the placement
		}
		var src unsafe.Pointer
		switch {
		case loc.InFPR:
			// One element per V register, in its low bytes.
			buf := alignedBuf(t.Size, t.Alignment)
			for k := range loc.NRegs {
				copy(unsafe.Slice((*byte)(unsafe.Add(buf, uintptr(k)*loc.Elem)), loc.Elem),
					unsafe.Slice((*byte)(unsafe.Pointer(&frame[loc.Reg+k])), loc.Elem))
			}
			args[i] = buf
			continue
		case loc.InGPR:
			src = unsafe.Pointer(&frame[nRegs+loc.Reg])
		default:
			src = unsafe.Add(stack, loc.Offset)
		}
		if loc.ByRef {
			// The caller passed a pointer to its copy.
			src = *(*unsafe.Pointer)(src)
		}
		buf := alignedBuf(t.Size, t.Alignment)
		copy(unsafe.Slice((*byte)(buf), t.Size), unsafe.Slice((*byte)(src), t.Size))
		args[i] = buf
	}

	c.fn(ret, args)

	switch {
	case inMemory, rt.Kind == types.VoidType:
	case rt.Kind == types.FloatType || rt.Kind == types.DoubleType:
		a.fresult[0] = *(*uintptr)(ret)
	case hfa > 0:
		for k := range hfa {
			var w uintptr
			copy(unsafe.Slice((*byte)(unsafe.Pointer(&w)), elem),
				unsafe.Slice((*byte)(unsafe.Add(ret, uintptr(k)*elem)), elem))
			a.fresult[k] = w
		}
	case rt.Kind == types.StructType:
		words := (*[2]uintptr)(ret)
		a.result, a.result2 = words[0], words[1]
	default:
		// Integers and pointers. Apple's ABI has the callee extend narrow
		// results, and libffi's closures do it everywhere.
		a.result = extendInt(*(*uintptr)(ret), rt)
	}
}

// hasStruct reports whether a callback signature has a struct argument or
// result.
func hasStruct(typ reflect.Type) bool {
	for i := range typ.NumIn() {
		if typ.In(i).Kind() == reflect.Struct {
			return true
		}
	}
	return typ.NumOut() == 1 && typ.Out(0).Kind() == reflect.Struct
}

// checkCallbackStruct panics unless t is a struct that C has: not empty, and
// made of the scalar kinds NewCallback takes, arrays of them and structs.
func checkCallbackStruct(t reflect.Type) {
	if t.Size() == 0 {
		panic("ffi: unsupported callback struct: empty struct")
	}
	if _, err := descriptorOf(t); err != nil {
		panic("ffi: unsupported callback struct " + t.String() + ": " + err.Error())
	}
}

// descriptorOf describes the Go type t for the call path. A struct keeps Go's
// size and alignment, which are C's for these kinds; an array field becomes
// one member per element, as C classifies them; zero-size fields
// (structs.HostLayout, padding of length 0) are left out.
func descriptorOf(t reflect.Type) (*types.TypeDescriptor, error) {
	switch t.Kind() {
	case reflect.Bool, reflect.Uint8:
		return types.UInt8TypeDescriptor, nil
	case reflect.Int8:
		return types.SInt8TypeDescriptor, nil
	case reflect.Int16:
		return types.SInt16TypeDescriptor, nil
	case reflect.Uint16:
		return types.UInt16TypeDescriptor, nil
	case reflect.Int32:
		return types.SInt32TypeDescriptor, nil
	case reflect.Uint32:
		return types.UInt32TypeDescriptor, nil
	case reflect.Int, reflect.Int64:
		return types.SInt64TypeDescriptor, nil
	case reflect.Uint, reflect.Uint64, reflect.Uintptr:
		return types.UInt64TypeDescriptor, nil
	case reflect.Float32:
		return types.FloatTypeDescriptor, nil
	case reflect.Float64:
		return types.DoubleTypeDescriptor, nil
	case reflect.Pointer, reflect.UnsafePointer:
		return types.PointerTypeDescriptor, nil
	case reflect.Struct, reflect.Array:
		d := &types.TypeDescriptor{Kind: types.StructType, Size: t.Size(), Alignment: uintptr(t.Align())}
		add := func(ft reflect.Type) error {
			if ft.Size() == 0 {
				return nil
			}
			m, err := descriptorOf(ft)
			if err != nil {
				return err
			}
			if ft.Kind() == reflect.Array {
				// Flatten: C sees the elements, not a nested struct.
				d.Members = append(d.Members, m.Members...)
			} else {
				d.Members = append(d.Members, m)
			}
			return nil
		}
		if t.Kind() == reflect.Array {
			for range t.Len() {
				if err := add(t.Elem()); err != nil {
					return nil, err
				}
			}
			return d, nil
		}
		for i := range t.NumField() {
			if err := add(t.Field(i).Type); err != nil {
				return nil, err
			}
		}
		return d, nil
	default:
		return nil, errors.New("field of kind " + t.Kind().String())
	}
}

// reflectClosure turns the Go function fn, whose signature has a struct, into
// a closure decoded from descriptors of its Go types.
func reflectClosure(fn reflect.Value) *closure {
	typ := fn.Type()
	c := &closure{cif: types.CallInterface{Convention: types.UnixCallingConvention,
		ArgCount: typ.NumIn(), ReturnType: types.VoidTypeDescriptor}}
	for i := range typ.NumIn() {
		d, _ := descriptorOf(typ.In(i)) // validateCallbackSignature checked it
		c.cif.ArgTypes = append(c.cif.ArgTypes, d)
	}
	if typ.NumOut() == 1 {
		c.cif.ReturnType, _ = descriptorOf(typ.Out(0))
	}
	c.fn = func(ret unsafe.Pointer, args []unsafe.Pointer) {
		in := make([]reflect.Value, len(args))
		for i, p := range args {
			t := typ.In(i)
			if t.Kind() == reflect.Bool {
				// A C _Bool is one byte, 0 or 1; build the Go bool from it.
				in[i] = reflect.ValueOf(*(*uint8)(p) != 0)
				continue
			}
			in[i] = reflect.NewAt(t, p).Elem()
		}
		out := fn.Call(in)
		if len(out) == 1 {
			reflect.NewAt(typ.Out(0), ret).Elem().Set(out[0])
		}
	}
	return c
}
