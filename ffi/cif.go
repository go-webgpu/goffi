package ffi

import (
	"errors"
	"fmt"
	"runtime"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/types"
)

// ErrTooManyArguments is returned when the argument count exceeds the platform
// limit of registers plus stack slots supported by the syscall layer.
var ErrTooManyArguments = errors.New("goffi: argument count exceeds platform limit")

// prepareCallInterfaceCore implements core call interface preparation
func prepareCallInterfaceCore(
	cif *types.CallInterface,
	convention types.CallingConvention,
	argCount int,
	fixedArgCount int,
	returnType *types.TypeDescriptor,
	argTypes []*types.TypeDescriptor,
) error {
	convention = resolveConvention(convention)

	// Validate input parameters
	if convention < types.UnixCallingConvention || convention > types.GnuWindowsCallingConvention {
		return &CallingConventionError{
			Convention: int(convention),
			Platform:   fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
			Reason:     "value must be 1 (Unix), 2 (Windows), or 3 (GNU Windows)",
		}
	}

	cif.Convention = convention
	cif.ArgCount = argCount
	// Set before the platform check: Apple arm64 lays variadic arguments out
	// differently, so the stack it needs depends on it. A CallInterface
	// reused after PrepareVariadicCallInterface must not keep the old count.
	cif.FixedArgCount = fixedArgCount
	cif.ArgTypes = argTypes
	cif.ReturnType = returnType

	// Initialize composite types
	if err := initializeStruct(returnType, 0); err != nil {
		return err
	}

	if !isValidType(returnType) {
		return newInvalidTypeError("returnType", int(returnType.Kind), "unsupported type kind")
	}
	if reason := checkLayout(returnType); reason != "" {
		return newInvalidTypeError("returnType", int(returnType.Kind), reason)
	}

	// Calculate stack size
	stackBytes := uintptr(0)
	for i, t := range argTypes {
		if t == nil {
			return newInvalidTypeAtIndexError("argTypes", 0, i, "argument type is nil")
		}
		if t.Kind == types.VoidType {
			return newInvalidTypeAtIndexError("argTypes", int(t.Kind), i, "void is not an argument type")
		}
		if err := initializeStruct(t, 0); err != nil {
			return fmt.Errorf("argument type at index %d: %w", i, err)
		}
		if !isValidType(t) {
			return newInvalidTypeAtIndexError("argTypes", int(t.Kind), i, "unsupported type kind")
		}
		if reason := checkLayout(t); reason != "" {
			return newInvalidTypeAtIndexError("argTypes", int(t.Kind), i, reason)
		}
		stackBytes = align(stackBytes, typeAlign(t))
		stackBytes += align(t.Size, 8)
	}
	cif.StackBytes = stackBytes

	return preparePlatformSpecific(cif)
}

// preparePlatformSpecific performs platform-specific preparation
func preparePlatformSpecific(cif *types.CallInterface) error {
	if arch.Registry.Classifier == nil {
		return types.ErrUnsupportedArchitecture
	}

	cif.Flags = arch.Registry.Classifier.ClassifyReturn(cif.ReturnType, cif.Convention)

	// Architectures that lay out the stack exactly (arm64: AAPCS64 and Apple
	// packing) decide whether the arguments fit.
	if layout, ok := arch.Registry.Caller.(arch.StackLayout); ok {
		need, limit, err := layout.StackArgBytes(cif)
		if err != nil {
			return err
		}
		if need > limit {
			return fmt.Errorf("%w: arguments need %d bytes of stack, platform supports %d",
				ErrTooManyArguments, need, limit)
		}
	} else if err := checkStackSlots(cif); err != nil {
		return err
	}

	// Windows-specific: requires 32-byte shadow space
	if cif.Convention == types.WindowsCallingConvention && cif.StackBytes < 32 {
		cif.StackBytes = 32
	}

	return nil
}

