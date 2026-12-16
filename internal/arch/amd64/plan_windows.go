//go:build windows && amd64

package amd64

import (
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/types"
)

// A winPlan passes the scalar arguments of one call interface in its
// slots, argument i in slot i, after the result pointer when there is one.
type winPlan struct {
	impl  *Implementation
	cif   *types.CallInterface
	kinds []types.TypeKind
	first int
}

// Plan returns a plan for cif when its arguments are all scalars and fit
// the slots the call path supports.
func (i *Implementation) Plan(cif *types.CallInterface) arch.Plan {
	p := &winPlan{impl: i, cif: cif, kinds: make([]types.TypeKind, len(cif.ArgTypes))}
	if cif.Flags&types.ReturnViaPointer != 0 {
		p.first = 1
	}
	if p.first+len(cif.ArgTypes) > maxWindowsSlots {
		return nil
	}
	for k, t := range cif.ArgTypes {
		switch t.Kind {
		case types.SInt8Type, types.UInt8Type, types.SInt16Type, types.UInt16Type, types.SInt32Type, types.UInt32Type,
			types.IntType, types.SInt64Type, types.UInt64Type, types.FloatType, types.DoubleType, types.PointerType:
			p.kinds[k] = t.Kind
		default:
			return nil
		}
	}
	return p
}

func (p *winPlan) Execute(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer, _ uintptr) (uintptr, error) {
	var slots [maxWindowsSlots]uintptr
	args := slots[:p.first+len(p.kinds)]
	if p.first == 1 {
		args[0] = uintptr(rvalue)
	}
	for k, kind := range p.kinds {
		v := avalue[k]
		var w uintptr
		switch kind {
		case types.SInt8Type, types.UInt8Type:
			w = uintptr(*(*uint8)(v))
		case types.SInt16Type, types.UInt16Type:
			w = uintptr(*(*uint16)(v))
		case types.SInt32Type, types.UInt32Type, types.IntType:
			w = uintptr(*(*uint32)(v))
		case types.FloatType:
			w = uintptr(math.Float32bits(*(*float32)(v)))
		default:
			w = *(*uintptr)(v)
		}
		args[p.first+k] = w
	}
	ret, floatRet, lastErr := syscall.SyscallN(uintptr(fn), args...)
	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)
	if k := p.cif.ReturnType.Kind; k == types.FloatType || k == types.DoubleType {
		ret = floatRet
	}
	return uintptr(lastErr), p.impl.handleReturn(p.cif, rvalue, uint64(ret), 0, 0, 0)
}
