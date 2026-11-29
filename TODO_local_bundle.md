# TODO: local (offline) inference bundle for `psw`

Status: **design / measurement phase**. Nothing here is committed as a plan yet.

Goal (plain): make `psw` work with no API keys on any of my machines — Windows (PowerShell) and
Linux (bash/zsh) — with the engine and the weights shipped next to it, no network, no installers,
no updaters, no background daemons beyond what the tool itself starts.

Two independent questions, deliberately not answered yet:

1. **Engine** — how much CPU inference speed can be bought by patching a llama.cpp fork with the
   `openset-llm` kernels, versus stock llama.cpp CPU, versus the same model on the local GPU?
2. **Model** — which weights are good enough for PowerShell/bash command generation. Explicitly
   *not* decided. Anything in the model section below is inventory, not a recommendation.

---

## Verified facts (checked, with source)

### The engine lineage

| Fact | Source |
|---|---|
| `openset-llm` is **not** a custom engine: it is a patch set on the PrismML llama.cpp fork, pinned at `e3de715222b2667c54a267441159a5729f11155e` | `install.sh` (`FORK_URL`, `FORK_SHA`), `NOTICE` |
| Engine delta = `kernels/` (9 files, ~208 KB) + `patches/0001..0010` (~164 KB). Everything else (ggml, GGUF, tokenizers, samplers, server) is llama.cpp's | repo tree, `patches/apply.sh` |
| The kernel work is CPU-only. `0001` hooks `ggml_compute_forward_mul_mat` (+ a workspace-size bump in `ggml_graph_plan`); `0008`/`0009` add a fused attention kernel and q8_K / kv4 / kv5 / kv6 KV types; `0002..0007,0010` are llama.cpp runtime features (graph fusions, MTP speculation, multistream, resume) | `patches/apply.sh` header comments |
| The fast path applies to **any** `GGML_TYPE_PTQ1_0` tensor (contiguous, `ne[2]==ne[3]==1`, `src1` F32, `ne[0] % 128 == 0`) — it is architecture-agnostic inside ggml | `kernels/ptq1-fast.inc` (`ptq1f_applies`) |
| There **is** a non-AVX-512 path: without AVX-512 the code delegates to `ptq1-avx2.inc` (`ptq1a_*`, AVX2 + AVX-VNNI dot when the build has it) | `kernels/ptq1-fast.inc`, `kernels/ptq1-avx2.inc` |
| `ptq1-drop.h` (page-drop after repack) is already `#if defined(__linux__)` — a no-op on Windows | `kernels/ptq1-drop.h` |
| Their performance claims (27B, 4× vs ik_llama.cpp, AVX2 = 3.5× the fork's own ternary kernel = 0.7× of their AVX-512 path, pp512 8.4× vs PrismML) are **self-reported**, with scripts in `bench/`. None of it is reproduced on my hardware yet | openset `README.md` |
| `openset-llm` itself is Linux-only (`install.sh` refuses non-Linux) and hardcodes the 27B model | `install.sh`, `serve` |

### The model format / the fork

| Fact | Source |
|---|---|
| PrismML's fork adds the `PTQ1_0` (dense trits, ~1.78 bpw) and `PQ2_0` (2-bit slots) ggml types, the Bonsai runtime, MTP/DFlash2 drafters | fork, model cards |
| The fork at `e3de715` has **Vulkan shaders for `PTQ1_0`**: `dequant_ptq1_0.comp`, `mul_mat_vec_ptq1_0.comp`, `mul_mat_vecq_ptq1_0.comp`, `ptq1_0.glsl` (also `ggml-cuda/`, `ggml-sycl/ptq1-t2.*`) | fork tree at that SHA |
| Upstream llama.cpp **rejects** `PTQ1_0` and `PQ2_0` as unknown types | model card (9B) |
| The same weights also ship as `Q2_0`, which runs on **upstream llama.cpp `b11556` or newer** | model card (9B) |
| Bonsai 2 weights sit in a Hadamard-rotated basis; the runtime must apply the matching transform to activations. A runtime that knows `Q2_0` but not Bonsai produces gibberish **without warning** | PrismML docs / model card |
| All Bonsai 2 files are **vision-language** (separate `mmproj` packs) on a **hybrid-attention** backbone (≈3 linear : 1 full), thinking **on by default** (3k+ thinking tokens on simple prompts; `chat_template_kwargs.enable_thinking=false` to disable) | model card (9B) |
| Licence: Apache-2.0 for weights, MIT for llama.cpp/ggml and for the openset patch set | NOTICE, model cards |

### Model inventory present on the Hub (verified via HF API — inventory only, no choice made)

| Repo | `PTQ1_0` | `PQ2_0` | `Q2_0` | extras |
|---|---|---|---|---|
| `prism-ml/Ternary-Bonsai-2-27B-gguf` | 5.54 GiB | 6.71 | 7.10 | F16, mmproj |
| `prism-ml/Ternary-Bonsai-2.5-27B-GGUF` | 5.58 | 6.76 | 7.15 | **PTQ1_0-mtp** 5.80 |
| `prism-ml/Ternary-Bonsai-2-9B-gguf` | 1.86 | 2.25 | 2.38 | PQ2_0-MTP-Q8_0, DFlash2, mmproj |
| `prism-ml/Ternary-Bonsai-2-4B-gguf` | 0.88 | 1.07 | 1.13 | PQ2_0-MTP-Q8_0, DFlash2, mmproj |
| `prism-ml/Ternary-Bonsai-2-2B-gguf` | 0.40 | 0.48 | 0.51 | mmproj |
| `prism-ml/Ternary-Bonsai-1.7B / 4B / 8B-gguf` | — | 0.43 / 1.00 / 2.03 | 0.43 / 1.00 / 2.03 | family 1: **no PTQ1_0 at all** |

Also on the Hub and relevant only as format precedent: `prism-ml/Ternary-Bonsai-2-27B-gguf-dev`.

### This machine (measured)

- CPU: `12th Gen Intel Core i7-12700H` — 14 cores / 20 threads, **AVX2 + AVX-VNNI, no AVX-512**
  (i.e. the "256-bit kernels" tier, *not* the fast AVX-512 path).
- RAM: 24 GB. OS: Windows 11 (10.0.26300).
- Toolchain present: git 2.43, cmake 3.28.1, ninja 1.11.1, Python 3.10, `hf` CLI 2.4.0,
  VS 2022 BuildTools at `C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools`.
- Vulkan SDK `1.4.3570` at `C:\VulkanSDK\1.4.3570.0`; a stock llama.cpp Vulkan build already works here.
- **No clang-cl / LLVM installed** — MSVC only. Consequence: `__AVX2__`/`__FMA__`/`__F16C__` are not
  the macros MSVC defines, and `__attribute__((always_inline))` / `__attribute__((aligned(N)))` /
  `pthread_mutex_t` / `aligned_alloc` in `ptq1-avx2.inc` need a small portability shim.
  The AVX-VNNI dot (`_mm256_dpbusd_epi32`) is gated on `__AVXVNNI__`, which MSVC does not define;
  the kernel file has a supported fallback (`PTQ1A_FORCE_MADD` → the `vpmaddubsw` dot).

---

## Decisions taken so far

- Engine under evaluation: **PrismML fork @ `43f31f4`** (prism HEAD as of 2026-11-27) plus only openset's
  kernels and their two `ggml-cpu.c` hooks. Branch `ptq1-cpu` on `kapojko/llama.cpp` (`36b99d75b`,
  `3e6e85f6f`); the older e3de715-based version is preserved locally as `backup/ptq1-cpu-e3de715`.
  Fork-side details: `D:\Github\llama-prism\TODO_ptq1-avx2-windows.md`.
- Patches are **never** applied by an end user: they live in a build script, users get binaries.
  No installers, no updaters (matches the "no nasty runners" constraint).
- Model files come from the Hub by `hf download` during development only; the shipped bundle is
  a fat offline archive (decision already made).
- Everything is measured before it is designed: no fine-tuning, no packaging, no `psw` changes
  until the numbers exist.
- Measurement rig lives in `util/` (see `util/README.md`): it uses psw's real system prompt and
  response parser, so failures are the ones `psw` would actually hit.

## Results so far (permanent, reproduce via `LOG_local_bundle.md`)

### Engine (i7-12700H, 6 P-cores, `-t 6`; tok/s prefill / decode)

| model | stock CPU (`prism` HEAD) | + openset kernels | Arc A550M (Vulkan) |
|---|---|---|---|
| 2-4B (895 MiB) | 21.1 / 14.5 | **82.8 / 24.0** | 217.3 / **60.3** |
| 2-9B (1.85 GiB) | 11.5 / 8.3 | **47.2 / 14.5** | 114.1 / **43.4** |
| 2.5-27B-PTQ1_0-mtp | 1.8 / 1.5¹ | 13.9 / 4.8¹ | 29.0 / 9.3¹ |

¹ measured on the old base, kernels are base-independent.

- The kernels still pay: **1.66-1.75× decode, ~4× prefill** over PrismML's *current* own kernel (they
  shipped an AVX2+VNNI `vec_dot` for this type in the meantime, which ate most of the old 3× advantage).
