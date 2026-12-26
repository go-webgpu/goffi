// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd || netbsd)

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// Consumer by-value shapes from webgpu.h, with the descriptors wgpu's loader
// declares (pointer members are PointerTypeDescriptor, integers their own
// kinds). They are natural structs with no packed or unaligned member: the
// System V amd64 classification must keep the 16-byte pairs in registers and
// pass or return the 40/64/96-byte structs in memory, as the C functions in
// testdata/structtest.c compiled by the host compiler do.

func wgStruct(size uintptr, members ...*types.TypeDescriptor) *types.TypeDescriptor {
	return &types.TypeDescriptor{Kind: types.StructType, Size: size, Alignment: 8, Members: members}
}

var (
	wgSVType           = wgStruct(16, types.PointerTypeDescriptor, types.UInt64TypeDescriptor)
	wgFeaturesType     = wgStruct(16, types.UInt64TypeDescriptor, types.PointerTypeDescriptor)
	wgCallbackInfoType = wgStruct(40, types.PointerTypeDescriptor, types.UInt32TypeDescriptor,
		types.PointerTypeDescriptor, types.PointerTypeDescriptor, types.PointerTypeDescriptor)
	wgSurfaceCapsType = wgStruct(64, types.PointerTypeDescriptor, types.UInt64TypeDescriptor,
		types.UInt64TypeDescriptor, types.PointerTypeDescriptor, types.UInt64TypeDescriptor,
		types.PointerTypeDescriptor, types.UInt64TypeDescriptor, types.PointerTypeDescriptor)
	wgAdapterInfoType = wgStruct(96, types.PointerTypeDescriptor, wgSVType, wgSVType, wgSVType, wgSVType,
		types.UInt32TypeDescriptor, types.UInt32TypeDescriptor, types.UInt32TypeDescriptor,
		types.UInt32TypeDescriptor, types.UInt32TypeDescriptor, types.UInt32TypeDescriptor)
)

type wgSV struct {
	Data   uintptr
	Length uint64
}

func (s wgSV) val() uint64 { return uint64(s.Data) + 3*s.Length }

type wgFeatures struct {
	Count    uint64
	Features uintptr
}

type wgCallbackInfo struct {
	Next      uintptr
	Mode      uint32
	Callback  uintptr
	Userdata1 uintptr
	Userdata2 uintptr
}

type wgSurfaceCaps struct {
	Next   uintptr
	Usages uint64
	Count1 uint64
	Arr1   uintptr
	Count2 uint64
	Arr2   uintptr
	Count3 uint64
	Arr3   uintptr
}

type wgAdapterInfo struct {
	Next         uintptr
	Vendor       wgSV
	Architecture wgSV
	Device       wgSV
	Description  wgSV
	Backend      uint32
	AdapterType  uint32
	VendorID     uint32
	DeviceID     uint32
	SubgroupMin  uint32
	SubgroupMax  uint32
}

var shapeGuard = [8]byte{0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE}

func shapeCall(t *testing.T, name string, ret *types.TypeDescriptor, argTypes []*types.TypeDescriptor,
	args []unsafe.Pointer, out unsafe.Pointer) {
	t.Helper()
	fn, err := GetSymbol(structTestLib, name)
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, ret, argTypes); err != nil {
		t.Fatal(err)
	}
	if _, err := CallFunction(&cif, fn, out, args); err != nil {
		t.Fatal(err)
	}
}