// callInterfaceForCall returns the CallInterface CallFunctionContext executes.
//
// PrepareCallInterface sets Flags for every struct result (no classification
// returns 0 for a struct, see TestPrepareCallInterface_StructReturnFlagsNonZero),
// so a struct result with Flags == 0 means the CallInterface was filled in by
// hand. Arguments are laid out from ArgTypes on every call either way, but a
// struct result is read according to Flags: the register pair of a 9-16 byte
// struct on System V amd64, HFA and indirect (X8) results on arm64. For such a
// CallInterface the result is classified here, on a copy: the caller's
// CallInterface and its type descriptors may be shared between goroutines and
// are never written. A CallInterface from PrepareCallInterface is returned as is.
func callInterfaceForCall(cif *types.CallInterface) (*types.CallInterface, error) {
	ret := cif.ReturnType
	if ret == nil {
		return nil, &InvalidCallInterfaceError{
			Field:  "returnType",
			Reason: "must not be nil",
			Index:  -1,
		}
	}
	if ret.Kind != types.StructType || cif.Flags != 0 {
		return cif, nil
	}
	if ret.Size == 0 || ret.Alignment == 0 {
		return nil, &InvalidCallInterfaceError{
			Field:  "returnType",
			Reason: "struct size and alignment are not set; prepare the call interface with PrepareCallInterface",
			Index:  -1,
		}
	}
	if arch.Registry.Classifier == nil {
		return nil, types.ErrUnsupportedArchitecture
	}
	prepared := *cif
	prepared.Convention = resolveConvention(prepared.Convention)
	prepared.Flags = arch.Registry.Classifier.ClassifyReturn(ret, prepared.Convention)
	return &prepared, nil
}

// resolveConvention maps DefaultCall to the platform's convention. On Windows
// it also maps UnixCallingConvention, which types.CDecl is, to the Win64
// convention: Windows has one C calling convention and its call path always
// uses it, so classifying a call by System V rules there counted the wrong
// argument slots, returned structs the wrong way and left out the shadow space.
func resolveConvention(c types.CallingConvention) types.CallingConvention {
	if c == types.DefaultCall || (runtime.GOOS == "windows" && c == types.UnixCallingConvention) {
		return types.DefaultConvention()
	}
	return c
}

// checkStackSlots is the generic argument-count check: it counts the
// registers each argument needs and the 8-byte stack slots that overflow.
func checkStackSlots(cif *types.CallInterface) error {
	if cif.Convention == types.WindowsCallingConvention || cif.Convention == types.GnuWindowsCallingConvention {
		// Win64 gives every argument exactly one slot (a struct that is not
		// 1, 2, 4 or 8 bytes goes by reference), whatever its class, and a
		// struct result through a hidden pointer takes one more. Counting
		// registers by class, as below, got this wrong both ways.
		slots := len(cif.ArgTypes)
		if cif.Flags&types.ReturnViaPointer != 0 {
			slots++
		}
		if limit := maxGPRegisters(cif.Convention) + maxStackSlots(cif.Convention); slots > limit {
			return fmt.Errorf("%w: %d argument slots, platform supports %d",
				ErrTooManyArguments, slots, limit)
		}
		return nil
	}
	var gprCount, sseCount int
	maxGPR, maxSSE := maxGPRegisters(cif.Convention), maxSSERegisters(cif.Convention)
	maxStack := maxStackSlots(cif.Convention)

	for _, arg := range cif.ArgTypes {
		classification := arch.Registry.Classifier.ClassifyArgument(arg, cif.Convention)
		gprCount += classification.GPRCount
		sseCount += classification.SSECount
	}

	// Compute stack overflow counts
	gprStack := 0
	if gprCount > maxGPR {
		gprStack = gprCount - maxGPR
	}
	sseStack := 0
	if sseCount > maxSSE {
		sseStack = sseCount - maxSSE
	}
	totalStack := gprStack + sseStack

	if totalStack > maxStack {
		return fmt.Errorf("%w: %d args overflow to stack, platform supports %d stack slots",
			ErrTooManyArguments, totalStack, maxStack)
	}
	return nil
}

// maxStructDepth bounds how deeply structs nest in a descriptor. C
// guarantees 63 levels; the bound is there so that a descriptor that
// contains itself is rejected instead of overflowing the stack.
const maxStructDepth = 256

