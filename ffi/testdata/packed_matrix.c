// Scratch packed-struct ABI probes. Built with gcc and clang.
#include <stdint.h>
#include <string.h>
#include <stddef.h>
#define P __attribute__((packed))
struct P p_ci { char c; int32_t i; };
struct P p_cd { char c; double d; };
struct P p_cf { char c; float f; };
struct P p_cq { char c; int64_t q; };
struct P p_cs { char c; int16_t s; };
struct P p_ii { int32_t a; int32_t b; };
struct P p_dd { double a; double b; };
struct P p_16 { int64_t a; int32_t b; int16_t c; int8_t d; int8_t e; };
struct P p_17 { int64_t a; int64_t b; int8_t c; };
struct P p_16u { char c; int64_t q; int32_t i; int16_t s; char e; };
struct P p_ff { float a; float b; };
struct P p_fff { float a; float b; float c; };
struct P p_sc { int16_t s; char c; };
struct P p_id { int32_t a; double d; };
struct P p_fd { float f; double d; };
struct P p_ip { int32_t a; void *p; };
struct P p_c7 { char c; char arr[7]; };
struct P p_cs3 { char c; int16_t a[3]; };
struct P p_f3c { float f[3]; char c; };
struct P p_ccsi { char c; char d; int16_t s; int32_t i; };
struct P p_dc { double d; char c; };            /* size 9, aligned members */
struct P p_qic { int64_t q; int32_t i; char c; }; /* 13 */
struct n_in_ii { int32_t a; int32_t b; };
struct n_c_pii { char c; struct p_ii in; };      /* normal outer, packed inner at 1 */
struct P p_c_nii { char c; struct n_in_ii in; }; /* packed outer, normal inner at 1 */
struct P p_i_nii { int32_t a; struct n_in_ii in; }; /* packed outer, all aligned */
struct n_pci { struct p_ci in; };                /* normal wrapping packed-unaligned */
struct n_pci_i { struct p_ci in; int32_t x; };   /* p_ci then int at 8? */
struct a1_ci { char c; int32_t i; } __attribute__((aligned(1)));
typedef int32_t ua_i32 __attribute__((aligned(1)));
struct t_ci { char c; ua_i32 i; };               /* typedef-lowered alignment */
typedef double ua_f64 __attribute__((aligned(1)));
struct t_cd { char c; ua_f64 d; };
#pragma pack(push, 2)
struct k2_ci { char c; int32_t i; };
struct k2_si { int16_t s; int32_t i; };
struct k2_sd { int16_t s; double d; };
#pragma pack(pop)
#pragma pack(push, 4)
struct k4_iq { int32_t a; int64_t q; };
struct k4_id { int32_t a; double d; };
struct k4_di { double d; int32_t a; };
#pragma pack(pop)
struct P p_cii { char c; int32_t i; int32_t j; char pad[7]; }; /* 16, unaligned */
struct P p_ic { int32_t i; char c; };            /* 5, aligned */
struct P p_fc { float f; char c; };              /* 5, aligned */
struct P p_dic { double d; int32_t i; char c; }; /* 13 */

struct in_a4 { char a[4]; } __attribute__((aligned(4)));
struct P d1 { char c; struct in_a4 x; };            /* over-aligned inner at offset 1 */
struct in_a8 { int32_t a; int32_t b; } __attribute__((aligned(8)));
struct P d3 { int32_t i; struct in_a8 x; };          /* 8-aligned inner at offset 4, scalars aligned */
struct P d4 { char c; struct p_sc x[2]; char e; };   /* int16 at 1 and 4 */
struct arr_psc { struct p_sc a[2]; };                /* int16 at 0 and 3 */
struct P d5 { int16_t s; struct n_in_ii x; int16_t t; }; /* ints at 2, 6 */
typedef struct n_in_ii ua_nii __attribute__((aligned(1)));
struct d6 { char c; ua_nii x; };
struct d7 { char c; char pad[3]; ua_i32 i; };        /* typedef-lowered but lands aligned */
struct P d8 { float f; struct P { float g; double d; } x; }; /* double at 8, 16 bytes */
#define LIST(X) X(d1) X(d3) X(d4) X(arr_psc) X(d5) X(d6) X(d7) X(d8) X(p_ci) X(p_cd) X(p_cf) X(p_cq) X(p_cs) X(p_ii) X(p_dd) X(p_16) X(p_17) X(p_16u) \
 X(p_ff) X(p_fff) X(p_sc) X(p_id) X(p_fd) X(p_ip) X(p_c7) X(p_cs3) X(p_f3c) X(p_ccsi) X(p_dc) X(p_qic) \
 X(n_c_pii) X(p_c_nii) X(p_i_nii) X(n_pci) X(n_pci_i) X(a1_ci) X(t_ci) X(t_cd) X(k2_ci) X(k2_si) X(k2_sd) \
 X(k4_iq) X(k4_id) X(k4_di) X(p_cii) X(p_ic) X(p_fc) X(p_dic)

#define DEF(T) \
 int64_t take_##T(int64_t a, struct T s, int64_t b, uint8_t *out) { memcpy(out, &s, sizeof s); return a*1000+b; } \
 int64_t take7_##T(int64_t a1,int64_t a2,int64_t a3,int64_t a4,int64_t a5,int64_t a6, struct T s, int64_t b, uint8_t *out) { memcpy(out, &s, sizeof s); return a1+a2+a3+a4+a5+a6+b*1000; } \
 double takef_##T(double x, struct T s, double y, uint8_t *out) { memcpy(out, &s, sizeof s); return x*1000+y; } \
 struct T ret_##T(int64_t seed) { struct T s; uint8_t *p=(uint8_t*)&s; for (size_t i=0;i<sizeof s;i++) p[i]=(uint8_t)(seed+i*3); return s; } \
 int64_t cb_##T(int64_t (*f)(int64_t, struct T, int64_t), int64_t seed) { struct T s; uint8_t *p=(uint8_t*)&s; for (size_t i=0;i<sizeof s;i++) p[i]=(uint8_t)(seed+i*3); return f(7, s, 8); } \
 int64_t sizeof_##T(void) { return sizeof(struct T); } \
 int64_t alignof_##T(void) { return _Alignof(struct T); }
LIST(DEF)
