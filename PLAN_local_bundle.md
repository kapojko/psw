# PLAN: local (offline) inference bundle for `psw`

Status: **agreed plan, not started.** Builds on the measurement record in `TODO_local_bundle.md`.
All earlier planning notes (validation, training) are folded into this file.

Scope of this iteration: **Windows / PowerShell only** (both 7.x and 5.1 — the validator and knowledge
index key off `$PSVersionTable` and probe the actual machine; version-sensitive checks are
gated accordingly). bash/zsh support is deferred to a follow-up phase after the whole chain
(validation → harness → model → bundle) works end-to-end for PowerShell.

---

## Decisions taken (from discussion)

| # | Decision | Rationale |
|---|---|---|
| D1 | Validation is **fully deterministic** — no LLM judge in the scoring loop | Reproducible, fast, no GPU contention. "Does it do what was asked" is encoded as executable assertions per task (Terminal-Bench-style: instruction + fixture + tests) |
| D2 | Execution tasks run on the **Windows host in per-task fixture sandboxes**, not containers | Deterministic existence checks (modules, drives, PS 5.1 quirks) are only real on the host; Windows containers are heavy and differ from the target env; psw tasks are mostly filesystem/query tasks, safely fixturable. Service-class tasks are static-check-only (no admin in the suite) |
| D3 | Teacher model = **Qwen3.8-Flash-Next** (180B-A6B MoE, AA Intelligence Index 28 — above Mistral Large, on par with GPT-6 Luna), run locally on the Linux box as an IQ3_XSS Strata finetune | Strong enough both as SFT teacher and, if ever needed, as an advisory reviewer (it is used for real coding work already). It is kept out of the *scoring loop* purely for reproducibility and speed (D1), not for lack of capability. Every teacher sample still passes the deterministic filter before entering the dataset |
| D4 | Harness uses **native OpenAI-style tool calling** | Bonsai 2 models support it natively (Bonsai-demo `TOOLS.md`); `llama-server` already implements the tool parser. No hand-rolled text protocol |
| D5 | **Thinking ON** for the shipped model | Expectation: small models fail without thinking. Latency budget: ≤10 s typical, 30–40 s acceptable for complex requests. (Still confirmed empirically in Phase 0) |
| D6 | Shipped artifact is **PTQ1_0**; a LoRA path produces a **Q4 artifact first**, ternarization is a separate risk-gated step | LoRA cannot train on ternary GGUF. Re-ternarization (dense → PTQ1_0, Hadamard-rotated basis) is the riskiest step in the plan and gets an early throwaway spike (Phase 0.2) |
| D7 | LoRA training happens on the **Xeon E5-2690V4 machine** (64 GB DDR4, RX 7800 XT 16 GB + RX 7600 XT 16 GB, HIP/ROCm installed) | Dedicated training box; validation/inference rigs stay free. Backup if RDNA3 QLoRA proves unusable: workstation RTX 3090 Ti (CUDA) or a rented cloud GPU (RTX 6000 Ada class) |
| D8 | Engine = PrismML fork `ptq1-cpu` branch (existing decision, unchanged) | Measured: kernels worth 1.66–1.75× decode / ~4× prefill; Vulkan on Arc is 2.5–3× over patched CPU |

## Targets (definition of done for the model question)

- **First-shot validity ≥ 80 %** on the ≥35-task execution suite, scored with zero human review,
  on a 4B-class local model inside the harness. (Baseline to beat, human-reviewed on the old 13-prompt
  set: 9B = 9/13 ≈ 69 %, 4B = 1/3.)
- **Latency**: ≤ 10 s typical, ≤ 40 s worst case, thinking on, on mid-tier reference hardware
  (i7-12700H patched-CPU and/or Arc A550M Vulkan), with a resident server + prefix cache.
- **Fully offline**: bundle runs with no network, no API keys, on a clean Windows machine.

### Machine fleet (roles)

| machine | hardware | role |
|---|---|---|
| dev laptop | i7-12700H, 24 GB, Arc A550M (Vulkan) | primary validation + inference rig; engine measurement baseline (existing numbers) |
| workstation | Ryzen 9 5900X, 64 GB, RTX 3090 Ti + RTX 5060 | validation + inference (CUDA/Vulkan cross-check); backup training rig |
| second laptop | Ryzen 5 6600H, 32 GB, RTX 3050 Ti | validation + inference (mid-tier CUDA/Vulkan cross-check) |
| edge laptop | Ryzen 3 3200U, 32 GB, no usable GPU | **low-end acceptance target**: CPU-only bundle must remain usable here |
| training box | Xeon E5-2690V4, 64 GB, RX 7800 XT 16 GB + RX 7600 XT 16 GB (HIP/ROCm) | LoRA training (D7) |
| teacher box (Linux) | 64 GB RAM + 32 GB VRAM | hosts Qwen3.8-Flash-Next IQ3_XSS (Strata finetune) for dataset generation (D3) |