- The GPU wins anyway: the Arc is **2.5-3.0×** faster than patched CPU. "CPU-only instead of GPU" is the
  achievable framing, not "CPU beats GPU".

### Task quality (Bonsai, thinking on, card sampling, Arc)

| run | latency to `</command>` | mean tokens | correctness (human review) |
|---|---|---|---|
| 4B, 3 prompts | 5.2-16.8 s | 262-681 | **1/3** |
| 9B, 13 prompts | mean 10.4 s (2.7-31.1) | 423 (93-1209) | **9/13** |

`util/validate.ps1` (syntax + cmdlet/parameter existence) says 10/13 for the 9B run and 3/3 for the 4B
probe — it does **not** find the semantic failures, only 3 of the 4 there. See `TODO_validation.md`.

**Failure taxonomy** (what matters for any fine-tuning decision):

1. invalid PowerShell syntax (2 of 13 at 9B) — inline `if` in an expression, mangled
   `Sort-Object @{...}; {...}; -Descending`. Fixable by a parse-and-retry loop; `psw` already parses.
2. hallucinated identifiers (2 of 13) — `Compress-Archive -Exclude` (no such parameter),
   `Restart-Service PrintSpooler` (the name is `Spooler`, display name localized).
3. non-existent/wrong properties and inverted comparisons (4B) — `PSIsDirectory` (it is `PSIsContainer`),
   directory `Length` as a size, `(Get-Date) -lt $_.LastWriteTime`.