// initializeStruct lays out every struct in t that is not laid out yet
// (Size 0), at any depth, and gives a scalar with Size 0 its kind's size.
// A struct filled in by hand, as a packed one must be, keeps its own size
// and alignment, but a Size 0 struct inside it is laid out too: only the
// structs goffi laid out itself used to be walked, so
// packed { struct { uint8_t; uint16_t; } in; float f; } with the inner
// struct left at Size 0 was rejected as smaller than its members.
//
// It also gives a scalar member with Size 0 its kind's size. depth is how
// many structs enclose t; deeper than maxStructDepth is an error.
func initializeStruct(t *types.TypeDescriptor, depth int) error {
	if t == nil {
		return nil
	}
	if t.Kind != types.StructType {
		// {Kind: SInt32Type} without a size: as a struct member it
		// took no room and moved every member after it. A scalar's size
		// is its natural alignment on every target goffi supports.
		if t.Size == 0 && t.Kind != types.VoidType && isValidType(t) {
			t.Size = naturalAlign(t)
		}
		return nil
	}
	if depth > maxStructDepth {
		return newInvalidTypeError("struct", int(t.Kind),
			fmt.Sprintf("structs nest deeper than %d levels (does the struct contain itself?)", maxStructDepth))
	}
	if t.Size == 0 {
		return initializeCompositeType(t, depth)
	}
	for i, m := range t.Members {
		if err := initializeStruct(m, depth+1); err != nil {
			return fmt.Errorf("struct member at index %d: %w", i, err)
		}
	}
	return nil
}

// initializeCompositeType computes the size and alignment of struct t from
// its members, laying out nested structs first. depth is t's nesting depth.
func initializeCompositeType(t *types.TypeDescriptor, depth int) error {
	if t == nil {
		return &TypeValidationError{
			TypeName: "compositeType",
			Kind:     0,
			Reason:   "type descriptor is nil",
			Index:    -1,
		}
	}
	if t.Kind != types.StructType {
		return &TypeValidationError{
			TypeName: "compositeType",
			Kind:     int(t.Kind),
			Reason:   "expected StructType",
			Index:    -1,
		}
	}
	if t.Members == nil {
		return &TypeValidationError{
			TypeName: "compositeType",
			Kind:     int(t.Kind),
			Reason:   "struct has no members",
			Index:    -1,
		}
	}

	t.Size = 0
	t.Alignment = 0

	for i, member := range t.Members {
		if member == nil {
			return newInvalidTypeAtIndexError("structMember", 0, i, "struct member is nil")
		}
		if err := initializeStruct(member, depth+1); err != nil {
			return fmt.Errorf("struct member at index %d: %w", i, err)
		}
		if !isValidType(member) {
			return newInvalidTypeAtIndexError("structMember", int(member.Kind), i, "unsupported type kind")
		}

		a := typeAlign(member)
		t.Size = align(t.Size, a)
		t.Size += member.Size
		t.Alignment = max(t.Alignment, a)
	}

	t.Size = align(t.Size, t.Alignment)
	return nil
}

// isValidType validates type descriptor
func isValidType(t *types.TypeDescriptor) bool {
	switch t.Kind {
	case types.VoidType, types.IntType, types.FloatType, types.DoubleType,
		types.UInt8Type, types.SInt8Type, types.UInt16Type, types.SInt16Type,
		types.UInt32Type, types.SInt32Type, types.UInt64Type, types.SInt64Type,
		types.StructType, types.PointerType:
		return true
	default:
		return false
	}
}

// maxTypeSize bounds the size of one type descriptor. It keeps the layout
// arithmetic (sizes, offsets, stack bytes) far from uintptr overflow; no C
// value passed by value comes anywhere near it.
const maxTypeSize = 1 << 30

