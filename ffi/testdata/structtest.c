#include <stdint.h>
#include <stdarg.h>

// Scalar float returns use XMM0 on Windows AMD64. Keep a pointer argument so
// the end-to-end tests exercise the same call shape as pointer-based native APIs.
float return_float32(const void *value) {
    return value ? 0.125f : 0.0f;
}
double return_float64(const void *value) {
    return value ? 0.625 : 0.0;
}

// ≤ 8 bytes: {int32, uint32} — INTEGER class, single GP register
struct pair_i32_u32 { int32_t a; uint32_t b; };
int64_t take_struct_8(struct pair_i32_u32 s) {
    return (int64_t)s.a * 1000 + (int64_t)s.b;
}
void callback_struct_8(int32_t a, uint32_t b, void (*callback)(struct pair_i32_u32 s))
{
    struct pair_i32_u32 s = {.a = a, .b = b};
    callback(s);
}

// ≤ 8 bytes: {float, float} — SSE class, single XMM register
struct pair_f32 { float x; float y; };
float take_struct_2floats(struct pair_f32 s) {
    return s.x + s.y;
}
void callback_struct_2floats(float x, float y, void (*callback)(struct pair_f32 s))
{
    struct pair_f32 s = {.x = x, .y = y};
    callback(s);
}

// 16 bytes: {int64, int64} — two INTEGER eightbytes
struct pair_i64 { int64_t a; int64_t b; };
int64_t take_struct_16(struct pair_i64 s) {
    return s.a + s.b;
}
void callback_struct_16(int64_t a, int64_t b, void (*callback)(struct pair_i64 s))
{
    struct pair_i64 s = {.a = a, .b = b};
    callback(s);
}

// 24 bytes: > 16B — MEMORY class, passed on stack
struct triple_i64 { int64_t a; int64_t b; int64_t c; };
int64_t take_struct_24(struct triple_i64 s) {
    return s.a + s.b + s.c;
}
void callback_struct_24(int64_t a, int64_t b, int64_t c, void (*callback)(struct triple_i64 s))
{
    struct triple_i64 s = {.a = a, .b = b, .c = c};
    callback(s);
}

// Mixed: struct arg + scalar args (verify register allocation)
int64_t take_struct_and_int(struct pair_i32_u32 s, int64_t extra) {
    return (int64_t)s.a + (int64_t)s.b + extra;
}
void callback_struct_and_int(int32_t a, uint32_t b, int64_t extra,
                             void (*callback)(struct pair_i32_u32 s, int64_t extra))
{
    struct pair_i32_u32 s = {.a = a, .b = b};
    callback(s, extra);
}

// Struct RETURN functions — test XMM0:XMM1 / RAX:RDX register pair selection.
// {double, double}: SysV AMD64 ABI returns this in XMM0:XMM1 (SSE, SSE).
// Models NSPoint / NSSize on macOS Intel.
struct pair_f64 { double a; double b; };
struct pair_f64 return_struct_2doubles(double a, double b) {
    struct pair_f64 s = {.a = a, .b = b};
    return s;
}

// {int64, double}: eightbyte0 INTEGER (RAX), eightbyte1 SSE (XMM0).
struct mixed_int_float { int64_t a; double b; };
struct mixed_int_float return_struct_int_float(int64_t a, double b) {
    struct mixed_int_float s = {.a = a, .b = b};
    return s;
}

// {double, int64}: eightbyte0 SSE (XMM0), eightbyte1 INTEGER (RAX).
struct mixed_float_int { double a; int64_t b; };
struct mixed_float_int return_struct_float_int(double a, int64_t b) {
    struct mixed_float_int s = {.a = a, .b = b};
    return s;
}

// Mixed int/float structs passed by value. On arm64 a composite that is not
// an HFA goes in X registers as raw bytes, floating-point members included;
// on SysV amd64 each eightbyte is classified on its own.
int64_t take_mixed_int_float(struct mixed_int_float s) {
    return s.a * 1000 + (int64_t)(s.b * 10);
}
int64_t take_mixed_float_int(struct mixed_float_int s) {
    return (int64_t)(s.a * 10) * 1000 + s.b;
}

// {int64, int64}: both INTEGER, returned in RAX:RDX.
struct return_pair_i64 { int64_t a; int64_t b; };
struct return_pair_i64 return_struct_2ints(int64_t a, int64_t b) {
    struct return_pair_i64 s = {.a = a, .b = b};
    return s;
}

