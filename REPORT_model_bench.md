# REPORT: local model bench — CPU vs Arc A550M, PTQ1_0 vs Q4_K_M, MTP/DFlash

Measurement record for the "why is a 4B at ~1.75 bpw so slow" question and for the model ladder in
`PLAN_local_bundle.md`. Everything below was measured on this machine, sequentially (one process at a
time, no builds or downloads running). Raw logs and result files are listed in §9.

---

## 1. Machine setup

| item | value |
|---|---|
| CPU | 12th Gen Intel Core i7-12700H, 14C/20T (6 P-cores + 8 E-cores), **AVX2 + AVX-VNNI, no AVX-512** |
| RAM | 24 GB |
| GPU | Intel Arc A550M (Vulkan1, discrete, `rebar: 1`, `int dot: 1`, `matrix cores: none` = Xe1/DG2, **no DPAS**) |
| iGPU | Intel Iris Xe (Vulkan0, UMA) — detected, not used |
| OS | Windows 11 10.0.26300 |
| toolchain | MSVC 19.41.34120.0 (no clang-cl/LLVM), Vulkan SDK 1.4.3570, CMake 3.28.1 |
| CPU threads for all CPU runs | `-t 6` (P-cores only, project convention) |
| driver mode | Intel proprietary Windows Vulkan driver |

Consequence of the toolchain: the PTQ1 kernels build with `PTQ1A_FORCE_MADD` (no `vpdpbusd`), because
`vpdpbusd` is only emitted by a clang build. See §6.1 — this matters for the CPU prefill ceiling.

## 2. Engines used

| arm | binary | source | commit | notes |
|---|---|---|---|---|
| CPU | `D:\Github\llama-prism\build-ptq1\bin\Release` | `kapojko/llama.cpp` `ptq1-cpu` | `3e6e85f6f` | `43f31f4` + openset PTQ1 kernels (`36b99d75b`) + mul_mat hook (`3e6e85f6f`); `-DGGML_VULKAN=OFF`, `/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD` |
| Arc | `D:\Github\llama-prism\build-ptq1-vk\bin\Release` | same branch | `7a0be8774` | identical code + `-DGGML_VULKAN=ON`; `7a0be8774` is `3e6e85f6f` + a docs-only commit. One binary, both backends |
| (rejected) | `D:\Github\llama-prism\build` | fork `prism` | **`e3de71522`** | the pre-existing "Vulkan arm". Cannot load *any* model in this report: `git show e3de71522:src/llama-arch.cpp` has no `qwen35`, `gemma4` or `dflash`. Also has no PTQ1 CPU kernels |

`GGML_PTQ1_FAST` defaults to `7` (max); no env var was set. Verified live by the smoke test
(4B PTQ1_0: CPU `pp64 88.4 / tg16 23.7`; Arc `pp64 155.5 / tg16 60.0`) — with the patch off the same
model measures ~11/8.7.

**Consequence:** the Arc numbers in `TODO_local_bundle.md` (217/60, 114/43, 29/9.3 t/s) cannot have come
from the binary in `build\`. They are not reproducible from anything in the repo and should be treated as
unattributed until replaced — the numbers in §4 are the checked ones.

### 2.1 Build commands (replicable on another machine)

Prerequisites: git, CMake ≥ 3.28, **VS 2022 with the C++ workload** (MSVC 19.41 here), and for the
Vulkan arm a **Vulkan SDK** providing `glslc` (1.4.3570 here). No clang/LLVM is required — the kernels
have an MSVC path. `util/ggufinfo.py` is stdlib-only Python.

```powershell
git clone https://github.com/kapojko/llama.cpp D:\Github\llama-prism
cd D:\Github\llama-prism
git checkout ptq1-cpu   # 7a0be8774 = fork base 43f31f4 + PTQ1_0 kernels + mul_mat hook
```

**CPU arm** (the "CPU" column of §4 — commit `3e6e85f6f`):

```powershell
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build-ptq1 `
      -DGGML_VULKAN=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD" `
      "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build D:\Github\llama-prism\build-ptq1 --config Release -j 14