// checkLayout returns why t's size or alignment cannot describe a C type, or
// "" when they can: an alignment is 0 (not given) or a power of two, a size
// is at most maxTypeSize, and a struct is at least as large as its members
// laid out at their alignments. Descriptors filled in by hand skip
// initializeCompositeType, so without this an odd alignment, or a size that
// wraps, reached the layout code (align() assumes a power of two).
func checkLayout(t *types.TypeDescriptor) string {
	if t.Kind == types.VoidType {
		// Only a result can be void, and its size isn't used, but a size
		// of 0 is no type at all: libffi rejects it too. VoidTypeDescriptor
		// has Size 1.
		if t.Size == 0 {
			return "void has size 0 (use types.VoidTypeDescriptor)"
		}
		return ""
	}
	if t.Size > maxTypeSize {
		return "size exceeds 1 GiB"
	}
	// Alignment 0 means "not given": callers and the arm64 layout code rely
	// on it, and the layout code uses the kind's natural alignment instead.
	if t.Alignment&(t.Alignment-1) != 0 {
		return "alignment must be a power of two"
	}
	if t.Kind != types.StructType {
		// A scalar is its kind's size, or a multiple of it standing for
		// an array (uint8_t data[7] as a 7-byte UInt8Type). The kind's
		// size is its natural alignment on every target goffi supports.
		if k := naturalAlign(t); t.Size == 0 || t.Size%k != 0 {
			return fmt.Sprintf("size %d is not a multiple of the kind's size %d", t.Size, k)
		}
		return ""
	}
	var end uintptr
	for _, m := range t.Members {
		if m == nil {
			return "struct member is nil"
		}
		if m.Kind == types.VoidType {
			return "struct member is void"
		}
		if reason := checkLayout(m); reason != "" {
			return "struct member: " + reason
		}
		a := typeAlign(m)
		if t.Alignment > 0 && t.Alignment < a {
			// The struct's own alignment caps its members', as
			// #pragma pack(n) does: the README's packed {char; int32_t},
			// {Size 5, Alignment 1} with the predefined descriptors, is valid.
			a = t.Alignment
		}
		end = align(end, a)
		end += m.Size
		if end > maxTypeSize {
			return "struct members exceed 1 GiB"
		}
	}
	if end > t.Size {
		return "struct size is smaller than its members"
	}
	return ""
}

// align rounds value up to a multiple of alignment, a power of two; an
// alignment of 0 leaves value as it is.
func align(value, alignment uintptr) uintptr {
	if alignment == 0 {
		return value
	}
	return (value + alignment - 1) &^ (alignment - 1)
}

// typeAlign is t's alignment, or the natural alignment of its kind when
// Alignment is 0 ("not given"), as C would lay it out.
func typeAlign(t *types.TypeDescriptor) uintptr {
	if t.Alignment > 0 {
		return t.Alignment
	}
	return naturalAlign(t)
}

// naturalAlign is the alignment C gives a value of t's kind. The kind
// decides, not the size: a member of a scalar kind may stand for an array of
// it (uint8_t data[7] as a 7-byte UInt8Type). A struct takes its largest
// member's.
func naturalAlign(t *types.TypeDescriptor) uintptr {
	switch t.Kind {
	case types.UInt16Type, types.SInt16Type:
		return 2
	case types.IntType, types.UInt32Type, types.SInt32Type, types.FloatType:
		return 4
	case types.UInt64Type, types.SInt64Type, types.DoubleType, types.PointerType:
		return 8
	case types.StructType:
		a := uintptr(1)
		for _, m := range t.Members {
			if m != nil {
				a = max(a, typeAlign(m))
			}
		}
		return a
	}
	return 1
}

// maxGPRegisters returns max general purpose registers for the calling convention.
func maxGPRegisters(convention types.CallingConvention) int {
	switch convention {
	case types.WindowsCallingConvention, types.GnuWindowsCallingConvention:
		return 4 // Windows Win64: RCX, RDX, R8, R9
	default:
		// System V AMD64: RDI, RSI, RDX, RCX, R8, R9 (6)
		// AAPCS64 (ARM64): X0-X7 (8)
		// At compile time the correct value is selected by arch-specific code;
		// here we use the AMD64 Unix default which is also used for overflow checking.
		return 6
	}
}

// maxSSERegisters returns max SSE/FP registers for the calling convention.
func maxSSERegisters(convention types.CallingConvention) int {
	switch convention {
	case types.WindowsCallingConvention, types.GnuWindowsCallingConvention:
		return 4 // Windows Win64: XMM0-XMM3
	default:
		return 8 // System V AMD64 / AAPCS64: XMM0-7 / D0-D7
	}
}

// maxStackSlots returns the maximum number of additional stack argument slots
// supported by the platform-specific syscall layer. Only architectures
// without an arch.StackLayout use it: Windows amd64 (4 register slots + 38
// stack slots, internal/arch/amd64/call_windows.go). System V amd64 and arm64
// compute their exact stack size instead.
func maxStackSlots(convention types.CallingConvention) int {
	if convention == types.WindowsCallingConvention || convention == types.GnuWindowsCallingConvention {
		// The Windows amd64 path passes every slot to syscall.SyscallN: 4 in
		// registers, 38 on the stack. 42 is goffi's own slot cap
		// (internal/arch/amd64 maxWindowsSlots); it matched SyscallN's fixed
		// limit on Go 1.25 and 1.26, and Go 1.27 passes a slice instead.
		return 42 - 4
	}
	return 9
}