// 24-byte struct (> 16 bytes) returned by value through the sret ABI: the caller
// passes a hidden destination pointer (RDI on SysV AMD64, X8 on AAPCS64) and the
// callee writes the struct into it. The Go test calls this with a real rvalue
// buffer and checks the returned fields. triple_i64 is defined above.
struct triple_i64 return_struct_24(void) {
    struct triple_i64 s = {.a = 11, .b = 22, .c = 33};
    return s;
}

// Variadic: sum N int64_t values.
// Prototype: int64_t sum_variadic(int64_t count, ...)
// nfixedargs = 1 (only 'count' is fixed).
int64_t sum_variadic(int64_t count, ...) {
    va_list ap;
    va_start(ap, count);
    int64_t sum = 0;
    for (int64_t i = 0; i < count; i++) {
        sum += va_arg(ap, int64_t);
    }
    va_end(ap);
    return sum;
}

// Variadic: two fixed args plus one variadic int64_t.
// Prototype: int64_t variadic_two_fixed(int64_t a, int64_t b, ...)
// nfixedargs = 2 (a and b are fixed).
int64_t variadic_two_fixed(int64_t a, int64_t b, ...) {
    va_list ap;
    va_start(ap, b);
    int64_t extra = va_arg(ap, int64_t);
    va_end(ap);
    return a + b + extra;
}

// Variadic: sum N double values. On System V amd64 the caller must set AL to
// (an upper bound of) the number of vector registers used; a callee that
// reads AL = 0 does not save XMM0-XMM7 and va_arg returns garbage.
// Prototype: double sum_variadic_doubles(int64_t count, ...)
double sum_variadic_doubles(int64_t count, ...) {
    va_list ap;
    va_start(ap, count);
    double sum = 0;
    for (int64_t i = 0; i < count; i++) {
        sum += va_arg(ap, double);
    }
    va_end(ap);
    return sum;
}

// C-to-Go callbacks with floating-point arguments and return values (#93).
// The C compiler is the ground truth for the calling convention: these
// callers place float/double arguments and read float/double results exactly
// as any C library would, so the Go callback sees the real ABI rather than a
// hand-built register frame.

// float arguments arrive in the low 32 bits of XMMn / in Sn.
int32_t cb_call_float_args(int32_t (*f)(float, float), float a, float b) {
    return f(a, b);
}

int32_t cb_call_double_args(int32_t (*f)(double, double), double a, double b) {
    return f(a, b);
}

// float/double results are read from XMM0 / S0 / D0.
float cb_call_float_ret(float (*f)(int64_t), int64_t a) {
    return f(a);
}

double cb_call_double_ret(double (*f)(int64_t), int64_t a) {
    return f(a);
}

// Integer and floating-point arguments interleaved: each class fills its own
// registers independently.
double cb_call_mixed(double (*f)(int32_t, float, int64_t, double, float),
                     int32_t a, float b, int64_t c, double d, float e) {
    return f(a, b, c, d, e);
}

// Nine floats: the first eight in XMM0-7 / S0-S7, the ninth on the stack.
// The result is computed by C from the callback's float return.
typedef float (*float9_fn)(float, float, float, float, float, float, float, float, float);
float cb_call_float9(float9_fn f) {
    return f(1.0f, 2.0f, 3.0f, 4.0f, 5.0f, 6.0f, 7.0f, 8.0f, 9.5f) + 0.25f;
}

// Eight doubles in registers, then a float and a double on the stack.
typedef double (*double8_float_double_fn)(double, double, double, double, double, double, double, double,
                                          float, double);
double cb_call_stack_float_double(double8_float_double_fn f) {
    return f(1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.5f, 10.25);
}

// A callback whose integer result must not be disturbed by the float result
// register: the C caller reads only RAX / X0.
int64_t cb_call_int_ret(int64_t (*f)(double), double a) {
    return f(a);
}

// Stack arguments (#96). Each function weights its arguments by position, so
// an argument read from the wrong stack offset changes the result.

// Ten int32: two are passed on the stack on arm64. Apple packs them into one
// 8-byte slot ([sp], [sp+4]); standard AAPCS64 and SysV use one slot each.
int64_t stack_i32x10(int32_t a0, int32_t a1, int32_t a2, int32_t a3, int32_t a4,
                     int32_t a5, int32_t a6, int32_t a7, int32_t a8, int32_t a9) {
    return a0 + 2 * (int64_t)a1 + 3 * (int64_t)a2 + 4 * (int64_t)a3 + 5 * (int64_t)a4 +
           6 * (int64_t)a5 + 7 * (int64_t)a6 + 8 * (int64_t)a7 + 9 * (int64_t)a8 + 10 * (int64_t)a9;
}