```

**CPU + Vulkan arm** (the "Arc" column of §4 — commit `7a0be8774`; the *only* difference is
`-DGGML_VULKAN=ON`):

```powershell
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build-ptq1-vk `
      -DGGML_VULKAN=ON -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD" `
      "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build D:\Github\llama-prism\build-ptq1-vk --config Release -j 14
```

Both invocations were re-read from the resulting `CMakeCache.txt` when writing this section, so the
flags above are the ones that actually produced the binaries: `BUILD_SHARED_LIBS=ON`,
`GGML_NATIVE=ON`, `GGML_OPENMP=ON`, `LLAMA_CURL=OFF`, `LLAMA_BUILD_TESTS=OFF`, generator
`Visual Studio 17 2022`, `CMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD`,
`CMAKE_CXX_FLAGS=/arch:AVX2`. (`GGML_NATIVE=ON` overrides the arch flags for ggml-cpu objects; that is
how the reference builds were made. For a portable binary on an older CPU, drop it and keep
`/arch:AVX2`.) The same recipe, with the reasoning behind each flag, is in
`D:\Github\llama-prism\TODO_ptq1-avx2-windows.md` §4.

`PTQ1A_FORCE_MADD` is needed because the kernels' `vpdpbusd` path is clang-only (see §6.1); the define
pins the `vpmaddubsw` variant deterministically.

Binaries land in `build-*/bin/Release/`. They are **shared-library builds**: `llama-server.exe` is a
~10 KB launcher and the work is in `ggml-cpu.dll` / `ggml-vulkan.dll` / `llama.dll` / `*-impl.dll`.
Copy the whole directory, never just the `.exe`. The Vulkan SDK's `glslc` is invoked at build time to
generate ~1 500 shader variants — that step is the bulk of the ~20 min Vulkan build.

Sanity checks:

```powershell
& build-ptq1-vk\bin\Release\llama-bench.exe --version        # commit hash + MSVC version
& build-ptq1-vk\bin\Release\llama-bench.exe --list-devices   # Vulkan0/iGPU, Vulkan1/Arc