func TestStructConsumerShapes_WebGPU(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	if unsafe.Sizeof(wgSV{}) != 16 || unsafe.Sizeof(wgFeatures{}) != 16 ||
		unsafe.Sizeof(wgCallbackInfo{}) != 40 || unsafe.Sizeof(wgSurfaceCaps{}) != 64 ||
		unsafe.Sizeof(wgAdapterInfo{}) != 96 {
		t.Fatalf("Go mirrors of the webgpu shapes have wrong sizes: %d %d %d %d %d",
			unsafe.Sizeof(wgSV{}), unsafe.Sizeof(wgFeatures{}), unsafe.Sizeof(wgCallbackInfo{}),
			unsafe.Sizeof(wgSurfaceCaps{}), unsafe.Sizeof(wgAdapterInfo{}))
	}
	u64 := []*types.TypeDescriptor{types.UInt64TypeDescriptor, types.UInt64TypeDescriptor}

	t.Run("StringView16", func(t *testing.T) {
		sv := wgSV{Data: 0x1020, Length: 0x3040}
		var got uint64
		shapeCall(t, "wg_take_sv", types.UInt64TypeDescriptor, []*types.TypeDescriptor{wgSVType},
			[]unsafe.Pointer{unsafe.Pointer(&sv)}, unsafe.Pointer(&got))
		if got != sv.val() {
			t.Errorf("wg_take_sv = %#x, want %#x", got, sv.val())
		}

		type out struct {
			wgSV
			Guard [8]byte
		}
		o := out{Guard: shapeGuard}
		data, length := uint64(0x1111), uint64(0x2222)
		shapeCall(t, "wg_ret_sv", wgSVType, u64,
			[]unsafe.Pointer{unsafe.Pointer(&data), unsafe.Pointer(&length)}, unsafe.Pointer(&o))
		want := out{wgSV: wgSV{Data: uintptr(data), Length: length}, Guard: shapeGuard}
		if o != want {
			t.Errorf("wg_ret_sv = %+v, want %+v", o, want)
		}
	})

	t.Run("SupportedFeatures16", func(t *testing.T) {
		f := wgFeatures{Count: 3, Features: 0x5000}
		var got uint64
		shapeCall(t, "wg_take_features", types.UInt64TypeDescriptor, []*types.TypeDescriptor{wgFeaturesType},
			[]unsafe.Pointer{unsafe.Pointer(&f)}, unsafe.Pointer(&got))
		if want := 5*f.Count + uint64(f.Features); got != want {
			t.Errorf("wg_take_features = %#x, want %#x", got, want)
		}

		type out struct {
			wgFeatures
			Guard [8]byte
		}
		o := out{Guard: shapeGuard}
		count, features := uint64(7), uint64(0x6000)
		shapeCall(t, "wg_ret_features", wgFeaturesType, u64,
			[]unsafe.Pointer{unsafe.Pointer(&count), unsafe.Pointer(&features)}, unsafe.Pointer(&o))
		want := out{wgFeatures: wgFeatures{Count: count, Features: uintptr(features)}, Guard: shapeGuard}
		if o != want {
			t.Errorf("wg_ret_features = %+v, want %+v", o, want)
		}
	})

	t.Run("CallbackInfo40", func(t *testing.T) {
		info := wgCallbackInfo{Next: 0x10, Mode: 0x203, Callback: 0x30, Userdata1: 0x40, Userdata2: 0x50}
		var got uint64
		shapeCall(t, "wg_take_cbinfo", types.UInt64TypeDescriptor, []*types.TypeDescriptor{wgCallbackInfoType},
			[]unsafe.Pointer{unsafe.Pointer(&info)}, unsafe.Pointer(&got))
		wantTake := uint64(info.Next) + 3*uint64(info.Mode) + 5*uint64(info.Callback) +
			7*uint64(info.Userdata1) + 11*uint64(info.Userdata2)
		if got != wantTake {
			t.Errorf("wg_take_cbinfo = %#x, want %#x", got, wantTake)
		}

		type out struct {
			wgCallbackInfo
			Guard [8]byte
		}
		o := out{Guard: shapeGuard}
		next, mode, callback, ud1, ud2 := uint64(0x101), uint64(0x202), uint64(0x303), uint64(0x404), uint64(0x505)
		shapeCall(t, "wg_ret_cbinfo", wgCallbackInfoType, []*types.TypeDescriptor{
			types.UInt64TypeDescriptor, types.UInt64TypeDescriptor, types.UInt64TypeDescriptor,
			types.UInt64TypeDescriptor, types.UInt64TypeDescriptor},
			[]unsafe.Pointer{unsafe.Pointer(&next), unsafe.Pointer(&mode), unsafe.Pointer(&callback),
				unsafe.Pointer(&ud1), unsafe.Pointer(&ud2)}, unsafe.Pointer(&o))
		want := out{wgCallbackInfo: wgCallbackInfo{Next: uintptr(next), Mode: uint32(mode),
			Callback: uintptr(callback), Userdata1: uintptr(ud1), Userdata2: uintptr(ud2)}, Guard: shapeGuard}
		if o != want {
			t.Errorf("wg_ret_cbinfo = %+v, want %+v", o, want)
		}
	})

	t.Run("SurfaceCapabilities64", func(t *testing.T) {
		c := wgSurfaceCaps{Next: 0x10, Usages: 0x20, Count1: 0x30, Arr1: 0x40, Count2: 0x50, Arr2: 0x60, Count3: 0x70, Arr3: 0x80}
		var got uint64
		shapeCall(t, "wg_take_surface_caps", types.UInt64TypeDescriptor, []*types.TypeDescriptor{wgSurfaceCapsType},
			[]unsafe.Pointer{unsafe.Pointer(&c)}, unsafe.Pointer(&got))
		wantTake := uint64(c.Next) + 2*c.Usages + 3*c.Count1 + 4*uint64(c.Arr1) +
			5*c.Count2 + 6*uint64(c.Arr2) + 7*c.Count3 + 8*uint64(c.Arr3)
		if got != wantTake {
			t.Errorf("wg_take_surface_caps = %#x, want %#x", got, wantTake)
		}

		type out struct {
			wgSurfaceCaps
			Guard [8]byte
		}
		o := out{Guard: shapeGuard}
		seed := uint64(100)
		shapeCall(t, "wg_ret_surface_caps", wgSurfaceCapsType, []*types.TypeDescriptor{types.UInt64TypeDescriptor},
			[]unsafe.Pointer{unsafe.Pointer(&seed)}, unsafe.Pointer(&o))
		want := out{wgSurfaceCaps: wgSurfaceCaps{Next: uintptr(seed + 1), Usages: seed + 2,
			Count1: seed + 3, Arr1: uintptr(seed + 4), Count2: seed + 5, Arr2: uintptr(seed + 6),
			Count3: seed + 7, Arr3: uintptr(seed + 8)}, Guard: shapeGuard}
		if o != want {
			t.Errorf("wg_ret_surface_caps = %+v, want %+v", o, want)
		}
	})

	t.Run("AdapterInfo96", func(t *testing.T) {
		info := wgAdapterInfo{
			Next:   0x10,
			Vendor: wgSV{0x20, 0x21}, Architecture: wgSV{0x30, 0x31},
			Device: wgSV{0x40, 0x41}, Description: wgSV{0x50, 0x51},
			Backend: 0x60, AdapterType: 0x61, VendorID: 0x62, DeviceID: 0x63,
			SubgroupMin: 0x64, SubgroupMax: 0x65,
		}
		var got uint64
		shapeCall(t, "wg_take_adapter_info", types.UInt64TypeDescriptor, []*types.TypeDescriptor{wgAdapterInfoType},
			[]unsafe.Pointer{unsafe.Pointer(&info)}, unsafe.Pointer(&got))
		wantTake := uint64(info.Next) + 2*info.Vendor.val() + 4*info.Architecture.val() +
			6*info.Device.val() + 8*info.Description.val() + 10*uint64(info.Backend) +
			11*uint64(info.AdapterType) + 12*uint64(info.VendorID) + 13*uint64(info.DeviceID) +
			14*uint64(info.SubgroupMin) + 15*uint64(info.SubgroupMax)
		if got != wantTake {
			t.Errorf("wg_take_adapter_info = %#x, want %#x", got, wantTake)
		}

		type out struct {
			wgAdapterInfo
			Guard [8]byte
		}
		o := out{Guard: shapeGuard}
		seed := uint64(200)
		shapeCall(t, "wg_ret_adapter_info", wgAdapterInfoType, []*types.TypeDescriptor{types.UInt64TypeDescriptor},
			[]unsafe.Pointer{unsafe.Pointer(&seed)}, unsafe.Pointer(&o))
		want := out{wgAdapterInfo: wgAdapterInfo{
			Next:         uintptr(seed + 1),
			Vendor:       wgSV{uintptr(seed + 2), seed + 3},
			Architecture: wgSV{uintptr(seed + 4), seed + 5},
			Device:       wgSV{uintptr(seed + 6), seed + 7},
			Description:  wgSV{uintptr(seed + 8), seed + 9},
			Backend:      uint32(seed + 10), AdapterType: uint32(seed + 11), VendorID: uint32(seed + 12),
			DeviceID: uint32(seed + 13), SubgroupMin: uint32(seed + 14), SubgroupMax: uint32(seed + 15),
		}, Guard: shapeGuard}
		if o != want {
			t.Errorf("wg_ret_adapter_info = %+v, want %+v", o, want)
		}
	})
}
