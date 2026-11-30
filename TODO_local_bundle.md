# TODO: local (offline) inference bundle for `psw`

Status: **measurement record; the plan of record is `PLAN_local_bundle.md`.** Work so far lives on
branch `local-inference-harness` (this repo: `util/` harness + results + this doc) and on branch
`ptq1-cpu` of `kapojko/llama.cpp` (the patched engine). This file was the initial approach; the plan
supersedes it for decisions and next steps, and keeps the verified facts and measurements below.

Goal (plain): make `psw` work with no API keys on any of my machines — Windows (PowerShell) and Linux
(bash/zsh) — with the engine and the weights shipped next to it: no network, no installers, no updaters,
no background daemons beyond what the tool itself starts.

Decision shape, in practice: does a small local model emit a command that runs **unmodified** fast enough
to be useful in a shell. Success metric = first-shot validity (parses + every cmdlet/parameter/property/
identifier resolves on the real machine + does what was asked), measured on our own prompts.

---

## Verified facts that still matter

### Engine lineage

| Fact | Source |
|---|---|
| `openset-llm` is **not** a custom engine: a patch set on the PrismML llama.cpp fork, written against `e3de715` | their `install.sh` (`FORK_URL`, `FORK_SHA`), `NOTICE` |
| Engine delta = `kernels/` (9 files, ~208 KB) + `patches/0001..0010` (~164 KB); everything else is llama.cpp's | repo tree, `patches/apply.sh` |
| The kernel work is CPU-only. `0001` hooks `ggml_compute_forward_mul_mat` (+ workspace size); `0008`/`0009` add an attention kernel and q8_K/kv4/kv5/kv6 KV types; `0002..0007,0010` are runtime features (fusions, speculation, multistream, resume) | `patches/apply.sh` |
| The fast path applies to **any** `GGML_TYPE_PTQ1_0` tensor (contiguous, `ne[2]==ne[3]==1`, `src1` F32, `ne[0]%128==0`) — architecture-agnostic inside ggml | `kernels/ptq1-fast.inc` |
| There is a non-AVX-512 path: the code delegates to `ptq1-avx2.inc` (`ptq1a_*`, AVX2 + AVX-VNNI dot) | `kernels/ptq1-fast.inc` |
| `ptq1-drop.h` is already `#if defined(__linux__)` → no-op on Windows | `kernels/ptq1-drop.h` |
| Their headline numbers (4× vs ik_llama.cpp etc.) are self-reported and measured against their October baseline; not reproduced here | openset `README.md` |
| `openset-llm` itself is Linux-only and hardcodes the 27B model | `install.sh`, `serve` |

Our own measurement, on the current base (`prism` @ `43f31f4` + these kernels): the kernels are worth
**1.66–1.75× decode and ~3.9–4.1× prefill** over the fork's own current CPU kernel, and the Arc A550M is
**2.5–3.0×** faster than that. Numbers and caveats: **Results** below.

### Format and runtime

| Fact | Source |
|---|---|
| The PrismML fork adds `PTQ1_0` (dense trits, ~1.75 bpw) and `PQ2_0` (2-bit slots) ggml types, the Bonsai runtime, MTP/DFlash2 drafters | fork, model cards |
| The fork has **Vulkan shaders for `PTQ1_0`** (`dequant_ptq1_0.comp`, `mul_mat_vec_ptq1_0.comp`, `mul_mat_vecq_ptq1_0.comp`, `ptq1_0.glsl`); also CUDA and SYCL implementations | fork tree |
| Upstream llama.cpp **rejects** `PTQ1_0` and `PQ2_0` as unknown types | model card |
| The same weights ship as `Q2_0`, which runs on **upstream llama.cpp `b11556`+** | model card |
| Weights sit in a Hadamard-rotated basis; the runtime must apply the matching transform to activations, or the output is gibberish **with no warning** | PrismML docs / model card |
| These models are vision-language (separate `mmproj`), hybrid-attention, and **think by default** (3k+ thinking tokens on simple prompts; `chat_template_kwargs.enable_thinking=false` to disable) | model card |
| Licence: Apache-2.0 weights, MIT for llama.cpp/ggml and for the openset patch set | `NOTICE`, model cards |

### Model inventory on the Hub (verified via API — inventory, not a recommendation)

