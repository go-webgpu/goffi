//go:build ((linux && !android) || darwin || freebsd || netbsd) && amd64

package ffi

import (
	"reflect"
	"testing"
	"unsafe"
)

func testCallbackStruct[T comparable](
	t *testing.T,
	// Argument frame (System V AMD64 ABI)
	// Layout: [XMM0-7][RDI,RSI,RDX,RCX,R8,R9][stack...]
	frame [128]uintptr,
	// A struct that is the expected callback argument
	expected T,
) {
	t.Helper()

	var arg T
	callback := func(s T) { arg = s }

	ptr := NewCallback(callback)
	if ptr == 0 {
		t.Fatal("NewCallback returned nil pointer")
	}

	idx := callbackIndex(ptr)

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if arg != expected {
		t.Errorf("Expected result %#v, got %#v", expected, arg)
	}
}

func TestCallbackStructEmpty(t *testing.T) {
	type struct_ struct{}
	testCallbackStruct(t, [128]uintptr{}, struct_{})
}

func TestCallbackStructSingleFloat(t *testing.T) {
	type struct_ struct{ a float32 }
	expected := struct_{a: 3.14}

	testCallbackStruct(t, [128]uintptr{
		*(*uintptr)(unsafe.Pointer(&expected.a)), // XMM0
	}, expected)
}