All Windows machines are validation targets: the suite and the static validator must produce the same
verdicts for the same commands regardless of which rig runs them (existence checks naturally differ
per machine — the recorded results must carry the machine id).

If Phase 2 (harness, no training) already hits the targets with 4B, **Phase 3 is skipped**.
If 4B plateaus below target, escalate in order: LoRA-4B → plain 9B → LoRA-9B → different base.

---

## Phase 0 — Spikes and decision gates (cheap, resolves the big risks first)

- [ ] **0.1 Thinking on/off confirmation.** 9B thinking-off on the 13 legacy prompts; 4B on all 13.
      Already the top "next step" in `TODO_local_bundle.md`. Output: confirms D5, gives the latency
      envelope the harness must live in.
- [ ] **0.2 Ternarization round-trip spike (no LoRA).** Take a small dense model (or the Bonsai dense
      lineage if published), run it through an OpenBonsai-style dense → PTQ1_0 pipeline
      (github.com/esokullu/openbonsai), compare quality against PrismML's own PTQ1_0 of the same model.
      **Gate for D6**: if the round-trip degrades badly or the tooling can't reproduce Prism's rotated
      basis, the trained model ships as Q4 GGUF and ternary stays only for untrained models.
- [ ] **0.3 4B tool-calling verification.** Does Ternary-Bonsai-2-4B emit valid OpenAI-style
      `tool_calls` through the fork's `llama-server`? (Documented for 27B/9B; unverified for 4B.)
      **Gate for D4 at 4B**: if 4B can't tool-call reliably, either the harness degrades to
      prompt-embedded knowledge injection for 4B, or 9B becomes the floor.