| Repo | `PTQ1_0` | `PQ2_0` | `Q2_0` | extras |
|---|---|---|---|---|
| `prism-ml/Ternary-Bonsai-2-27B-gguf` | 5.54 GiB | 6.71 | 7.10 | F16, mmproj |
| `prism-ml/Ternary-Bonsai-2.5-27B-GGUF` | 5.58 | 6.76 | 7.15 | **PTQ1_0-mtp** 5.80 |
| `prism-ml/Ternary-Bonsai-2-9B-gguf` | 1.86 | 2.25 | 2.38 | PQ2_0-MTP-Q8_0, DFlash2, mmproj |
| `prism-ml/Ternary-Bonsai-2-4B-gguf` | 0.88 | 1.07 | 1.13 | PQ2_0-MTP-Q8_0, DFlash2, mmproj |
| `prism-ml/Ternary-Bonsai-2-2B-gguf` | 0.40 | 0.48 | 0.51 | mmproj |
| `prism-ml/Ternary-Bonsai-1.7B / 4B / 8B-gguf` | — | 0.43 / 1.00 / 2.03 | same | family 1: **no PTQ1_0** |

### This machine (measured)

- CPU `12th Gen Intel Core i7-12700H`, 14C/20T, **AVX2 + AVX-VNNI, no AVX-512** (the "256-bit kernels" tier).
- 24 GB RAM, Windows 11 (10.0.26300), VS 2022 BuildTools (MSVC 19.41), Vulkan SDK 1.4.3570,
  Intel Arc A550M (`Vulkan1`) + Iris Xe (`Vulkan0`), git 2.43, cmake 3.28.1, Python 3.10, `hf` 2.4.0.
- **No clang-cl/LLVM**: MSVC only, hence the `PTQ1A_FORCE_MADD` fallback (no `vpdpbusd`) and the port
  shim described in the fork's TODO.

## Sources and local layout

| what | where |
|---|---|
| engine fork (used) | https://github.com/PrismML-Eng/llama.cpp — branch `prism`, this work on `43f31f400` |
| kernels + patch set (source) | https://github.com/opensetlabs/openset-llm — written against `e3de715222b2667c54a267441159a5729f11155e` (clone `d47281c`) |
| our branch | https://github.com/kapojko/llama.cpp — `ptq1-cpu` |

Local clones:

