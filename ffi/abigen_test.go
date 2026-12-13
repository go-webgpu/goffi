// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && amd64) || ((freebsd || netbsd) && (amd64 || arm64))) && !goffi_static

package ffi

// Random C types and functions for TestABIConformance_Generated.
//
// The generator builds a C struct type, its layout under the C rules, and the
// goffi descriptor a user would write for it. The C compiler is the oracle:
// the generated source reports sizeof, _Alignof and offsetof of every scalar,
// and each generated function copies its arguments into a buffer and returns
// a known byte pattern, so a call through goffi can be checked byte by byte.

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/go-webgpu/goffi/types"
)

type genScalar struct {
	c    string
	size uintptr
	desc *types.TypeDescriptor
}

var genScalars = []genScalar{
	{"int8_t", 1, types.SInt8TypeDescriptor},
	{"uint8_t", 1, types.UInt8TypeDescriptor},
	{"int16_t", 2, types.SInt16TypeDescriptor},
	{"uint16_t", 2, types.UInt16TypeDescriptor},
	{"int32_t", 4, types.SInt32TypeDescriptor},
	{"uint32_t", 4, types.UInt32TypeDescriptor},
	{"int64_t", 8, types.SInt64TypeDescriptor},
	{"uint64_t", 8, types.UInt64TypeDescriptor},
	{"float", 4, types.FloatTypeDescriptor},
	{"double", 8, types.DoubleTypeDescriptor},
	{"void *", 8, types.PointerTypeDescriptor},
}

// genBool is C's _Bool, passed as a one-byte integer holding 0 or 1. It is
// drawn only for arguments and results, where its value matters to the
// callee: as a struct member it is one byte like uint8_t.
var genBool = genScalar{"_Bool", 1, types.UInt8TypeDescriptor}

// genType is a scalar or a struct. For a struct, pack is 0 for the natural
// layout, 1 for __attribute__((packed)), and 2 or 4 for #pragma pack(n).
// capped selects how the descriptor of a packed struct is written: members
// keep their predefined descriptors and the struct's own Alignment caps
// them (the README's form), instead of each member carrying its alignment.
// over is 16 for a natural struct declared __attribute__((aligned(16))).
type genType struct {
	scalar *genScalar
	name   string
	pack   uintptr
	capped bool
	over   uintptr
	fields []genField
	size   uintptr // C layout, from the model
	align  uintptr
}

// genField is a struct member; count > 0 makes it an array of a scalar.
// A flat array is described as one member of the element's kind whose Size
// is the whole array, as uint8_t data[7] is a 7-byte UInt8Type.
type genField struct {
	t     *genType
	count int
	flat  bool
}

// genLeaf is one scalar of a struct, at any nesting depth, as C lays it out.
type genLeaf struct {
	path string // offsetof designator, e.g. "f2.f0[1]"
	off  uintptr
	size uintptr
}

func (t *genType) isBool() bool { return t.scalar == &genBool }

func (t *genType) natAlign() uintptr {
	if t.scalar != nil {
		return t.scalar.size
	}
	return t.align
}

// cName is the type as written in C.
func (t *genType) cName() string {
	if t.scalar != nil {
		return t.scalar.c
	}
	return "struct " + t.name
}

func (t *genType) memberAlign(f genField) uintptr {
	a := f.t.natAlign()
	if t.pack > 0 && a > t.pack {
		a = t.pack
	}
	return a
}

func alignUp(v, a uintptr) uintptr { return (v + a - 1) &^ (a - 1) }

// layout computes size and alignment by the C rules (the model the
// compiler's own answers are checked against before goffi is).
func (t *genType) layout() {
	var off uintptr
	maxA := uintptr(1)
	for _, f := range t.fields {
		a := t.memberAlign(f)
		off = alignUp(off, a) + f.t.size*uintptr(max(1, f.count))
		maxA = max(maxA, a)
	}
	maxA = max(maxA, t.over)
	t.size, t.align = alignUp(off, maxA), maxA
}

