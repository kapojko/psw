# PLAN: local (offline) inference bundle for `psw`

Status: **agreed plan, not started (rev. 4 — §2.2 redesigned: two-tool grep harness, validate-on-submit; targets, validator, tiers, locale, run modes settled).** Builds on the
measurement record in `TODO_local_bundle.md`. All earlier planning notes (validation, training)
are folded into this file.

Scope of this iteration: **Windows / PowerShell only** (both 7.x and 5.1 — the validator and knowledge
index key off `$PSVersionTable` and probe the actual machine; version-sensitive checks are
gated accordingly, including PS7-only syntax). bash/zsh support is deferred to a follow-up phase
after the whole chain (validation → harness → model → bundle) works end-to-end for PowerShell.
**Flagged deviation** from the original goal in `TODO_local_bundle.md` (Windows + Linux): the model
chosen here must be re-validated for bash in that phase, not assumed to transfer.

## Status (keep updated through the implementation)

Values: `NOT STARTED` · `IN PROGRESS` · `DONE` · `SKIPPED` · `BLOCKED`.

| Phase | Scope | Status |
|---|---|---|
| 0 | Spikes and decision gates: 0.1 thinking on/off · 0.2 ternarization round-trip · 0.3 4B tool-calling · 0.4 dense lineage / small-specialist research | NOT STARTED |
| 1 | Validation toolchain: 1.1 validator inside psw · 1.2 execution suite (easy/medium, bare/harness runner) | NOT STARTED |
| 2 | Embedded harness: local provider, tools, knowledge corpus, repair loop, measurements | NOT STARTED |
| 3 | Model: baselines, data pipeline, training, ternarization, escalation (conditional — only if Phase 2 plateaus) | NOT STARTED |
| 4 | Engine binaries: reproducible builds, smoke tests, license hygiene (parallelizable with 1–3) | NOT STARTED |
| 5 | psw integration and bundle: layout, offline first-run, backend selection, UX, acceptance | NOT STARTED |

---

## Decisions taken (from discussion)

| # | Decision | Rationale |
|---|---|---|
| D1 | Validation is **fully deterministic** — no LLM judge in the scoring loop | Reproducible, fast, no GPU contention. "Does it do what was asked" is encoded as executable assertions per task (Terminal-Bench-style: instruction + fixture + tests) |
| D2 | Execution tasks run on the **Windows host in per-task fixture sandboxes**, not containers | Deterministic existence checks (modules, drives, PS 5.1 quirks) are only real on the host; Windows containers are heavy and differ from the target env; psw tasks are mostly filesystem/query tasks, safely fixturable. Service-class tasks are static-check-only (no admin in the suite) |
| D3 | Teacher model = **Qwen3.8-Flash-Next** (180B-A6B MoE, AA Intelligence Index 28 — above Mistral Large, on par with GPT-6 Luna), run locally on the Linux box as an IQ3_XSS Strata finetune | Strong enough both as SFT teacher and, if ever needed, as an advisory reviewer (it is used for real coding work already). It is kept out of the *scoring loop* purely for reproducibility and speed (D1), not for lack of capability. Every teacher sample still passes the deterministic filter before entering the dataset |
| D4 | Harness uses **native OpenAI-style tool calling** | Bonsai 2 models support it natively (Bonsai-demo `TOOLS.md`); `llama-server` already implements the tool parser. No hand-rolled text protocol |
| D5 | **Thinking ON is the default hypothesis, not a settled decision** | Expectation: small models fail without thinking — but measured 9B thinking-on latency (10.4 s mean on Arc, ~31 s patched CPU, *before* tool round-trips) already exceeds any comfortable budget. Phase 0.1 decides on/off; thinking-off stays a candidate ship config, especially for a finetuned specialist. Latency is a measured envelope, not a gate (see Targets) |
| D6 | Untrained models: **both full-scale and ternary are evaluated**, PTQ1_0 is the intended ship format; a LoRA path produces a **Q4_K_M artifact first**, ternarization is a separate risk-gated step | LoRA cannot train on ternary GGUF. Re-ternarization (dense → PTQ1_0, Hadamard-rotated basis) is the riskiest step in the plan and gets an early throwaway spike (Phase 0.2). Ternary stays on the ladder because its payoff is real for CPU decode: AVX2 kernels + ~half the memory bandwidth ≈ 2× decode speed. But below ~2B parameters Q4 is already small and fast, so the small-specialist rung (§3.5) skips ternary entirely |
| D7 | LoRA training happens on the **Xeon E5-2690V4 machine** (64 GB DDR4, RX 7800 XT 16 GB + RX 7600 XT 16 GB, HIP/ROCm installed) | Dedicated training box; validation/inference rigs stay free. Backup if RDNA3 QLoRA proves unusable: workstation RTX 3090 Ti (CUDA) or a rented cloud GPU (RTX 6000 Ada class) |
| D8 | Engine = PrismML fork `ptq1-cpu` branch (existing decision, unchanged) | Measured: kernels worth 1.66–1.75× decode / ~4× prefill; Vulkan on Arc is 2.5–3× over patched CPU |
| D9 | Harness tool set = **`search` (grep over a disk corpus) + `submit_command` (validate-on-submit)**; system prompt is fully procedural | Prefill wall: full cmdlet index ≈ 15–17k tokens vs ~300-token capped grep slices (measured: 681 cmdlets on the dev laptop). Grep leverages the model's existing coding-agent prior. Structural validation can't be skipped and saves a round-trip + double decode of the command. Small models can't calibrate confidence, so prompt rules are actions ("search each cmdlet you will use"), not judgments ("don't invent") |