// Ten floats: the ninth and tenth go on the stack.
float stack_f32x10(float a0, float a1, float a2, float a3, float a4,
                   float a5, float a6, float a7, float a8, float a9) {
    return a0 + 2 * a1 + 3 * a2 + 4 * a3 + 5 * a4 + 6 * a5 + 7 * a6 + 8 * a7 + 9 * a8 + 10 * a9;
}

// Eight int64 fill the registers; int8, int16, int32, int8 follow on the stack.
// Apple: offsets 0, 2, 4, 8. Standard AAPCS64 and SysV: 0, 8, 16, 24.
int64_t stack_narrow_mix(int64_t r0, int64_t r1, int64_t r2, int64_t r3,
                         int64_t r4, int64_t r5, int64_t r6, int64_t r7,
                         int8_t a, int16_t b, int32_t c, int8_t d) {
    return r0 + r1 + r2 + r3 + r4 + r5 + r6 + r7 +
           (int64_t)a * 1000000000 + (int64_t)b * 100000 + (int64_t)c * 10 + d;
}

// Eight floats fill the FP registers, so the {float, float} HFA goes on the
// stack as one contiguous 8-byte block (as libffi's allocate_to_stack does).
float stack_hfa_after_8f(float f0, float f1, float f2, float f3,
                         float f4, float f5, float f6, float f7, struct pair_f32 s) {
    return f0 + f1 + f2 + f3 + f4 + f5 + f6 + f7 + s.x * 10 + s.y * 100;
}

// Seven int64 leave one X register; a 16-byte non-HFA struct needs two, so it
// is copied to the stack, not passed by reference (AAPCS64: composites of at
// most 16 bytes go by value; libffi copies them with allocate_to_stack).
int64_t stack_s16_after_7i(int64_t r0, int64_t r1, int64_t r2, int64_t r3,
                           int64_t r4, int64_t r5, int64_t r6, struct pair_i64 s) {
    return r0 + r1 + r2 + r3 + r4 + r5 + r6 + s.a * 1000 + s.b;
}

// Sixteen int64: more arguments than goffi's call path supports on amd64 (15)
// and arm64 (8 registers + 7 stack slots). The call must fail, not drop some.
int64_t stack_i64x16(int64_t a0, int64_t a1, int64_t a2, int64_t a3, int64_t a4, int64_t a5,
                     int64_t a6, int64_t a7, int64_t a8, int64_t a9, int64_t a10, int64_t a11,
                     int64_t a12, int64_t a13, int64_t a14, int64_t a15) {
    return a0 + a1 + a2 + a3 + a4 + a5 + a6 + a7 + a8 + a9 + a10 + a11 + a12 + a13 + a14 + 16 * a15;
}

// Sixteen doubles: eight in FP registers, eight on the stack. That passes the
// generic argument-count check (which assumes 9 stack slots everywhere) but
// exceeds the 7 stack slots of goffi's arm64 call path.
double stack_f64x16(double a0, double a1, double a2, double a3, double a4, double a5,
                    double a6, double a7, double a8, double a9, double a10, double a11,
                    double a12, double a13, double a14, double a15) {
    return a0 + a1 + a2 + a3 + a4 + a5 + a6 + a7 + a8 + a9 + a10 + a11 + a12 + a13 + a14 + 16 * a15;
}

// C `int` arguments and results (#99), described by types.IntTypeDescriptor.
// The weights make a misplaced or misread argument change the result.
int int_weighted3(int a, int b, int c) {
    return a + 2 * b + 3 * c;
}

// Narrow integer arguments widened to 64 bits by the callee: the result shows
// whether the value the caller put in the register or stack slot is extended
// the way the callee's compiler expects. gcc re-extends in the callee; clang
// relies on the caller having extended char and short to 32 bits (Apple clang
// 17, x86-64: narrow_s8 is `movslq %edi, %rax`).
int64_t narrow_s8(int8_t a) { return a; }
int64_t narrow_s16(int16_t a) { return a; }
uint64_t narrow_u8(uint8_t a) { return a; }
uint64_t narrow_u16(uint16_t a) { return a; }

// The same on the stack: eight int64 fill the integer registers on every
// target (6 on SysV, 4 on Win64, 8 on arm64), the narrow arguments follow.
int64_t narrow_stack(int64_t r0, int64_t r1, int64_t r2, int64_t r3, int64_t r4, int64_t r5,
                     int64_t r6, int64_t r7, int8_t a, int16_t b) {
    return r0 + r1 + r2 + r3 + r4 + r5 + r6 + r7 + (int64_t)a * 100000 + b;
}

