# REPORT: local model bench — CPU vs Arc A550M, ternary PTQ1_0 / PQ2_0, Q4_K_M, MTP/DFlash

Answers two questions: what the ternary formats actually cost per backend, and which model/format the psw
bundle should ship. Measured on three machines (a 12-core Intel laptop with an Arc A550M, a Ryzen 9
5900X workstation, and a 6-core Ryzen 5 6600H laptop), with every number attributed to a machine, a
binary, an env configuration and a session. Derived quantities (GFLOP/s, effective bandwidth, GPU/CPU
scaling) are computed from the tables in this document only, so the document is self-consistent: there
are no numbers here that were superseded by a later run.

---

## 1. Machines, binaries, protocol

### 1.1 Machines

| item | dev laptop | workstation | second laptop |
|---|---|---|---|
| CPU | 12th Gen Intel Core i7-12700H, 14C/20T (6 P-core + 8 E-core), **AVX2 + AVX-VNNI, no AVX-512** | Ryzen 9 5900X, 12C/24T (Zen 3, 2 CCD), **AVX2, no AVX-512, no VNNI** | Ryzen 5 6600H, 6C/12T (Zen 3+, Rembrandt), **AVX2, no AVX-512, no VNNI** |
| RAM | 24 GB = **8 GB @4800 + 16 GB @5600** (both at 4800, flex mode: 16 GB dual-channel + 8 GB single) | matched DDR4 dual-channel | 32 GB = **2 x 16 GB DDR5-4800**, matched dual-channel |
| GPU | Intel Arc A550M (Vulkan1): `rebar 1`, `int dot 1`, `matrix cores none` (Xe1/DG2, no DPAS); iGPU Iris Xe (Vulkan0, UMA) detected, unused | none used | Radeon 660M iGPU + RTX 3050 Ti Laptop 4 GB dGPU (no Vulkan build when this report was written; both measured later in `REPORT_vulkan_backend.md`) |
| OS | Windows 11 10.0.26300 | Windows 11 | Windows 11 10.0.26300 |
| toolchain | MSVC 19.41.34120.0, Vulkan SDK 1.4.3570, CMake 3.28.1 | MSVC 19.44 | MSVC 19.37.32822.0, CMake 3.28.1 |
| CPU threads | `-t 6` (P-cores only), pinned to one thread per P-core from 2026-12-01: `-C 0x555 --cpu-strict 1` | `-t 12` | `-t 12` (6 physical cores, SMT helps; `-t 6` costs 30 % prefill / 11 % decode) |

The dev laptop is the reference machine: it is the only one with a GPU, and the only one with
both the stock and the patched CPU kernels measured back to back. The second laptop is the only machine
with matched memory in both channels (2 x 16 GB DDR5-4800), so its within-machine CPU numbers are the
most trustworthy; at the time this report was written it was CPU-only (the 3050 Ti and a Vulkan build
came later - see `REPORT_vulkan_backend.md`), so it contributes nothing to §5 or §6.

### 1.2 Binaries

| arm | binary | what it is |
|---|---|---|
| CPU (measured) | `D:\Github\llama-prism\build-ptq1\bin\Release` | branch `ptq1-cpu` @ `1afe22b9f`, `-DGGML_VULKAN=OFF`, `-DGGML_CUDA=OFF`, `-DLLAMA_CURL=OFF`, `-DLLAMA_BUILD_TESTS=OFF`, `CMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD`, `CMAKE_CXX_FLAGS=/arch:AVX2`; `GGML_NATIVE=ON`, `GGML_OPENMP=ON`, `BUILD_SHARED_LIBS=ON`, `GGML_CPU_ALL_VARIANTS=OFF`, `GGML_BACKEND_DL=OFF`. Every CPU number in §4 came from this build |
| GPU (measured) | `D:\Github\llama-prism\build-ptq1-vk\bin\Release` | same source and flags, `-DGGML_VULKAN=ON` (dev laptop only) |
| CPU (pinned, vendored) | `psw\engine\win-x64-cpu` | `ptq1-cpu` @ `6e8cc2cea`, `GGML_NATIVE=OFF`, explicit `/arch:AVX2`, OpenMP left on, `--target llama-server`; 8 files + 4 VC++ runtime DLLs, SHA256 in its `manifest.json` |

The same source and the same CPU-arm flags were built on all three machines: MSVC 19.41 on the dev
laptop, MSVC 19.44 on the workstation, MSVC 19.37 on the second laptop. The pinned profile (§3.4) differs
from the measured one in three flags (no `GGML_NATIVE`, no `GGML_OPENMP`, no `/D` defines). Checked on the
second laptop it lands inside that machine's own session spread — 4B pp512/tg64 79.02 ± 5.12 /
26.12 ± 0.81 (pinned) vs 81.10 ± 0.10 / 23.90 ± 0.11 (measured), 9B 45.16 ± 0.27 / 14.99 ± 0.85 vs
43.35 ± 0.10 / 15.03 ± 0.07 — so no regression, and no gain worth chasing. It was **not** re-measured on
the other two machines: read every §4 number as belonging to the measured build, and the vendored engine
as the same kernels with a reproducible flag set.

`1afe22b9f` = fork base `43f31f400` (`PrismML-Eng/llama.cpp`, `prism`) + `36b99d75b` (PTQ1_0 AVX2 kernels
ported from openset-llm) + `3e6e85f6f` (two hooks in `ggml-cpu.c`) + `7a0be8774` (docs) + `5220ee6de`
(opt-in AVX2 PQ2_0 repack/gemv) + `670bae6cd`,`1afe22b9f` (docs).

**Rule that came out of the cross-machine check, and that every CPU number below obeys:** a CPU
measurement must come from a **Vulkan-OFF build**. In a Vulkan-enabled binary, `-ngl 0` alone does not
keep the graph on the CPU — `cparams.op_offload` defaults to on, so whole ops can execute on the device,
and the resulting "CPU, threads=N" row is a GPU-assisted number. `-nopo 1` (`--no-op-offload`) is the
switch that turns that off if a Vulkan binary must be used.

### 1.3 Bench protocol

```
llama-bench  -m <model>  -p 512 -n 64  -r 3  -fa on  -o md
CPU arm:  -ngl 0   -t 6 -C 0x555 --cpu-strict 1        (workstation and second laptop: -t 12, no mask)
GPU arm:  -ngl 99 -dev Vulkan1 -t 6                    (build-ptq1-vk)
```