- [ ] **0.4 Dense base lineage research.** Determine what dense weights Bonsai-2-4B derives from
      (Qwen3.5-4B per PrismML docs) and whether they're obtainable for LoRA. Also research the
      GGUF-LoRA-runtime-adapter route (precedent: AtomicChat's PTQ1_0 GGUF LoRA) and QLoRA-on-GGUF
      training (unsloth-style). Output: ranked LoRA options for Phase 3.

Phase 0 is days, not weeks, and every later phase depends on its answers.

## Phase 1 — Validation toolchain (before the harness: the harness repair loop consumes it)

### 1.1 Static validator

Sharpen `util/validate.ps1` into a layered validator with `-Json` output:

- existing: syntax parse + cmdlet/parameter existence;
- **property existence**: cmdlet → sample-object map (`Get-ChildItem` → `FileInfo`/`DirectoryInfo`,
  `Get-Process` → `Process`, …), resolve via `Get-Member` on a representative object, allow common
  `PSObject` members; skip unresolvable pipelines (never guess);
- **bare-identifier existence**: services (`Get-Service -Name`, not display name), processes, modules
  (`Get-Module -ListAvailable`), drives; skip wildcards/variables;
- **pipeline-shape lint** (warning, not failure): `Sort-Object`/`Where-Object` on a property the
  pipeline never produced;
- **risk flags** (warning): destructive verbs without `-WhatIf`/`-Confirm`, writes outside cwd;
- **semantic heuristics**: inverted date comparisons, directory `Length`, `-Encoding UTF8` BOM
  behavior (version-gated: differs between PS 5.1 and 7);
- **machine-readable JSON**: `{id, syntax, cmdlets[], parameters[], properties[], identifiers[],
  warnings[], risky[]}` — consumed by the bench runner and later by the harness repair loop;
- **regression fixtures**: known-bad commands from the 4B/9B runs as `util/validation_cases.jsonl`
  + `-SelfTest`;
- optional `PSScriptAnalyzer` integration when installed, degrade gracefully;
- deferred: parameter-set validity, executing the command inside the validator.

### 1.2 Execution suite (the trustful 30+ task validation)

Task format (Terminal-Bench-shaped), one directory per task under `util/suite/tasks/<family>/<id>/`:

```
task.json     { prompt, family, timeout_s, risk, static_only? }
fixture.ps1   creates the sandbox state (files, dirs, test processes) in $WorkDir
assert.ps1    runs after the candidate command; exit 0 = pass, writes JSON verdict
```

Runner (`util/suite/run.ps1` or Go under `util/`):

1. create a fresh temp `$WorkDir` per task; run `fixture.ps1`;
2. obtain the candidate command (from the harness/psw under test — the runner is model-agnostic);
3. static-validate first (1.1) — a static failure is scored without executing;
4. execute inside a `Start-Job` with the task timeout, cwd = `$WorkDir`, no elevation,
   dangerous-verb denylist as a safety net;
5. run `assert.ps1`; record `{task, command, static_json, executed, exit, assert_json, latency}`
   into `util/results/<run-id>/results.jsonl`.

Task set: **≥35 tasks**, balanced across the families already observed in real failures —
size sorting / human-readable formatting, port→PID→process, archive with exclusions, file search &
filter by date/extension, content grep & replace, process management (fixture-spawned processes only),
CSV/JSON wrangling, date math. Service tasks are `static_only` (existence check, no execution).
Every task must be fixture-able without admin rights.

**Done when**: re-scoring the two legacy runs (4B×3, 9B×13) through the suite reproduces the
human-review verdicts on all mechanically-decidable rows, with zero human input.

## Phase 2 — Embedded harness (psw's local provider)

### 2.1 Engine integration shape

- `psw` spawns and manages a **resident `llama-server`** child process (PrismML fork build,
  `--jinja` for tool parsing, prefix cache / KV retention, thinking enabled per D5).
- Provider plugs into the existing LLM seam: `internal/llm/client.go` +
  `internal/llm/openai-compatible.go` — a local OpenAI-compatible provider, no new protocol.
- New `internal/powershell` package: environment probing, knowledge index, validator invocation
  (the shell abstraction seam anticipated in `TODO_local_bundle.md`; bash sibling comes in the
  deferred Linux phase).

### 2.2 Tools (OpenAI function-calling schema, per D4)

Small, known-format tool set — the model is trained to recognize exactly this shape:

| tool | purpose | notes |
|---|---|---|
| `list_commands` | filtered local knowledge index: cmdlets + parameter names/aliases for the task domain | direct fix for invented cmdlets |
| `get_help` | `Get-Help <cmdlet> -Parameter *` trimmed to the parameters the request implies | never dump whole pages — prefill is latency |
| `validate_command` | run the 1.1 static validator, return its JSON errors | the repair-loop backbone |

System prompt carries an **environment block** (OS build, PS version, module list, drives, cwd) and
**strongly mandates**: check `validate_command` before finalizing; on errors, fix and re-validate.

### 2.3 Knowledge index

Built once per machine (cached, invalidated on module changes): every cmdlet with parameters/aliases,
module list, PS/OS version, drive list. Query results are injected per request via `list_commands`
(50–150 relevant tokens), not guessed by the model.

### 2.4 Verify → repair loop

On validator failure: append the error JSON as the tool result (native tool-call round-trip, the
format the model was trained on), let the model iterate. Max 2 repair rounds, then fall back to
presenting candidates / a clarifying question instead of a confident wrong command.

### 2.5 Measure, don't argue

Run the Phase 1 suite after every harness change: 4B and 9B, thinking on, CPU and Vulkan.
Record in `util/results/`. **Gate**: harness + 9B should clearly beat the 9/13 baseline;
harness + 4B decides whether Phase 3 is needed at all.

## Phase 3 — Model: LoRA and ternarization (only if Phase 2 plateaus below target)

### 3.1 Baselines in the harness (no training)

- 4B PTQ1_0 (1.67 bpw) and 4B Q8_0/BF16 on the full suite → quantization gap at 4B;
- 9B PTQ1_0 on the full suite → the untrained ceiling;
- latency/quality spot-checks on the edge laptop (CPU-only) so the low-end target is measured,
  not assumed.

### 3.2 Data pipeline (the expensive part; runs on this laptop + teacher wherever it lives)

- Seeds: real `psw` usage + the suite's task families (never the suite tasks themselves —
  the eval slice is family-disjoint and frozen).
- Teacher: **Qwen3.8-Flash-Next** generates SFT samples **in harness format** — i.e. including the
  tool-call round-trips (`list_commands` / `get_help` / `validate_command` / repair), so the student
  learns to use the harness, not to replace it. Multiple samples per prompt for diversity.
- **Filter = the Phase 1 toolchain**: keep only samples whose final command passes static validation
  *and* the task's execution assertions (fixture-built ad-hoc tasks for generated prompts).
  Validity beats volume.
- Volume: a few thousand pairs for format/idiom; balance families; dedup; hold out ~10 %.
- Reproducibility: dataset, filter version, and eval results versioned alongside the adapter.