// Callbacks with stack arguments: C calls the Go callback with 1..10.
int64_t cb_call_stack_i32x10(int64_t (*f)(int32_t, int32_t, int32_t, int32_t, int32_t,
                                          int32_t, int32_t, int32_t, int32_t, int32_t)) {
    return f(1, 2, 3, 4, 5, 6, 7, 8, 9, 10);
}

float cb_call_stack_f32x10(float (*f)(float, float, float, float, float,
                                      float, float, float, float, float)) {
    return f(1.0f, 2.0f, 3.0f, 4.0f, 5.0f, 6.0f, 7.0f, 8.0f, 9.0f, 10.0f);
}

// A packed struct with an unaligned int. System V AMD64 gives it class MEMORY
// (psABI §3.2.3): passed on the stack and returned through a hidden pointer,
// although it is only 5 bytes.
struct __attribute__((packed)) packed_ci { char c; int32_t i; };
int64_t take_packed_ci(int64_t a, struct packed_ci p, int64_t b) {
    return (a == 7 && b == 8 && p.c == 'x') ? p.i : -1;
}
struct packed_ci return_packed_ci(int32_t i) {
    struct packed_ci p = {'x', i};
    return p;
}

// Structs of N bytes, returned and passed by value. Which sizes travel in
// registers differs per target: Win64 uses a register only for 1, 2, 4 and 8
// bytes and a hidden result pointer / a pointer to a caller-owned copy for every
// other size; System V amd64 and AAPCS64 use registers up to 16 bytes. The Go
// tests check every byte of the result, that nothing past the struct is
// written, and that the callee's writes to its by-value argument never reach
// the caller's value (the volatile stores cannot be optimized away).
#define BYTES_FUNCS(N)                                                    \
    struct bytes##N { uint8_t b[N]; };                                    \
    struct bytes##N return_bytes##N(uint8_t seed) {                       \
        struct bytes##N s;                                                \
        for (int i = 0; i < N; i++) s.b[i] = (uint8_t)(seed + i * 7);     \
        return s;                                                         \
    }                                                                     \
    int64_t take_bytes##N(struct bytes##N s) {                            \
        int64_t sum = 0;                                                  \
        volatile uint8_t *p = s.b;                                        \
        for (int i = 0; i < N; i++) { sum = sum * 31 + p[i]; p[i] = 0xEE; } \
        return sum;                                                       \
    }

BYTES_FUNCS(1)
BYTES_FUNCS(2)
BYTES_FUNCS(3)
BYTES_FUNCS(4)
BYTES_FUNCS(5)
BYTES_FUNCS(6)
BYTES_FUNCS(7)
BYTES_FUNCS(8)
BYTES_FUNCS(9)
BYTES_FUNCS(12)
BYTES_FUNCS(15)
BYTES_FUNCS(16)
BYTES_FUNCS(17)
BYTES_FUNCS(24)
BYTES_FUNCS(32)
BYTES_FUNCS(600)

// Two structs passed by reference in one call, as Metal's
// dispatchThreadgroups:threadsPerThreadgroup: passes two 24-byte MTLSize: each
// must be its own copy.
int64_t take_two_bytes24(struct bytes24 a, struct bytes24 b) {
    return take_bytes24(a) * 1000003 + take_bytes24(b);
}

// A struct passed by reference, read after a callback: the callback may grow
// the calling goroutine's stack, and the copy must not move with it.
int64_t take_bytes24_after(struct bytes24 s, int64_t (*cb)(int64_t)) {
    int64_t r = cb(0);
    return take_bytes24(s) * 1000003 + r;
}

// Small structs of floating-point members. System V amd64 returns an eightbyte
// of only float/double members in XMM0 (12 bytes: XMM0:XMM1); AAPCS64 returns
// an HFA of one to four members in S0-S3 / D0-D3, a single-member one included;
// Win64 returns an 8-byte struct in RAX whatever its members, and 12 bytes
// through a hidden result pointer. A mixed eightbyte is INTEGER on System V.
struct one_f32 { float a; };
struct one_f32 return_struct_1float(float a) { struct one_f32 s = {a}; return s; }

struct one_f64 { double a; };
struct one_f64 return_struct_1double(double a) { struct one_f64 s = {a}; return s; }

struct pair_f32 return_struct_2floats(float a, float b) { struct pair_f32 s = {a, b}; return s; }

