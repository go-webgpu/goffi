//go:build amd64 && (linux || darwin || freebsd || netbsd)

package amd64

import (
	"math"
	"runtime"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

const (
	inGPR = iota
	inSSE
	onStack
)

// A sysvSlot is where one scalar argument goes: a register or stack word.
type sysvSlot struct {
	t     *types.TypeDescriptor
	where uint8
	idx   int
}

// A sysvPlan places the scalar arguments of one call interface with the
// layout Execute would compute for each call.
type sysvPlan struct {
	impl   *Implementation
	cif    *types.CallInterface
	slots  []sysvSlot
	nstack int
	sret   bool
}

// Plan returns a plan for cif when its arguments are all scalars and fit
// the stack the call path supports.
func (i *Implementation) Plan(cif *types.CallInterface) arch.Plan {
	stackBytes := sysvStackBytes(cif)
	if stackBytes > MaxStackBytes {
		return nil
	}
	p := &sysvPlan{impl: i, cif: cif, slots: make([]sysvSlot, len(cif.ArgTypes)), nstack: int(stackBytes / 8)}
	var alloc SysVAllocator
	if p.sret = sysvRetInMemory(cif); p.sret {
		alloc.GPR()
	}
	for k, t := range cif.ArgTypes {
		if t.Kind == types.StructType {
			return nil
		}
		reg, sse, word := alloc.placeScalar(t)
		switch {
		case reg < 0:
			p.slots[k] = sysvSlot{t, onStack, word}
		case sse:
			p.slots[k] = sysvSlot{t, inSSE, reg}
		default:
			p.slots[k] = sysvSlot{t, inGPR, reg}
		}
	}
	return p
}

func (p *sysvPlan) Execute(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer, errnoFn uintptr) (uintptr, error) {
	b := gosyscall.GetBlock(p.nstack)
	gpr, sse, stack := b.GPR(), b.SSE(), b.Stack()
	if p.sret {
		gpr[0] = uintptr(rvalue)
	}
	for k, s := range p.slots {
		w := scalarWord(s.t, avalue[k])
		switch s.where {
		case inGPR:
			gpr[s.idx] = w
		case inSSE:
			sse[s.idx] = w
		default:
			stack[s.idx] = w
		}
	}
	r1, r2, f1, f2, cerrno := b.Call(uintptr(fn), errnoFn)
	gosyscall.PutBlock(b)
	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)
	if p.sret {
		return cerrno, nil
	}
	ret := uint64(r1)
	if k := p.cif.ReturnType.Kind; k == types.FloatType || k == types.DoubleType {
		ret = uint64(f1)
	}
	return cerrno, p.impl.handleReturn(p.cif, rvalue, ret, uint64(r2), math.Float64frombits(uint64(f1)), math.Float64frombits(uint64(f2)))
}