### 3.3 LoRA training (on the 32 GB VRAM machine, per D7)

Route decided by Phase 0.4, in preference order:

1. dense base (Qwen3.5-4B lineage) → QLoRA → merge → **Q4 GGUF artifact** (ships even if 3.4 fails);
2. GGUF-LoRA adapter trained on the Bonsai base directly (AtomicChat precedent), applied at runtime;
3. fallback: no ternary for the trained model (D6 gate failed) — Q4/Q8 is the shipped artifact.

Training rig: Xeon + RX 7800 XT over ROCm/HIP (already installed), per D7. Gate: a one-day QLoRA
smoke test (4B base, 2k ctx) before the data pipeline is scaled up; if RDNA3 tooling fails,
fall back to the RTX 3090 Ti or a rented RTX 6000 Ada-class GPU.

### 3.4 Ternarization (gated by Phase 0.2)

Merged dense/LoRA model → PTQ1_0 via the validated pipeline. Evaluate **both** artifacts on the suite:
Q4-merged and PTQ1_0. Ship PTQ1_0 only if the quality delta is inside noise.

### 3.5 Escalation ladder

Trained-4B < target → plain 9B in harness → LoRA-9B → different base model. One rung at a time,
each measured on the same frozen suite.

## Phase 4 — Engine binaries (parallelizable with Phases 1–3)

- [ ] Reproducible build scripts for `kapojko/llama.cpp` `ptq1-cpu` (pinned SHA):
      CPU (AVX2+VNNI tier; AVX-512 tier optional) and Vulkan; `llama-server` is the shipped binary.
- [ ] Smoke-test the Vulkan build on a non-Arc GPU machine and the CPU build on a GPU-less machine.
- [ ] License hygiene: MIT (llama.cpp/ggml, openset patches) NOTICE bundle; Apache-2.0 for weights;
      Qwen Community License 1.0 does **not** apply to shipped artifacts (teacher output is data, but
      keep a note in the bundle's legal file).

## Phase 5 — psw integration and bundle

- [ ] Bundle layout next to `psw.exe`: `engine/` (binaries), `models/` (GGUF + mmproj if kept),
      `index/` (machine knowledge cache location), versions pinned in a manifest.
- [ ] First-run: build the knowledge index; no network calls anywhere (`psw` local mode works
      with networking disabled — test it).
- [ ] Distribution: **fat offline zip first** (matches the original "no installers" decision);
      an installer is a later convenience layer, flagged as a deviation from `TODO_local_bundle.md`
      and decided at packaging time.
- [ ] Update `docs/CODE.md` for every structural change (repo rule).
- [ ] Acceptance test on the edge laptop (CPU-only path) before declaring the bundle done.

---

## Risks, ranked

| risk | hit | mitigation |
|---|---|---|
| Re-ternarization can't reproduce Prism's rotated basis / quality | trained model can't ship as PTQ1_0 | Phase 0.2 spike before any training spend; D6 fallback = ship Q4 |
| 4B can't tool-call reliably | harness design invalid at 4B | Phase 0.3; fallback = prompt-embedded index injection or 9B floor |
| Dense base for Bonsai-4B unobtainable | LoRA route 1 dead | Phase 0.4; routes 2/3 in §3.3 |
| Execution suite can't fixture some task families | suite coverage holes | keep such tasks `static_only`; coverage tracked per family |
| Teacher style drift: filtering guarantees validity, not elegance | dataset of valid-but-clunky commands | few-shot canonical recipes from hand-written exemplars seed the teacher's style; spot-review a sample of each family |
| AMD training stack: RDNA3 QLoRA over ROCm — gfx1101 support is partial and two 16 GB cards don't pool for one run (HIP/ROCm is installed, but untested for training) | Phase 3 blocked or slow | One-day QLoRA smoke test on the Xeon box before scaling the data pipeline; fallback = RTX 3090 Ti (CUDA) or rented RTX 6000 Ada-class GPU |
| Tool round-trips blow the latency budget | >10 s typical | prefill measurements per round-trip in Phase 2.5; cap repairs at 2; prefix cache |

## Open items (not blocking Phase 0–1)

- Installer vs fat-zip final call (Phase 5).
- Whether mmproj/vision is stripped from shipped weights (text-only use; smaller bundle).
- MTP/DFlash2 drafters: the fork supports them for Bonsai — free decode speedup, evaluate in Phase 2.5.
- bash/zsh follow-up phase: separate plan once PowerShell chain ships.

## Housekeeping

- `TODO_local_bundle.md` stays as the measurement record / initial task description until Phase 2
  completes; this file is the single plan of record.
