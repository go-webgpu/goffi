//go:build arm64 && (linux || darwin || windows || freebsd || netbsd)

package arm64

import (
	"math"
	"runtime"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

// A planSlot is where one scalar argument goes, as the placer put it.
type planSlot struct {
	t      *types.TypeDescriptor
	kind   locKind
	reg    int
	offset uintptr
	size   uintptr
	elem   uintptr
	widen  bool
}

// A plan places the scalar arguments of one call interface with the
// layout Execute would compute for each call.
type plan struct {
	impl  *Implementation
	cif   *types.CallInterface
	slots []planSlot
	sret  bool
}

// Plan returns a plan for cif when its arguments are all scalars and fit
// the stack the call path supports.
func (i *Implementation) Plan(cif *types.CallInterface) arch.Plan {
	p := &plan{impl: i, cif: cif, slots: make([]planSlot, len(cif.ArgTypes)), sret: cif.Flags&types.ReturnViaPointer != 0}
	placer := newArgPlacer(cif, runtime.GOOS)
	for k, t := range cif.ArgTypes {
		if t.Kind == types.StructType {
			return nil
		}
		loc, err := placer.next(k)
		if err != nil || loc.byRef || loc.kind == locSplit || placer.stack.Bytes() > maxStackBytes {
			return nil
		}
		p.slots[k] = planSlot{t: t, kind: loc.kind, reg: loc.reg, offset: loc.offset, size: loc.size, elem: loc.elem, widen: loc.widen}
	}
	return p
}

func (p *plan) Execute(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer, errnoFn uintptr) (uintptr, error) {
	b := gosyscall.GetBlock()
	gpr, fpr, stack := b.GPR(), b.FPR(), unsafe.Pointer(b.Stack())
	for k, s := range p.slots {
		v := avalue[k]
		switch s.kind {
		case locGPR:
			gpr[s.reg] = uintptr(loadInteger(s.t, v))
		case locFPR:
			if s.elem == 4 {
				fpr[s.reg] = uintptr(math.Float32bits(*(*float32)(v)))
			} else {
				fpr[s.reg] = uintptr(*(*uint64)(v))
			}
		default:
			dst := unsafe.Add(stack, s.offset)
			if s.widen {
				*(*uint64)(dst) = loadInteger(s.t, v)
			} else {
				copy(unsafe.Slice((*byte)(dst), s.size), unsafe.Slice((*byte)(v), s.size))
			}
		}
	}
	var r8 uintptr
	if p.sret {
		r8 = uintptr(rvalue)
	}
	r1, r2, fret, cerrno := b.Call(uintptr(fn), r8, errnoFn)
	gosyscall.PutBlock(b)
	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)
	return cerrno, p.impl.handleReturn(p.cif, rvalue, uint64(r1), uint64(r2), fret)
}