// leaves lists the scalars of t in declaration order with their C offsets.
func (t *genType) leaves(prefix string, base uintptr, out []genLeaf) []genLeaf {
	var off uintptr
	for i, f := range t.fields {
		off = alignUp(off, t.memberAlign(f))
		name := fmt.Sprintf("%sf%d", prefix, i)
		switch {
		case f.t.scalar == nil:
			out = f.t.leaves(name+".", base+off, out)
		case f.count == 0:
			out = append(out, genLeaf{name, base + off, f.t.size})
		default:
			for k := range f.count {
				out = append(out, genLeaf{fmt.Sprintf("%s[%d]", name, k), base + off + uintptr(k)*f.t.size, f.t.size})
			}
		}
		off += f.t.size * uintptr(max(1, f.count))
	}
	return out
}

// descriptor returns the goffi descriptor for t placed with alignment a.
// Every call returns new descriptors, since PrepareCallInterface fills in
// the size and alignment of a natural struct (Size 0) in place.
//
// A natural struct at its natural alignment is left for goffi to lay out,
// as a user would write it. A packed or over-aligned struct is filled in by
// hand (goffi cannot know about the attribute), and so is
// everything inside it: goffi computes a Size 0 member only when it lays out
// the enclosing struct itself. Its members carry the alignment C gives them,
// or, when capped, their own and the struct's Alignment caps them; capped
// applies only where the struct sits at its own alignment, since a smaller
// one would cap its members below what C uses.
func (t *genType) descriptor(a uintptr) *types.TypeDescriptor { return t.desc(a, false) }

func (t *genType) desc(a uintptr, inHandFilled bool) *types.TypeDescriptor {
	if t.scalar != nil {
		if a == t.scalar.size {
			return t.scalar.desc
		}
		d := *t.scalar.desc
		d.Alignment = a
		return &d
	}
	d := &types.TypeDescriptor{Kind: types.StructType}
	handFilled := inHandFilled || t.pack > 0 || t.over > 0 || a != t.align
	capped := t.capped && a == t.align
	for _, f := range t.fields {
		ma := t.memberAlign(f)
		if capped {
			ma = f.t.natAlign()
		}
		if f.flat {
			m := *f.t.scalar.desc
			m.Size = f.t.size * uintptr(f.count)
			m.Alignment = 0 // the kind's
			if t.pack > 0 && !capped {
				m.Alignment = ma
			}
			d.Members = append(d.Members, &m)
			continue
		}
		m := f.t.desc(ma, handFilled)
		for range max(1, f.count) {
			d.Members = append(d.Members, m)
		}
	}
	if handFilled {
		d.Size, d.Alignment = t.size, a
	}
	return d
}

// caseKind is how a generated function is called.
type caseKind int

const (
	// ret f<id>(args..., uint8_t *out), called from Go.
	plainCall caseKind = iota
	// ret f<id>(uint8_t *out, fixed args..., ...), called from Go with
	// the arguments after nfixed passed as variadic ones.
	variadicCall
	// void f<id>(ret (*cb)(args...), uint8_t *out): C calls back into Go
	// with args and stores what the callback returns.
	callbackCall
)

// genCase is one C function. ret is nil for void.
type genCase struct {
	id     int
	kind   caseKind
	ret    *genType
	args   []*genType
	nfixed int // the arguments before "...": all of them unless variadic
}

func (c genCase) fn() string { return fmt.Sprintf("f%d", c.id) }

// retSeed is the first byte of the pattern f<id> returns.
func (c genCase) retSeed() byte { return byte(0x21 + c.id*13) }

// argSeed is the first byte of the pattern of argument k.
func (c genCase) argSeed(k int) byte { return byte(0x40 + c.id*3 + k*17) }

func (c genCase) retName() string {
	if c.ret == nil {
		return "void"
	}
	return c.ret.cName()
}