4. fidelity caveats in otherwise-correct answers — e.g. `-replace` + `Set-Content` rewrites newlines and
   encoding when making a `.bak`.

**More reasoning did not prevent these**: the longest 9B attempt (31 s, 1,209 tokens) was a syntax error,
while a correct cautious answer took 368 tokens.

### Open questions carried forward

- Is ~10 s (9B, Arc, thinking on) acceptable for `psw`, or must it be 2-3 s? Thinking-off quality is
  **not measured** — that A/B is the decisive missing datapoint.
- Is CPU-only still a requirement? If yes, 9B+thinking is out (~31 s) and 4B's measured quality (1/3) is
  the ceiling.
- Is a parse-retry loop acceptable product-wise (costs time only on failures)?
- 9B is already 9/13 first-shot; the remaining case for fine-tuning is the hallucinated-identifier class
  and terseness, not general capability.

## Open questions (unverified — do not act on these yet)

- Which model (size/quant/backbone) is good enough for PowerShell **and** bash command generation.
  No candidate has been tested on `psw`'s prompts.
- Whether a small ternary model is degraded in a way that matters for shell syntax (untested).
- Whether fine-tuning is needed at all, and on what data (depends on the previous two).
- Real latency budget for `psw` (target: command executable within ~2 s warm; unconfirmed).
- Whether a resident engine (prefix cache) beats one-shot per invocation on real hardware.
- Linux side: bash/zsh is required (PowerShell 7 is *not* an acceptable substitute).