## Targets (definition of done for the model question)

The earlier fixed ≥80 % gate was dropped as ungrounded. Targets are tiered and result-driven:

- **Easy-tier tasks: 100 % validity** on the execution suite, scored with zero human review.
  A miss on an easy task is a bug to investigate, not statistical noise. (Suite tasks carry a
  `tier` field; the easy tier must be large enough for this to mean something.)
- **Medium-tier tasks: measured and reported per family, no fixed gate.** Some prompts will defeat
  any model one-shot; the ship decision is judgment on the real results, including how gracefully
  the harness fails (repair loop, candidates, clarifying question).
- **Decisions ride on harness-mode metrics.** Every evaluation runs paired bare/harness (§1.2);
  ship / training / escalation gates use the harness numbers, bare is the attribution baseline.
  Harness A/B arms: **search policy** (grounded-mandatory vs encouraged, §2.2) and thinking on/off (D5).
- Validity is reported **both first-shot and post-repair** (≤2 repair rounds). Post-repair is the
  user-experienced number; first-shot is the diagnostic.
- **Latency: a measured envelope, not a gate.** Recorded per machine (resident server + prefix
  cache) for every run; budgets are set only after Phase 0.1 / 2.5 data exists. The legacy numbers
  (9B thinking-on: 10.4 s mean on Arc, ~31 s patched CPU, no tool round-trips) are the starting
  point, not a target.
- **Fully offline**: bundle runs with no network, no API keys, on a clean Windows machine.

Context only, not comparable baselines: the legacy human-reviewed runs (9B = 9/13, 4B = 1/3) used
the old 13-prompt set and human semantic review; suite scores are deterministic and on new tasks.

### Machine fleet (roles)

| machine | hardware | role |
|---|---|---|
| dev laptop | i7-12700H, 24 GB, Arc A550M (Vulkan) | primary validation + inference rig; engine measurement baseline (existing numbers) |
| workstation | Ryzen 9 5900X, 64 GB, RTX 3090 Ti + RTX 5060 | validation + inference (CUDA/Vulkan cross-check); backup training rig |
| second laptop | Ryzen 5 6600H, 32 GB, RTX 3050 Ti | validation + inference (mid-tier CUDA/Vulkan cross-check) |
| edge laptop | Ryzen 3 3200U, 32 GB, no usable GPU | **low-end acceptance target**: CPU-only bundle must pass the suite here — **correctness only, no latency gate** |
| training box | Xeon E5-2690V4, 64 GB, RX 7800 XT 16 GB + RX 7600 XT 16 GB (HIP/ROCm) | LoRA training (D7) |
| teacher box (Linux) | 64 GB RAM + 32 GB VRAM | hosts Qwen3.8-Flash-Next IQ3_XSS (Strata finetune) for dataset generation (D3) |