// prototype is the function as declared in C, with the types of the
// variadic arguments shown after the "...".
func (c genCase) prototype() string {
	var b strings.Builder
	switch c.kind {
	case variadicCall:
		fmt.Fprintf(&b, "%s %s(uint8_t *out, ", c.retName(), c.fn())
		for i, a := range c.args[:c.nfixed] {
			fmt.Fprintf(&b, "%s a%d, ", a.cName(), i)
		}
		b.WriteString("...")
		for i, a := range c.args[c.nfixed:] {
			fmt.Fprintf(&b, " %s a%d", a.cName(), c.nfixed+i)
		}
		b.WriteString(")")
	case callbackCall:
		fmt.Fprintf(&b, "void %s(%s, uint8_t *out)", c.fn(), c.cbDecl("(*cb)"))
	default:
		fmt.Fprintf(&b, "%s %s(", c.retName(), c.fn())
		for i, a := range c.args {
			fmt.Fprintf(&b, "%s a%d, ", a.cName(), i)
		}
		b.WriteString("uint8_t *out)")
	}
	return b.String()
}

// cbDecl declares name as the callback type of a callbackCall.
func (c genCase) cbDecl(name string) string {
	ts := make([]string, len(c.args))
	for i, a := range c.args {
		ts[i] = a.cName()
	}
	return fmt.Sprintf("%s %s(%s)", c.retName(), name, strings.Join(ts, ", "))
}

// narrow reports whether t is an integer narrower than 32 bits, which the
// x86-64 and Apple arm64 callers widen to 32 bits and clang relies on.
func (t *genType) narrow() bool {
	return t.scalar != nil && t.scalar.size < 4 && t.scalar.c != "void *"
}

type generator struct {
	r       *rand.Rand
	structs []*genType // in definition order: members before their users
}

func newGenerator(seed uint64) *generator {
	return &generator{r: rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))}
}

func (g *generator) scalar() *genType {
	s := &genScalars[g.r.IntN(len(genScalars))]
	return &genType{scalar: s, size: s.size, align: s.size}
}

// structOpts limits what structType may generate.
type structOpts struct {
	natural  bool // no packing and no over-alignment, as a Go struct
	inPacked bool // inside a packed struct, where aligned(16) means little
}

func (g *generator) structType(depth int, o structOpts) *genType {
	t := &genType{}
	switch g.r.IntN(8) {
	case 4, 5:
		t.pack = 1
	case 6:
		t.pack = 2
	case 7:
		t.pack = 4
	}
	if o.natural {
		t.pack = 0
	}
	t.capped = t.pack > 0 && g.r.IntN(2) == 0
	if g.r.IntN(10) == 0 && t.pack == 0 && !o.natural && !o.inPacked {
		t.over = 16
	}
	inner := structOpts{natural: o.natural, inPacked: o.inPacked || t.pack > 0}
	for range 1 + g.r.IntN(5) {
		switch x := g.r.IntN(10); {
		case x < 2 && depth < 2:
			t.fields = append(t.fields, genField{t: g.structType(depth+1, inner)})
		case x < 4:
			t.fields = append(t.fields, genField{t: g.scalar(), count: 2 + g.r.IntN(3), flat: g.r.IntN(2) == 0})
		default:
			t.fields = append(t.fields, genField{t: g.scalar()})
		}
	}
	// Named after its members, which append themselves first.
	t.name = fmt.Sprintf("s%d", len(g.structs))
	t.layout()
	g.structs = append(g.structs, t)
	return t
}

// argScalar is a scalar argument or result: _Bool now and then.
func (g *generator) argScalar() *genType {
	if g.r.IntN(12) == 0 {
		return &genType{scalar: &genBool, size: 1, align: 1}
	}
	return g.scalar()
}

func (g *generator) argType() *genType {
	if g.r.IntN(10) < 4 {
		return g.structType(0, structOpts{})
	}
	return g.argScalar()
}

