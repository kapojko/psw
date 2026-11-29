# LOG: local inference bundle — engine build & baseline measurements

Replication log for `TODO_local_bundle.md`. Every step here was actually executed, on the machine
described below, with the commands as written. Copy the blocks in order to reproduce on another
machine. Facts are separated from predictions; predictions are marked **PREDICTION**.

Session date: **2026-11-29 22:14** (local). Log created after step 5 completed.

---

## 0. Machine / environment snapshot

| Item | Value | How it was read |
|---|---|---|
| OS | Windows 11 (10.0.26300), Home, single-language (RU) | `Get-CimInstance Win32_OperatingSystem` |
| CPU | 12th Gen Intel Core i7-12700H, 14C / 20T, AVX2 + AVX-VNNI, **no AVX-512** | `Get-CimInstance Win32_Processor` |
| RAM | 23.6 GB | `Win32_ComputerSystem.TotalPhysicalMemory` |
| GPU 0 | Intel Iris Xe Graphics (iGPU, UMA, 12073 MiB, 11305 MiB free) | `llama-server --list-devices` |
| GPU 1 | Intel Arc A550M (dGPU, 8098 MiB, 7328 MiB free) | `llama-server --list-devices` |
| Vulkan | SDK 1.4.3570 at `C:\VulkanSDK\1.4.3570.0`; loader apiVersion 1.4.323 / 1.4.359 | `vulkaninfo --summary` |
| Compiler | MSVC via VS 2022 **BuildTools**, `C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools`. **No clang-cl / LLVM** | `where clang-cl`, VS Llvm dir |
| git | 2.43.0.windows.1 | `git --version` |
| cmake | 3.28.1 | `cmake --version` |
| ninja | 1.11.1 | `ninja --version` |
| Python | 3.10.11 | `python --version` |
| hf CLI | 2.4.0 (`huggingface-cli` is deprecated/gone) | `hf version` |

Verify a new machine with:

```powershell
(Get-CimInstance Win32_Processor).Name
git --version; cmake --version; hf version
Test-Path 'C:\VulkanSDK'      # the build needs glslc from the Vulkan SDK
where.exe clang-cl            # expected to fail on this class of box
```

## 1. Prerequisites on a fresh machine