func TestCallbackStruct8BTwoFloat32s(t *testing.T) {
	type struct_ struct {
		a float32
		b float32
	}
	expected := struct_{a: 3.14, b: 2.86}

	// Pack 2 floats in to a 64 bit area.
	var floats [8]byte
	*(*float32)(unsafe.Pointer(&floats[0])) = expected.a
	*(*float32)(unsafe.Pointer(&floats[4])) = expected.b
	frame := [128]uintptr{}
	frame[0] = *(*uintptr)(unsafe.Pointer(&floats)) // XMM0
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct8BFloat64(t *testing.T) {
	type struct_ struct {
		a float64
	}
	expected := struct_{a: 3.14}

	frame := [128]uintptr{}
	frame[0] = *(*uintptr)(unsafe.Pointer(&expected.a)) // XMM0
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct8BMixedIntegers3(t *testing.T) {
	type struct_ struct {
		a byte
		b int16
	}
	expected := struct_{a: 0x10, b: 0x2000}

	frame := [128]uintptr{}
	frame[callbackIntRegIndex(0)] = 0x20000010 // first int arg
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct6BMixedIntegers(t *testing.T) {
	type struct_ struct {
		a byte
		b int16
		c byte
	}
	expected := struct_{a: 0x10, b: 0x2000, c: 0x30}

	frame := [128]uintptr{}
	frame[callbackIntRegIndex(0)] = 0x3020000010 // first int arg
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct8BInt64(t *testing.T) {
	type struct_ struct {
		a int64
	}
	expected := struct_{a: -10}

	frame := [128]uintptr{}
	frame[callbackIntRegIndex(0)] = uintptr(expected.a) // first int arg
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct16BFloatFloat(t *testing.T) {
	type struct_ struct {
		a float64
		b float64
	}
	expected := struct_{a: 3.14, b: 2.86}

	frame := [128]uintptr{}
	frame[0] = *(*uintptr)(unsafe.Pointer(&expected.a)) // XMM0
	frame[1] = *(*uintptr)(unsafe.Pointer(&expected.b)) // XMM1
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct16BIntInt(t *testing.T) {
	type struct_ struct {
		a int64
		b int64
	}
	expected := struct_{a: 10, b: 20}

	frame := [128]uintptr{}
	frame[callbackIntRegIndex(0)] = uintptr(expected.a) // first int arg
	frame[callbackIntRegIndex(1)] = uintptr(expected.b) // second int arg
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct16BFloatInt(t *testing.T) {
	type struct_ struct {
		a float64
		b int64
	}
	expected := struct_{a: 3.14, b: 20}

	frame := [128]uintptr{}
	frame[0] = *(*uintptr)(unsafe.Pointer(&expected.a)) // XMM0
	frame[callbackIntRegIndex(0)] = uintptr(expected.b) // first int arg
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct16BIntFloat(t *testing.T) {
	type struct_ struct {
		a int64
		b float64
	}
	expected := struct_{a: 20, b: 3.14}

	frame := [128]uintptr{}
	frame[callbackIntRegIndex(0)] = uintptr(expected.a) // first int arg
	frame[0] = *(*uintptr)(unsafe.Pointer(&expected.b)) // XMM0
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct17B(t *testing.T) {
	type struct_ struct {
		a [16]byte
		b uint8 // partial chunk - 1 byte
	}
	expected := struct_{
		a: [16]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F},
		b: 0x11,
	}

	frame := [128]uintptr{}
	frame[callbackStackIndex(0)] = uintptr(0x0706050403020100)
	frame[callbackStackIndex(1)] = uintptr(0x0F0E0D0C0B0A0908)
	frame[callbackStackIndex(2)] = uintptr(0x11)
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct18B(t *testing.T) {
	type struct_ struct {
		a [16]byte
		b uint16 // partial chunk - 2 bytes
	}
	expected := struct_{
		a: [16]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F},
		b: 0x0011,
	}

	frame := [128]uintptr{}
	frame[callbackStackIndex(0)] = uintptr(0x0706050403020100)
	frame[callbackStackIndex(1)] = uintptr(0x0F0E0D0C0B0A0908)
	frame[callbackStackIndex(2)] = uintptr(0x0011)
	testCallbackStruct(t, frame, expected)
}

func TestCallbackStruct20B(t *testing.T) {
	type struct_ struct {
		a [16]byte
		b uint32 // partial chunk - 4 bytes
	}
	expected := struct_{
		a: [16]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F},
		b: 0x00000011,
	}

	frame := [128]uintptr{}
	frame[callbackStackIndex(0)] = uintptr(0x0706050403020100)
	frame[callbackStackIndex(1)] = uintptr(0x0F0E0D0C0B0A0908)
	frame[callbackStackIndex(2)] = uintptr(0x00000011)
	testCallbackStruct(t, frame, expected)
}

// The classes of a struct's eightbytes (true = SSE), nested structs and arrays
// included: psABI §3.2.3 classifies every scalar field by its offset, at any
// depth, and INTEGER wins within an eightbyte.
func TestCallbackStructClasses(t *testing.T) {
	type pairF32 struct{ _, _ float32 } // only the layout matters
	tests := []struct {
		name    string
		struct_ any
		n       int
		sse     [2]bool
		memory  bool
	}{
		{"empty", struct{}{}, 0, [2]bool{}, false},
		{"float32", struct{ a float32 }{}, 1, [2]bool{true}, false},
		{"float64", struct{ a float64 }{}, 1, [2]bool{true}, false},
		{"float32, float64", struct {
			a float32
			b float64
		}{}, 2, [2]bool{true, true}, false},
		{"float32, int", struct {
			a float32
			b int
		}{}, 2, [2]bool{true, false}, false},
		{"nested, float", struct {
			a float32
			b struct{ a float32 }
		}{}, 1, [2]bool{true}, false},
		{"nested, mixed", struct {
			a float32
			b struct {
				a float32
				b int32
			}
		}{}, 2, [2]bool{true, false}, false},
		{"two nested float pairs", struct{ a, b pairF32 }{}, 2, [2]bool{true, true}, false},
		{"float array", struct{ a [4]float32 }{}, 2, [2]bool{true, true}, false},
		{"int then nested floats", struct {
			a int64
			b pairF32
		}{}, 2, [2]bool{false, true}, false},
		{"over 16 bytes", struct{ a, b, c float64 }{}, 0, [2]bool{}, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			typ := reflect.ValueOf(test.struct_).Type()
			sse, n, memory := callbackStructClasses(typ)
			if n != test.n || sse != test.sse || memory != test.memory {
				t.Fatalf("callbackStructClasses = (%v, %d, %t), want (%v, %d, %t)",
					sse, n, memory, test.sse, test.n, test.memory)
			}
		})
	}
}