## Next steps

- [x] Clone fork at `e3de715`, build **stock** with Vulkan + CPU; confirm `PTQ1_0` loads on both backends.
- [x] `llama-bench` baseline: `-ngl 99` (Vulkan) vs `-ngl 0` (stock CPU), `-p 512 -n 128 -t 6`.
- [x] Port `kernels/` to Windows/MSVC (shim) + apply `0001`; rebuild CPU-only; compare
      `GGML_PTQ1_FAST=7` vs `=0` in the same binary.
- [x] Rebase the branch onto `prism` HEAD `43f31f4`, re-port (2 hunks), re-gate, force-push.
- [x] Measure on `psw`-like prompts: 4B probe (3 prompts) and 9B (13 prompts), Arc, thinking on;
      results and failure taxonomy in **Results so far** above.
- [ ] 9B **thinking off** on the same 13 prompts — the decisive missing datapoint (quality vs latency).
- [ ] 4B on all 13 prompts, for a like-for-like number against 9B.
- [ ] Repair-loop experiment on the failing prompts (parse error fed back, temp > 0).
- [ ] Then, and only then: pick the model, decide on fine-tuning, write the `psw` provider.
- [ ] Consider `TODO_validation.md` items 1-2 before the next scoring run (they would have caught the
      4B `PSIsDirectory` and the 9B `PrintSpooler` automatically).

Longer-term directions (harness, LoRA, distillation, hardware): `TODO_training.md`. Not started; the
cheap harness work in there comes before any training.

Engine numbers and the comparison against the fork's own kernel: see **Results so far** above (the
earlier 2.8-3.2× / 6.8-7.9× figures were against the October kernel and are now historical).

Fork-side task list (Windows port, correctness status, open work):
`D:\Github\llama-prism\TODO_ptq1-avx2-windows.md` — that file is meant to become a branch of the fork.

## Links

Engine / kernels
- openset-llm: https://github.com/opensetlabs/openset-llm
- its patch set: https://github.com/opensetlabs/openset-llm/tree/main/patches
- its kernels: https://github.com/opensetlabs/openset-llm/tree/main/kernels
- its NOTICE (what is whose): https://github.com/opensetlabs/openset-llm/blob/main/NOTICE
- PrismML fork: https://github.com/PrismML-Eng/llama.cpp (branch `prism`, pinned `e3de715`)
- fruit of that fork's PTQ1_0 Vulkan work:
  https://github.com/PrismML-Eng/llama.cpp/tree/e3de715222b2667c54a267441159a5729f11155e/ggml/src/ggml-vulkan/vulkan-shaders
- upstream llama.cpp: https://github.com/ggml-org/llama.cpp

Models / format
- Bonsai docs (three packings, runtime matrix): https://docs.prismml.com/download/formats
- Bonsai demo repo (source of truth for running): https://github.com/PrismML-Eng/Bonsai-demo
- `prism-ml/Ternary-Bonsai-2-9B-gguf`: https://huggingface.co/prism-ml/Ternary-Bonsai-2-9B-gguf
- `prism-ml/Ternary-Bonsai-2-4B-gguf`: https://huggingface.co/prism-ml/Ternary-Bonsai-2-4B-gguf
- `prism-ml/Ternary-Bonsai-2-2B-gguf`: https://huggingface.co/prism-ml/Ternary-Bonsai-2-2B-gguf
- `prism-ml/Ternary-Bonsai-2-27B-gguf`: https://huggingface.co/prism-ml/Ternary-Bonsai-2-27B-gguf
- `prism-ml/Ternary-Bonsai-2.5-27B-GGUF`: https://huggingface.co/prism-ml/Ternary-Bonsai-2.5-27B-GGUF

`psw` side
- this repo's LLM seam (already there): `internal/llm/client.go`, `internal/llm/openai-compatible.go`
- shell abstraction to add later: `internal/powershell` (Windows) + a bash/zsh sibling
