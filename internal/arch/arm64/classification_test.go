//go:build arm64

package arm64

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// TestClassifyReturnHFA tests HFA (Homogeneous Floating-point Aggregate) return classification.
// This is critical for NSRect (4 x float64) and similar Objective-C types on macOS ARM64.
func TestClassifyReturnHFA(t *testing.T) {
	tests := []struct {
		name     string
		typ      *types.TypeDescriptor
		expected int
	}{
		{
			name:     "single float",
			typ:      types.FloatTypeDescriptor,
			expected: types.ReturnInXMM32,
		},
		{
			name:     "single double",
			typ:      types.DoubleTypeDescriptor,
			expected: types.ReturnInXMM64,
		},
		{
			name: "HFA 2 doubles (CGPoint)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      16,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			expected: types.ReturnHFA2 | types.ReturnInXMM64,
		},
		{
			name: "HFA 3 doubles",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      24,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			expected: types.ReturnHFA3 | types.ReturnInXMM64,
		},
		{
			name: "HFA 4 doubles (NSRect)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      32,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			expected: types.ReturnHFA4 | types.ReturnInXMM64,
		},
		{
			name: "nested HFA 4 doubles (CGRect)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      32,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					{
						Kind:      types.StructType,
						Alignment: 8,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.DoubleTypeDescriptor,
						},
					},
					{
						Kind:      types.StructType,
						Alignment: 8,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.DoubleTypeDescriptor,
						},
					},
				},
			},
			expected: types.ReturnHFA4 | types.ReturnInXMM64,
		},
		{
			name: "HFA 4 floats (CGRect float)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      16,
				Alignment: 4,
				Members: []*types.TypeDescriptor{
					types.FloatTypeDescriptor,
					types.FloatTypeDescriptor,
					types.FloatTypeDescriptor,
					types.FloatTypeDescriptor,
				},
			},
			expected: types.ReturnHFA4 | types.ReturnInXMM32,
		},
		{
			name: "small struct (not HFA)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      8,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.UInt64TypeDescriptor,
				},
			},
			expected: types.ReturnInt64,
		},
		{
			name: "16-byte struct (not HFA)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      16,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
				},
			},
			expected: types.ReturnInt64,
		},
		{
			name: "large struct (sret)",
			typ: &types.TypeDescriptor{
				Kind:      types.StructType,
				Size:      64,
				Alignment: 8,
				Members: []*types.TypeDescriptor{
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
					types.UInt64TypeDescriptor,
				},
			},
			expected: types.ReturnViaPointer | types.ReturnVoid,
		},
		{
			name:     "void",
			typ:      types.VoidTypeDescriptor,
			expected: types.ReturnVoid,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := classifyReturnARM64(tc.typ, types.UnixCallingConvention)
			if result != tc.expected {
				t.Errorf("classifyReturnARM64(%s) = %d (0x%x), want %d (0x%x)",
					tc.name, result, result, tc.expected, tc.expected)
			}
		})
	}
}

// TestIsHomogeneousFloatAggregate tests HFA detection.
func TestIsHomogeneousFloatAggregate(t *testing.T) {
	tests := []struct {
		name     string
		typ      *types.TypeDescriptor
		isHFA    bool
		hfaCount int
	}{
		{
			name: "4 doubles (NSRect)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			isHFA:    true,
			hfaCount: 4,
		},
		{
			name: "2 doubles (CGPoint)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			isHFA:    true,
			hfaCount: 2,
		},
		{
			name: "nested 2 doubles (CGSize)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					{
						Kind: types.StructType,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.DoubleTypeDescriptor,
						},
					},
				},
			},
			isHFA:    true,
			hfaCount: 2,
		},
		{
			name: "nested 4 doubles (CGRect)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					{
						Kind: types.StructType,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.DoubleTypeDescriptor,
						},
					},
					{
						Kind: types.StructType,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.DoubleTypeDescriptor,
						},
					},
				},
			},
			isHFA:    true,
			hfaCount: 4,
		},
		{
			name: "mixed types (not HFA)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.UInt64TypeDescriptor,
				},
			},
			isHFA:    false,
			hfaCount: 0,
		},
		{
			name: "nested mixed types (not HFA)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					{
						Kind: types.StructType,
						Members: []*types.TypeDescriptor{
							types.DoubleTypeDescriptor,
							types.UInt64TypeDescriptor,
						},
					},
				},
			},
			isHFA:    false,
			hfaCount: 0,
		},
		{
			name: "5 doubles (too many for HFA)",
			typ: &types.TypeDescriptor{
				Kind: types.StructType,
				Members: []*types.TypeDescriptor{
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
					types.DoubleTypeDescriptor,
				},
			},
			isHFA:    false,
			hfaCount: 0,
		},
		{
			name: "empty struct",
			typ: &types.TypeDescriptor{
				Kind:    types.StructType,
				Members: []*types.TypeDescriptor{},
			},
			isHFA:    false,
			hfaCount: 0,
		},
		{
			name:     "not a struct",
			typ:      types.UInt64TypeDescriptor,
			isHFA:    false,
			hfaCount: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isHFA, hfaCount, _ := isHomogeneousFloatAggregate(tc.typ)
			if isHFA != tc.isHFA || hfaCount != tc.hfaCount {
				t.Errorf("isHomogeneousFloatAggregate(%s) = (%v, %d), want (%v, %d)",
					tc.name, isHFA, hfaCount, tc.isHFA, tc.hfaCount)
			}
		})
	}
}