// vaScalars are the scalar types a variadic argument can have, as indices
// into genScalars (int32_t, uint32_t, int64_t, uint64_t, double, void *): C
// promotes float to double and narrower integers to int.
var vaScalars = []int{4, 5, 6, 7, 9, 10}

func (g *generator) vaArgType() *genType {
	if g.r.IntN(10) < 4 {
		return g.structType(0, structOpts{})
	}
	s := &genScalars[vaScalars[g.r.IntN(len(vaScalars))]]
	return &genType{scalar: s, size: s.size, align: s.size}
}

// cbArgType is a type a Go callback can take: a scalar or a struct Go can
// lay out as C does (natural layout).
func (g *generator) cbArgType() *genType {
	if g.r.IntN(10) < 3 {
		return g.structType(0, structOpts{natural: true})
	}
	return g.argScalar()
}

func (g *generator) cases(n int) []genCase {
	out := make([]genCase, n)
	for i := range out {
		c := genCase{id: i, kind: plainCall}
		switch g.r.IntN(10) {
		case 0:
			c.kind = variadicCall
		case 1:
			c.kind = callbackCall
		}
		switch x := g.r.IntN(10); {
		case x < 2:
		case x < 6, c.kind == callbackCall && x < 8:
			c.ret = g.argScalar()
		case c.kind == callbackCall:
			// goffi's callbacks return no structs: these count as
			// unsupported, so the gap shows in the results.
			c.ret = g.structType(0, structOpts{natural: true})
		default:
			c.ret = g.structType(0, structOpts{})
		}
		switch c.kind {
		case variadicCall:
			for range g.r.IntN(4) {
				c.args = append(c.args, g.argType())
			}
			c.nfixed = len(c.args)
			for range 1 + g.r.IntN(6) {
				c.args = append(c.args, g.vaArgType())
			}
		case callbackCall:
			for range 1 + g.r.IntN(8) {
				c.args = append(c.args, g.cbArgType())
			}
			c.nfixed = len(c.args)
		default:
			for range 1 + g.r.IntN(10) {
				c.args = append(c.args, g.argType())
			}
			c.nfixed = len(c.args)
		}
		out[i] = c
	}
	return out
}