All Windows machines are validation targets: the suite and the static validator must produce the same
verdicts for the same commands regardless of which rig runs them (existence checks naturally differ
per machine — the recorded results must carry the machine id).

If Phase 2 (harness, no training) already hits the easy-tier target with acceptable medium-tier
results, **Phase 3 is skipped**. Otherwise escalate one rung at a time (§3.5), each measured on the
same frozen suite. Phase 2 is the real decision point: the observed failures are knowledge failures,
which the harness fixes mechanically — training may only be needed for the medium tier, latency,
and the edge story.

---

## Phase 0 — Spikes and decision gates (cheap, resolves the big risks first)

- [ ] **0.1 Thinking on/off measurement (bare mode).** 9B thinking-off on the 13 legacy prompts; 4B on all 13.
      Output: decides D5 (on/off; possibly adaptive — off for trivial requests, on for hard ones),
      and gives the first real latency envelope. Note the legacy numbers were measured without tool
      round-trips; the harness adds prefill + decode per round.
- [ ] **0.2 Ternarization round-trip spike (no LoRA) — only if a ternary rung is pursued.** First
      verify the fork actually ships dense → PTQ1_0 conversion tooling (and its calibration needs).
      Then run a small dense model through an OpenBonsai-style pipeline
      (github.com/esokullu/openbonsai), compare quality against PrismML's own PTQ1_0 of the same model.
      Prefer the real Bonsai dense lineage if 0.4 finds it — a round-trip on a *different* model is
      weak evidence about reproducing Prism's rotated basis for Bonsai specifically.
      **Gate for D6**: if the round-trip degrades badly or the tooling can't reproduce the rotated
      basis, trained models ship as Q4_K_M GGUF and ternary stays only for untrained models.
- [ ] **0.3 4B tool-calling verification.** Does Ternary-Bonsai-2-4B emit valid OpenAI-style
      `tool_calls` through the fork's `llama-server`? (Documented for 27B/9B; unverified for 4B.)
      **Gate for D4 at 4B**: if 4B can't tool-call reliably, either the harness degrades to
      prompt-embedded knowledge injection for 4B, or 9B becomes the floor. The outcome **freezes the
      harness format** before any Phase 3.2 teacher data is generated.
