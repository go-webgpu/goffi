package arch

import (
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// FunctionCaller defines the contract for function execution.
// Execute captures C errno inside the assembly trampoline immediately after
// the C function returns. On Windows errnoFn is 0: Windows amd64 returns the
// thread's last-error value (GetLastError) as cerrno, Windows arm64 returns 0.
type FunctionCaller interface {
	Execute(cif *types.CallInterface, fn unsafe.Pointer, rvalue unsafe.Pointer, avalue []unsafe.Pointer, errnoFn uintptr) (cerrno uintptr, err error)
}

// Planner is implemented by architectures that can lay out the arguments
// of a call interface once, ahead of its calls. Plan returns nil for a
// call interface it has no plan for.
type Planner interface {
	Plan(cif *types.CallInterface) Plan
}

// A Plan calls functions of the call interface it was made for, as
// FunctionCaller.Execute does, with the argument layout already worked out.
type Plan interface {
	Execute(fn unsafe.Pointer, rvalue unsafe.Pointer, avalue []unsafe.Pointer, errnoFn uintptr) (cerrno uintptr, err error)
}

// ArgumentClassifier defines the contract for argument classification.
type ArgumentClassifier interface {
	ClassifyReturn(t *types.TypeDescriptor, abi types.CallingConvention) int
	ClassifyArgument(t *types.TypeDescriptor, abi types.CallingConvention) ArgumentClassification
}

// StackLayout is implemented by architectures whose call path computes the
// exact stack space a call needs. PrepareCallInterface uses it instead of the
// generic register/slot count, which assumes amd64's limits.
type StackLayout interface {
	StackArgBytes(cif *types.CallInterface) (need, limit uintptr, err error)
}

// ArgumentClassification contains argument passing information.
type ArgumentClassification struct {
	GPRCount int
	SSECount int
}

// Registry contains registered implementations.
var Registry struct {
	Caller     FunctionCaller
	Classifier ArgumentClassifier
}

// Register registers implementations for the current architecture.
func Register(caller FunctionCaller, classifier ArgumentClassifier) {
	Registry.Caller = caller
	Registry.Classifier = classifier
}