struct three_f32 { float a, b, c; };
struct three_f32 return_struct_3floats(float a, float b, float c) {
    struct three_f32 s = {a, b, c};
    return s;
}

struct f32_i32 { float a; int32_t b; };
struct f32_i32 return_struct_float_int32(float a, int32_t b) { struct f32_i32 s = {a, b}; return s; }

// Stack-argument layout (TASK-098). All targets are 64-bit, so uint64_t
// stands in for pointers and size_t; C never dereferences these values.

// {data, length}: webgpu.h's WGPUStringView, 16 bytes, two INTEGER eightbytes.
struct sv { uint64_t data; uint64_t length; };

// 96 bytes, the shape of webgpu.h's WGPUAdapterInfo. SysV amd64 copies it onto
// the stack (12 words, MEMORY class); arm64 and Win64 pass a pointer to a copy.
struct info96 {
    uint64_t next;
    struct sv vendor, architecture, device, description;
    uint32_t backend, adapter_type, vendor_id, device_id, sub_min, sub_max;
};
static uint64_t info96_sum(const struct info96 *s) {
    return s->next + 2 * s->vendor.data + 3 * s->vendor.length + 4 * s->architecture.data +
           5 * s->architecture.length + 6 * s->device.data + 7 * s->device.length +
           8 * s->description.data + 9 * s->description.length + 10 * (uint64_t)s->backend +
           11 * (uint64_t)s->adapter_type + 12 * (uint64_t)s->vendor_id + 13 * (uint64_t)s->device_id +
           14 * (uint64_t)s->sub_min + 15 * (uint64_t)s->sub_max;
}
uint64_t take_struct_96(struct info96 s) { return info96_sum(&s); }

// 64 bytes, as webgpu.h's WGPUSurfaceCapabilities: 8 stack words on SysV amd64.
struct words8 { uint64_t w[8]; };
uint64_t take_struct_64(struct words8 s) {
    uint64_t sum = 0;
    for (int i = 0; i < 8; i++) sum += (uint64_t)(i + 1) * s.w[i];
    return sum;
}

// 40 bytes, as webgpu.h's WGPUBufferMapCallbackInfo, after four integer
// arguments: the shape of wgpuBufferMapAsync.
struct cbinfo40 { uint64_t next; uint32_t mode; uint64_t callback, userdata1, userdata2; };
uint64_t map_async_like(uint64_t buffer, uint32_t mode, uint64_t offset, uint64_t size,
                        struct cbinfo40 info) {
    return buffer + 2 * (uint64_t)mode + 3 * offset + 5 * size + 7 * info.next +
           11 * (uint64_t)info.mode + 13 * info.callback + 17 * info.userdata1 + 19 * info.userdata2;
}

// Two 96-byte structs and scalars: 24 stack words on SysV amd64.
uint64_t two_info96(int64_t a, struct info96 x, int64_t b, struct info96 y) {
    return (uint64_t)a + 1000 * info96_sum(&x) + 7 * (uint64_t)b + 100000 * info96_sum(&y);
}

// A 16-byte argument that does not fit in the registers left goes to the stack
// whole, and the registers stay free for later arguments (psABI §3.2.3; libffi
// src/x86/ffi64.c). Five int64 leave R9; s needs two GPRs, so s goes on the
// stack and last takes R9.
int64_t split_s16_after_5i(int64_t r0, int64_t r1, int64_t r2, int64_t r3, int64_t r4,
                           struct pair_i64 s, int64_t last) {
    return r0 + 2 * r1 + 3 * r2 + 4 * r3 + 5 * r4 + 1000 * s.a + 100 * s.b + 100000 * last;
}

// The same for SSE: seven doubles leave XMM7; {double, double} goes on the
// stack and last takes XMM7.
double split_d2_after_7d(double d0, double d1, double d2, double d3, double d4, double d5,
                         double d6, struct pair_f64 s, double last) {
    return d0 + 2 * d1 + 3 * d2 + 4 * d3 + 5 * d4 + 6 * d5 + 7 * d6 + 1000 * s.a + 100 * s.b +
           100000 * last;
}

// {int64, double} needs one GPR and one SSE register. Six int64 use every GPR,
// so s goes on the stack whole and last takes XMM0.
double split_mixed_after_6i(int64_t r0, int64_t r1, int64_t r2, int64_t r3, int64_t r4,
                            int64_t r5, struct mixed_int_float s, double last) {
    return (double)(r0 + 2 * r1 + 3 * r2 + 4 * r3 + 5 * r4 + 6 * r5) + 1000 * (double)s.a +
           100 * s.b + 100000 * last;
}