// A float or double array written as one member of that kind with the
// array's size (float v[4] as a 16-byte FloatType) is an HFA of its
// elements. Each element used to count as one, so struct { float v[4]; }
// went in one V register instead of four.
func TestHFA_ArrayMemberCountsElements(t *testing.T) {
	cases := []struct {
		name  string
		m     *types.TypeDescriptor
		hfa   bool
		count int
	}{
		{"float[4]", &types.TypeDescriptor{Kind: types.FloatType, Size: 16, Alignment: 4}, true, 4},
		{"double[2]", &types.TypeDescriptor{Kind: types.DoubleType, Size: 16, Alignment: 8}, true, 2},
		{"float[5]", &types.TypeDescriptor{Kind: types.FloatType, Size: 20, Alignment: 4}, false, 0},
		{"float", types.FloatTypeDescriptor, true, 1},
	}
	for _, c := range cases {
		st := &types.TypeDescriptor{Kind: types.StructType, Size: c.m.Size, Alignment: c.m.Alignment,
			Members: []*types.TypeDescriptor{c.m}}
		hfa, n, _ := isHomogeneousFloatAggregate(st)
		if hfa != c.hfa || (hfa && n != c.count) {
			t.Errorf("%s: isHomogeneousFloatAggregate = %v, %d; want %v, %d", c.name, hfa, n, c.hfa, c.count)
		}
	}
}

// A float-only struct with padding is not an HFA:
// struct __attribute__((aligned(16))) { double d; } is 16 bytes, and clang
// passes it in X1 and X2 (Linux and Apple), not in D0.
func TestHFA_PaddingIsNotHFA(t *testing.T) {
	cases := []struct {
		name string
		st   *types.TypeDescriptor
		hfa  bool
	}{
		{"aligned(16) {double}", &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor}}, false},
		{"aligned(16) {float, float}", &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{types.FloatTypeDescriptor, types.FloatTypeDescriptor}}, false},
		{"{double, double}", &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
			Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor, types.DoubleTypeDescriptor}}, true},
		{"not laid out yet", &types.TypeDescriptor{Kind: types.StructType,
			Members: []*types.TypeDescriptor{types.FloatTypeDescriptor}}, true},
	}
	for _, c := range cases {
		if hfa, _, _ := isHomogeneousFloatAggregate(c.st); hfa != c.hfa {
			t.Errorf("%s: isHomogeneousFloatAggregate = %v, want %v", c.name, hfa, c.hfa)
		}
	}
	// It takes two X registers, and the next argument the third.
	if c := classifyArgumentARM64(cases[0].st, types.UnixCallingConvention); c.GPRCount != 2 || c.FPRCount != 0 {
		t.Errorf("aligned(16) {double}: classifyArgumentARM64 = %+v, want 2 GPRs", c)
	}
	locs, _ := mustLayout(t, "linux", 0, cases[0].st, types.SInt64TypeDescriptor)
	wantReg(t, locs[0], locGPR, 0, 2)
	wantReg(t, locs[1], locGPR, 2, 1)
	// Returned in X0 and X1, not V0.
	for _, c := range cases[:2] {
		if got := classifyReturnARM64(c.st, types.UnixCallingConvention); got != types.ReturnInt64 {
			t.Errorf("%s: classifyReturnARM64 = %d, want ReturnInt64", c.name, got)
		}
	}
}