// cSource is the C file for cases: the struct definitions, lay_<struct>
// (sizeof, _Alignof, then offset and size of each scalar) and the functions.
func (g *generator) cSource(cases []genCase) string {
	var b strings.Builder
	b.WriteString("#include <stdarg.h>\n#include <stddef.h>\n#include <stdint.h>\n#include <string.h>\n\n")
	b.WriteString("#ifdef _WIN32\n#define EXPORT __declspec(dllexport)\n#else\n" +
		"#define EXPORT __attribute__((visibility(\"default\")))\n#endif\n\n")
	b.WriteString("static void fill(void *p, size_t n, unsigned seed) {\n" +
		"\tunsigned char *b = p;\n\tfor (size_t i = 0; i < n; i++) b[i] = (unsigned char)(seed + i * 7);\n}\n\n")
	for _, t := range g.structs {
		switch t.pack {
		case 0:
			if t.over > 0 {
				fmt.Fprintf(&b, "struct __attribute__((aligned(%d))) %s {\n", t.over, t.name)
				break
			}
			fmt.Fprintf(&b, "struct %s {\n", t.name)
		case 1:
			fmt.Fprintf(&b, "struct __attribute__((packed)) %s {\n", t.name)
		default:
			fmt.Fprintf(&b, "#pragma pack(push, %d)\nstruct %s {\n", t.pack, t.name)
		}
		for i, f := range t.fields {
			if f.count > 0 {
				fmt.Fprintf(&b, "\t%s f%d[%d];\n", f.t.cName(), i, f.count)
			} else {
				fmt.Fprintf(&b, "\t%s f%d;\n", f.t.cName(), i)
			}
		}
		b.WriteString("};\n")
		if t.pack > 1 {
			b.WriteString("#pragma pack(pop)\n")
		}
		fmt.Fprintf(&b, "EXPORT int64_t lay_%s(int64_t *o) {\n\tint n = 0;\n", t.name)
		fmt.Fprintf(&b, "\to[n++] = sizeof(struct %[1]s);\n\to[n++] = _Alignof(struct %[1]s);\n", t.name)
		for _, l := range t.leaves("", 0, nil) {
			fmt.Fprintf(&b, "\to[n++] = offsetof(struct %[1]s, %[2]s); o[n++] = sizeof(((struct %[1]s *)0)->%[2]s);\n", t.name, l.path)
		}
		b.WriteString("\treturn n;\n}\n\n")
	}
	for _, c := range cases {
		if c.kind == callbackCall {
			g.cCallback(&b, c)
			continue
		}
		if c.kind == variadicCall {
			fmt.Fprintf(&b, "EXPORT %s %s(uint8_t *out, ", c.retName(), c.fn())
			for i, a := range c.args[:c.nfixed] {
				fmt.Fprintf(&b, "%s a%d, ", a.cName(), i)
			}
			last := "out"
			if c.nfixed > 0 {
				last = fmt.Sprintf("a%d", c.nfixed-1)
			}
			fmt.Fprintf(&b, "...) {\n\tsize_t o = 0;\n\tva_list ap;\n\tva_start(ap, %s);\n", last)
		} else {
			fmt.Fprintf(&b, "EXPORT %s {\n\tsize_t o = 0;\n", c.prototype())
		}
		for i, a := range c.args {
			if i >= c.nfixed {
				fmt.Fprintf(&b, "\t%s a%d = va_arg(ap, %[1]s);\n", a.cName(), i)
			}
			fmt.Fprintf(&b, "\tmemcpy(out + o, &a%[1]d, sizeof a%[1]d); o += sizeof a%[1]d;\n", i)
		}
		if c.kind == variadicCall {
			b.WriteString("\tva_end(ap);\n")
		}
		// A narrow integer read as 32 bits: clang takes the caller's
		// widening on trust, so a missing one shows here.
		for i, a := range c.args[:c.nfixed] {
			if a.narrow() {
				w := "int32_t"
				if strings.HasPrefix(a.scalar.c, "u") {
					w = "uint32_t"
				}
				fmt.Fprintf(&b, "\t{ %s w = a%d; memcpy(out + o, &w, 4); o += 4; }\n", w, i)
			}
		}
		switch {
		case c.ret == nil:
		case c.ret.isBool():
			fmt.Fprintf(&b, "\treturn %d;\n", c.retSeed()&1)
		default:
			fmt.Fprintf(&b, "\t%s r;\n\tfill(&r, sizeof r, %d);\n\treturn r;\n", c.ret.cName(), c.retSeed())
		}
		b.WriteString("}\n\n")
	}
	return b.String()
}

// cCallback writes f<id> for a callbackCall: it fills each argument with its
// pattern, calls cb, and copies the result to out.
func (g *generator) cCallback(b *strings.Builder, c genCase) {
	fmt.Fprintf(b, "EXPORT %s {\n", c.prototype())
	names := make([]string, len(c.args))
	for i, a := range c.args {
		if a.isBool() {
			fmt.Fprintf(b, "\t_Bool a%d = %d;\n", i, c.argSeed(i)&1)
		} else {
			fmt.Fprintf(b, "\t%s a%d;\n\tfill(&a%[2]d, sizeof a%[2]d, %d);\n", a.cName(), i, c.argSeed(i))
		}
		names[i] = fmt.Sprintf("a%d", i)
	}
	if c.ret == nil {
		fmt.Fprintf(b, "\tcb(%s);\n}\n\n", strings.Join(names, ", "))
		return
	}
	fmt.Fprintf(b, "\t%s r = cb(%s);\n\tmemcpy(out, &r, sizeof r);\n}\n\n", c.ret.cName(), strings.Join(names, ", "))
}