// Callbacks with the same shapes: C calls the Go callback.
int64_t cb_call_split_s16(int64_t (*f)(int64_t, int64_t, int64_t, int64_t, int64_t,
                                       struct pair_i64, int64_t)) {
    struct pair_i64 s = {.a = 42, .b = 7};
    return f(1, 2, 3, 4, 5, s, 9);
}
double cb_call_split_d2(double (*f)(double, double, double, double, double, double, double,
                                    struct pair_f64, double)) {
    struct pair_f64 s = {.a = 42, .b = 7};
    return f(1, 2, 3, 4, 5, 6, 7, s, 9);
}
uint64_t cb_call_info96(uint64_t (*f)(struct info96)) {
    struct info96 s = {
        .next = 1, .vendor = {2, 3}, .architecture = {4, 5}, .device = {6, 7},
        .description = {8, 9}, .backend = 10, .adapter_type = 11, .vendor_id = 12,
        .device_id = 13, .sub_min = 14, .sub_max = 15,
    };
    return f(s);
}

// Nested structs are classified by their scalar members (psABI §3.2.3): two
// {float, float} pairs make two SSE eightbytes on SysV amd64 (XMM0, XMM1), a
// four-float HFA on arm64, a pointer to a copy on Win64.
struct quad_f32 { struct pair_f32 a, b; };
float take_nested_f32x4(struct quad_f32 s) {
    return s.a.x + 2 * s.a.y + 3 * s.b.x + 4 * s.b.y;
}
struct quad_f32 return_nested_f32x4(float a, float b, float c, float d) {
    struct quad_f32 s = {{a, b}, {c, d}};
    return s;
}
float cb_call_nested_f32x4(float (*f)(struct quad_f32)) {
    struct quad_f32 s = {{1, 2}, {3, 4}};
    return f(s);
}

// An out-pointer written after a callback into Go (the vkMapMemory shape: the
// driver writes *ppData). The Go callback makes the goroutine stack move, so a
// Go local passed as out must not be on that stack.
void call_then_store(void (*cb)(void), int64_t *out, int64_t v) {
    cb();
    *out = v;
}

// Called by the constructor of testdata/ctorhook.c and by the ifunc resolver
// of testdata/ifunchook.c, which find it through dlsym(RTLD_DEFAULT):
// ffi.LoadLibrary opens this library RTLD_GLOBAL. The test stores a goffi
// callback here before loading them.
void (*goffi_ctor_hook)(void);

// More arguments than the on-stack placement array of the System V amd64
// call path keeps (16). Eight doubles take XMM0-XMM7 and the rest the stack.
double stack_f64x17(double a0, double a1, double a2, double a3, double a4, double a5,
                    double a6, double a7, double a8, double a9, double a10, double a11,
                    double a12, double a13, double a14, double a15, double a16) {
    return a0 + 2 * a1 + 3 * a2 + 4 * a3 + 5 * a4 + 6 * a5 + 7 * a6 + 8 * a7 +
           9 * a8 + 10 * a9 + 11 * a10 + 12 * a11 + 13 * a12 + 14 * a13 + 15 * a14 +
           16 * a15 + 17 * a16;
}
double stack_s16_f64x16(struct pair_i64 s, double a0, double a1, double a2, double a3,
                        double a4, double a5, double a6, double a7, double a8, double a9,
                        double a10, double a11, double a12, double a13, double a14, double a15) {
    return (double)s.a + 2.0 * (double)s.b + 3.0 * a0 + 4.0 * a1 + 5.0 * a2 + 6.0 * a3 +
           7.0 * a4 + 8.0 * a5 + 9.0 * a6 + 10.0 * a7 + 11.0 * a8 + 12.0 * a9 + 13.0 * a10 +
           14.0 * a11 + 15.0 * a12 + 16.0 * a13 + 17.0 * a14 + 18.0 * a15;
}
// Seventeen arguments and a 24-byte result returned through a hidden pointer:
// the sret argument takes RDI before the arguments are placed.
struct triple_i64 stack17_ret_s24(int64_t a0, int64_t a1, int64_t a2, int64_t a3,
                                  int64_t a4, int64_t a5, int64_t a6, int64_t a7,
                                  int64_t a8, int64_t a9, int64_t a10, int64_t a11,
                                  int64_t a12, int64_t a13, int64_t a14, int64_t a15,
                                  int64_t a16) {
    struct triple_i64 s = {a0 + a16, a1 + 2 * a16, a2 + 3 * a16};
    return s;
}