- [ ] **0.4 Dense base lineage research.** Determine what dense weights Bonsai-2-4B derives from
      (Qwen3.5-4B per PrismML docs) and whether they're obtainable for LoRA. Also research the
      GGUF-LoRA-runtime-adapter route (precedent: AtomicChat's PTQ1_0 GGUF LoRA) and QLoRA-on-GGUF
      training (unsloth-style). **Add: small-specialist candidates** — 0.5–2B dense bases (incl.
      whatever Bonsai-2-2B derives from) for full finetune or LoRA-merge, shipped as Q4_K_M/Q8_0 with
      no ternarization; this is the best-supported training path and deletes the re-ternarization
      risk. Output: ranked training options for Phase 3, small specialist included.

Phase 0 is days, not weeks, and every later phase depends on its answers.

## Phase 1 — Validation toolchain (before the harness: the harness repair loop consumes it)

### 1.1 Static validator — inside psw, one code path

Build the layered validator **inside psw** (`internal/powershell`), not as a standalone script:
the PowerShell logic (AST + metadata) lives in a `go:embed`-ed script shipped inside `psw.exe`;
Go owns process spawn, JSON schema, timeouts, engine choice (`powershell.exe` for the 5.1 verdict,
`pwsh.exe` for 7) and the index cache. Expose it as a utility flag/subcommand
(e.g. `psw --validate-json <command>`) so bench and the suite runner call **the exact same code the
runtime repair loop uses** — scoring must measure what ships. `util/validate.ps1` becomes a thin
dev wrapper or is retired. Performance: powershell.exe spawn costs ~0.3–1 s, so the embedded script
supports a **batch mode** (JSONL in → JSONL out, one process) for scoring runs, and per-command
checks read the cached knowledge corpus instead of re-enumerating `Get-Command`.

Layers, with JSON output:

- syntax parse + cmdlet/parameter existence (the current `util/validate.ps1` checks);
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
- **PS7-only syntax detection**: ternary `?:`, `??`/`??=`, `-Parallel` etc. flagged when the target
  is 5.1 — parse under the lowest supported engine (5.1) for the portability verdict;
- **machine-readable JSON**: `{id, syntax, cmdlets[], parameters[], properties[], identifiers[],
  warnings[], risky[]}` — consumed by the bench runner and the harness repair loop. Problems are
  **structured codes we generate ourselves** (`{cmdlet, parameter, problem}`), never localized
  PowerShell error strings — the repair loop stays locale-proof on ru-RU machines;
- **regression fixtures**: known-bad commands from the 4B/9B runs as `util/validation_cases.jsonl`,
  run as Go tests against the embedded validator;
- optional `PSScriptAnalyzer` integration when installed, degrade gracefully;
- deferred: parameter-set validity, executing the command inside the validator.

### 1.2 Execution suite (the trustful 30+ task validation)

Task format (Terminal-Bench-shaped), one directory per task under `util/suite/tasks/<family>/<id>/`:

```
task.json     { prompt, family, tier (easy|medium), timeout_s, risk, static_only? }
fixture.ps1   creates the sandbox state (files, dirs, test processes) in $WorkDir
assert.ps1    runs after the candidate command; exit 0 = pass, writes JSON verdict
```

Runner (Go under `util/`, calling `psw --validate-json` for step 3), with **two modes**
(`-Mode bare|harness`):

- **bare** — prompt straight to the server (today's `util/bench` path): no tools, no index, no
  repair. The attribution baseline and the anchor to the legacy numbers.
- **harness** — the full chain that ships: env block + tools + validate/repair loop.

Same tasks, same asserts, same seed in both modes → paired per-task comparison. **All ship /
training / escalation decisions are judged on harness-mode metrics** (that is the user experience);
bare mode shows where a gain came from (harness vs model).

1. create a fresh temp `$WorkDir` per task; run `fixture.ps1`;
2. obtain the candidate command in the selected mode (the runner is model-agnostic);
3. static-validate first (1.1) — a static failure is scored without executing;
4. execute inside a `Start-Job` with the task timeout, cwd = `$WorkDir`, no elevation,
   dangerous-verb denylist as a safety net;
5. run `assert.ps1`; record `{task, mode, command, static_json, executed, exit, assert_json,
   repairs, first_shot_ok, final_ok, latency}` into `util/results/<run-id>/results.jsonl` —
   the harness's speed cost is measured, not assumed.

Task set: **≥35 tasks (prefer 50+** — at 35 tasks a single flip moves the score ~3 %, so report
counts, not just percentages), split into **two scored tiers** with operational definitions:

- **easy** (≥15–20 tasks): single cmdlet or trivial pipeline, common parameters, no joins
  ("top 5 processes by memory", "what is my PATH"). Target 100 %; one miss ≈ 5–7 %.
- **medium** (≥20 tasks): multi-step pipelines, calculated properties, date math, archive
  exclusions, port→PID→process chains. Reported per family, no gate.

Truly adversarial prompts can live later as an unscored probe set — keep them out of the medium
gate. Families balanced within each tier, drawn from the failures already observed: size sorting /
human-readable formatting, port→PID→process, archive with exclusions, file search & filter by
date/extension, content grep & replace, process management (fixture-spawned processes only),
CSV/JSON wrangling, date math. Service tasks are `static_only` (existence check, no execution).
Every task must be fixture-able without admin rights.

**Prompts are English-only; the environment is ru-RU Windows** — locale robustness, not ru prompts:
service display names, error text and date formats are localized, while cmdlet/parameter/property
names and service `Name` are invariant. Asserts and fixtures key on invariant names (`Spooler`,
never the localized display name), never on output text; the knowledge corpus keys on `Name`;
validator problems are structured codes (1.1), so tool round-trips are locale-proof.

Every run pins sampler settings + seed (bench already uses seed 42) and records them, so scores
are reproducible.

**Done when**: re-scoring the two legacy runs (4B×3, 9B×13) through the suite reproduces the
human-review verdicts on all mechanically-decidable rows, with zero human input.

## Phase 2 — Embedded harness (psw's local provider)

### 2.1 Engine integration shape

- `psw` spawns and manages a **resident `llama-server`** child process (PrismML fork build,
  `--jinja` for tool parsing, prefix cache / KV retention, thinking per the D5 outcome).
  **Lifecycle: two modes** — clean exit when `psw` exits, or resident with a configurable TTL and an
  explicit offload command (e.g. `psw --local-stop`). Plus: single-instance lock, port selection /
  conflict handling, health check + crash restart, cold-start load time measured into the latency
  envelope. This honors the "no daemons beyond what the tool itself starts" goal.
- Provider plugs into the existing LLM seam: `internal/llm/client.go` +
  `internal/llm/openai-compatible.go` — a local OpenAI-compatible provider. **Named code changes,
  not "no new protocol":** the current `Client.ChatCompletion(ctx, model, []Message) (string, error)`
  has no tools parameter, no `tool` role and is single-shot — it needs extending (or a richer
  local-only interface) for multi-turn tool calling; `internal/prompt/system.go` currently *forbids*
  tool tags and must gain a harness prompt; the response parser changes. **Final-answer format (decided, D9)**: the accepted `submit_command` tool call *is* the final answer;
  the user-facing copy/exec flow in `internal/cli/root.go` consumes its arguments. No `<command>` XML
  in harness mode.
- `util/bench`'s `command_close_sec` (time until `</command>`) becomes meaningless under tool calling —
  replace with **time-to-final-command** (time until the first *accepted* `submit_command`) before
  Phase 2.5 scoring.
- New `internal/powershell` package: environment probing, knowledge corpus, validator invocation
  (the shell abstraction seam anticipated in `TODO_local_bundle.md`; bash sibling comes in the
  deferred Linux phase).

### 2.2 Tools (OpenAI function-calling schema, per D4/D9)

**Two tools only.** The design driver is the prefill/round-trip envelope (REPORT §6.2): the dev laptop
has **681 cmdlets** — names alone ≈ 3.9k tokens (≈18 s prefill on Arc PTQ1_0, ≈34 s CPU), names +
synopses ≈ 15–17k (70–80 s Arc), one full manual 2–4k. None of that can enter context. The corpus lives
on disk (§2.3); only capped grep slices (~150–300 tokens) are injected. Every round-trip also costs
decode (~25–60 tokens per tool call at 29–60 t/s), so the tool set minimizes **rounds**, not just tokens.

| tool | purpose | notes |
|---|---|---|
| `search(pattern, before=0, after=0)` | regex grep over the knowledge corpus (§2.3): command index, parameter lines, recipes | case-insensitive; plain-text result lines (grep prior, not JSON); **auto-expand**: a pattern matching exactly one command name gets that command's parameter lines appended (capped ~250 tokens) — collapses "search index → read card" into one round-trip; hard cap ~20 lines / ~300 tokens, then `[N more matches — refine pattern]`; identical repeat searches return the cached result + a note; harness caps at 3 searches/request, then nudges to submit. Regex alternation (`Get-Process\|Get-Service`) covers several cmdlets in one call |
| `submit_command(command, explanation?)` | **the only exit** — deliver the final command; the harness runs the §1.1 validator on every submit | errors → returned as the tool result, model fixes and re-submits (the repair loop, §2.4); OK → command delivered to the user, loop ends; warnings (risk flags) are surfaced to the user, not looped on. Validation is **structural, not prompt-mandated** — it cannot be skipped or faked. Saves a round-trip and the double decode of the command vs. a separate `validate_command` + final turn |

This replaces the earlier `list_commands` / `get_help` / `validate_command` trio. The grep shape is
deliberate: local models already have a strong grep/regex/context-lines prior from coding-agent
training data (observed in the pi-vcc-mini fork), so the tool leverages existing behavior instead of
teaching a query DSL. Phase 0.3 freezes this exact schema before any teacher data is generated.

**System prompt** (~200 tokens, static prefix; **fully procedural** — no rule may depend on the model
assessing its own confidence, which is poorly calibrated at 4B: it hallucinates confidently, so
"don't invent" is unenforceable by the model, "search each cmdlet you will use" is an action):

```
You are psw. Output: one PowerShell command, PS 5.1-compatible.

Tools:
- search(pattern): regex grep over the PowerShell knowledge base (commands,
  parameters, recipes). Case-insensitive. Optional: before, after (context lines).
- submit_command(command): deliver the command. The harness validates it.
  Errors -> fix and submit again. OK -> stop.

Steps:
1. Choose the cmdlets for the task.
2. search each of them. Use names and parameters from the results.
3. Write one command. No PS7 syntax (?:, ??, -Parallel). No filters the user
   did not ask for.
4. submit_command.

Think in 1-3 sentences before acting. Max 3 searches.
```

- Search policy: **grounded-mandatory** ("search each cmdlet you will use") is the default hypothesis;
  the encouraged variant ("prefer searching over guessing", submit-gate as safety net) is the A/B arm
  in §2.5. Caps (3 searches, 2 repairs) are enforced by the harness, never trusted to the prompt.
- **Environment block stays tiny** (~40 tokens: PS version/edition, OS build). Module list, drives,
  services live in the searchable corpus (§2.3), not the prompt — a prompt-injected module list costs
  200+ tokens for something the model can grep.
- **Prefix-cache ordering**: `[static prompt + tool schemas] → [machine env, stable per machine] →
  [cwd + user request]`. Volatile tokens last, so the resident server's prefix cache (§2.1) hits
  maximally; per-request prefill is only the new suffix (request + tool results + repair rounds).

### 2.3 Knowledge corpus (the grep target for `search`)

Built once per machine (cached, invalidated on module changes). Three layers, **every line
self-contained** so any grep hit is interpretable without surrounding context:

- **Index** — one line per command: `Get-ChildItem [Management] : gets files and folders in a location`.
  Names/aliases/types from **`Get-Command` reflection — always available offline**; the English
  one-line descriptions are **shipped curated text**, not harvested: on ru-RU machines `Get-Help`
  synopses are localized, and on a clean machine they are auto-generated stubs anyway (`Update-Help`
  needs network — the offline trap).
- **Parameter lines** — `Get-ChildItem -Filter <String> : server-side wildcard filter, faster than -Include`.
  Reflection for names/types/aliases + curated descriptions; common parameters included.
- **Recipes** — ~20–40 curated canonical one-liners for the observed failure families (directory sizes,
  human-readable formatting, date math, port→PID→process, archive exclusions…). The REPORT §8 failures
  are **idiom failures, not existence failures** — recipes fix them mechanically, and double as the
  canonical exemplars that seed teacher style (§3.2 and the style-drift risk row).

Machine state (installed modules, drives, services keyed on invariant `Name`) is appended as searchable
lines, rebuilt per machine — never prompt-injected. Corpus size is decoupled from prefill: ~100k tokens
on disk is fine; only capped hits enter context. The validator (§1.1) reads the same index for its
existence checks and nearest-match suggestions (§2.4).

### 2.4 Verify → repair loop (driven by submit rejections)

On validator failure the `submit_command` call is rejected: the harness returns the problems as the
tool result (native tool-call round-trip, the format the model was trained on); the model fixes and
re-submits. Max 2 repair rounds, then fall back to presenting candidates / a clarifying question
instead of a confident wrong command. Identical re-submits after rejection count as a repair round;
two identical rejections break to the fallback early.

**What the model sees** is a rendered English message with a nearest-match suggestion, generated by
the harness from the index — not bare codes, not localized PowerShell error text:

```
REJECTED (2 problems):
1. Get-Date has no parameter -DayOffset. Closest: -Day, -Date.
2. FileInfo has no property 'Size'. Use 'Length'.
Fix and submit again.
```

Every observed hallucination (REPORT §8: `PSIsDirectory`→`PSIsContainer`, `.Size`→`Length`,
`-DayOffset`→`-Day`) is edit-distance 1–3 from a real name; an inline suggestion makes repair a
one-shot fix **without another search round-trip**. The structured JSON (`{cmdlet, parameter, problem}`
codes, §1.1) is kept alongside for scoring and stays locale-proof on ru-RU machines.

### 2.5 Measure, don't argue

Run the Phase 1 suite after every harness change, **paired bare vs harness** (§1.2): 4B and 9B,
thinking on and off, CPU and Vulkan, both search-policy arms (§2.2). Record in `util/results/` with machine id, mode, sampler
settings and seed. **Gate (harness mode)**: easy tier at ~100 % and acceptable medium-tier results
decide whether Phase 3 is needed at all; report first-shot and post-repair separately, and the
latency/repair cost of the harness vs bare.

## Phase 3 — Model: LoRA and ternarization (only if Phase 2 plateaus below target)

### 3.1 Baselines (no training)

- 4B PTQ1_0 (1.67 bpw) and 4B Q8_0/BF16 on the full suite → quantization gap at 4B;
- 9B PTQ1_0 on the full suite → the untrained ceiling;
- every artifact evaluated **paired bare/harness**; trained artifacts are judged on harness mode
  (bare optionally, to see raw capability gain);
- correctness spot-checks on the edge laptop (CPU-only) — acceptance there is correctness only,
  no latency gate; latency is still recorded.

### 3.2 Data pipeline (the expensive part; runs on this laptop + teacher wherever it lives)

- Seeds: real `psw` usage + the suite's task families (never the suite tasks themselves —
  the eval slice is **instance-disjoint, family-balanced, and frozen**).
- Teacher: **Qwen3.8-Flash-Next** generates SFT samples **in the harness format frozen after
  Phase 0.3 / Phase 2** — i.e. including the tool-call round-trips (`search` / `submit_command` /
  repair rejections), so the student learns to use the harness, not to replace it.
  Multiple samples per prompt for diversity.
- **Teacher gates before mass generation**: (a) teacher scores ≥95 % on the Phase 1 suite in harness
  format — capability on *this* task, not benchmark adjectives; (b) a 50-sample pilot estimates
  throughput and dataset wall-clock (IQ3 of a 180B MoE is ~70 GB of weights — it fits the teacher box
  only with expert offload, and speed decides whether "a few thousand multi-turn samples" is days
  or weeks); (c) **verify the actual license text** on using outputs for training — the assertion
  "teacher output is data" must be checked, not assumed.
- **Filter = the Phase 1 toolchain**: keep only samples whose final command passes static validation
  *and* the task's execution assertions (fixture-built ad-hoc tasks for generated prompts).
  Validity beats volume.
- Volume: a few thousand pairs for format/idiom; balance families; dedup; hold out ~10 %.
- Reproducibility: dataset, filter version, and eval results versioned alongside the adapter.

### 3.3 Training (on the training box, per D7)

Route decided by Phase 0.4. The **small specialist** (0.5–2B dense, full finetune or LoRA-merge,
Q4_K_M/Q8_0, no ternarization) is a first-class route — best-supported tooling, feasible on the
existing GPUs, and it deletes the re-ternarization risk. LoRA routes in preference order:

1. dense base (Qwen3.5-4B lineage) → QLoRA → merge → **Q4_K_M GGUF artifact** (ships even if 3.4 fails);
2. GGUF-LoRA adapter trained on the Bonsai base directly (AtomicChat precedent), applied at runtime;
3. fallback: no ternary for the trained model (D6 gate failed) — Q4/Q8 is the shipped artifact.

Training rig: Xeon + RX 7800 XT over ROCm/HIP (already installed), per D7. Gate: a one-day QLoRA
smoke test (4B base, 2k ctx) before the data pipeline is scaled up; if RDNA3 tooling fails,
fall back to the RTX 3090 Ti or a rented RTX 6000 Ada-class GPU.

### 3.4 Ternarization (gated by Phase 0.2)

Merged dense/LoRA model → PTQ1_0 via the validated pipeline. Evaluate **both** artifacts on the suite:
Q4_K_M-merged and PTQ1_0. Ship PTQ1_0 only if the quality delta is inside noise *and* the CPU decode
speedup (AVX2 kernels + ~half the memory bandwidth) is worth it on the target machines.

### 3.5 Escalation ladder

1. **Harness + 4B/9B, no training** (Phase 2). Easy tier at ~100 % here means training is only
   about the medium tier, latency, and the edge story.
2. **Small specialist**: 0.5–2B dense base, SFT or LoRA-merge on the filtered PowerShell data,
   shipped Q4_K_M/Q8_0 — no ternary, no rotated basis, standard tooling. Lower risk and cheaper than
   ternarizing a LoRA'd 4B; likely non-thinking, which is where CPU latency comes from.
3. **LoRA-4B** → Q4_K_M ships first; ternary only if the 0.2 gate passed.
4. **Plain 9B in harness** → the untrained ceiling.
5. **LoRA-9B** → different base model.

One rung at a time, each measured on the same frozen suite. Caveats on rung 2: small models are
weaker at tool calling (0.3 applies harder) and at novel medium-tier tasks — the frozen
instance-disjoint eval is what catches overfitting to the training families.

## Phase 4 — Engine binaries (parallelizable with Phases 1–3)

- [ ] Reproducible build scripts for `kapojko/llama.cpp` `ptq1-cpu` (pinned SHA):
      CPU (AVX2+VNNI tier; AVX-512 tier optional) and Vulkan; `llama-server` is the shipped binary.
- [ ] Smoke-test the Vulkan build on a non-Arc GPU machine and the CPU build on a GPU-less machine.
- [ ] License hygiene: MIT (llama.cpp/ggml, openset patches) NOTICE bundle; Apache-2.0 for weights;
      Teacher-model license: **verify the actual text** on output use for training before assuming
      it doesn't reach shipped artifacts; keep the conclusion + a note in the bundle's legal file.

## Phase 5 — psw integration and bundle

- [ ] Bundle layout next to `psw.exe`: `engine/` (binaries), `models/` (GGUF + mmproj if kept),
      `index/` (machine knowledge cache location), versions pinned in a manifest.
- [ ] First-run: build the knowledge corpus; no network calls anywhere (`psw` local mode works
      with networking disabled — test it).
- [ ] Runtime backend selection: Vulkan when a usable GPU is present, CPU otherwise, with explicit
      fallback on Vulkan failure. (PTQ1_0 Vulkan on non-Arc GPUs is unmeasured until Phase 4 smoke.)
- [ ] CLI UX for long waits: progress feedback while the harness thinks/repairs (10–40 s is possible);
      the local model must also serve psw's general-question mode (`questionSystemPrompt`), not only
      command generation.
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
| Tool round-trips blow the latency envelope | unusable waits on CPU | prefill measurements per round-trip in Phase 2.5; cap repairs at 2; prefix cache; thinking-off / small-specialist rungs |
| Small specialist overfits its training families | medium-tier collapse, weak tool-calling on novel tasks | instance-disjoint frozen eval; 0.3-style tool-call check on the small base; 9B rung stays available |

## Open items (not blocking Phase 0–1)

- Installer vs fat-zip final call (Phase 5).
- Adaptive thinking (off for trivial requests, on for hard ones) — evaluate after Phase 0.1 data.
- Whether mmproj/vision is stripped from shipped weights (text-only use; smaller bundle).
- MTP/DFlash2 drafters: the fork supports them for Bonsai — free decode speedup, evaluate in Phase 2.5.
- bash/zsh follow-up phase: separate plan once PowerShell chain ships.

## Housekeeping

- Keep the **Status table** above current: mark phases `IN PROGRESS` / `DONE` / `SKIPPED` / `BLOCKED`
  as implementation proceeds; a skipped Phase 3 is a success, not a gap.
- `TODO_local_bundle.md` stays as the measurement record / initial task description until Phase 2
  completes; this file is the single plan of record.