# the PTQ1 fast path is ON by default (GGML_PTQ1_FAST=7); 30-second proof:
& build-ptq1\bin\Release\llama-bench.exe -m <4B-PTQ1_0.gguf> -p 64 -n 16 -r 1 -t 6 -ngl 0 -fa on
#   expect ~88 pp / ~24 tg on this CPU;  with $env:GGML_PTQ1_FAST=0 expect ~11 / ~8.7
```

## 3. Models

Inventory from `util/ggufinfo.py` (GGUF headers only, no inference):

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

### 3.1 Where the weights come from (Hugging Face)

All sources verified to exist at write time; the local `D:\Models\<owner>--<repo>` folders mirror these
repos.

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

Download with the layout used here, e.g.:

```powershell
hf download prism-ml/Ternary-Bonsai-2-4B-gguf --include "Ternary-Bonsai-2-4B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf"
```

The `prism-ml` repos ship a `SHA256SUMS` file — verify it after download; the others do not.

Drafters that exist but were **not** used in this report (listed so the gap is explicit):

| drafter | HF repo | note |
|---|---|---|
| Bonsai-2-4B DFlash2 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-4B-gguf | `Ternary-Bonsai-2-4B-DFlash2-BF16.gguf` (1.47 GiB), not downloaded; the 4B row uses MTP instead. Hub card: DFlash2 helps copy-heavy work and is slower than plain decoding on general chat |
| Bonsai-2-9B DFlash2 | https://huggingface.co/prism-ml/Ternary-Bonsai-2-9B-gguf | `Ternary-Bonsai-2-9B-DFlash2-Q8_0.gguf` (1.47 GiB), not downloaded |
| Ornith-1.5-9B DFlash | https://huggingface.co/aminya/Ornith-1.5-9B-DFlash-GGUF | `Ornith-1.5-9B-DFlash-Q4_K_M.gguf` (730 MB) … `-BF16.gguf` (2.47 GB); **not measured** — the Ornith row in §5 uses its in-file MTP head, so Ornith may still be leaving speed on the table |

No drafter exists for Qwen3.5-4B: the GGUF carries no `nextn_predict_layers` and
`unsloth/Qwen3.5-4B-GGUF` ships no drafter, so Qwen3.5-4B runs without speculative decoding in §4/§7.

Facts that shape the results:

- **PTQ1_0 and MTP are mutually exclusive for Bonsai 4B/9B.** The Hub MTP sidecar is a complete
  *PQ2_0* model with the head built in (`USAGE.md`: "its weights are identical to `…-PQ2_0.gguf`, plus
  the head"). There is no PTQ1_0+MTP file for 4B/9B and no head-graft tool in the fork
  (`llama-mtp-export` is a trajectory exporter). So "PTQ1_0 or MTP" is a real choice at 4B/9B;
  27B ships both.
- **PQ2_0 has no CPU fast path.** The openset kernels apply only to `GGML_TYPE_PTQ1_0`; PQ2_0 falls
  back to the stock decoder. Measured below: 3.2× slower prefill and 1.5× slower decode than PTQ1_0
  at the same parameter count on CPU.
- Nemotron's `Q8_0` 3.49 B tensor is a lookup table, not per-token weights — its effective bandwidth
  and GFLOP/s figures in §6 are therefore not comparable to the other rows and are marked as such.

## 4. Speed bench (llama-bench, `-p 512 -n 64 -r 2 -fa on`)

Prefill = `pp512` t/s, decode = `tg64` t/s. CPU arm `-ngl 0 -t 6`; Arc arm `-ngl 99 -dev Vulkan1 -t 6`.

| model | prefill CPU | decode CPU | prefill Arc | decode Arc | Arc/CPU prefill | Arc/CPU decode |
|---|---|---|---|---|---|---|
| Bonsai-2-4B PTQ1_0 | 115.53 ±0.28 | 29.03 ±0.19 | **217.01 ±0.40** | **60.15 ±0.42** | **1.9×** | 2.1× |
| Qwen3.5-4B Q4_K_M | 102.22 ±0.97 | 13.49 ±0.08 | **590.35 ±1.95** | 33.81 ±0.09 | **5.8×** | 2.5× |
| Bonsai-2-4B PQ2_0-MTP-Q8_0 | 35.85 ±0.44 | 19.69 ±0.03 | 263.12 ±0.12 | 40.91 ±0.11 | 7.3× | 2.1× |
| Bonsai-2-9B PTQ1_0 | 44.70 ±0.18 | 14.39 ±0.21 | **113.79 ±0.19** | **43.93 ±0.27** | **2.5×** | 3.1× |
| Bonsai-2-9B PQ2_0-MTP-Q8_0 | 19.08 ±0.02 | 11.82 ±0.03 | 140.57 ±0.17 | 26.48 ±0.00 | 7.4× | 2.2× |
| Ornith-1.5-9B Q4_K_M | 40.67 ±0.94 | 6.95 ±0.46 | **375.33 ±0.19** | 20.41 ±0.02 | **9.2×** | 2.9× |
| Nemotron-3.5-E4B Q4_K_M ¹ | 69.69 ±0.31 | 13.00 ±0.12 | 627.34 ±2.51 | 29.73 ±0.02 | 9.0× | 2.3× |
| Bonsai-2.5-27B PTQ1_0-mtp | 13.04 ±0.18 | 4.75 ±0.06 | **32.34 ±0.07** | **13.87 ±0.04** | **2.5×** | 2.9× |

¹ Nemotron's size/speed is dominated by a 3.49 B `Q8_0` per-layer-embedding table that is *not* read
per token; treat its absolute numbers as "7.5 B of file, ~4 B of active work". Its prefill is the
highest of the set for that reason.

**Bold** rows/columns are the answer to the question: for PTQ1_0 the GPU buys only **1.9–2.5× prefill**,
while every non-PTQ1 quantisation in the same harness buys **5.8–9.2×**. Decode scales the same
(2.1–3.1×) for all types.

## 5. Speculative decoding (llama-cli, 128 tokens, `--temp 0`, Arc, 2 repeats each)

Fixed ~30-token prompt, thinking on, `-ngl 99 -dev Vulkan1 -fa on`. Method validated against
§4: no-spec gen t/s reproduces `tg64` within 3 % (40.2 vs 40.9, 26.3 vs 26.5, 13.8 vs 13.87,
20.3 vs 20.4).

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

**Use MTP wherever it exists, with `--spec-draft-n-max 2`.** The fork's default (3) leaves 30–45 % of
the gain on the table, and ≥4 actively hurts. The Hub card suggests `--spec-draft-n-max 2` for Bonsai
as well, so this is a default-value fix, not a discovery.

**Caveat for DFlash**: the Nemotron row above was measured with the **default `n_max = 3`** (confirmed
in the server log: `draft-dflash … - n_max=3, n_min=0, p_min=0.00`); the `n-max` sweep was only run
for `draft-mtp`. So "+83 % with n_max=3" is what DFlash does out of the box, and a sweep may find
more — it has not been tested.

Server logs also give the acceptance rates that explain the gains (from the real-prompt runs, §7):

| model | spec | draft acceptance | mean accepted len |
|---|---|---|---|
| Bonsai-2-4B PQ2_0-MTP | `draft-mtp`, n_max 2 | 0.475 / 0.572 / 0.656 | 1.95 → 2.31 |
| Bonsai-2-9B PQ2_0-MTP | `draft-mtp`, n_max 2 | 0.567 / 0.636 / 0.679 | 2.13 → 2.36 |
| Bonsai-2.5-27B PTQ1_0-mtp | `draft-mtp`, n_max 2 | 0.603 / 0.686 / 0.762 | 2.21 → 2.52 |
| Ornith-1.5-9B Q4_K_M | `draft-mtp`, n_max 2 | 0.647 / 0.619 | 2.29 / 2.24 |
| Nemotron E4B | `draft-dflash`, n_max 3 | 0.550 / 0.589 / 0.639 | 2.65 → 2.92 |

Acceptance rises through a conversation (first prompt lowest, later prompts highest) — the head is
weakest on a cold prompt. Also logged but not used: `MTP chained drafts off: off by default
(LLAMA_MTP_CHAIN=1 turns it on)` — a second-stage draft chain that is off, so every number above is
with chaining disabled.

Note: the DFlash run prints `E llama_init_from_model: … dflash requires ctx_other to be set (this
warning is normal during memory fitting)`. It comes from the memory-fitting probe; final init succeeds
and the +83 % is real (repeated twice).

## 6. Why a 4B at 1.75 bpw feels slow — analysis

Short answer, in three parts: (1) at decode it is *not* slow — it is the fastest thing on this box per
model-size; (2) prefill on the GPU is genuinely hobbled — PTQ1_0 has no batched GEMM anywhere, and that
is a kernel gap, not a consequence of 1.75 bpw; (3) prefill is nevertheless only 5–15 % of the wait for
psw's 105-token prompt, so "feels slow" is mostly thinking tokens at 20–60 t/s (§6.2).

### 6.1 It is not slow at decode; it is slow at *prefill*, and only on the GPU

Derived from §3 + §4 (bytes = file size; FLOP/s = 2 × params × pp512):

| model | eff. decode bandwidth CPU | prefill GFLOP/s CPU | eff. decode bandwidth Arc | prefill GFLOP/s Arc |
|---|---|---|---|---|
| 4B PTQ1_0 | 25.3 GiB/s | 972 | 52.6 GiB/s | 1 827 |
| Qwen3.5-4B Q4_K_M | **34.3 GiB/s** | 860 | **85.9 GiB/s** | **4 971** |
| 9B PTQ1_0 | 26.6 GiB/s | 800 | 81.2 GiB/s | 2 037 |
| Ornith-9B Q4_K_M | **37.3 GiB/s** | 749 | **109.6 GiB/s** | **6 906** |
| 27B PTQ1_0-mtp | 27.5 GiB/s | 710 | 80.3 GiB/s | 1 764 |
| Nemotron E4B Q4_K_M ¹ | (74.6) | (1 048) | (170.5) | (9 432) |

¹ not comparable, see §3.

1. **Decode on CPU**: the memory bus is the wall, and PTQ1_0 is the fastest thing per model-size —
   29.0 t/s vs 13.5 t/s for the *same* 4.21 B model in Q4_K_M. But PTQ1 reaches only 25.3 GiB/s where
   the mature Q4_K path reaches 34.3–37.3 GiB/s: **the PTQ1_0 decode kernel runs at ~70 % of the
   bandwidth efficiency the same CPU achieves with Q4_K**. That 30 % is real but is not what makes it
   feel slow.
2. **Decode on Arc**: 60.15 t/s = 52.6 GiB/s. The 27B gets 80.3 GiB/s from the same shader, so the 4B
   is losing to per-token fixed cost (dispatch), not to bandwidth — A550M has ~224 GB/s theoretical.
   Nothing to fix by quantisation here.
3. **Prefill on CPU**: 972 GFLOP/s for PTQ1 vs 860 GFLOP/s for Q4_K_M at identical parameter count —
   i.e. **the PTQ1 prefill kernel is fine on CPU**; the ceiling is the CPU itself. 6 P-cores, AVX2
   only, and MSVC with `PTQ1A_FORCE_MADD` (no `vpdpbusd`) land at ≈0.9 TFLOP/s int8, and a mature
   Q4_K GEMM on the same 6 cores lands at ≈0.86 TFLOP/s. There is no PTQ1-specific prefill problem on
   CPU; there is a *laptop-CPU* problem.
4. **Prefill on Arc is where PTQ1_0 is genuinely broken**: 217 t/s vs **590 t/s** for the same 4.21 B
   shape in Q4_K_M, and 114 vs 375 for the 9B shape. Expressed as GPU/CPU scaling: PTQ1_0 gains only
   **1.9–2.5×** from the GPU, while every other type gains **5.8–9.2×**. The kernel is not
   under-tuned, it is *absent*: `ggml/src/ggml-vulkan/vulkan-shaders/` contains
   `dequant_ptq1_0.comp`, `mul_mat_vec_ptq1_0.comp`, `mul_mat_vecq_ptq1_0.comp` — **mat-vec only, no
   `mul_mm`/batched GEMM pipeline** (Q4_K/Q2_0 have one). `ggml_vk_should_use_mmvq()` routes PTQ1_0 to
   the mat-vec shader for *all* batch sizes when `int dot` is present (which it is on this Xe1 part),
   so prefill is a batched mat-vec: 217/60.2 = 3.6× pp/tg, against 590/33.8 = 17.5× for Q4_K_M.
   The same shape of defect exists on CPU — `ptq1-fast.inc` decodes weights once per `PTQ1F_COLS = 8`
   tokens, so `pp512` walks the weights 64 times — but there the CPU is the binding constraint anyway,
   so it does not show.
5. **The 4B is hit hardest** because it has the least arithmetic per byte. At 27B the GPU still reaches
   80 GiB/s decode and the prefill deficit is diluted by size; at 4B, per-token overhead dominates and
   the missing GEMM is 2.7× in plain view.

### 6.2 The prefill fix is real but is not today's latency — thinking is

A batched PTQ1_0 GEMM (Vulkan `mul_mm`-style pipeline; CPU with a K-tiled multi-token path that decodes
weights once for the whole 512-token batch) would move Arc prefill from ~217 toward the Q4_K_M
neighbourhood of ~590 t/s for the 4B shape.

**But it would not fix today's latency**, and the numbers say so plainly: `util/bench` reports
`prompt_n ≈ 105` for every run (the psw system prompt in `internal/prompt/system.go` is ~350 chars),
so prefill is 105/217 ≈ 0.5 s on the 4B/Arc and 0.9 s on the 9B/Arc out of a 5–20 s wait — 5–15 %.
Decomposing the 4B/Arc `ps-big-files` run (first token 3.54 s, `</cmd>` 4.90 s, 280 tokens at
59.5 t/s ≈ 4.7 s of decoding): **~0.5 s prefill, ~3 s thinking, ~1.5 s command+explanation.** Thinking
tokens are 50–70 % of the wait. A 2.7× prefill gain is therefore worth ~0.3 s today; MTP (+80 %) is
worth ~2 s.

The GEMM becomes the dominant term only when prompts get long — i.e. in the PLAN Phase 2 harness,
where an environment block, `list_commands` results and 1–2 repair round-trips push each request to
500–1500 prefill tokens. At 217 t/s that is 2.3–6.9 s; at 590 t/s it is 0.8–2.5 s. So: engine work
worth doing before Phase 2.5 scoring, not before Phase 0.1.

Either way it would also make PTQ1_0 strictly better than PQ2_0 on the Arc instead of the near-tie
measured in §6.3.

### 6.3 Quantisation choice, per backend

| backend | 4B | 9B |
|---|---|---|
| CPU | **PTQ1_0** (115.5/29.0) — PQ2_0 is 3.2× worse at prefill (35.9/19.7), and 1.5× worse at decode (19.7 vs 29.0) | **PTQ1_0** (44.7/14.4) |
| Arc, no spec | PTQ1_0 (217/60.2) | PTQ1_0 (113.8/43.9) |
| Arc, with MTP | **PQ2_0-MTP** (263/72.7) beats PTQ1_0 by +21 % prefill / +21 % decode, but costs CPU usage entirely | **PQ2_0-MTP** (140.6/44.8–48.3) ≈ tie on decode, +24 % prefill |

So PTQ1_0 remains the right *single* shipped format for a CPU+Vulkan bundle, and PQ2_0+MTP is only
worth it if the machine has a GPU whose PTQ1 prefill deficit you are willing to trade for MTP.

## 7. Real-prompt results (thinking **on**, 3 prompts, Arc, `-c 4096`, seed 42, temp 1.0/top_p 0.95/top_k 20/presence 1.0)

`util/bench` with psw's real system prompt and `ParseResponse`; `first` = first streamed token,
`</cmd>` = time until the command is runnable (what the user actually waits). Servers ran with
`--spec-type draft-mtp --spec-draft-n-max 2` or `--spec-type draft-dflash` where applicable.

Two measurement notes: (a) prompt prefill is only **~105 tokens** (`prompt_n` in the JSONL), so these
numbers are decode-dominated; (b) `first_token_sec` counts the first **content** delta, and these
templates emit reasoning on a separate channel — so `first` is effectively "after thinking finished"
and naturally lands just before `</cmd>`. It is not the prefill time.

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
³ Scored on the two prompts that completed. The third was cut off by the harness cap, not by the model
— see the caveat at the top of §8.

Real-prompt decode confirms §5 on actual psw content: 27B 17.8–21.8 t/s (bench: 13.87 without spec),
Ornith 29.8–30.7 (20.41), Nemotron 44.3–52.4 (29.73), 9B-PQ2_0 40.5–45.6 (26.48), 4B-PQ2_0 49.8–63.9
(40.91). PTQ1_0 models without a head (4B 59.3–59.5, 9B 42.3–42.9) match their no-spec bench numbers,
as expected.

### 7.1 VRAM accounting — did anything spill to CPU?

**Not proven from logs, but the arithmetic and the scaling ratios say no meaningful spill.** Stated
plainly because it is a legitimate challenge to `-ngl 99` on an 8 GB card.

What was actually used: `-ngl 99 -dev Vulkan1`, **default f16 KV** (`-ctk`/`-ctv` unset), `-c 4096`,
`kv_unified=true`, `n_slots=4`; **draft KV also default f16** (`-ctkd`/`-ctvd` unset). Vulkan heap at
detection: 8098 MiB total, 7328 MiB free.

| model | weights | + drafter | KV, f16 @ 4096 tok | headroom vs 7328 MiB |
|---|---|---|---|---|
| Bonsai-2-4B PTQ1_0 | 895 MiB | — | ~16 MiB | ≈ 6.3 GiB |
| Bonsai-2-4B PQ2_0-MTP | 1.18 GiB | in-file | ~16 MiB | ≈ 5.9 GiB |
| Bonsai-2-9B PTQ1_0 | 1.85 GiB | — | ~32 MiB | ≈ 5.2 GiB |
| Bonsai-2-9B PQ2_0-MTP | 2.48 GiB | in-file | ~32 MiB | ≈ 4.6 GiB |
| Ornith-1.5-9B Q4_K_M | 5.37 GiB | in-file | ~32 MiB | ≈ 1.7 GiB |
| Nemotron-3.5-E4B | 5.74 GiB | 0.74 GiB | ~32 MiB | **≈ 0.6 GiB** |
| Bonsai-2.5-27B PTQ1_0-mtp | 5.79 GiB | in-file | ~40 MiB | **≈ 1.3 GiB** |

KV math for qwen35: 2 × 4 kv-heads × 256 head-dim × 2 B = 4 KiB/token ⇒ 4096 unified tokens ≈ 16 MiB.
KV is *not* the pressure anywhere; the pressure at 27B and Nemotron is weights plus compute/graph
buffers at `-ub 512`, and possibly the fixed recurrent state of the hybrid-attention layers (which the
loader reports and which I did not capture — see below).

Three reasons to believe nothing spilled:

1. **Device-local heaps on Intel Vulkan do not oversubscribe.** An allocation past the 8098 MiB heap
   fails loudly (`ggml_vulkan: failed to allocate …`); no such error appears in any of the eight runs.
2. **The GPU/CPU speed ratios are uniform** — 1.9–2.5× prefill, 2.1–3.1× decode, for models spanning
   895 MiB to 5.79 GiB. A partial offload of even 10 layers would collapse the 27B and Nemotron ratios
   well below their smaller siblings; they are 2.48×/2.25×, i.e. right in family.
3. `common_fit_params` aborted for the tight models
   (`W common_fit_params: failed to fit params to free device memory: n_gpu_layers already set by user
   to 99, abort`), so there was no quiet auto-fit: either the split was 99 layers as asked, or the load
   would have hard-failed.

What I failed to capture, and would change in a re-run: llama.cpp's own loader report
(`load_tensors: offloaded N/M layers to GPU`, `Vulkan1 model buffer size = … MiB`, compute/graph buffer
sizes). Stdout was redirected to a `.log` that stayed 0 bytes (buffered, lost when the server was
killed); stderr only carried `srv`/`slot` lines. So the table above is computed, not read. For a
future run: `-lv 4` and `*>&1 | Tee-Object server.log`, or `--fit-target` with a margin instead of a
blanket `-ngl 99`.

On your settings: **q8_0 KV + q4_0 draft KV only lowers pressure** (≈ 10–20 MiB at 4k ctx), so nothing
here argues against them — but they are not what makes these models fit or not. The real levers on the
tight models are `-c`, `-ub` and the drafter's placement (`-ngld 0` if a drafter must live on CPU).

## 8. Prompt-by-prompt correctness (judged by hand; 23 of 24 commands)

**One row is not a verdict.** `util/bench` defaults to `-max-tokens 2048`, and the 27B's
`ps-sort-subdirs` run was cut off by that cap while still thinking. A token cap is not a fair limit for
a thinking model, so that row proves nothing about correctness — only that the model is slow. It is
marked **NOT PROVEN** below and excluded from the score. Before the next scoring run the bench default
should be raised (4k+) or a truncated generation should be recorded as its own outcome instead of
silently becoming an empty command.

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

**Read this as a hint, not a ranking**: 3 prompts per model is far too few (one flip = 33 %), the
sample is not balanced across families, and the legacy 13-prompt runs scored 9B at 9/13 and 4B at 1/3.
The one signal that survives the sample size: **failure classes are still exactly the three from
`TODO_local_bundle.md`** — invented identifiers (`PSIsDirectory`, `Format-Number`, `ConvertTo-String`,
`Get-Date -DayOffset`, `.Size` on files), inverted/misused comparisons, and mangled `Sort-Object`/
`if` syntax. Every single failure is mechanically detectable by the Phase 1.1 validator, and none of
them needed more reasoning — the 9B spent 1209 tokens on a syntax error.

Two further observations:

- **Thinking on costs a lot at these speeds**: 15–35 s time-to-command on 4–9B models, with 400–1200
  thinking tokens. The 27B blew the token cap on a trivial prompt. Thinking-off remains the strongest
  latency lever (§ D5 in PLAN), independent of model choice.
- **The best model here is not the biggest**: Nemotron-E4B, the only non-qwen35 architecture and the
  only 3/3, also lands at 15.6 s to command — mid-pack for latency.

## 9. Artifacts

| path | content |
|---|---|
| `util/results/engine/phase1-cpu.log` | raw `llama-bench -o md` output, CPU arm |
| `util/results/engine/phase2-arc.log` | same, Arc arm |
| `util/results/engine/phase3-spec.log`, `phase3b-nmax.log`, `phase3c-repeat.log`, `phase3d-nemotron.log` | spec A/B, n-max sweep, repeats |
| `util/results/engine/servers/*.log` | `llama-server` logs for every prompt run |
| `util/results/prompts/<label>.jsonl` | `util/bench` results: command, explanation, reasoning, timings |
| `util/ggufinfo.py` | GGUF header inspector used for §3 (no deps, no numpy) |

Reproduce (CPU arm; swap to `build-ptq1-vk` + `-ngl 99 -dev Vulkan1` for the Arc arm):

```powershell
$b = "D:\Github\llama-prism\build-ptq1\bin\Release\llama-bench.exe"
& $b -m D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf `
     -p 512 -n 64 -r 2 -t 6 -ngl 0 -fa on -o md
```

## 10. Open points this raises

1. **Thinking length is the dominant latency term, not prefill** (§7): ~50–70 % of the wait, 150–1200
   tokens, and the 27B blew the 2048-token cap on a trivial prompt. Phase 0.1 (thinking on/off) is
   therefore the right next measurement, and it is worth more than any engine change.
2. **`--spec-draft-n-max 2` should be the shipped default**; the fork's default of 3 costs 30–45 % of
   the spec gain at 4B/9B (`PLAN` open item "MTP/DFlash2 drafters … evaluate in Phase 2.5" — now
   measured). This is the cheapest decode win available: +57…+84 %.
3. **A batched PTQ1_0 GEMM is worth ~0.3 s today and 1.5–4.4 s per request once Phase 2's tool/
   repair round-trips lengthen the prompt** (§6.2) — schedule it before Phase 2.5 scoring, not now.
4. **PQ2_0's CPU path is a trap**: enabling MTP on 4B/9B silently makes the CPU bundle 3.2× slower at
   prefill. Any config that switches 4B/9B to PQ2_0 must be GPU-gated.
5. **27B is not usable with thinking on** at these speeds (129.5 s and still going when the cap hit — the
   run was truncated, not wrong). If it stays on the ladder it needs thinking-off, or a cap-and-retry
   policy, **and** the harness's `-max-tokens` default has to be raised so that a slow answer is not
   scored as a wrong one.
6. The three-prompt quality numbers are too weak to select a model; PLAN Phase 1.2's ≥35-task suite is
   the right instrument, and this run changes nothing about that.
7. **PQ2_0 has no fast CPU kernels either, and writing them looks tractable** — a follow-up worth
   keeping in mind rather than doing: `PQ2_0` packs 2-bit fields (4 per byte, ~2.13 bpw, block 128 +
   scale). Unpacking it is a shift/mask/`vpshufb` LUT problem, strictly easier than PTQ1_0's base-3
   trits, which need the `vpmaddubsw` base-3 decode trick. The reusable half of `ptq1-fast.inc`
   (per-thread repack into 8-row panels, Q8_0-style activation quantisation, K-sliced multi-token
   blocking, `ptq1f_wsize` plumbing) is type-agnostic; only `ptq1f_unpack_block` + the dot would need a
   PQ2_0 sibling. Expected effect if it mirrors PTQ1_0: CPU decode ~1.5× (more bytes than PTQ1_0 at the
   same efficiency) and prefill ~3× (35.9 → ~100+ t/s), which would make PQ2_0-MTP the best *single*
   format per machine instead of a GPU-only choice (§6.3). Not measured, and it does not beat "write the
   Vulkan batched GEMM" or "turn thinking off" on payoff for psw.