// Consumer by-value shapes from webgpu.h, matching the descriptors wgpu's
// loader declares: natural structs of pointers and 32/64-bit integers, with no
// packed or unaligned member. They pin the System V amd64 classification:
// 16-byte pairs in registers, 40/64/96-byte structs in memory (passed on the
// stack, returned through a hidden pointer) as gcc compiles them.
struct wg_sv { void *data; uint64_t length; };
struct wg_features { uint64_t count; void *features; };
struct wg_cbinfo { void *next; uint32_t mode; void *callback; void *userdata1; void *userdata2; };
struct wg_surface_caps {
    void *next;
    uint64_t usages;
    uint64_t count1; void *arr1;
    uint64_t count2; void *arr2;
    uint64_t count3; void *arr3;
};
struct wg_adapter_info {
    void *next;
    struct wg_sv vendor, architecture, device, description;
    uint32_t backend, adapter_type, vendor_id, device_id, subgroup_min, subgroup_max;
};
static uint64_t wg_sv_val(struct wg_sv s) { return (uint64_t)(uintptr_t)s.data + 3 * s.length; }
uint64_t wg_take_sv(struct wg_sv s) { return wg_sv_val(s); }
struct wg_sv wg_ret_sv(uint64_t data, uint64_t length) {
    struct wg_sv s = {(void *)(uintptr_t)data, length};
    return s;
}
uint64_t wg_take_features(struct wg_features s) { return 5 * s.count + (uint64_t)(uintptr_t)s.features; }
struct wg_features wg_ret_features(uint64_t count, uint64_t features) {
    struct wg_features s = {count, (void *)(uintptr_t)features};
    return s;
}
uint64_t wg_take_cbinfo(struct wg_cbinfo s) {
    return (uint64_t)(uintptr_t)s.next + 3 * (uint64_t)s.mode + 5 * (uint64_t)(uintptr_t)s.callback +
           7 * (uint64_t)(uintptr_t)s.userdata1 + 11 * (uint64_t)(uintptr_t)s.userdata2;
}
struct wg_cbinfo wg_ret_cbinfo(uint64_t next, uint64_t mode, uint64_t callback,
                               uint64_t userdata1, uint64_t userdata2) {
    struct wg_cbinfo s = {(void *)(uintptr_t)next, (uint32_t)mode, (void *)(uintptr_t)callback,
                          (void *)(uintptr_t)userdata1, (void *)(uintptr_t)userdata2};
    return s;
}
uint64_t wg_take_surface_caps(struct wg_surface_caps s) {
    return (uint64_t)(uintptr_t)s.next + 2 * s.usages + 3 * s.count1 + 4 * (uint64_t)(uintptr_t)s.arr1 +
           5 * s.count2 + 6 * (uint64_t)(uintptr_t)s.arr2 + 7 * s.count3 + 8 * (uint64_t)(uintptr_t)s.arr3;
}
struct wg_surface_caps wg_ret_surface_caps(uint64_t seed) {
    struct wg_surface_caps s = {(void *)(uintptr_t)(seed + 1), seed + 2, seed + 3,
                                (void *)(uintptr_t)(seed + 4), seed + 5, (void *)(uintptr_t)(seed + 6),
                                seed + 7, (void *)(uintptr_t)(seed + 8)};
    return s;
}
uint64_t wg_take_adapter_info(struct wg_adapter_info s) {
    return (uint64_t)(uintptr_t)s.next + 2 * wg_sv_val(s.vendor) + 4 * wg_sv_val(s.architecture) +
           6 * wg_sv_val(s.device) + 8 * wg_sv_val(s.description) + 10 * (uint64_t)s.backend +
           11 * (uint64_t)s.adapter_type + 12 * (uint64_t)s.vendor_id + 13 * (uint64_t)s.device_id +
           14 * (uint64_t)s.subgroup_min + 15 * (uint64_t)s.subgroup_max;
}
struct wg_adapter_info wg_ret_adapter_info(uint64_t seed) {
    struct wg_adapter_info s = {
        (void *)(uintptr_t)(seed + 1),
        {(void *)(uintptr_t)(seed + 2), seed + 3},
        {(void *)(uintptr_t)(seed + 4), seed + 5},
        {(void *)(uintptr_t)(seed + 6), seed + 7},
        {(void *)(uintptr_t)(seed + 8), seed + 9},
        (uint32_t)(seed + 10), (uint32_t)(seed + 11), (uint32_t)(seed + 12),
        (uint32_t)(seed + 13), (uint32_t)(seed + 14), (uint32_t)(seed + 15),
    };
    return s;
}