1. VS 2022 Build Tools **with the C++ workload** (MSVC + Windows SDK). No LLVM needed for this phase.
2. CMake ≥ 3.28 and git on `PATH`.
3. Vulkan SDK (only because we build the GPU baseline; CPU-only builds don't need it).
4. `hf` CLI (Hugging Face) — `winget`/`pip`/standalone; `huggingface-cli` no longer exists.
5. ~4 GB disk for: fork clone + build tree + the two model files (~2.8 GiB).

## 2. Model download

Commands as executed (both models were fetched; the 9B one was optional):

```powershell
hf download prism-ml/Ternary-Bonsai-2-4B-gguf --include "Ternary-Bonsai-2-4B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf"
hf download prism-ml/Ternary-Bonsai-2-9B-gguf --include "Ternary-Bonsai-2-9B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf"
```

Resulting files (verified on disk):

| File | Size |
|---|---|
| `D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf` | 0.88 GiB (895.04 MiB; 4.21 B params, 1.75 bpw) |
| `D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf\Ternary-Bonsai-2-9B-PTQ1_0.gguf` | 1.86 GiB (1.85 GiB reported by llama-bench; 8.95 B params, 1.75 bpw) |

Note: `--local-dir` preserves the Hub layout, so the filename is unchanged and the directory is
`<owner>--<repo>`. Both files are GGUF with the fork-only `PTQ1_0` type; upstream llama.cpp rejects them.

## 3. Fork, pinned to the SHA the openset patch set is written against

```powershell
git clone --filter=blob:none https://github.com/PrismML-Eng/llama.cpp D:\Github\llama-prism
git -C D:\Github\llama-prism checkout e3de715222b2667c54a267441159a5729f11155e
git -C D:\Github\llama-prism rev-parse HEAD
```

`rev-parse` output: `e3de715222b2667c54a267441159a5729f11155e` (llama-bench banner shows `e3de71522 (10777)`).

Why this SHA: `opensetlabs/openset-llm` pins exactly this commit in `install.sh` (`FORK_SHA`), and its
`patches/*.patch` are written against it. Any other commit → patch conflicts.

## 4. Configure and build the **stock** engine (Vulkan + CPU)

```powershell
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build `
      -DGGML_VULKAN=ON -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF

cmake --build D:\Github\llama-prism\build --config Release -j 16 `
      --target llama-bench llama-cli llama-server
```

- Generator: default Visual Studio 17 2022 (multi-config → everything lands in `bin\Release`).
- Binaries: `D:\Github\llama-prism\build\bin\Release\` (`llama-bench.exe`, `llama-cli.exe`, `llama-server.exe`).
- Keeping `D:\Github\llama-prism\build` untouched is deliberate: it is the baseline binary. The
  patched kernel build goes into a **separate** `build-ptq1` directory (CPU-only, different flags).

## 5. Device enumeration (do this first — it changed the interpretation of the numbers)

```powershell
$env:PATH = "C:\VulkanSDK\1.4.3570.0\Bin;$env:PATH"
vulkaninfo --summary | Select-String -Pattern "deviceName|apiVersion"
& D:\Github\llama-prism\build\bin\Release\llama-server.exe --list-devices
```

Output:

```
Vulkan0: Intel(R) Iris(R) Xe Graphics (12073 MiB, 11305 MiB free)
Vulkan1: Intel(R) Arc(TM) A550M Graphics (8098 MiB, 7328 MiB free)
```

`llama-bench`/`llama-server` have `-dev, --device <dev0/dev1/...>` with **default `auto`**. Because
two Vulkan devices exist, every GPU number below was re-measured with `-dev Vulkan1` (Arc) and
`-dev Vulkan0` (Iris Xe) explicitly. `auto` happened to match the Arc result at 4B, but that is not
something to rely on — always pass `-dev`.

## 6. Baseline measurements (stock, unpatched)

Common flags: `-t 6` (P-cores only; the box has 6P + 8E), `-fa 1`, `-p 512 -n 128`.

```powershell
$b = "D:\Github\llama-prism\build\bin\Release"
$m4 = "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf"
$m9 = "D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf\Ternary-Bonsai-2-9B-PTQ1_0.gguf"

& "$b\llama-bench.exe" -m $m4 -p 512 -n 128 -t 6 -ngl 99 -dev Vulkan1 -fa 1 -r 2   # Arc
& "$b\llama-bench.exe" -m $m4 -p 512 -n 128 -t 6 -ngl 99 -dev Vulkan0 -fa 1 -r 2   # Iris Xe
& "$b\llama-bench.exe" -m $m4 -p 512 -n 128 -t 6 -ngl 0            -fa 1 -r 2       # CPU
& "$b\llama-bench.exe" -m $m9 -p 512 -n 128 -t 6 -ngl 0            -fa 1 -r 2       # CPU
& "$b\llama-bench.exe" -m $m9 -p 512 -n 128 -t 6 -ngl 99 -dev Vulkan1 -fa 1 -r 2   # Arc
```

### 6.1 Ternary-Bonsai-2-4B PTQ1_0 (895.04 MiB)

| Backend | pp512 tok/s | tg128 tok/s |
|---|---|---|
| Arc A550M (`-ngl 99 -dev Vulkan1`) | 203.50 ± 0.16 | **40.21 ± 0.21** |
| Iris Xe iGPU (`-ngl 99 -dev Vulkan0`) | 66.95 ± 1.37 | 15.89 ± 0.01 |
| **CPU (`-ngl 0`)** | **180.40 ± 0.08** | **9.44 ± 0.05** |
| `auto` (first, r=3; identical to Arc within noise) | 202.91 ± 0.41 | 39.85 ± 0.02 |

### 6.2 Ternary-Bonsai-2-9B PTQ1_0 (1.85 GiB)

| Backend | pp512 tok/s | tg128 tok/s |
|---|---|---|
| Arc A550M | 109.16 ± 0.03 | **28.32 ± 0.01** |
| **CPU (`-ngl 0`)** | **102.16 ± 0.31** | **4.25 ± 0.02** |

### 6.3 Observations (facts from the numbers above)

- On this box the **Arc A550M is 4.3× (4B) and 6.7× (9B) faster than the stock CPU path on decode**;
  on prefill the Arc is only 1.1× (4B: 203 vs 180) to 1.07× (9B) faster — prefill is nearly a tie.
- The Iris Xe iGPU is not a substitute (2.5× slower than the Arc on decode).
- Effective stock-CPU weight bandwidth: `tg128 × model_GiB` = **8.4 GB/s (4B)** and **7.9 GB/s (9B)**.
  Both far below the machine's ~50 GB/s. So the stock CPU path is **not** memory-bound — it is bound
  by the fork's per-row trit re-decode, exactly the thing openset rewrote. (Same conclusion holds at
  both model sizes, which is why the ratio should carry across sizes.)
- llama-bench prints `Vulkan` in the `backend` column even at `-ngl 0` (it labels the build's device
  list, not the device actually used). The `-ngl 0` numbers are CPU: 9.44 tok/s is impossible for
  the Arc at this size, and the CPU-only build will confirm it.

### 6.4 Predictions to test next

**PREDICTION.** openset reports their AVX2 kernels at **3.5× the fork's own ternary kernel** on decode
(measured by them on a 27B, Linux, AVX-512 disabled). Applying that ratio to the numbers above:

| Model | stock CPU (measured) | **PREDICTION** patched CPU | Arc A550M (measured) | patched CPU / Arc |
|---|---|---|---|---|
| 4B | 9.44 | ~30–33 tok/s | 40.21 | ~0.75–0.82 |
| 9B | 4.25 | ~14–15 tok/s | 28.32 | ~0.5 |

If that holds, the 4B model becomes usable **on the CPU alone** at ~75–80% of the Arc's speed, which
is the whole point (VRAM on this box is usually busy). It is a prediction: the 3.5× was measured on a
different model size, a different CPU and a different OS. Details that will make or break it:
the MSVC port loses the AVX-VNNI dot (`PTQ1A_FORCE_MADD`), and the kernels' first-use repack costs
~1 s (4B) / ~2 s (9B) per process start plus 2× peak RAM while repacking.

## 7. Planned next steps at that point (all of them were then done; see §9-§19)

> Historical list, kept as a record of the plan. The rowsplit part of `0001` turned out to be already
> upstream, so only its two `ggml-cpu.c` hunks were ever used (§18).

- [ ] Vendor the 4 files needed on AVX2 (`ptq1-common.h`, `ptq1-drop.h`, `ptq1-avx2.inc`,
      `ptq1-fast.inc`) from `opensetlabs/openset-llm` into the fork's `ggml/src/ggml-cpu/`.
- [ ] Add `ptq1-port.h`: pthread→SRWLOCK, `__attribute__((always_inline))`→`__forceinline`,
      `__attribute__((aligned(N)))`→`__declspec(align(N))`, `aligned_alloc`→`_aligned_malloc`.
      (`ptq1-drop.h` needs nothing — it is already `#if defined(__linux__)`.)
- [ ] Apply only patch `0001` (matmul hook + `ggml_graph_plan` workspace bump + rowsplit).
      Skip `0002..0010` (server/runtime features, attention kernel, KV types).
- [ ] Configure `build-ptq1`: CPU-only, `/arch:AVX2 /D__FMA__ /D__F16C__ /DDPTQ1A_FORCE_MADD`.
- [ ] **Correctness gate before any speed claim:** same greedy output as stock on a fixed prompt set,
      `GGML_PTQ1_FAST=0` vs `=7`, same binary.
- [ ] Re-measure 6.1/6.2 for the patched build.
- [ ] Measure on `psw`-like prompts (TTFT, tok/s, time to `</command>`), not just `llama-bench`.

## 8. Replication cheat-sheet (other machine, same order)

```powershell
# 1. models
hf download prism-ml/Ternary-Bonsai-2-4B-gguf --include "Ternary-Bonsai-2-4B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf"
# 2. fork at the pinned SHA
git clone --filter=blob:none https://github.com/PrismML-Eng/llama.cpp D:\Github\llama-prism
git -C D:\Github\llama-prism checkout e3de715222b2667c54a267441159a5729f11155e
# 3. build (Vulkan + CPU)
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build -DGGML_VULKAN=ON -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF
cmake --build D:\Github\llama-prism\build --config Release -j 16 --target llama-bench llama-cli llama-server
# 4. devices, then measure (always select the device explicitly)
& D:\Github\llama-prism\build\bin\Release\llama-server.exe --list-devices
& D:\Github\llama-prism\build\bin\Release\llama-bench.exe -m $m4 -p 512 -n 128 -t 6 -ngl 0 -fa 1 -r 2
& D:\Github\llama-prism\build\bin\Release\llama-bench.exe -m $m4 -p 512 -n 128 -t 6 -ngl 99 -dev Vulkan1 -fa 1 -r 2
```

Notes for a different machine:
- `-t` = number of **P-cores** on Intel hybrid CPUs (6 here). Do not use the logical thread count.
- If the box has one GPU only, `-dev` can be omitted, but pass it anyway when >1 device is listed.
- A CPU-only build (`-DGGML_VULKAN=OFF`) is enough for everything except the GPU baseline, and is
  much faster to build (no shader compilation).

---

# Part 2 — patched CPU build (openset PTQ1_0 kernels on MSVC)

Everything below was done on 2026-11-29 as well, after the 27B download finished. The fork-side write-up
lives in the fork itself: `D:\Github\llama-prism\TODO_ptq1-avx2-windows.md` (it will become a branch of
the fork on GitHub).

## 9. Get the kernel sources

```powershell
git clone --depth 1 https://github.com/opensetlabs/openset-llm D:\Github\openset-llm
```

Cloned HEAD: `d47281c`. The pieces that matter: `kernels/` (9 files) and `patches/0001..0010`.

## 10. Branch + the 4 files that are actually needed on AVX2

```powershell
git -C D:\Github\llama-prism switch -c ptq1-cpu
Copy-Item D:\Github\openset-llm\kernels\ptq1-common.h,D:\Github\openset-llm\kernels\ptq1-drop.h,`
          D:\Github\openset-llm\kernels\ptq1-avx2.inc,D:\Github\openset-llm\kernels\ptq1-fast.inc `
          D:\Github\llama-prism\ggml\src\ggml-cpu\ -Force
```

Not copied, on purpose: `ptq1-panel.inc`, `ptq1-vbmi.inc` (AVX-512/VBMI), `attn-fast.inc` + `kvq.h`
(own attention kernel + KV types), `x1-q4k.inc` (MTP draft layer), and patches `0002..0010`.

## 11. The Windows port: one new header + 4 mechanical replacements

New `ggml/src/ggml-cpu/ptq1-port.h` (MSVC shims): `pthread_mutex_t`→`SRWLOCK`,
`__atomic_load_n/store_n`→plain access, `__atomic_add_fetch`→`_InterlockedExchangeAdd`,
`aligned_alloc`→`_aligned_malloc`, `PTQ1_INLINE`=`static __forceinline`, `PTQ1_ALIGN(n)`=`__declspec(align(n))`.
(`ptq1-drop.h` needs nothing — it is already `#if defined(__linux__)`.)

Edits to the vendored `ptq1-avx2.inc` (all via literal `.Replace()`, verify `grep -c __attribute__` = 0):

| From | To |
|---|---|
| `#include <pthread.h>` | `#include "ptq1-port.h"` |
| `static inline __attribute__((always_inline))` (4 sites) | `PTQ1_INLINE` |
| `static const uint8_t ptq1a_tab[2][32] __attribute__((aligned(32))) = {` | `static const uint8_t PTQ1_ALIGN(32) ptq1a_tab[2][32] = {` |
| `__m256i codes[...] __attribute__((aligned(64)));` | `PTQ1_ALIGN(64) __m256i codes[...];` |

`ptq1-fast.inc`: add `#include "ptq1-port.h"` before `#include "ptq1-common.h"`.

Gotcha: `[IO.File]::ReadAllText("relative")` resolves against the **process** cwd, not PowerShell's `cd`.
Use absolute paths inside a one-liner `foreach`, or write files by absolute path.

## 12. Apply only patch 0001

```powershell
git -C D:\Github\llama-prism apply --verbose D:\Github\openset-llm\patches\0001-ptq1-fast-path-and-rowsplit.patch
```

Result: `Applied patch ggml/src/ggml-cpu/ggml-cpu.c cleanly.` / `... ops.cpp cleanly.` (the patch is written
against exactly this SHA, so no conflicts). Worktree after this: `M ggml-cpu.c`, `M ops.cpp`, plus the 5
untracked kernel files.

## 13. Build (CPU-only, separate build dir)

```powershell
cmake -S D:\Github\llama-prism -B D:\Github\llama-prism\build-ptq1 `
      -DGGML_VULKAN=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD" `
      "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build D:\Github\llama-prism\build-ptq1 --config Release -j 12 `
      --target llama-bench llama-cli llama-server llama-perplexity
```

Why those defines: MSVC defines none of `__AVX2__`/`__FMA__`/`__F16C__`/`__AVXVNNI__`, so without them the
kernel body compiles out **silently** and you measure the stock fork. `PTQ1A_FORCE_MADD` selects the kernel's
own `vpmaddubsw` dot because MSVC has no AVX-VNNI path.

Warnings only: `warning C4068: unknown pragma "GCC"` (from `#pragma GCC unroll` in the kernels).

Build gotcha that cost time: piping the build into `Select-Object -First N` **terminates MSBuild**, leaves
zombie `MSBuild.exe`/`cl.exe`, and the next build dies with
`error C1083 ... unicode-data.obj: Permission denied`. Fix: `Get-Process cl,MSBuild | Stop-Process`, delete
the stale `.obj`, rebuild with output redirected to a log file.

## 14. Correctness gate (before trusting any speed number)

A/B **in the same binary** via `GGML_PTQ1_FAST=0` (stock) vs `=7` (patched). `test-backend-ops` cannot do
this — it compares backends, and both arms here are the same CPU backend.

Greedy generation, 4B, 48 tokens, chat template, `--temp 0 -s 42 -st --no-warmup`:

```
0: 1318 bytes, sha256 F3EE881746756420
7: 1318 bytes, sha256 92A97C24209A5437
```

`Compare-Object` shows **one differing line only**: `[ Prompt: 95.5 t/s | Generation: 30.5 t/s ]` vs
`[ Prompt: 14.1 t/s | Generation: 10.9 t/s ]`. The generated text is byte-identical. **Gate passed.**

PPL, 512 tokens of English (`-c 512 --chunks 1`):

| | PPL | s/pass |
|---|---|---|
| `FAST=0` | 3.4445 ± 0.50562 | 42.5 |
| `FAST=7` | 3.4465 ± 0.50604 | 6.8 |

0.06% apart, deterministic → not bit-exact. Most likely the `vpmaddubsw` int16 accumulate/saturate vs VNNI's
int32 accumulate, or summation order. Recorded as open work (KLD + `test-backend-ops -o MUL_MAT -b Vulkan0,CPU`)
in the fork's `TODO_ptq1-avx2-windows.md`.

**Why the first PPL attempt looked catastrophic**: it ran while the 27B download was in flight. `--chunks 8`
at the stock path's ~12 tok/s prefill is 6+ minutes *by design*, and page-cache pressure from the 5.8 GB
download pushed the mmap'd weights out, so the first observed pass took 193 s instead of 42 s. Nothing was
wrong with the kernel. Lesson: no benchmarks while a multi-GB download runs; `--chunks 1` is enough for a gate.

## 15. Patched-build results — historical (base `e3de715`)

> Superseded by §17 (the fork's own kernel got faster) and §18 (rebase + re-measure on `prism` HEAD).
> Kept as a record; the current numbers are in `TODO_local_bundle.md`.

CPU arms: `build-ptq1\bin\Release`, `-ngl 0 -t 6 -fa 1`. Arc arm: stock `build\bin\Release`,
`-ngl 99 -dev Vulkan1 -t 6 -fa 1` (Vulkan is untouched by these patches).

```powershell
foreach ($f in @("0","7")) { $env:GGML_PTQ1_FAST=$f
  & $bp\llama-bench.exe -m $m4 -p 512 -n 128 -t 6 -ngl 0 -fa 1 -r 2 }
Remove-Item Env:\GGML_PTQ1_FAST
```

| Model (PTQ1_0) | stock CPU pp | **patched CPU pp** | Arc pp | stock CPU tg | **patched CPU tg** | Arc tg |
|---|---|---|---|---|---|---|
| 2-4B (895 MiB) | 11.87 | **80.41** | 203.50 | 8.75 | **24.45** | 40.21 |
| 2-9B (1.85 GiB) | 6.23 | **47.27** | 109.16 | 4.83 | **14.74** | 28.32 |
| 2.5-27B-PTQ1_0-mtp (5.79 GiB) | 1.76 | **13.90** | 29.04 | 1.51 | **4.81** | 9.31 |

- patched ÷ stock: prefill **6.8× / 7.6× / 7.9×**, decode **2.8× / 3.1× / 3.2×**.
- patched CPU ÷ Arc A550M: prefill 40-48%, **decode 52-61%**.
- open source's own claim on a 27B (Linux, AVX-512 disabled) was 3.5× decode / 8.4× prefill; we land slightly
  under on decode, as expected without the AVX-VNNI dot.
- 27B at 4.81 tok/s decode is ~21 s for a 100-token answer → not viable for `psw`. 4B at 24.5 tok/s (~4 s)
  and 9B at 14.7 tok/s (~7 s) are in the usable range; the Arc buys 1.6-1.9× over patched CPU and costs VRAM.

Run-to-run variance is real: the same 4B `tg128` measured 30.13 tok/s (`-r 1`, tiny batch) and 24.45
(`-r 2`). Final numbers want `-r 3` on a quiet machine.

## 16. Where things stood at that point

> Historical. The branch was rebased onto `prism` HEAD (§18) and re-measured; the checklist that used to
> sit here mixed done and open items and is therefore replaced by pointers: current engine numbers and
> open work in `TODO_ptq1-avx2-windows.md` (that branch), current `psw` results in `TODO_local_bundle.md`.

## 17. The fork moved: `prism` HEAD (43f31f4) re-measured

Our base `e3de715` is 1,485 commits behind PrismML `prism` HEAD (`43f31f4`, 2026-11-27). Worktree
`D:\Github\llama-head` at that SHA, same flags (`/arch=AVX2`, `-t 6`), CPU-only build plus a separate
`build-vk`:

| Model | e3de715 stock CPU | e3de715 + kernels | **HEAD stock CPU** | e3de715 Arc | **HEAD Arc** |
|---|---|---|---|---|---|
| 4B pp512 | 11.87 | 80.41 | **20.68** | 203.50 | **217.28** |
| 4B tg128 | 8.75 | 24.45 | **14.50** | 40.21 | **60.34** |
| 9B pp256/pp512 | 6.23 | 47.27 | **11.08** | 109.16 | **114.12** |
| 9B tg64/128 | 4.83 | 14.74 | **8.15** | 28.32 | **43.38** |

Caveat: 9B CPU arms are `-p 256 -n 64`, GPU arms `-p 512 -n 128` — compare within a group, not across.

Why: PrismML added `ggml-cpu: AVX-512 VNNI and AVX2 vec_dot for PTQ1_0 x Q8_0 on x86 (#250, #392)` and
a PQ1_0 NEON/AVX2/AVX/SSSE3 set (#255) in that range, and improved the Vulkan `mmvq-ptq1_0` path.

Consequences for `psw`:

- openset's kernels beat *today's* fork kernel by **1.69× / 1.81×** on decode and **3.9× / 4.3×** on
  prefill (4B / 9B) — real, but no longer 3×. Prefill is where the patch still pays most.
- The Arc is **2.5-2.9× faster than patched CPU**: 4B 60.3 tok/s, 9B 43.4 tok/s (HEAD).
- A 100-token answer: ~1.7 s (Arc), ~4.1 s (patched CPU, kernels unchanged by the base), ~6.9 s
  (stock HEAD CPU).
- Conclusion: the patch is worth keeping, but "CPU-only instead of GPU" is the framing, not "CPU beats GPU".
  And the branch must be rebased before any upstream offer.

## 18. Rebase of `ptq1-cpu` onto `prism` HEAD (one-time, 2026-11-29)

```powershell
$r = "D:\Github\llama-prism"
git -C $r branch -f backup/ptq1-cpu-e3de715 ptq1-cpu      # safety: 0d8eb844d
git -C $r reset --hard origin/prism                      # 43f31f400
git -C $r cherry-pick 638c4bde9                          # kernels: applied cleanly (new files)
# then hand-applied only the two hooks in ggml-cpu.c, recommitted (see below)
git -C $r push --force-with-lease mine ptq1-cpu           # 0d8eb844d -> 3e6e85f6f
```

Result: `ptq1-cpu` = `43f31f400` + `36b99d75b` (kernels) + `3e6e85f6f` (hooks + TODO). Worktree clean;
old branch preserved locally as `backup/ptq1-cpu-e3de715`.

Re-port was smaller than expected: **only 2 hunks** in `ggml-cpu.c` (`#include "ptq1-fast.inc"` + the
`ptq1f_mul_mat` call before the hint/tiled paths; the `ptq1f_wsize` bump in `ggml_graph_plan`).
**openset's `ops.cpp` row-splitting hunks are now redundant**: the fork gained the same behaviour
(concat `split over flattened rows ... so a single-sequence concat still uses every thread`,
get_rows `with fewer rows than threads, split each row into column blocks`). `GGML_ROWSPLIT` is gone.

Rebuild + re-gate on the new base (fresh `build-ptq1`, CPU-only):

```powershell
cmake -S $r -B $r\build-ptq1 -DGGML_VULKAN=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2 /D__FMA__ /D__F16C__ /DPTQ1A_FORCE_MADD" "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build $r\build-ptq1 --config Release -j 14 --target llama-bench llama-cli llama-server llama-perplexity
```

Gate: greedy 48 tokens **byte-identical** (`FAST=0` vs `=7`); PPL 512 tokens **3.4444 vs 3.4465** (same
0.06% as on the old base). Measurements: 4B `pp512` 21.11 -> **82.81**, `tg128` 14.51 -> **24.03**;
9B `pp256` 11.46 -> **47.18**, `tg64` 8.28 -> **14.50**.

## 19. `psw` harness + first real-prompt measurements (2026-11-29)

Created `util/` (see `util/README.md`): `prompts.jsonl` (13 psw-style prompts, two in Russian),
`bench/main.go` (uses psw's own `internal/prompt` system prompt and `ParseResponse`; streams and records
first token, `</command>` close, total, `timings`), `validate.ps1` (PS parser + cmdlet/parameter
existence). Harness flags added for the thinking question: `-thinking on|off`, `-temp -top-p -top-k
-min-p -presence -seed -max-tokens -limit -ids`.

Arc server used for the quality runs (thinking ON = no `chat-template-kwargs`; the model card's sampling):

```powershell
$sv = "D:\Github\llama-head\build-vk\bin\Release\llama-server.exe"
& $sv -m <model>.gguf -c 8192 -t 6 -ngl 99 -dev Vulkan1 -fa on --jinja --host 127.0.0.1 --port 8082
go run ./util/bench -base http://127.0.0.1:8082 -label <label> [-limit 3]
```

### Probe: 4B, Arc, thinking on, first 3 prompts

| id | tokens | to first content | `</command>` | total |
|---|---|---|---|---|
| ps-sort-subdirs | 681 | 15.3 s | 16.3 s | 16.8 s |
| ps-big-files | 280 | 3.5 s | 4.9 s | 5.5 s |
| ps-top-mem | 262 | 4.2 s | 4.7 s | 5.2 s |

`validate.ps1`: 3/3 clean. Semantic review: **1/3 correct**. `PSIsDirectory` (verified: only
`PSIsContainer` exists), a directory's `Length` is not its size, `Sort-Object Size` on a renamed
property; and `(Get-Date) -lt $_.LastWriteTime` (inverted → matches nothing).

### 9B, Arc, thinking on, all 13 prompts (`util/results/9b-arc-think.jsonl`)

Mean **10.41 s** to `</command>`, 11.16 s total, **423 tokens**; range 2.7-31.1 s, 93-1209 tokens.
`validate.ps1`: 10/13. Semantic review: **9/13 correct**. Failures: invalid PowerShell syntax ×2
(inline `if` inside an expression; mangled `Sort-Object @{...}; {...}; -Descending`), `Compress-Archive
-Exclude` (verified: no such parameter), `Restart-Service PrintSpooler` (verified: 0 matches; the
service name is `Spooler`, display name localized).

Derived latency for the same 9B answers on other backends (Arc 43.4 tok/s): patched CPU ~31 s, stock
CPU ~51 s. Not re-measured, computed from the decode rates in section 17.

Not done: 4B all 13 prompts; 9B thinking **off** A/B (the decisive one); repair-loop experiment;
all servers stopped afterwards.

## 20. Repository operations (one-time, 2026-11-29)

| action | result |
|---|---|
| `gh repo fork PrismML-Eng/llama.cpp --fork-name llama.cpp-prism` | **renamed the existing `kapojko/llama.cpp` fork** (gh resolves the fork-network root `ggml-org/llama.cpp` and applies `--fork-name` as a rename). My error: treated "already exists" as a no-op |
| `gh repo rename llama.cpp -R kapojko/llama.cpp-prism -y` | name restored; `-prism` URL now redirects |
| `git push --force-with-lease mine ptq1-cpu` | rewrote only `refs/heads/ptq1-cpu` on the fork; other branches untouched |

Verified after: `kapojko/llama.cpp` = `master 0ce7f213` + four `gqa6-fold-rdna3-*` branches (untouched)
+ `ptq1-cpu 3e6e85f6`; `llama-cpp-rdna-boosts` and `llama-cpp-rdna-boosts-decode` untouched.

## 21. State at the end of the session (2026-11-29)

- **Engine branch**: `kapojko/llama.cpp` → `ptq1-cpu` = `43f31f400` + `36b99d75b` (kernels) +
  `3e6e85f6f` (hooks) + documentation commits; local `D:\Github\llama-prism` in sync. The old
  `e3de715`-based branch exists only locally, as `backup/ptq1-cpu-e3de715` (never pushed).
- **`psw` branch**: `local-inference-harness` — harness (`util/`), results (`util/results/`), and the docs
  (`TODO_local_bundle.md`, `LOG_local_bundle.md`, `TODO_validation.md`, `TODO_training.md`).
- **Weights on disk**: `D:\Models\prism-ml--*` — 4B and 9B `PTQ1_0`, and the 2.5-27B `PTQ1_0-mtp` file
  (downloaded by the user with `hf download prism-ml/Ternary-Bonsai-2.5-27B-GGUF --include
  "Ternary-Bonsai-2.5-27B-PTQ1_0-mtp.gguf"`).
- **Builds on disk** (gitignored, ~1.8 GB total): `llama-prism\build` (old base, Vulkan),
  `llama-prism\build-ptq1` (patched CPU, current base), `llama-head\build` (stock CPU) and
  `llama-head\build-vk` (Vulkan incl. `llama-server`); `llama-head` is a git worktree of the fork at
  `43f31f4`.
- **Nothing running**: no `llama-server`, no bench, no build, no background process; no ports held.
- **Where the current numbers live**: `TODO_local_bundle.md` (results for `psw`'s decision) and
  `TODO_ptq1-avx2-windows.md` (engine branch, committed on that branch).
- **Not measured**: 9B with thinking off, 4B on all 13 prompts, any repair-loop experiment, KLD.
  No files under `D:\Temp` are needed — they are scratch logs and duplicated kernel copies.