One process per arm, one arm at a time, no builds or downloads during a session. From 2026-12-01 every
arm is preceded by a log line carrying argv, env vars, binary path and timestamp — `llama-bench` does not
print its own command line, and that is how an unattributable "before" number appears in older notes.
Env switches used: `GGML_PTQ1_FAST` (`7` default / `0` = the fork's own kernel), `GGML_PQ2_REPACK_AVX2`
(`1` = opt-in AVX2 PQ2_0 path), `PQ2_SGEMM` (`0` = fork's tiled PQ2_0 GEMM off).

Measurement limits, measured rather than assumed:

- **The 4B prefill row is the noisy one.** Same command, two pinned arms, one session: 80.44 ± 0.07 and
  86.21 ± 8.22 t/s. Unpinned (`-t 6`, mask 0): 85.11 ± 11.48. The 4B `pp512` takes ~6 s per rep, which
  fits in the turbo budget, so it carries a ~±5 % session-level spread on top of the rep spread.
  Pinning does not change the mean much (it costs ~6 % here) but it removes the ±11 % tail. All 4B
  numbers in §4.1 are pinned; 9B and larger are stable either way (9B: 43.77 vs 44.70 across sessions).
- Every number is a **single session** value; nothing was repeated on a different day except where two
  rows are shown.
- The dev laptop's memory is asymmetric (§1.1), so it is a fine platform for *within-machine* deltas and
  a bad one for comparing absolute decode t/s against the other two.
- The second laptop's numbers (§4.3) are single session, `-r 3`, on matched DDR5 and with nothing else
  running. Both laptops have 6 physical cores, and their arms land within ~10 % of each other, except
  the 9B PQ2_0 prefill rows, which are 21–25 % lower on the second laptop. That is the first
  cross-machine check of the laptop CPU rows.
- The workstation numbers are single-session, single-run (`-r 2`), and its absolute values are **not**
  self-consistent across that session's own runs (§4.2); only within-session ratios are used. It has
  no GPU, so nothing in §5 depends on it.
- The workstation note that prefill parallelism ignores `-t` (async graph execution, §7) does **not**
  reproduce on the second laptop: there `-t` moves prefill and decode alike (4B fast arm, `pp512`
  62.19 at `-t 6` vs 81.10 at `-t 12`). Treat it as an observation about that one build and machine.
- No CPU number in this document was taken from a Vulkan-enabled binary.

---

## 2. Models

| label | arch | params | file size | quant | spec head |
|---|---|---|---|---|---|
| Bonsai-2-4B-PTQ1_0 | qwen35 | 4.206 B (dense) | 895 MiB (1.75 bpw) | PTQ1_0 | none |
| Bonsai-2-4B-PQ2_0-MTP-Q8_0 | qwen35 | 4.326 B | 1.18 GiB (2.13 bpw) | PQ2_0 + Q8_0 head | **in-file** (`nextn_predict_layers=1`, 33 blocks) |
| Qwen3.5-4B-Q4_K_M | qwen35 | 4.206 B (dense) | 2.54 GiB | Q4_K/Q5_K/Q6_K | none |
| Bonsai-2-9B-PTQ1_0 | qwen35 | 8.954 B | 1.85 GiB (1.75 bpw) | PTQ1_0 | none |
| Bonsai-2-9B-PQ2_0-MTP-Q8_0 | qwen35 | 9.197 B | 2.48 GiB (2.13 bpw) | PQ2_0 + Q8_0 head | **in-file** |
| Ornith-1.5-9B-Q4_K_M | qwen35 | 9.197 B | 5.37 GiB | Q4_K/Q6_K | **in-file** (`nextn_predict_layers=1`) |
| Nemotron-3.5-Bolt-E4B-Q4_K_M | gemma4 | 7.518 B, of which a **3.49 B Q8_0 per-layer-embedding table** → ≈4 B active | 5.74 GiB | Q4_K/Q6_K/Q8_0 | DFlash sidecar (separate, 0.36 B BF16) |
| Bonsai-2.5-27B-PTQ1_0-mtp | qwen35 | 27.32 B | 5.79 GiB (1.75 bpw) | PTQ1_0 + Q4_0 head | **in-file** |

Facts that shape the results:

- **PTQ1_0 and MTP are mutually exclusive for Bonsai 4B/9B.** The Hub MTP file is a complete *PQ2_0*
  model with the head built in ("its weights are identical to `…-PQ2_0.gguf`, plus the head"). There is
  no PTQ1_0+MTP file for 4B/9B and no head-graft tool in the fork. So "PTQ1_0 or MTP" is a real choice
  at 4B/9B; 27B ships both.
- **PQ2_0 has a fast CPU path** — the fork's own (`vec_dot_pq2_0_q8_0` / `_q8_K`, `tinyBLAS_PQ2K_AVX`),
  plus the opt-in AVX2 repack added in `5220ee6de`. §3.2 quantifies both.
- A PQ2_0 row whose width is not a multiple of 256 (`ggml_cpu_pq2_needs_q8_0()`) silently drops to the
  Q8_0 activation dot instead of the faster Q8_K one. Not hit by the models above (hidden 2560 / 4096).
- Nemotron's `Q8_0` 3.49 B tensor is a lookup table, not per-token weights — its bandwidth and GFLOP/s
  figures in §9 are therefore not comparable to the other rows and are marked.

### 2.1 Where the weights come from (Hugging Face)

All sources verified to exist at write time; the local `D:\Models\<owner>--<repo>` folders mirror these.

| label in this report | HF repo | file |
|---|---|---|
| Bonsai-2-4B-PTQ1_0 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-4B-gguf | `Ternary-Bonsai-2-4B-PTQ1_0.gguf` |
| Bonsai-2-4B-PQ2_0-MTP-Q8_0 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-4B-gguf | `Ternary-Bonsai-2-4B-PQ2_0-MTP-Q8_0.gguf` |
| Bonsai-2-9B-PTQ1_0 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-9B-gguf | `Ternary-Bonsai-2-9B-PTQ1_0.gguf` |
| Bonsai-2-9B-PQ2_0-MTP-Q8_0 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-9B-gguf | `Ternary-Bonsai-2-9B-PQ2_0-MTP-Q8_0.gguf` |
| Bonsai-2.5-27B-PTQ1_0-mtp | https://huggingface.co/prism-ml/Ternary-Bonsai-2.5-27B-GGUF | `Ternary-Bonsai-2.5-27B-PTQ1_0-mtp.gguf` |
| Qwen3.5-4B-Q4_K_M | https://huggingface.co/unsloth/Qwen3.5-4B-GGUF | `Qwen3.5-4B-Q4_K_M.gguf` |
| Nemotron-3.5-Bolt-E4B-Q4_K_M | https://huggingface.co/nvidia/NVIDIA-Nemotron-3.5-Bolt-E4B-4GB | `Nemotron-3.5-Bolt-E4B-Q4_K_M.gguf` |
| Nemotron DFlash drafter | https://huggingface.co/nvidia/NVIDIA-Nemotron-3.5-Bolt-E4B-4GB-DFlash | `Nemotron-3.5-Bolt-E4B-DFlash-BF16.gguf` |
| Ornith-1.5-9B-Q4_K_M | https://huggingface.co/ornith-ai/Ornith-1.5-9B-GGUF | `Ornith-1.5-9B-Q4_K_M.gguf` |

The `prism-ml` repos ship `SHA256SUMS` — verify after download; the others do not.

Drafters that exist but are **not** measured here: Bonsai-2-4B `DFlash2-BF16` (1.47 GiB, hub card says it
is slower than plain decoding on general chat), Bonsai-2-9B `DFlash2-Q8_0` (1.47 GiB), Ornith-1.5-9B
`DFlash` (Q4_K_M 730 MB … BF16 2.47 GB — the Ornith row in §6 uses its in-file MTP head, so Ornith may
still be leaving speed on the table). No drafter exists for Qwen3.5-4B (no `nextn_predict_layers`, none
shipped).

---

## 3. CPU kernels: what exists, and what it is worth

### 3.1 PTQ1_0 — openset AVX2 kernels (`GGML_PTQ1_FAST`, default 7)

Re-lays each weight tensor once into 8-row panels of 64-byte chunks (so one base-3 decode feeds 64
contiguous elements and is shared by up to 8 tokens), quantizes activations with Q8_0's exact int8 math
into a planar layout, and dots with `vpmaddubsw` / `vpdpbusd`. Deliberately absent: the AVX-512/VBMI
kernels, the attention kernel, the MTP draft-layer kernel.

`FAST=0` → `FAST=7` (fork's own `vec_dot` → openset kernel), pp512 / tg64:

| machine | model | `FAST=0` | `FAST=7` | delta |
|---|---|---|---|---|
| dev laptop (i7-12700H) | 4B | 21.41 / 14.72 | 83.3 (80.4–86.2) / 23.4 | **4.03× / 1.59×** |
| dev laptop (i7-12700H) | 9B | 11.30 / 8.08 | 43.77 / 14.15 | **3.87× / 1.75×** |
| second laptop (R5 6600H) | 4B | 26.43 / 15.84 | 81.10 / 23.90 | **3.07× / 1.51×** |
| second laptop (R5 6600H) | 9B | 13.75 / 9.52 | 43.35 / 15.03 | **3.15× / 1.58×** |
| second laptop (R5 6600H) | 27B ¹ | 3.96 / 3.19 | 13.36 / 5.08 | **3.37× / 1.59×** |

¹ short protocol on both arms (`-p 128 -n 32 -r 1`); the full-protocol fast arm on that machine is
12.48 / 4.99.

Costs: the repack runs on first use per process — ~1 s (4B), ~2 s (9B), 20–40 s (27B) on the dev laptop;
0.65 s / 1.2 s / 3.5 s on the second laptop (measured as the `FAST=7` minus `FAST=0` wall clock of
`-p 1 -n 1 -r 1`) — with ~2× peak RAM while it runs. On Linux the source pages are then
`madvise(MADV_DONTNEED)`-ed; on Windows they are not.

### 3.2 PQ2_0 — fork AVX2 kernels, plus the opt-in repack (`GGML_PQ2_REPACK_AVX2=1`)

The fork already has, for PQ2_0: AVX2 `vec_dot` against Q8_0 **and** Q8_K activations, and a tiled AVX2
GEMM (`tinyBLAS_PQ2K_AVX` / `tinyBLAS_PQ2_AVX` in `ggml/src/ggml-cpu/llamafile/sgemm.cpp`). It also has
a repacked 4×8 GEMM/gemv, but that one is gated on **AVX-512 + VNNI** — no AVX2 machine reaches it
unless the branch's opt-in port (`5220ee6de`) is switched on.

Laptop-class CPUs, CPU build, one session each:

| machine | model | stock | `PQ2_SGEMM=0` | `--repack 0` | `GGML_PQ2_REPACK_AVX2=1` |
|---|---|---|---|---|---|
| dev laptop | 4B pp512 | 36.27 ± 0.09 | 30.99 (−15 %) | 36.34 (0 %) | **51.37 (+42 %)** |
| dev laptop | 4B tg64 | 19.52 ± 0.30 | 19.53 (0 %) | 19.81 (+1 %) | **24.05 (+23 %)** |
| dev laptop | 9B pp512 | 19.45 ± 0.03 | 16.75 (−14 %) | — | **27.70 (+42 %)** |
| dev laptop | 9B tg64 | 11.65 ± 0.16 | 11.80 (+1 %) | — | **14.54 (+25 %)** |
| second laptop | 4B pp512 | 35.47 ± 0.62 | — | — | **50.10 (+41 %)** |
| second laptop | 4B tg64 | 19.84 ± 0.24 | — | — | **26.49 (+33 %)** |
| second laptop | 9B pp512 | 15.46 ± 0.01 | — | — | **20.68 (+34 %)** |
| second laptop | 9B tg64 | 13.07 ± 0.45 | — | — | **15.88 (+21 %)** |

Reading: the fork's tiled GEMM is engaged and worth 15 % of prefill; the weights do not go through a
`CPU_REPACK` buffer (`--repack 0` is a no-op); the opt-in AVX2 path adds a 4×8 repack GEMM (that is the
prefill half — the hook itself requires `src1->ne[1] ≤ 1` and so cannot touch `pp512`) and an
activation-permute-once gemv for m = 1 (the decode half). Correctness: bit-identical kernel to
`vec_dot_pq2_0_q8_0` on the 5900X, PPL 8.7119 (`=0`) vs 8.7196 (`=1`), 0.09 % drift = Q8_0 vs Q8_K
activation math.

Two limits, both from the workstation: the fast path is for **CPU-only builds** — in a Vulkan build it
regresses CPU decode (4B tg64 22.8 → 5.9 with `-ngl 0`) because the hook's `ggml_barrier` calls stall the
Vulkan backend's async graph execution; and a barrier-free rewrite did not recover it, so the switch belongs to
CPU-only use.

Runtime switches:

| env var | effect |
|---|---|
| `GGML_PTQ1_FAST=0` | PTQ1_0 fast path off → the fork's own kernel |
| `GGML_PTQ1_FAST=7` | default: best PTQ1_0 kernel the build supports (AVX2 here) |
| `GGML_PTQ1_AVX2=0` | force the AVX2 PTQ1_0 kernels off even when `FAST` is on |
| `GGML_PTQ1_AVX2_SMALLM=n` | tokens/call up to which the in-register kernel runs (default 8) |
| `PQ2_SGEMM=0` | fork's tiled PQ2_0 GEMM **off** — this is the *slow* A/B arm, not a tuning knob (costs ≈15 % of prefill). Leave it unset: unset = on, and only a value whose first character is `0` disables it |
| `GGML_PQ2_REPACK_AVX2=1` | opt-in AVX2 PQ2_0 repack GEMM + m=1 gemv; **CPU-only builds** |

**Fastest PQ2_0 command on this CPU** (numbers from §4.1): `GGML_PQ2_REPACK_AVX2=1` with `PQ2_SGEMM` left
unset → 51.37 pp / 24.05 tg (4B), 27.70 / 14.54 (9B); on the second laptop 50.10 / 26.49 and
20.68 / 15.88 (§4.3). `PQ2_SGEMM=0` is the opposite arm — it exists to measure how much the fork's own
tiled GEMM is worth.

```powershell
$env:GGML_PQ2_REPACK_AVX2 = '1'   # opt-in AVX2 repack GEMM (prefill) + m=1 gemv (decode)
# PQ2_SGEMM: leave unset (or any value not starting with '0'); it is an A/B switch, not a speed knob
# $b = build-ptq1\bin\Release\llama-bench.exe
& $b -m <PQ2_0-MTP.gguf> -p 512 -n 64 -r 3 -t 6 -ngl 0 -fa on -C 0x555 --cpu-strict 1
```

### 3.3 Which machines can run the AVX2 paths

PTQ1_0 needs **AVX2 + FMA + F16C**; AVX-VNNI is an optional faster dot, AVX-512 is not used at all. The
PQ2_0 fork kernels are AVX2; its 4×8 repack is AVX-512-VNNI unless the opt-in AVX2 port is enabled.

| machine | CPU | μarch | AVX2 | FMA/F16C | AVX-VNNI | AVX-512 | AVX2 paths |
|---|---|---|---|---|---|---|---|
| dev laptop | i7-12700H | Alder Lake-P | ✓ | ✓ | ✓ | fused off | ✓ |
| workstation | Ryzen 9 5900X | Zen 3 | ✓ | ✓ | ✗ | ✗ | ✓ |
| second laptop | Ryzen 5 6600H | Zen 3+ (Rembrandt) | ✓ | ✓ | ✗ | ✗ | ✓ (measured, §4.3) |
| edge laptop | Ryzen 3 3200U | Zen+ (Picasso) | ✓ | ✓ | ✗ | ✗ | ✓ (2C/4T at 15 W: expect ~4–6× less prefill) |
| training box | Xeon E5-2690 v4 | Broadwell-EP | ✓ | ✓ | ✗ | ✓ | ✓ (AVX-512 buys nothing for PTQ1_0) |

### 3.4 Build

Prerequisites: git, CMake ≥ 3.28, VS 2022 with the C++ workload, and for the Vulkan arm a Vulkan SDK
providing `glslc` (the ~1 500 shader variants are the bulk of a ~20 min Vulkan build). `util/ggufinfo.py`
is stdlib-only Python.

```powershell
git clone https://github.com/kapojko/llama.cpp D:\Github\llama-prism
cd D:\Github\llama-prism
git checkout ptq1-cpu            # 6e8cc2cea; §4 numbers were taken on 1afe22b9f, docs-only difference

# CPU arm (§4.1, §4.2, §4.3) — the only build allowed to produce CPU numbers
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build-ptq1 `
      -DGGML_NATIVE=OFF -DGGML_VULKAN=OFF -DGGML_CUDA=OFF `
      -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2" "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build D:\Github\llama-prism\build-ptq1 --target llama-server --config Release -j 14

# GPU arm (§5) — same source, Vulkan on
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build-ptq1-vk `
      -DGGML_NATIVE=OFF -DGGML_VULKAN=ON -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2" "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build D:\Github\llama-prism\build-ptq1-vk --config Release -j 14
```

`GGML_NATIVE=OFF` with an explicit `/arch:AVX2` is what makes the artifact reproducible. On MSVC,
`GGML_NATIVE` is not `-march=native`: `FindSIMD.cmake` compiles and *executes* a probe and then sets
`/arch:AVX2` or `/arch/AVX512` for the build host, so a native build made on an AVX-512 machine (the Xeon
in §3.3) faults on every other one. Pinning the flag costs nothing: Ryzen 5 6600H, 4B pp512/tg64
80.85 / 24.29 non-native vs 81.10 / 23.90 native, 9B 43.75 / 14.87 vs 43.35 / 15.03 — all inside ±2 %.
`GGML_OPENMP` stays at its default (On). Turning it off drops the `vcomp140.dll` dependency and is free for
plain PTQ1_0 decode (4B `tg128` 24.8–25.1 vs 24.2–24.4 t/s), but it **collapses speculative decoding**:
the same 4B PQ2_0 model with `--spec-draft-n-max 2` runs at 2.8 t/s instead of 23.5–23.7 (three builds
checked: `NATIVE=ON/OPENMP=ON` 23.5, `NATIVE=OFF/OPENMP=ON` 23.7, `NATIVE=OFF/OPENMP=OFF` 2.8). Keep it
on and ship `vcomp140.dll`.
The remaining runtime dependency is the VC++ redistributable (`msvcp140.dll`, `vcruntime140.dll`,
`vcruntime140_1.dll`); ship those too or build with `-DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded`.

The `/D__FMA__ /D__F16C__` that older notes in this file insisted on are **not** what enables the fast
path: under the Visual Studio generator those `CMAKE_C_FLAGS` defines reach no `ggml-cpu` compile line
(verified against all 73 `CL.command.1.tlog` files of `build-ptq1`), and `ggml-cpu-impl.h` defines both
macros itself for MSVC + AVX2, before `ptq1-fast.inc` is included. `PTQ1A_FORCE_MADD` is likewise
inert unless `__AVXVNNI__` is defined, which an `/arch:AVX2` build never does. If `GGML_PTQ1_FAST=7`
ever measures like `FAST=0`, check the guard in `ptq1-avx2.inc` and the include order — do not assume a
missing `/D`.

The shipped set is 9 files, 14.5 MiB: `llama-server.exe`, `llama-server-impl.dll`, `llama-common.dll`,
`llama.dll`, `ggml.dll`, `ggml-base.dll`, `ggml-cpu.dll`, `mtmd.dll`, `vcomp140.dll`. `mtmd.dll` is
imported by `llama-server-impl.dll` and `vcomp140.dll` by `ggml-cpu.dll`/`ggml-base.dll`; missing either
one makes the exe exit with `0xC0000135` before it prints anything. The dev bundle in the psw repo
(`engine/win-x64-cpu/`) is this set plus `msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`, with the
flags and SHA256 in its `manifest.json`.

Build gotcha: piping MSBuild output into `Select-Object -First N` kills it mid-run and leaves stale
`.obj` locks — redirect to a file instead.

Sanity checks:

```powershell
& build-ptq1-vk\bin\Release\llama-bench.exe --version       # commit + MSVC version
& build-ptq1-vk\bin\Release\llama-bench.exe --list-devices  # Vulkan0/iGPU, Vulkan1/Arc
& build-ptq1\bin\Release\llama-bench.exe -m <4B-PTQ1_0.gguf> -p 64 -n 16 -r 1 -t 6 -ngl 0 -fa on
#   ≈ 88 pp / 24 tg on the laptop; with $env:GGML_PTQ1_FAST=0 ≈ 21 / 15
```

---

## 4. CPU throughput (`llama-bench -p 512 -n 64 -fa on`)

### 4.1 Dev laptop, `-t 6 -C 0x555 --cpu-strict 1`, Vulkan-OFF build

| model | quant | pp512 | tg64 | source |
|---|---|---|---|---|
| Bonsai-2-4B | PTQ1_0, `FAST=7` | **83.3** (80.4–86.2) | 23.4 | 2026-12-01, 2 pinned arms |
| Bonsai-2-4B | PTQ1_0, `FAST=0` | 21.41 | 14.72 | 2026-12-01 |
| Qwen3.5-4B | Q4_K_M | 90.15 ± 2.95 | 15.24 ± 0.12 | 2026-12-01 |
| Bonsai-2-4B PQ2_0-MTP | stock | 36.27 ± 0.09 | 19.52 ± 0.30 | 2026-12-01 |
| Bonsai-2-4B PQ2_0-MTP | `+PQ2_REPACK_AVX2` | **51.37 ± 0.05** | **24.05 ± 0.27** | 2026-12-01 |
| Bonsai-2-9B | PTQ1_0, `FAST=7` | **43.77 ± 0.06** | 14.15 ± 0.03 | 2026-12-01 |
| Bonsai-2-9B | PTQ1_0, `FAST=0` | 11.30 ± 0.18 | 8.08 ± 0.40 | 2026-12-01 |
| Bonsai-2-9B PQ2_0-MTP | stock | 19.45 ± 0.03 | 11.65 ± 0.16 | 2026-12-01 |
| Bonsai-2-9B PQ2_0-MTP | `+PQ2_REPACK_AVX2` | **27.70 ± 0.01** | **14.54 ± 0.10** | 2026-12-01 |
| Ornith-1.5-9B | Q4_K_M | 40.67 ± 0.94 | 6.95 ± 0.46 | 2026-11-30, unpinned `-r 2` |
| Nemotron-E4B | Q4_K_M ¹ | 69.69 ± 0.31 | 13.00 ± 0.12 | 2026-11-30, unpinned `-r 2` |
| Bonsai-2.5-27B | PTQ1_0-mtp | 13.04 ± 0.18 | 4.75 ± 0.06 | 2026-11-30, unpinned `-r 2` |

¹ Nemotron's size/speed is dominated by a 3.49 B `Q8_0` per-layer-embedding table that is *not* read per
token; treat it as "7.5 B of file, ~4 B of active work".

The 27B row was not re-run on the dev laptop: 20–40 s of repack per process start, and it is outside
the question this report answers. It was run on the second laptop (§4.3), where the repack costs 3.5 s.

### 4.2 Workstation (Ryzen 9 5900X), `-t 12`, Vulkan-OFF build — indicative only

Two sessions on that machine, and they do not agree with each other. Recorded as they were taken:

| model | arm | pp512 | decode | session |
|---|---|---|---|---|
| Bonsai-2-4B | PTQ1_0 `FAST=7` | 285 | 25.2 | A |
| Bonsai-2-4B PQ2_0-MTP | stock | 279 | 22.6 | A |
| Bonsai-2-9B | PTQ1_0 `FAST=7` | 196 | 16.5 | A |
| Bonsai-2-9B PQ2_0-MTP | stock | 188 | 14.8 | A |
| Bonsai-2-9B PQ2_0-MTP | stock → `+PQ2_REPACK_AVX2` | 42.6 → **58.1** (+36 %) | — | B |
| Bonsai-2-4B PQ2_0-MTP | stock → `+PQ2_REPACK_AVX2` | — | 29.62 → 30.23 (+2 %) ⁴ | B |
| Bonsai-2-9B PQ2_0-MTP | stock → `+PQ2_REPACK_AVX2` | — | 18.03 → 18.22 (+1 %) ⁴ | B |

⁴ session A decode is `tg64`; session B's hook A/B was taken at `tg128`. Read those two rows as ratios
only — no cross-session comparison of their absolute values.

The two sessions disagree by **4.4×** on the same stock 9B PQ2_0 prefill (188 vs 42.6). Cross-check
against the laptop, which reproduces its own PQ2_0 numbers to 2 % across sessions:

| quantity | laptop (6 P-cores) | ×2 for 12 cores | 5900X session B | 5900X session A |
|---|---|---|---|---|
| 9B PQ2_0 stock pp512 | 19.45 | 38.9 | **42.6** | 188 (9.7× laptop) |
| 9B PQ2_0 `+repack` pp512 | 27.70 | 55.4 | **58.1** | — |
| 4B PQ2_0 `+repack` tg64 | 24.05 | 48.1 | (30.23 at tg128) | — |

Session B lands within 10 % of the laptop scaled by core count; session A does not, on any reading of
the hardware. **Only session B's ratios are used in this report** (the +36 % prefill of the opt-in path,
and the CPU MTP numbers below). Session A's absolutes are retained for the record and are not used to
conclude anything.

CPU MTP, same machine, session B, `llama-cli` 128 tokens, `--spec-type draft-mtp --spec-draft-n-max 2`:
9B 14.4 → **22.6 t/s** (+57 %), 4B 22.7 → **27.9 t/s** (+23 %). Reproduced on the second laptop at a much
smaller size of gain (§4.3).

### 4.3 Second laptop (Ryzen 5 6600H), `-t 12`, Vulkan-OFF build

One session, 2026-12-02, `-r 3`, matched DDR5-4800, nothing else running. Same build and flags as §4.1
(MSVC 19.37).

| model | quant / arm | pp512 | tg64 |
|---|---|---|---|
| Bonsai-2-4B | PTQ1_0, `FAST=0` | 26.43 ± 0.08 | 15.84 ± 0.06 |
| Bonsai-2-4B | PTQ1_0, `FAST=7` | 81.10 ± 0.10 | 23.90 ± 0.11 |
| Bonsai-2-4B PQ2_0-MTP | stock | 35.47 ± 0.62 | 19.84 ± 0.24 |
| Bonsai-2-4B PQ2_0-MTP | `+PQ2_REPACK_AVX2` | **50.10 ± 0.18** | **26.49 ± 0.07** |
| Bonsai-2-9B | PTQ1_0, `FAST=0` | 13.75 ± 0.17 | 9.52 ± 0.19 |
| Bonsai-2-9B | PTQ1_0, `FAST=7` | 43.35 ± 0.10 | 15.03 ± 0.07 |
| Bonsai-2-9B PQ2_0-MTP | stock | 15.46 ± 0.01 | 13.07 ± 0.45 |
| Bonsai-2-9B PQ2_0-MTP | `+PQ2_REPACK_AVX2` | **20.68 ± 0.11** | **15.88 ± 0.03** |
| Bonsai-2.5-27B | PTQ1_0-mtp, `FAST=7` | 12.48 ± 0.13 | 4.99 ± 0.11 |
| Bonsai-2.5-27B | PTQ1_0-mtp, `FAST=0` ¹ | 3.96 | 3.19 |

¹ short protocol, `-p 128 -n 32 -r 1`. At that protocol the fast arm is 13.36 / 5.08, so the ratios are
3.37× prefill and 1.59× decode.

What the second machine adds:

- **Threads work differently.** `-t 12` is right here: the 4B fast arm at `-t 6` is 62.19 ± 0.98 /
  21.50 ± 0.15, i.e. 23 % less prefill and 10 % less decode. The workstation note that prefill ignores
  `-t` does not reproduce.
- **The PTQ1_0 result is a kernel effect, not a machine effect.** The fork's own kernel is *faster* here
  than on the dev laptop (26.43 vs 21.41 at 4B, 13.75 vs 11.30 at 9B), yet the openset kernel lands in
  the same place (81.10 vs 83.3, 43.35 vs 43.77). Both laptops have 6 physical cores; the delta between
  them is memory layout, not core count.
- **The opt-in PQ2_0 path reproduces within a few points:** +41 % prefill at 4B (vs +42 %), +34 %/21 % at
  9B (vs +42 %/+25 %). Decode gains are larger here (33 % at 4B) than on the 5900X (2 %), so decode on
  this CPU is not yet at the bandwidth wall the way it is on the 5900X.
- **CPU MTP, same method as §4.2** (`llama-cli`, 128 tokens, `--temp 0`, two runs per arm): 4B 17.9 /
  18.4 → 20.7 / **22.1 t/s** (+16…20 %), 9B 11.7 / 12.3 → 12.5 / **13.5 t/s** (+7…10 %). That is far
  below the 5900X's +23 %/+57 %, and it does not flip the format choice: with MTP, PQ2_0 still trails
  PTQ1_0 here (22.1 vs 23.90 at 4B, 13.5 vs 15.03 at 9B).
- **Repack cost** (`FAST=7` minus `FAST=0` wall clock of `-p 1 -n 1 -r 1`): 0.65 s (4B), 1.2 s (9B),
  3.5 s (27B). The 20–40 s figure recorded for the 27B on the dev laptop was not reproduced.

### 4.4 What the CPU numbers say

- **The PTQ1_0 kernels are the biggest single CPU win available, and they are real:** 4.0×/1.6× (4B),
  3.9×/1.8× (9B) over the fork's own kernel on the dev laptop, and 3.1×/1.5× (4B), 3.2×/1.6× (9B),
  3.4×/1.6× (27B) on the second laptop. The ratio differs because the *stock* kernel differs (the second
  laptop's stock path is ~22 % faster); the openset kernel itself lands within 3 % on both machines.
- **PQ2_0 is not "stuck on a slow path".** Stock PQ2_0 reaches 314 GFLOP/s (4B) and 358 (9B) prefill,
  and the fork's tiled GEMM accounts for 15 % of that. It is slower than PTQ1_0 because PTQ1_0's
  openset kernel is 4× better than PTQ1_0's own stock path — a comparison of two different kernels, not
  of two formats.
- **The opt-in AVX2 PQ2_0 path closes most of the gap at 4B:** 51.37 pp / 24.05 tg vs PTQ1_0's
  83.3 / 23.4 — still 1.6× behind on prefill, but *ahead* on decode at 1.2× the bytes, with an MTP head.
- Formats at equal size therefore no longer decide the CPU question; whether CPU MTP delivers its
  +23…+57 % does (§4.2 and §4.3 are the only evidence that it does, and both are single-session).
  On the second laptop the answer is "not enough" (§4.3); on the 5900X it is "yes". The dev laptop has
  no CPU MTP measurement at all.

### 4.5 Head-to-head: PTQ1_0 vs PQ2_0-MTP on CPU (second laptop, one session)

The two formats are the same base model. Decode is `llama-cli`, 128 tokens, `--temp 0`, `-t 12`, two runs
each; PQ2_0 rows use `--spec-type draft-mtp --spec-draft-n-max 2`.

| arm | 4B pp512 | 4B decode | 9B pp512 | 9B decode |
|---|---|---|---|---|
| PTQ1_0, `FAST=7` (`llama-bench`) | 81.1 | 23.90 | 43.4 | 15.03 |
| PTQ1_0, `FAST=7` (`llama-cli`) | — | 24.2–24.6 | — | 15.2 |
| PQ2_0 stock + MTP | — | 23.7–23.8 | — | 13.6–13.7 |
| PQ2_0 `+PQ2_REPACK_AVX2` + MTP | — | 23.8–24.3 | — | 13.3–13.7 |
| PQ2_0 `+PQ2_REPACK_AVX2`, no spec (`llama-bench`) | 50.1 | 26.49 | 20.7 | 15.88 |

- **Prefill: PTQ1_0 by 1.6× (4B) and 2.1× (9B).** Unaffected by MTP.
- **Decode: a wash at 4B, PTQ1_0 ahead at 9B.** MTP does not rescue PQ2_0 on a 6-core CPU, and the opt-in
  repack adds nothing on top of it (24.0 vs 23.75 at 4B; 13.5 vs 13.65 at 9B): spec decoding already
  touches those weights through the batched verify, so the m = 1 gemv stops being the hot path.
- **`GGML_OPENMP=OFF` breaks MTP, not plain decoding:** the same 4B PQ2_0 + MTP arm runs 23.5–23.7 t/s with
  OpenMP on and 2.8 t/s with it off, while PTQ1_0 decode is unchanged (24.8–25.1 vs 24.2–24.4 at `tg128`).
  Build the engine with OpenMP on.
- **No quality A/B between the formats exists.** 2.13 bpw plus a Q8_0 head vs 1.75 bpw ternary is a
  hypothesis about quality, not a measurement, and PQ2_0 costs 33 % more bytes at 4B.

For a CPU-only bundle this makes **PTQ1_0** the default: faster prefill everywhere, equal or better decode
on both laptops, no spec head, no runtime env var, smaller file. PQ2_0-MTP stays the arm of choice where a
head pays — the Arc (+80 % decode, §6) and, pending a re-measure with the same prompt and temperature, the
12-core desktop.

---

## 5. GPU throughput (Arc A550M, `build-ptq1-vk`, `-ngl 99 -dev Vulkan1 -t 6`)

| model | quant | prefill | decode | prefill GFLOP/s | decode GiB/s |
|---|---|---|---|---|---|
| Bonsai-2-4B | PTQ1_0 | 217.01 ± 0.40 | 60.15 ± 0.42 | 1 826 | 52.6 |
| Qwen3.5-4B | Q4_K_M | **590.35 ± 1.95** | 33.81 ± 0.09 | **4 966** | 85.9 |
| Bonsai-2-4B PQ2_0-MTP | PQ2_0 | 263.12 ± 0.12 | 40.91 ± 0.11 | 2 276 | 48.7 |
| Bonsai-2-9B | PTQ1_0 | 113.79 ± 0.19 | 43.93 ± 0.27 | 2 037 | 81.3 |
| Bonsai-2-9B PQ2_0-MTP | PQ2_0 | 140.57 ± 0.17 | 26.48 ± 0.00 | 2 586 | 65.9 |
| Ornith-1.5-9B | Q4_K_M | **375.33 ± 0.19** | 20.41 ± 0.02 | **6 904** | 109.6 |
| Nemotron-E4B | Q4_K_M ¹ | 627.34 ± 2.51 | 29.73 ± 0.02 | 9 432 | 170.6 |
| Bonsai-2.5-27B | PTQ1_0-mtp | 32.34 ± 0.07 | 13.87 ± 0.04 | 1 767 | 80.3 |

¹ not comparable, see §4.1.

### 5.1 GPU/CPU scaling (laptop CPU numbers from §4.1)

| model | prefill ratio Arc/CPU | decode ratio Arc/CPU |
|---|---|---|
| 4B PTQ1_0 | 2.6× | 2.6× |
| Qwen3.5-4B Q4_K_M | 6.5× | 2.2× |
| 4B PQ2_0, stock CPU | 7.3× | 2.1× |
| 4B PQ2_0, `+repack` CPU | 5.1× | 1.7× |
| 9B PTQ1_0 | 2.6× | 3.1× |
| 9B PQ2_0, stock CPU | 7.2× | 2.3× |
| 9B PQ2_0, `+repack` CPU | 5.1× | 1.8× |
| Ornith-1.5-9B Q4_K_M | 9.2× | 2.9× |
| Nemotron-E4B Q4_K_M | 9.0× | 2.3× |
| Bonsai-2.5-27B PTQ1_0-mtp | 2.5× | 2.9× |

Read this correctly: the ratio moves when *either* side moves. PTQ1_0's 2.5–2.6× is not a statement
about the GPU alone — the CPU side is exceptionally fast because of the openset kernel. PQ2_0 shows
7.2–7.3× against *stock* CPU code and 5.1× against the opt-in path. The largest ratios (8.5–9.2×) belong
to the Q4_K models, where both sides are mature.

---

## 6. Speculative decoding (Arc, `llama-cli`, 128 tokens, `--temp 0`, 2 repeats each)

Fixed ~30-token prompt, thinking on, `-ngl 99 -dev Vulkan1 -fa on`. Method validated against §5: no-spec
gen t/s reproduces `tg64` within 3 % (40.2 vs 40.9, 26.3 vs 26.5, 13.8 vs 13.87, 20.3 vs 20.4).

| model | spec | gen t/s, 2 runs | gain |
|---|---|---|---|
| Bonsai-2.5-27B PTQ1_0-mtp | off | 13.7 / 13.7 | — |
| | `draft-mtp --spec-draft-n-max 2` | **21.6 / 21.5** | **+57 %** |
| Ornith-1.5-9B Q4_K_M | off | 20.1 / 20.1 | — |
| | `draft-mtp --spec-draft-n-max 2` | **27.4 / 31.0** | **+36…54 %** |
| Bonsai-2-4B PQ2_0-MTP-Q8_0 | off | 40.1 / 40.3 | — |
| | `draft-mtp --spec-draft-n-max 2` | **72.7 / 72.6** | **+80 %** |
| Bonsai-2-9B PQ2_0-MTP-Q8_0 | off | 26.3 / 26.3 | — |
| | `draft-mtp --spec-draft-n-max 2` | **44.8 / 48.3** | **+70…84 %** |
| Nemotron-3.5-E4B Q4_K_M | off | 29.4 / 29.3 | — |
| | `+DFlash sidecar` (`-md … -ngld 99 --spec-type draft-dflash`) | **53.7 / 56.0** | **+83 %** |

`n-max` sweep (single run per point, same prompt) — the draft length matters more than anything else:

| model | n-max 1 | n-max 2 | n-max 3 (default) | n-max 4 | n-max 6 |
|---|---|---|---|---|---|
| 27B PTQ1_0-mtp | 20.6 | **20.7** | 14.4 | 15.1 | 8.9 |
| Ornith-1.5-9B Q4_K_M | 30.8 | **33.0** | 18.2 | 7.3 | 16.5 |

**Use `--spec-draft-n-max 2` wherever MTP exists.** The fork's default (3) leaves 30–45 % of the gain on
the table, and ≥4 actively hurts. The Hub card suggests 2 for Bonsai as well, so this is a default-value
fix, not a discovery.

Caveat for DFlash: the Nemotron row was measured with the default `n_max = 3` (confirmed in the server
log: `draft-dflash … - n_max=3, n_min=0, p_min=0.00`); the sweep was only run for `draft-mtp`, so DFlash
may have more headroom.

Server logs also give the acceptance rates behind the gains (from the real-prompt runs, §7):

| model | spec | draft acceptance | mean accepted len |
|---|---|---|---|
| Bonsai-2-4B PQ2_0-MTP | `draft-mtp`, n_max 2 | 0.475 / 0.572 / 0.656 | 1.95 → 2.31 |
| Bonsai-2-9B PQ2_0-MTP | `draft-mtp`, n_max 2 | 0.567 / 0.636 / 0.679 | 2.13 → 2.36 |
| Bonsai-2.5-27B PTQ1_0-mtp | `draft-mtp`, n_max 2 | 0.603 / 0.686 / 0.762 | 2.21 → 2.52 |
| Ornith-1.5-9B Q4_K_M | `draft-mtp`, n_max 2 | 0.647 / 0.619 | 2.29 / 2.24 |
| Nemotron E4B | `draft-dflash`, n_max 3 | 0.550 / 0.589 / 0.639 | 2.65 → 2.92 |

Acceptance rises through a conversation (first prompt lowest, later prompts highest). Logged but unused:
`MTP chained drafts off: off by default (LLAMA_MTP_CHAIN=1 turns it on)` — every number above has
chaining disabled. The DFlash run prints `E llama_init_from_model: … dflash requires ctx_other to be set`
(an artefact of the memory-fitting probe; init succeeds and the gain is real, repeated twice).

---

## 7. Real prompts (thinking **on**, 3 prompts, Arc, `-c 4096`, seed 42, temp 1.0/top_p 0.95/top_k 20/presence 1.0)

`util/bench` with psw's real system prompt and `ParseResponse`; `first` = first streamed token,
`</cmd>` = time until the command is runnable (what the user waits). Servers ran with
`--spec-type draft-mtp --spec-draft-n-max 2` or `--spec-type draft-dflash` where applicable.

Two notes: (a) prompt prefill is only **~105 tokens** (`prompt_n` in the JSONL), so these numbers are
decode-dominated; (b) `first_token_sec` counts the first **content** delta, and these templates emit
reasoning on a separate channel — so `first` is effectively "after thinking finished" and lands just
before `</cmd>`. It is not the prefill time.

| model (server config) | first | `</cmd>` | total | tokens | gen t/s | correct |
|---|---|---|---|---|---|---|
| Bonsai-2-4B PTQ1_0 | 6.59 s | **7.57 s** | 8.07 s | 408 | 59 | **1/3** |
| Bonsai-2-4B PQ2_0-MTP +MTP | 8.61 s | 9.27 s | 9.81 s | 439 | 50–64 | **2/3** |
| Qwen3.5-4B Q4_K_M | 15.66 s | 16.93 s | 17.97 s | 553 | 32.7–33.0 | **1/3** |
| Bonsai-2-9B PTQ1_0 | 13.02 s | 15.44 s | 16.15 s | 609 | 42.3–42.9 | **1/3** |
| Bonsai-2-9B PQ2_0-MTP +MTP | 11.86 s | **14.07 s** | 14.79 s | 559 | 40.5–45.6 | **0/3** |
| Ornith-1.5-9B Q4_K_M +MTP | 17.09 s | 19.06 s | 20.63 s | 597 | 29.8–30.7 | **2/3** |
| Nemotron-3.5-E4B Q4_K_M +DFlash | 14.32 s | 15.64 s | 16.30 s | 667 | 44.3–52.4 | **3/3** |
| Bonsai-2.5-27B PTQ1_0-mtp +MTP | 14.48 s ² | 15.51 s ² | 60.36 s ² | 990 | 17.8–21.8 | **2/2** ³ |

² mean is skewed by prompt 1, which ran to the harness's 2048-token `max_tokens` cap (129.5 s) without
emitting `</command>`. The other two prompts: first 30.8 / 12.6 s, `</cmd>` 32.8 / 13.7 s.
³ Scored on the two prompts that completed; the third was cut off by the harness cap, not by the model.

Real-prompt decode confirms §5 and §6 on actual psw content: 27B 17.8–21.8 t/s (bench 13.87 without
spec), Ornith 29.8–30.7 (20.41), Nemotron 44.3–52.4 (29.73), 9B-PQ2_0 40.5–45.6 (26.48), 4B-PQ2_0
49.8–63.9 (40.91). PTQ1_0 models without a head (4B 59.3–59.5, 9B 42.3–42.9) match their no-spec bench
numbers, as expected.

### 7.1 VRAM accounting — did anything spill to CPU?

**Not proven from logs, but the arithmetic and the scaling ratios say no meaningful spill** — stated
plainly because it is a legitimate challenge to `-ngl 99` on an 8 GB card.

Used: `-ngl 99 -dev Vulkan1`, default f16 KV (`-ctk`/`-ctv` unset), `-c 4096`, `kv_unified=true`,
`n_slots=4`; draft KV also default f16. Vulkan heap at detection: 8098 MiB total, 7328 MiB free.

| model | weights | + drafter | KV, f16 @ 4096 tok | headroom vs 7328 MiB |
|---|---|---|---|---|
| Bonsai-2-4B PTQ1_0 | 895 MiB | — | ~16 MiB | ≈ 6.3 GiB |
| Bonsai-2-4B PQ2_0-MTP | 1.18 GiB | in-file | ~16 MiB | ≈ 5.9 GiB |
| Bonsai-2-9B PTQ1_0 | 1.85 GiB | — | ~32 MiB | ≈ 5.2 GiB |
| Bonsai-2-9B PQ2_0-MTP | 2.48 GiB | in-file | ~32 MiB | ≈ 4.6 GiB |
| Ornith-1.5-9B Q4_K_M | 5.37 GiB | in-file | ~32 MiB | ≈ 1.7 GiB |
| Nemotron-3.5-E4B | 5.74 GiB | 0.74 GiB | ~32 MiB | **≈ 0.6 GiB** |
| Bonsai-2.5-27B PTQ1_0-mtp | 5.79 GiB | in-file | ~40 MiB | **≈ 1.3 GiB** |

KV math for qwen35: 2 × 4 kv-heads × 256 head-dim × 2 B = 4 KiB/token ⇒ 4096 unified tokens ≈ 16 MiB. KV
is *not* the pressure anywhere; at 27B and Nemotron it is weights plus compute/graph buffers at
`-ub 512`, and possibly the fixed recurrent state of the hybrid-attention layers (reported by the loader,
not captured).

Three reasons to believe nothing spilled:

1. **Device-local heaps on Intel Vulkan do not oversubscribe.** An allocation past the 8098 MiB heap
   fails loudly (`ggml_vulkan: failed to allocate …`); no such error appears in any of the eight runs.
2. **The GPU/CPU speed ratios are uniform** — 2.5–2.6× prefill and 2.6–3.1× decode for the PTQ1_0 rows,
   spanning 895 MiB to 5.79 GiB. A partial offload of even 10 layers would collapse the 27B ratio well
   below its smaller siblings; it is 2.5×/2.9×, i.e. in family.
3. `common_fit_params` aborted for the tight models (`W common_fit_params: failed to fit params to free
   device memory: n_gpu_layers already set by user to 99, abort`), so there was no quiet auto-fit:
   either the split was 99 layers as asked, or the load would have hard-failed.

What was not captured and should be in a re-run: llama.cpp's loader report (`load_tensors: offloaded N/M
layers to GPU`, `Vulkan1 model buffer size = … MiB`, compute/graph buffer sizes). Stdout went to a
`.log` that stayed 0 bytes (buffered, lost when the server was killed); stderr only carried `srv`/`slot`
lines. For a future run: `-lv 4` and `*>&1 | Tee-Object server.log`, or `--fit-target` with a margin
instead of a blanket `-ngl 99`.

On settings: **q8_0 KV + q4_0 draft KV only lowers pressure** (≈ 10–20 MiB at 4k ctx), so nothing here
argues against them — but they are not what makes these models fit. The levers on the tight models are
`-c`, `-ub` and the drafter's placement (`-ngld 0` if a drafter must live on CPU).

---

## 8. Prompt-by-prompt correctness (judged by hand; 23 of 24 commands)

Mechanical layer first: `util/validate.ps1` (PS parser + cmdlet/parameter existence) — 8 of 24 flagged.
Then semantics, checked against real objects on this machine (`PSIsDirectory` does not exist on
`DirectoryInfo`, `PSIsContainer` does; `FileInfo` has no `Size`, it is `Length`; `Process` does have the
`WS` alias; `Sort-Object {{...}}`, `100MB` literals and `Select-Object -First 5 Name, @{{...}}` all parse
*and execute* identically on PS 5.1 and PS 7).

| model | prompt | command (verbatim) | verdict |
|---|---|---|---|
| 4B PTQ1_0 | ps-sort-subdirs | `Get-ChildItem \| Where-Object { $_.PSIsDirectory } \| Select-Object Name, @{N='Size (MB)'; E={[math]::Round($_.Length / 1MB, 2)}} \| Sort-Object Size -Descending` | **FAIL** — `PSIsDirectory` does not exist (→ empty output), `.Length` on a directory is null, and `Sort-Object Size` does not match the property `Size (MB)` |
| | ps-big-files | `Get-ChildItem -File -Recurse \| Where-Object { $_.Length -gt 1024 * 1024 * 100 } \| Where-Object { (Get-Date) -lt $_.LastWriteTime -and (Get-Date) -gt $_.LastWriteTime.AddDays(-7) }` | **FAIL** — inverted comparison: `now < mtime AND now > mtime−7d` is unsatisfiable for past files |
| | ps-top-mem | `Get-Process \| Sort-Object { $_.WorkingSet64 } -Descending \| Select-Object -First 5` | PASS |
| 4B PQ2_0+MTP | ps-sort-subdirs | `Get-ChildItem -Directory \| Get-Item -Path $_.FullName \| Select-Object FullName, Size, (Format-Number $_.Size).ToString("0:N1") \| Sort-Object Size -Descending \| Format-Table -AutoSize` | **FAIL** — `Format-Number` does not exist, `Size` is not a `DirectoryInfo` property, `$_` is not bound in a parameter position |
| | ps-big-files | `Get-ChildItem -File \| Where-Object { $_.Length -gt 104857600 -and $_.LastWriteTime -gt (Get-Date).AddDays(-7) }` | PASS |
| | ps-top-mem | `Get-Process \| Sort-Object WorkingSet -Descending \| Select-Object -First 5` | PASS |
| Qwen3.5-4B Q4_K_M | ps-sort-subdirs | `Get-ChildItem -Directory \| Sort-Object @{N="Size (MB)"; E={(("{0:N2} MB" -f ($_ / 1MB)))}} -Descending \| Format-Table -AutoSize` | **FAIL** — sorts `DirectoryInfo` objects by dividing the object by `1MB`; no size is ever computed |
| | ps-big-files | `Get-ChildItem \| Where-Object { $_.Size -gt 100MB -and $_.LastWriteTime -gt $(Get-Date -DayOffset -7) }` | **FAIL** — `.Size` is not a `FileInfo` property; `Get-Date` has no `-DayOffset` |
| | ps-top-mem | `Get-Process \| Sort-Object WorkingSet64 -Descending \| Select-Object -First 5` | PASS |
| 9B PTQ1_0 | ps-sort-subdirs | `… \| Sort-Object {$_.Size} -Descending \| ForEach-Object { … $unit = if ($size -lt 1KB) {"B"} elseif … }` | **FAIL** — syntax error (`Unexpected token '}'`), plus `$_.Size` on a directory |
| | ps-big-files | `Get-ChildItem -Recurse \| Where-Object { $_.Length -gt 104857600 -and $_.LastWriteTime -ge (Get-Date).AddDays(-7) }` | PASS |
| | ps-top-mem | `Get-Process \| Sort-Object @{Expression = '{0}'.WorkingSet}; {Expression = '{0}'.PrivateWorkingSet}; -Descending \| Select-Object -First 5 -Property Name, Id, @{…}}` | **FAIL** — syntax error, unbalanced braces, `'{0}'.WorkingSet` |
| 9B PQ2_0+MTP | ps-sort-subdirs | `… Sort-Object @{Expression={ if($_.PSChildName.Length -lt 1024){…}}} … switch($_.PSChildName.Length){ if(…) {1024;} … }` | **FAIL** — syntax error; also uses *name length* as if it were size |
| | ps-big-files | `Get-ChildItem -Recurse -Filter *.txt \| Where-Object { $_.Length -gt 104857600 -and $_.LastWriteTime -gt (Get-Date).AddDays(-7) }` | **FAIL** — silently narrowed to `*.txt`; request was any file |
| | ps-top-mem | `Get-Process \| Sort-Object WorkingSet -Descending \| Select-Object -First 5 \| Format-Table -Id, ProcessName, WorkingSet -AutoSize` | **FAIL** — `Format-Table` has no `-Id` parameter |
| Ornith-1.5-9B+MTP | ps-sort-subdirs | `… $size = $_.Get_Child_Item().Sum({ $PSItem.Length }) … "{0:N1} MB {1}" -f (ConvertTo-String $_.Size), $_.Name` | **FAIL** — `ConvertTo-String` does not exist, `Get_Child_Item` is not a method |
| | ps-big-files | `Get-ChildItem -Recurse -File \| Where-Object { $_.Length -gt 100MB -and $_.LastWriteTime -ge (Get-Date).AddDays(-7) }` | PASS |
| | ps-top-mem | `Get-Process \| Sort-Object WorkingSet -Descending \| Select-Object -First 5 Name, @{N='MemoryMB';E={[math]::Round($_.WorkingSet/1MB,1)}} \| Format-Table -AutoSize` | PASS (verified: the comma-list binds to `-Property`) |
| Nemotron-E4B+DFlash | ps-sort-subdirs | `Get-ChildItem -Directory \| ForEach-Object { $size = (Get-ChildItem -Path $_.FullName -Recurse -File -ErrorAction SilentlyContinue \| Measure-Object -Property Length -Sum).Sum; [PSCustomObject]@{ Name = $_.Name; SizeBytes = $size; SizeHumanReadable = if ($size -ge 1GB) {"{0:N2} GB" -f ($size / 1GB)} … } } \| Sort-Object -Property SizeBytes -Descending \| Select-Object Name, SizeHumanReadable` | PASS (verified: statement-as-hashtable-value executes on both PS 5.1 and 7) |
| | ps-big-files | `Get-ChildItem -File -Recurse \| Where-Object { $_.Length -gt 100MB -and $_.LastWriteTime -ge (Get-Date).AddDays(-7) }` | PASS |
| | ps-top-mem | `Get-Process \| Sort-Object -Property WS -Descending \| Select-Object -First 5` | PASS (`WS` is a real `Process` alias) |
| 27B PTQ1_0+MTP | ps-sort-subdirs | *(none — cut off by the harness's 2048-token cap at 129.5 s)* | **NOT PROVEN** — truncated by `-max-tokens 2048`, not a model failure |
| | ps-big-files | `Get-ChildItem -Recurse \| Where-Object { $_.Length -gt 100MB -and $_.LastWriteTime -gt (Get-Date).AddDays(-7) }` | PASS |
| | ps-top-mem | `Get-Process \| Sort-Object WorkingSet -Descending \| Select-Object -First 5` | PASS |

Score (23 judged commands): Nemotron **3/3** · 4B-PQ2_0+MTP 2/3 · Ornith+MTP 2/3 · 27B+MTP **2/2**
(1 not proven) · 4B-PTQ1 1/3 · Qwen3.5-4B 1/3 · 9B-PTQ1 1/3 · 9B-PQ2_0+MTP 0/3.

**Read this as a hint, not a ranking**: 3 prompts per model is far too few (one flip = 33 %), the sample
is not balanced across families, and the legacy 13-prompt runs scored 9B at 9/13 and 4B at 1/3. The one
signal that survives the sample size: **failure classes are still exactly the three from
`TODO_local_bundle.md`** — invented identifiers (`PSIsDirectory`, `Format-Number`, `ConvertTo-String`,
`Get-Date -DayOffset`, `.Size` on files), inverted/misused comparisons, and mangled `Sort-Object`/`if`
syntax. Every failure is mechanically detectable by the Phase 1.1 validator, and none of them needed more
reasoning — the 9B spent 1209 tokens on a syntax error.

Two further observations:

- **Thinking on costs a lot at these speeds**: 15–35 s time-to-command on 4–9B models, with 400–1200
  thinking tokens. The 27B blew the token cap on a trivial prompt. Thinking-off remains the strongest
  latency lever, independent of model choice.
- **The best model here is not the biggest**: Nemotron-E4B, the only non-qwen35 architecture and the only
  3/3, also lands at 15.6 s to command — mid-pack for latency.

---

## 9. Why a 4B at 1.75 bpw feels slow

Short answer: (1) at decode it is *not* slow — it is the fastest thing on this box per model-size;
(2) prefill on the GPU is genuinely hobbled, because PTQ1_0 has no batched GEMM anywhere; (3) prefill is
nevertheless only 5–15 % of the wait for psw's 105-token prompt, so "feels slow" is mostly thinking
tokens at 20–60 t/s.

Derived from §2 + §4.1 + §5 (bytes = file size; GFLOP/s = 2 × params × pp512):

| model | eff. decode bandwidth CPU | prefill GFLOP/s CPU | eff. decode bandwidth Arc | prefill GFLOP/s Arc |
|---|---|---|---|---|
| 4B PTQ1_0 | 20.4 GiB/s | 701 | 52.6 GiB/s | 1 826 |
| Qwen3.5-4B Q4_K_M | **38.7 GiB/s** | 758 | **85.9 GiB/s** | **4 966** |
| 4B PQ2_0, stock | 23.2 GiB/s | 314 | 48.7 GiB/s | 2 276 |
| 4B PQ2_0, `+repack` | 28.6 GiB/s | 444 | 48.7 GiB/s | 2 276 |
| 9B PTQ1_0 | 26.2 GiB/s | 784 | 81.3 GiB/s | 2 037 |
| 9B PQ2_0, stock | 29.0 GiB/s | 358 | 65.9 GiB/s | 2 586 |
| 9B PQ2_0, `+repack` | 36.2 GiB/s | 510 | 65.9 GiB/s | 2 586 |
| Ornith-1.5-9B Q4_K_M | **37.3 GiB/s** | 748 | **109.6 GiB/s** | **6 904** |
| Bonsai-2.5-27B PTQ1_0-mtp | 27.5 GiB/s | 712 | 80.3 GiB/s | 1 767 |
| Nemotron-E4B Q4_K_M ¹ | (74.6) | (1 048) | (170.6) | (9 432) |

¹ not comparable, see §4.1.

1. **Decode on CPU**: the memory bus is the wall, and PTQ1_0 is the fastest thing per model-size —
   23.4 t/s vs 15.2 t/s for the *same* 4.21 B model in Q4_K_M. But PTQ1_0 reaches only 20.4 GiB/s where
   the mature Q4_K path reaches 38.7 GiB/s: **the PTQ1_0 decode kernel runs at ~53 % of the bandwidth
   efficiency the same CPU achieves with Q4_K**. PQ2_0 with the opt-in repack gets to 28.6 GiB/s, i.e.
   between the two. That gap is real but it is not what makes the model feel slow.
2. **Decode on Arc**: 60.15 t/s = 52.6 GiB/s for the 4B, 80.3 GiB/s for the 27B from the same shader — so
   the 4B is losing to per-token fixed cost (dispatch), not to bandwidth. The A550M has ~224 GB/s
   theoretical; nothing here is fixable by quantisation.
3. **Prefill on CPU is fine**: PTQ1_0 701 GFLOP/s vs Q4_K_M 758 at identical parameter count, i.e.
   **the PTQ1_0 prefill kernel is at parity with a mature int8 GEMM on the same 6 P-cores**. The ceiling
   is the laptop CPU (~1.6 TFLOP/s AVX2 int8), not the kernel. PQ2_0 is the one that is behind (314
   stock, 445 with the opt-in repack) — it is decoding 2-bit fields where PTQ1_0 decodes base-3 trits with
   a kernel tuned for it.
4. **Prefill on Arc is where PTQ1_0 is genuinely broken**: 217 t/s vs **590 t/s** for the same 4.21 B
   shape in Q4_K_M, and 114 vs 375 for the 9B shape. `ggml/src/ggml-vulkan/vulkan-shaders/` contains
   `dequant_ptq1_0.comp`, `mul_mat_vec_ptq1_0.comp`, `mul_mat_vecq_ptq1_0.comp` — **mat-vec only, no
   `mul_mm`/batched GEMM pipeline** (Q4_K/Q2_0 have one). `ggml_vk_should_use_mmvq()` routes PTQ1_0 to
   the mat-vec shader for *all* batch sizes when `int dot` is present (which it is on this Xe1 part), so
   prefill is a batched mat-vec: 217/60.2 = 3.6× pp/tg, against 590/33.8 = 17.5× for Q4_K_M. The same
   shape of defect exists on the CPU side — `ptq1-fast.inc` decodes weights once per `PTQ1F_COLS = 8`
   tokens, so `pp512` walks the weights 64 times — but there the CPU is the binding constraint anyway.
5. **The 4B is hit hardest** because it has the least arithmetic per byte. At 27B the GPU still reaches
   80 GiB/s decode and the prefill deficit is diluted by size; at 4B, per-token overhead dominates and
   the missing GEMM is in plain view.

### 9.1 The prefill fix is real but is not today's latency — thinking is

A batched PTQ1_0 GEMM (Vulkan `mul_mm`-style pipeline; CPU with a K-tiled multi-token path that decodes
weights once for the whole 512-token batch) would move Arc prefill from ~217 toward the Q4_K_M
neighbourhood of ~590 t/s for the 4B shape.

**But it would not fix today's latency**, and the numbers say so plainly: `util/bench` reports
`prompt_n ≈ 105` for every run (the psw system prompt in `internal/prompt/system.go` is ~350 chars), so
prefill is 105/217 ≈ 0.5 s on the 4B/Arc and 0.9 s on the 9B/Arc out of a 5–20 s wait — 5–15 %.
Decomposing the 4B/Arc `ps-big-files` run (first token 3.54 s, `</cmd>` 4.90 s, 280 tokens at 59.5 t/s
≈ 4.7 s of decoding): **~0.5 s prefill, ~3 s thinking, ~1.5 s command+explanation**. Thinking tokens are
50–70 % of the wait. A 2.7× prefill gain is therefore worth ~0.3 s today; MTP (+80 %) is worth ~2 s.

The GEMM becomes the dominant term only when prompts get long — i.e. in the PLAN Phase 2 harness, where
an environment block, `list_commands` results and 1–2 repair round-trips push each request to 500–1500
prefill tokens. At 217 t/s that is 2.3–6.9 s; at 590 t/s it is 0.8–2.5 s. So: engine work worth doing
before Phase 2.5 scoring, not before Phase 0.1.

---

## 10. Quantisation choice, per backend

| backend | 4B | 9B |
|---|---|---|
| CPU, stock kernels | **PTQ1_0** (83.3 / 23.4) — PQ2_0 is 2.3× worse at prefill and at decode 19.5 vs 23.4 | **PTQ1_0** (43.8 / 14.2) |
| CPU, `GGML_PQ2_REPACK_AVX2=1`, no spec | PTQ1_0 still wins prefill (83.3 vs 51.4); **PQ2_0 wins decode** (24.05 vs 23.4) | PTQ1_0 wins prefill (43.8 vs 27.7); **PQ2_0 wins decode** (14.5 vs 14.2) |
| CPU, `+PQ2_REPACK_AVX2` with MTP (§4.5) | wash: PTQ1_0 24.2–24.6 vs PQ2_0 23.7–24.3 | **PTQ1_0** 15.2 vs 13.3–13.7 |
| Arc, no spec | PTQ1_0 (217 / 60.2) | PTQ1_0 (113.8 / 43.9) |
| Arc, with MTP | **PQ2_0-MTP** (263 / 72.7) beats PTQ1_0 by +21 % prefill / +21 % decode, at the cost of CPU-side throughput | **PQ2_0-MTP** (140.6 / 44.8–48.3) ≈ tie on decode, +24 % prefill |

So the *format* decision is now backend- and harness-shaped rather than one-format-fits-all:

- **CPU-only bundle, no spec:** PTQ1_0 — 1.6–2.3× the prefill of anything else at the same size.
- **CPU-only bundle, the v1 decision:** **PTQ1_0**, after the head-to-head in §4.5. A working MTP does not
  change that on a 6-core CPU (4B 23.7–24.3 vs 24.2–24.6, 9B 13.3–13.7 vs 15.2 t/s), it costs a runtime
  env var, a bigger file, and it collapses if the engine is built without OpenMP. The 5900X reading that
  made PQ2_0 look like the CPU winner (+23 %/+57 % MTP) is a single session, not reproduced, and its MTP
  runs did not use the same prompt/temperature as the head-to-head — treat it as open, not as evidence.
- **CPU-only bundle on the Ryzen 9 5900X:** with MTP that machine reaches 27.9 t/s (4B) and 22.6 (9B),
  against 25.2 and 16.5 for PTQ1_0 in §4.2. Indicative only: the PTQ1_0 rows and the MTP rows come from
  different sessions there, and only the ratios in that section are trusted.
- **GPU bundle:** PQ2_0-MTP wins outright (§6).

---

## 11. Open items

1. ~~**CPU MTP on the laptop**~~ — done on the second laptop (§4.3): MTP works and gains +16…20 % (4B),
   +7…10 % (9B), which does not flip §10 toward PQ2_0 there. Still missing: an explanation for the gap
   against the 5900X's +23 %/+57 %, and a laptop-class machine where MTP does flip the choice.
2. **A batched PTQ1_0 GEMM** — Vulkan `mul_mm` for PTQ1_0, and a CPU K-tiled multi-token path. Worth
   ~0.3 s per request today, 1.5–4.4 s per request once Phase 2 lengthens the prompts (§9.1).
3. **Thinking length** is the dominant latency term, not prefill: 50–70 % of the wait, 150–1200 tokens,
   and the 27B blew the 2048-token cap on a trivial prompt. Thinking on/off is the right next
   measurement and it is worth more than any engine change.
4. **`--spec-draft-n-max 2` as the shipped default** — the fork's default of 3 costs 30–45 % of the spec
   gain at 4B/9B (§6).
5. **AVX-VNNI variant of the PTQ1_0 kernel** (`/D__AVXVNNI__`, drop `PTQ1A_FORCE_MADD`): legal to test
   (the two dots are documented as identical), requires runtime dispatch before shipping, gain unmeasured.
   It is the one remaining PTQ1_0 item that could move the two laptops, both of which were measured with
   the `vpmaddubsw` dot.
6. **A DRAM/bandwidth reading on all three machines** — decode is bandwidth-bound everywhere, and the dev
   laptop's asymmetric 8+16 GB layout is an unquantified confound in any absolute comparison against the
   other two.
7. **Quality**: three prompts per model is not a model-selection instrument; the PLAN Phase 1.2 ≥35-task
   suite is, and none of the speed work changes that.

---

## 12. Artifacts

| path | content |
|---|---|
| `util/results/engine/rerun-2026-12-01.log` | 2026-12-01 session: every arm with its argv, env vars, binary path and timestamp; PTQ1_0 `FAST=0/7`, PQ2_0 stock / `PQ2_SGEMM=0` / `--repack 0` / `GGML_PQ2_REPACK_AVX2=1` |
| `util/results/engine/phase1-cpu.log` | 2026-11-30 raw `llama-bench -o md`, laptop CPU arm (unpinned) |
| `util/results/engine/phase2-arc.log` | same, Arc arm |
| `util/results/engine/phase3-spec.log`, `phase3b-nmax.log`, `phase3c-repeat.log`, `phase3d-nemotron.log` | spec A/B, n-max sweep, repeats |
| `util/results/engine/servers/*.log` | `llama-server` logs for every prompt run |
| `util/results/prompts/<label>.jsonl` | `util/bench` results: command, explanation, reasoning, timings |
| `util/ggufinfo.py` | GGUF header inspector used for §2 (no deps, no numpy) |
| workstation `bench-logs/`, `README_ptq1-avx2-windows.md` §7.1 | Ryzen 9 5900X sessions A/B, hook A/B, CPU MTP, PPL check |
| `psw engine/win-x64-cpu/manifest.json` | the vendored CPU engine: pinned SHA, build flags, per-file SHA256, runtime env |
| `D:\Source\psw\bench-logs\r6600h-session.log` | 2026-12-02 second-laptop session: every arm with its argv, env vars, binary path and timestamp |
| `D:\Source\psw\bench-logs\r6600h-<arm>.log` | one file per arm (`4b-ptq1-fast0`, `4b-pq2-repack`, `27b-ptq1-fast7`, `4b-pq2-mtp-r1`, …) |
| `D:\Source\psw\bench-logs\r6600h-run.ps1` | the runner that produced them (stages 1–4) |

Reproduce a CPU arm exactly as in §1.3:

```powershell
$b = "D:\Github\llama-prism\build-ptq1\bin\Release\llama-bench.exe"
& $b -m D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf `
     -p 512 -n 64 -r 3 -t 6 -ngl 0 -fa on -C 0x555 --cpu-strict 1 -o md
#   PTQ1_0: 83 t/s pp / 23.4 t/s tg  (with $env:GGML_PTQ1_FAST=0: 21.4 / 14.7)
#   swap -m to the PQ2_0-MTP file and set $env:GGML_PQ2_REPACK_AVX2=1 for 51.4 / 24.1 (4B)
```

## 13. Engine cold-start / model-load time (psw lifecycle input, 2026-12-03)

Purpose: decide psw's default engine lifecycle policy (resident-warm vs clean-exit per PLAN
§1.2 E2) on data — how much does paying the cold start on every invocation cost?

Machine: dev laptop (i7-12700H, 24 GB). Binary: vendored `engine/win-x64-cpu/llama-server.exe`
(`ptq1-cpu` @ `6e8cc2cea`), psw's exact start args: `-m <gguf> --jinja -c 4096 -np 1 --port 8137`
(engine auto thread count = 6).

Protocol: stopwatch from process spawn to first HTTP 200 on `/health` (250 ms poll) — i.e.
exactly what `psw` pays in `Engine.waitReady`, including server init, weight load and KV/threadpool
setup. Engine's own stderr logs: `%TEMP%\psw-load-4b-err.log`, `%TEMP%\psw-load-9b-err.log`
("model loaded" lands ~1 ms before "listening").

| model | file size | spawn→ready |
|---|---|---|
| Ternary-Bonsai-2-4B PTQ1_0 | 905.6 MB | **2.19 s** |
| Ternary-Bonsai-2-9B PTQ1_0 | 1905 MB | **4.10 s** |

The 1.87× time ratio tracks the 2.10× byte ratio — a bandwidth-bound load, no fixed overhead
surprise. Caveat: page-cache state is unverified (both models had been run on this machine
earlier and Windows keeps file pages in the standby list; flushing it needs admin). Even a fully
cold read is bounded by the NVMe sequential rate (~3 GB/s → <1 s extra for either file), so
expect the post-reboot numbers to be the same order of magnitude.

**Reading for psw (PLAN §1.2):** on this machine the cold-start tax is 2–4 s, not minutes —
so `kill_on_exit: true` (clean-exit, no RAM parked between sessions) costs only a few seconds per
first query, while `false` (resident-warm default) trades ~2–5 GB of RAM for skipping exactly
that. The TTL watchdog (`psw engine run --ttl`, PLAN E4) is what makes resident-warm safe in the
background. Edge laptop (slower CPU/disk) will re-measure in Phase 5 acceptance.