- `D:\Github\llama-prism` — the fork; branch `ptq1-cpu`. Builds: `build-ptq1\` (patched CPU, current base),
  `build\` (old base, Vulkan).
- `D:\Github\llama-head` — git worktree of the same clone at `43f31f4`; builds `build\` (stock CPU) and
  `build-vk\` (Vulkan incl. `llama-server`).
- `D:\Github\openset-llm` — upstream source of the kernels and patches, for diffing.

Weights in `D:\Models\` (`hf` CLI 2.4.0; `--local-dir` keeps the `<owner>--<repo>` layout):

```powershell
hf download prism-ml/Ternary-Bonsai-2-4B-gguf --include "Ternary-Bonsai-2-4B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf"
hf download prism-ml/Ternary-Bonsai-2-9B-gguf --include "Ternary-Bonsai-2-9B-PTQ1_0.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf"
hf download prism-ml/Ternary-Bonsai-2.5-27B-GGUF --include "Ternary-Bonsai-2.5-27B-PTQ1_0-mtp.gguf" --local-dir "D:\Models\prism-ml--Ternary-Bonsai-2.5-27B-GGUF"
```

| file | size |
|---|---|
| `Ternary-Bonsai-2-4B-PTQ1_0.gguf` | 0.88 GiB |
| `Ternary-Bonsai-2-9B-PTQ1_0.gguf` | 1.86 GiB |
| `Ternary-Bonsai-2.5-27B-PTQ1_0-mtp.gguf` | 5.79 GiB |

Build recipe, flags and the MSVC traps: see `TODO_ptq1-avx2-windows.md` §4 of the engine branch
(`D:\Github\llama-prism`).

## Decisions taken

- Engine: **PrismML fork @ `43f31f4`** + openset's kernels + their two `ggml-cpu.c` hooks. Branch
  `ptq1-cpu` on `kapojko/llama.cpp`. Details, port table and open engine work:
  `D:\Github\llama-prism\TODO_ptq1-avx2-windows.md` (committed on that branch).
- Patches are never applied by an end user: they live in a build script, users get binaries.
- Weights are downloaded during development only; the shipped bundle is a fat offline archive.
- Measurement rig in `util/` uses psw's own system prompt and response parser, so the failures measured
  are the ones psw would hit.
- Nothing gets designed (fine-tuning, packaging, provider) before the numbers exist.

## Results

### Engine (i7-12700H, `-t 6`, tok/s prefill / decode)

| model | stock CPU (`prism` HEAD) | + openset kernels | Arc A550M (Vulkan) |
|---|---|---|---|
| 2-4B (895 MiB) | 21.1 / 14.5 | **82.8 / 24.0** | 217.3 / **60.3** |
| 2-9B (1.85 GiB) | 11.5 / 8.3 | **47.2 / 14.5** | 114.1 / **43.4** |
| 2.5-27B-PTQ1_0-mtp | 1.8 / 1.5¹ | 13.9 / 4.8¹ | 29.0 / 9.3¹ |

¹ before the engine branch was rebased; the kernel code has not changed since.

### Answer quality (these models, thinking on, card sampling, Arc)

| run | latency to `</command>` | tokens | correctness (human review) |
|---|---|---|---|
| 4B, 3 prompts | 5.2–16.8 s | 262–681 | **1/3** |
| 9B, 13 prompts | 10.4 s mean (2.7–31.1) | 423 mean (93–1209) | **9/13** |

`util/validate.ps1` (syntax + cmdlet/parameter existence) flags 3 of the 4 nine-B failures and **none** of
the 4B semantic ones. Sharpening it is PLAN Phase 1.1.

**Failure taxonomy** — what any fix must target:

1. invalid PowerShell syntax (2/13 at 9B): inline `if` inside an expression; mangled
   `Sort-Object @{...}; {...}; -Descending`. A parse-and-retry loop fixes this class; psw already parses.
2. hallucinated identifiers (2/13): `Compress-Archive -Exclude` (no such parameter),
   `Restart-Service PrintSpooler` (the name is `Spooler`). Needs an existence check, not more reasoning.
3. non-existent properties / inverted comparisons (4B): `PSIsDirectory` (it is `PSIsContainer`), a
   directory's `Length` used as its size, `(Get-Date) -lt $_.LastWriteTime`.
4. fidelity caveats inside correct answers: `-replace` + `Set-Content` rewrites newlines and encoding.

**More reasoning did not prevent them**: the longest 9B attempt (31 s, 1,209 tokens) was a syntax error,
while a correct cautious answer took 368 tokens.

## Open questions

Resolved by `PLAN_local_bundle.md` (rev. 3):

- **Parse-retry loop**: yes — PLAN §2.4, max 2 repair rounds, validator JSON fed back as tool results.
- **CPU-only requirement**: no hard requirement — both CPU and Vulkan paths ship; the edge laptop
  (CPU-only) is accepted on correctness alone, no latency gate.
- **Latency target**: no fixed gate — a measured envelope per machine; budgets set after real data.
- **Bash/zsh**: deferred to a follow-up phase (flagged deviation in PLAN); the chosen model must be
  re-validated for bash then. PowerShell 7 is still not a substitute for 5.1 — both are in scope.

Still open:

- **Thinking on or off?** On means 423 tokens / 10.4 s mean on the Arc; off is unmeasured. This is the
  decisive next datapoint (PLAN Phase 0.1 decides D5; thinking-off stays a candidate ship config).
- Which model is good enough — no candidate has been tested beyond the two above; the PLAN ladder
  now includes a small-specialist (0.5–2B, Q4/Q8, no ternary) rung.

## Next steps

Done, for reference: stock engine built and measured; kernels ported to MSVC; branch rebased onto
`prism` HEAD, re-gated and pushed; harness written; 4B probe and 9B full run measured and reviewed.

- [ ] 9B **thinking off** on the same 13 prompts (quality vs latency — the decisive comparison).
- [ ] 4B on all 13 prompts, for a like-for-like number against 9B.
- [ ] Repair-loop experiment on the failing prompts (parser error fed back, temp > 0).
- [ ] Validation toolchain before the next scoring run — PLAN Phase 1.
- [ ] Then: pick the model, decide whether training is needed, write the provider — PLAN Phases 2–3.

## Further reading

Engine
- upstream llama.cpp: https://github.com/ggml-org/llama.cpp
- the fork's `PTQ1_0` Vulkan shaders: https://github.com/PrismML-Eng/llama.cpp/tree/prism/ggml/src/ggml-vulkan/vulkan-shaders

Models / format
- Bonsai docs (three packings, runtime matrix): https://docs.prismml.com/download/formats
- Bonsai demo (source of truth for running these): https://github.com/PrismML-Eng/Bonsai-demo
- model repos: `prism-ml/Ternary-Bonsai-2-{2B,4B,9B,27B}-gguf`, `prism-ml/Ternary-Bonsai-2.5-27B-GGUF`

`psw` side
- LLM seam already present: `internal/llm/client.go`, `internal/llm/openai-compatible.go`
- shell abstraction to add: `internal/powershell` (Windows) + a bash/zsh sibling
- harness: `util/` (`README.md`), results: `util/results/`
- plan of record: `PLAN_local_bundle.md`