// aligned(16) structs whose second eightbyte is padding: System V passes and
// returns them in one register, XMM0 for the double and RAX for the uint16_t.
struct __attribute__((aligned(16))) pad_d { double d; };
struct __attribute__((aligned(16))) pad_u16 { uint16_t v; };
struct __attribute__((aligned(16))) pad_f { float v[2]; };
double pad_take_d(struct pad_d s, int64_t x, double y) { return s.d + 10 * (double)x + 100 * y; }
int64_t pad_take_u16(struct pad_u16 s, int64_t x, double y) { return s.v + 100000 * x + (int64_t)(10 * y); }
float pad_take_f(struct pad_f s, int64_t x, double y) { return s.v[0] + 2 * s.v[1] + 10 * (float)x + 100 * (float)y; }
struct pad_d pad_ret_d(double d) { struct pad_d s = {d}; return s; }
struct pad_u16 pad_ret_u16(uint16_t v) { struct pad_u16 s = {v}; return s; }
struct pad_f pad_ret_f(float a, float b) { struct pad_f s = {{a, b}}; return s; }

// A nested opaque 8-byte member (a descriptor with no members) in the second
// eightbyte is INTEGER, not padding: {double d; uint64_t u;} aligned(16).
struct __attribute__((aligned(16))) pad_opaque_two { double d; uint64_t u; };
double pad_opaque_take(struct pad_opaque_two s, int64_t x, double y) {
    return s.d + (double)s.u + 10 * (double)x + 100 * y;
}

// Calls past the 56 bytes of stack arguments arm64 used to copy. Each
// argument is weighted by its position, so one at the wrong offset changes
// the result.
int64_t stack_i64x40(int64_t a0, int64_t a1, int64_t a2, int64_t a3, int64_t a4, int64_t a5, int64_t a6, int64_t a7, int64_t a8, int64_t a9, int64_t a10, int64_t a11, int64_t a12, int64_t a13, int64_t a14, int64_t a15, int64_t a16, int64_t a17, int64_t a18, int64_t a19, int64_t a20, int64_t a21, int64_t a22, int64_t a23, int64_t a24, int64_t a25, int64_t a26, int64_t a27, int64_t a28, int64_t a29, int64_t a30, int64_t a31, int64_t a32, int64_t a33, int64_t a34, int64_t a35, int64_t a36, int64_t a37, int64_t a38, int64_t a39) {
    return 1*a0 + 2*a1 + 3*a2 + 4*a3 + 5*a4 + 6*a5 + 7*a6 + 8*a7 + 9*a8 + 10*a9 + 11*a10 + 12*a11 + 13*a12 + 14*a13 + 15*a14 + 16*a15 + 17*a16 + 18*a17 + 19*a18 + 20*a19 + 21*a20 + 22*a21 + 23*a22 + 24*a23 + 25*a24 + 26*a25 + 27*a26 + 28*a27 + 29*a28 + 30*a29 + 31*a30 + 32*a31 + 33*a32 + 34*a33 + 35*a34 + 36*a35 + 37*a36 + 38*a37 + 39*a38 + 40*a39;
}

// After the registers are full: narrow integers (packed by Apple), a float,
// a 16-byte struct and doubles, 88 bytes of stack on standard AAPCS64 (64 on
// Apple).
double stack_mix_past56(int64_t r0, int64_t r1, int64_t r2, int64_t r3,
                        int64_t r4, int64_t r5, int64_t r6, int64_t r7,
                        double d0, double d1, double d2, double d3,
                        double d4, double d5, double d6, double d7,
                        int8_t a, int16_t b, int32_t c, float f, double d,
                        struct pair_i64 p, int8_t e, uint16_t g, double h, int64_t i) {
    return (double)(r0 + 2*r1 + 3*r2 + 4*r3 + 5*r4 + 6*r5 + 7*r6 + 8*r7)
         + d0 + 2*d1 + 3*d2 + 4*d3 + 5*d4 + 6*d5 + 7*d6 + 8*d7
         + 9*a + 10*b + 11*c + 12*f + 13*d + 14*p.a + 15*p.b + 16*e + 17*g + 18*h + 19*i;
}

// n variadic int64 arguments, weighted by position.
int64_t va_sum_i64(int32_t n, ...) {
    va_list ap;
    va_start(ap, n);
    int64_t sum = 0;
    for (int32_t i = 0; i < n; i++) sum += (int64_t)(i + 1) * va_arg(ap, int64_t);
    va_end(ap);
    return sum;
}
