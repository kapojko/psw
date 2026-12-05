# PLAN: local (offline) inference bundle for `psw`

Status: **in progress (rev. 13 — Phase 1.1 corpus COMPLETE: 439/439 tier-1 cards (incl. D12 networking
modules) + 10/10 recipes, `validate` 449/449 clean; §1.2 engine binary DONE (pinned CPU build vendored at
`engine/win-x64-cpu/`, llama.cpp `ptq1-cpu` @ `6e8cc2cea`); §1.2 **Milestone A DONE**: `internal/engine`
lifecycle + `builtin` provider + `psw engine start|stop|status`, verified offline. §1.2 **Milestone B
DONE**: harness/tools — LLM-seam tool-calling on `builtin`, `internal/tools` corpus search +
nearest-match, `internal/harness` loop + provisional AST validator, `--mode harness|command|question`
(harness default, graceful fallback). Verified offline on `ternary-bonsai-2-4b` (two queries accepted,
unit tests reject `-Top` hallucination + unknown cmdlet). §1.2 **Milestone C DONE**: machine
knowledge, split indexes per D13 — machine-state lines (installed modules beyond tier-1, drives,
services keyed on invariant `Name`) → per-machine cache `%APPDATA%/psw/index/machine-state.json`
(7-day TTL, one pwsh enumeration) grepped by `search` under the shared hit cap; lazy per-name
`Get-Command` validator fallback on submit (existence **and** parameters vs reflected metadata,
batched one pwsh call, cached per run; unresolvable names → plain "Unknown command"). Verified
offline on `ternary-bonsai-2-4b`: tier-2 `Get-Printer` (PrintManagement, not in the corpus) found
via the machine line and accepted; hallucinated `-Top` on a tier-2 cmdlet rejected; unit tests
cover the resolver paths. §1.2 **Milestone D DONE**: `psw engine run --ttl` watchdog (E4) —
request-refreshed idle TTL verified live (an in-flight query extended the engine's lifetime past
the watchdog's own 30 s TTL; idle expiry stops the engine + removes the lock; Ctrl+C stops the
engine too). **Phase 1.2 closure extras**: stderr progress indication for long runs (in-place
"phase... Ns" line on TTY, phase lines on pipes; harness phases thinking/search k-3/validating/
repair k-2 + engine cold-start notice + all providers) and measured engine model-load times
(REPORT §13: 4B PTQ1_0 2.19 s, 9B 4.10 s spawn→ready on the dev laptop — cold start is seconds,
not minutes, which feeds the default lifecycle-policy choice). **Phase 5 DONE**: dev installer
(`build_install.ps1` + `models.psd1`) + runtime model-dir fallback, verified on the dev machine;
the redistributable bundle moved to Phase 6 (no design yet). **Rev. 13 revision**: Phase 2.5
(trace → triage → harness-iteration loop) inserted between the suite and model selection,
with a convergence gate on Phase 3 — motivated by two real 4B traces whose failures were
all harness/knowledge-side while the model's agentic mechanics were clean (§2.5).**
Next: Phase 2 (validation toolchain + execution suite), then the Phase 2.5 iteration loop — see §2.**
Single plan of record. Measurement record: `REPORT_model_bench.md` (this repo) and
`README_ptq1-avx2-windows.md` on the engine branch (`D:\Github\llama-prism`, branch `ptq1-cpu`).
`TODO_local_bundle.md` is deleted — its verified facts and measurements are superseded by those two.

Scope of this iteration: **Windows / PowerShell 7 only** (D11 — the original "both 7.x and 5.1"
scope was dropped during Phase 1.1: the 5.1 constraint taxes small models without addressing any
observed failure class, and Win11 24H2's backported 5.1 makes the portability gate machine-ambiguous.
Local mode probes `$PSVersionTable` at startup and requires PS7 with a friendly install hint).
bash/zsh support is deferred to a follow-up phase
after the whole chain (harness → validation → trace-triage iteration → model → bundle) works end-to-end for PowerShell.
**Flagged deviation** from the original goal (Windows + Linux): the model chosen here must be
re-validated for bash in that phase, not assumed to transfer.

## Status (keep updated through the implementation)

Values: `NOT STARTED` · `IN PROGRESS` · `DONE` · `SKIPPED` · `BLOCKED`.
A skipped Phase 4 is a success, not a gap.

| Phase | Scope | Status |
|---|---|---|
| 1 | Embedded harness: knowledge corpus (first step), local provider/engine, tools, repair loop | DONE (1.1 corpus committed; 1.2 A-D verified offline; §1.4 done-when met) |
| 2 | Validation toolchain + execution suite, built and tested inside the harness | NOT STARTED |
| 2.5 | Trace recording + failure triage + harness-iteration loop (convergence gate before model comparison) | NOT STARTED |
| 3 | Model selection & measurements: dev candidate 4B PTQ1_0 (CPU-first), PQ2_0-MTP as the GPU/MTP arm, other ready models only if needed | NOT STARTED (entry gated on Phase 2.5 convergence) |
| 4 | LoRA / training (conditional — only if Phase 3 finds no ready model that is both speedy and good) | NOT STARTED |
| 5 | psw integration: dev installer (`build_install.ps1` + `models.psd1`) + runtime model-dir fallback | DONE (verified on the dev machine; redistributable bundle moved to Phase 6) |
| 6 | Redistributable offline bundle | NOT STARTED (no design yet) |

---

## Decisions taken (from discussion)

| # | Decision | Rationale |
|---|---|---|
| D1 | Validation is **fully deterministic** — no LLM judge in the scoring loop | Reproducible, fast, no GPU contention. "Does it do what was asked" is encoded as executable assertions per task (Terminal-Bench-style: instruction + fixture + tests) |
| D2 | Execution tasks run on the **Windows host in per-task fixture sandboxes**, not containers | Deterministic existence checks (modules, drives, engine quirks) are only real on the host; Windows containers are heavy and differ from the target env; psw tasks are mostly filesystem/query tasks, safely fixturable. Service-class tasks are static-check-only (no admin in the suite) |
| D3 | Teacher model = **Qwen3.8-Flash-Next** (180B-A6B MoE, AA Intelligence Index 28 — above Mistral Large, on par with GPT-6 Luna), run locally on the Linux box as an IQ3_XSS Strata finetune | Strong enough both as SFT teacher and, if ever needed, as an advisory reviewer (it is used for real coding work already). It is kept out of the *scoring loop* purely for reproducibility and speed (D1), not for lack of capability. Every teacher sample still passes the deterministic filter before entering the dataset |
| D4 | Harness uses **native OpenAI-style tool calling** — **verified at 4B** | Check run on this machine (4B PQ2_0-MTP, Arc + MTP `n-max 2`, `llama-server --jinja`; script kept as `util/toolcheck.ps1`): `search` → `search` → `submit_command`, valid `tool_calls` with well-formed JSON args every turn, full loop ~9 s. `llama-server` implements the tool parser; no hand-rolled text protocol. The two-tool schema (§1.3) is frozen as of this check |
| D5 | Thinking ON is the default hypothesis; **on/off is a Phase 3 measurement, not a pre-harness gate** | Expectation: small models fail without thinking — but measured 9B thinking-on latency (10.4 s mean on Arc, ~31 s patched CPU, *before* tool round-trips) already exceeds any comfortable budget. Measured inside the harness once it works (§3.2); thinking-off stays a candidate ship config, especially for a finetuned specialist. Latency is a measured envelope, not a gate (see Targets) |
| D6 | Untrained models: **both full-scale and ternary are evaluated**; the shipped format is decided per backend in Phase 3 (REPORT §10); a LoRA path produces a **Q4_K_M artifact first**, ternarization is a separate risk-gated step inside Phase 4 | LoRA cannot train on ternary GGUF. Re-ternarization (dense → PTQ1_0, Hadamard-rotated basis) is the riskiest step and gets a throwaway spike at the start of Phase 4 (§4.1), only if a ternary rung is pursued — not before. Ternary stays on the ladder because its payoff is real for CPU decode: AVX2 kernels + ~half the memory bandwidth ≈ 2× decode speed. Below ~2B parameters Q4 is already small and fast, so the small-specialist rung (§4.5) skips ternary entirely |
| D7 | LoRA training happens on the **Xeon E5-2690V4 machine** (64 GB DDR4, RX 7800 XT 16 GB + RX 7600 XT 16 GB, HIP/ROCm installed) | Dedicated training box; validation/inference rigs stay free. Backup if RDNA3 QLoRA proves unusable: workstation RTX 3090 Ti (CUDA) or a rented cloud GPU (RTX 6000 Ada class) |
| D8 | Engine = PrismML fork `ptq1-cpu` branch (existing decision, unchanged) | Measured: kernels worth 1.66–1.75× decode / ~4× prefill; Vulkan on Arc is 2.5–3× over patched CPU (REPORT §3–5) |
| D9 | Harness tool set = **`search` (grep over a disk corpus) + `submit_command` (validate-on-submit)**; system prompt is fully procedural | Prefill wall: full cmdlet index ≈ 15–17k tokens vs ~300-token capped grep slices (measured: 681 cmdlets on the dev laptop). Grep leverages the model's existing coding-agent prior. Structural validation can't be skipped and saves a round-trip + double decode of the command. Small models can't calibrate confidence, so prompt rules are actions ("search each cmdlet you will use"), not judgments ("don't invent") |
| D10 | **Dev / first candidate = Ternary-Bonsai-2-4B PTQ1_0** (plain, no spec head) for all harness development and for the v1 CPU bundle; **PQ2_0-MTP-Q8_0 stays the second arm** where a head pays (GPU, 12-core desktop) | Revised 2026-12-02 after the three-machine CPU data. PTQ1_0 wins CPU prefill by 1.6–2.1× on every machine and is equal or better on decode once MTP is measured against it on the same hardware (4B 24.2–24.6 vs 23.7–24.3, 9B 15.2 vs 13.3–13.7 t/s, REPORT §4.3): MTP on CPU is not the 2× lever the earlier single-machine reading suggested. PQ2_0 also costs 33 % more bytes at 4B, adds a runtime env var, and has no quality A/B against PTQ1_0. PQ2_0-MTP keeps the GPU arm (+80 % decode on the Arc, REPORT §6) and remains the model the tool-calling check was verified on (D4), so Phase 3 re-runs that check on 4B PTQ1_0 first |
| D11 | **PowerShell 7 only — the 5.1 compatibility requirement is dropped** (decided during Phase 1.1 corpus authoring) | The 5.1 rule is an extra constraint on a 4B model that addresses none of the observed failure classes (REPORT §8: invented identifiers, inverted comparisons, mangled syntax — never version leaks); even frontier models leak version-specific flags. Win11 24H2's backported 5.1 (has `-Hidden`/`-Depth` on `Get-ChildItem`) makes a 5.1 verdict machine-ambiguous. One engine (`pwsh.exe`) simplifies validator, corpus authoring and the system prompt. Local mode probes `$PSVersionTable` at startup and requires PS7 with an install hint (`winget install Microsoft.PowerShell`); "PowerShell 7 only" annotations in corpus descriptions stay as informational grep hits. Flagged deviation from the original both-engines scope |
| D12 | **Tier-1 whitelist extends to the in-box Windows networking query modules — `NetTCPIP`, `NetConnection`, `DnsClient` (+57 cards)**; `NetAdapter` (78 commands) and `NetSecurity` (106) stay tier-2 | Motivated by a real gate failure, not a hunch: the `port-owner` recipe's canonical answer `Get-NetTCPConnection` (NetTCPIP) was rejected by the curated-text gate as an unresolved name, because the whitelist covered only `Microsoft.PowerShell.*` — the standard port→PID answer was unshippable. These three modules are the read-only troubleshooting surface (`Get-NetTCPConnection`, `Get-NetUDPEndpoint`, `Test-NetConnection`, `Get-NetIPConfiguration`, `Get-NetRoute`, `Get-NetIPAddress`, `Get-NetConnectionProfile`, `Resolve-DnsName`, `Get-DnsClientServerAddress`…), i.e. answers to the observed network questions; 57 cards ≈ 1 h / ≈$0.7 at probe rates, and the write-side cards (`Set-`/`New-`/`Remove-Net*`, firewall-class operations) cost nothing at inference time because grep is selective. `NetAdapter`/`NetSecurity` are configuration/RDMA/QoS/VM surfaces whose read-only members are rare in the observed families: 184 more cards for little likely gain, so they stay tier-2 (runtime name-only lines) and can be promoted later on usage data. **Done 2026-12-03**: 57/57 cards authored (55 gate-verified + 2 hand-fixed), `validate` 449/449 clean, 76 min / $0.66 |
| D13 | **Search corpus = shipped baseline only** (tier-1 cards + recipes + small machine-state lines); machine-wide reflection is demoted to a **lazy validator fallback**, never grepped | Tier-2 name-only lines carry no actionable knowledge (no descriptions/parameters, nothing for auto-expand) and steal the ~300-token grep budget on broad patterns — the same failure the D12 whitelist prevents. But the validator universe must stay machine-wide: baseline-only validation false-rejects *correct* commands using installed-module cmdlets (`Get-ADUser` on a machine with ActiveDirectory) — an unrepairable rejection that burns both repair rounds and tells the user a real cmdlet doesn't exist. Split indexes: search = baseline + machine-state cache; validation = tier-1 + targeted per-name `Get-Command` reflection on submit for names missing from tier-1. Kills the bulk tier-2 merge + module-change cache-invalidation machinery. Optional later: exact-name-only tier-2 lookup in search, if Phase 3 data shows a need |
| D14 | **All psw-side PowerShell (parse/validate, env probe, execution) resolves `pwsh` first; if absent, warn once and fall back to Windows PowerShell 5.1** | The PS7 parser accepts 5.1-style code, but the 5.1 parser rejects PS7-only syntax (ternary, `??`, `&&`/`||`) — parsing under 5.1 false-rejects correct PS7 commands in the repair loop, and execution must run under the engine the env block advertises. Relaxes D11's "requires PS7" to expect-and-warn: PS5-style output stays fine everywhere; PS7-only code on a 5.1-only machine is a warned, degraded case. Implemented in `internal/powershell/shell.go` (parse/env/execute on the resolved shell; CLI prints the warning once, except in question mode) |
| D15 | **Harness improvement is a closed, instrumented loop: record full traces → triage failures by attribution → fix → re-run the frozen suite; model comparison (Phase 3) only after harness convergence** (rev. 13, §2.5) | Two real 4B traces (2026-12-04: `.exe` file search, free VRAM/RAM) failed entirely on harness/knowledge grounds — search ranking + cap semantics, missing CIM/GPU knowledge, validator scope — while the model's tool-calling mechanics were clean. For a weak model the harness is the dominant lever at the easy tier; comparing models or training through an unconverged harness misattributes fixable failures to the model and risks the most expensive mistake in the plan (needless LoRA). Tool *output* is prompting for a small model: result rendering iterates in the same loop; the tool *schema* stays frozen (D4) |

## Targets (definition of done for the model question)

The earlier fixed ≥80 % gate was dropped as ungrounded. Targets are tiered and result-driven:

- **Easy-tier tasks: 100 % validity** on the execution suite, scored with zero human review.
  A miss on an easy task is a bug to investigate, not statistical noise. (Suite tasks carry a
  `tier` field; the easy tier must be large enough for this to mean something.)
- **Medium-tier tasks: measured and reported per family, no fixed gate.** Some prompts will defeat
  any model one-shot; the ship decision is judgment on the real results, including how gracefully
  the harness fails (repair loop, candidates, clarifying question).
- **Decisions ride on harness-mode metrics.** Every evaluation runs paired bare/harness (§2.2);
  ship / training / escalation gates use the harness numbers, bare is the attribution baseline.
  The harness itself is iterated to convergence first (Phase 2.5, D15), so model comparisons
  never ride on fixable harness failures.
  Harness A/B arms: **search policy** (grounded-mandatory vs encouraged, §1.3) and thinking on/off (D5).
- Validity is reported **both first-shot and post-repair** (≤2 repair rounds). Post-repair is the
  user-experienced number; first-shot is the diagnostic.
- **Latency: a measured envelope, not a gate.** Recorded per machine (resident server + prefix
  cache) for every run; budgets are set only after Phase 3 data exists. The legacy numbers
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

If Phase 3 (harness + ready models, no training) already hits the easy-tier target with acceptable
medium-tier results, **Phase 4 is skipped**. Otherwise escalate one rung at a time (§4.5), each
measured on the same frozen suite. Phase 3 is the real decision point: the observed failures are
knowledge failures, which the harness fixes mechanically — training may only be needed for the medium
tier, latency, and the edge story.

---

## Phase 1 — Embedded harness (psw's local provider; the first phase) — **DONE** (1.1 corpus: 439 cards + 10 recipes, `validate` 449/449 clean; 1.2 milestones A–D verified offline on `ternary-bonsai-2-4b`; §1.4 done-when met)

No model testing outside the harness: the harness is built first, and everything is measured inside
it afterwards. The knowledge corpus is the first step — it is the least mechanical part (curated
authoring, not machinery) and everything else greps against it.

### 1.1 Knowledge corpus (the grep target for `search`) — first step

Shipped frozen baseline + a small per-machine cache (machine-state lines only, D13 — the
machine-wide existence universe is validator-only). Three layers, **every line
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
  canonical exemplars that seed teacher style (§4.2).

Machine state (installed modules, drives, services keyed on invariant `Name`) is appended as searchable
lines, rebuilt per machine — never prompt-injected. Corpus size is decoupled from prefill: ~100k tokens
on disk is fine; only capped hits enter context. The validator (§2.1) reads the same **mechanical
skeleton** (names/types — available before any curation) for its existence checks and nearest-match
suggestions (§1.4); it never needs the curated descriptions.

**Authoring workflow — combined mechanical + strong LLM, but the LLM part is dev-time only.**
Ordering note: the skeleton (step 1) is the first deliverable and breaks the apparent corpus↔validator
cycle — authoring-time verification uses the **already-existing provisional validator**
(`util/validate.ps1`), not the Phase 2 layered one, so corpus work never waits for Phase 2:

1. **Mechanical skeleton**: a build script reflects `Get-Command`/metadata and emits every index and
   parameter line with an **empty description slot**.
2. **LLM fills the slots** (one cmdlet/parameter at a time; any strong model — teacher box or an API,
   network is fine at dev time): sources are the skeleton + en-US `Get-Help` text (`Update-Help
   -UICulture en-US` on the dev box) + MS Learn docs. Output is a **frozen curated text file that
   ships in the bundle** — authored once, not per machine.
3. **Recipes are LLM-drafted and mechanically verified**: each candidate one-liner must parse, pass
   the provisional validator (`util/validate.ps1` — syntax + cmdlet/parameter existence), and execute
   against a small fixture with an assert — only verified recipes ship (execution is the real gate:
   property-level hallucinations fail at runtime regardless of static checks; same filter philosophy
   as the teacher-data pipeline, §4.2).
4. **Mechanical gates on all curated text**: every cmdlet/parameter name mentioned in a description
   must resolve against the reflection skeleton (hallucinated names are rejected, not shipped);
   human spot-review per family for style — validity ≠ elegance.
5. **Runtime build is purely mechanical and offline**: shipped curated text + machine-state lines →
   per-machine search cache (D13); the machine-wide existence universe is reflected lazily by the
   validator, not merged into the search corpus. **No LLM anywhere in the runtime path.**

Coverage fallback (D13): curated text targets the built-in Microsoft cmdlets. A module cmdlet on the
user's machine with no shipped card is resolved **by the validator only** — lazy targeted `Get-Command`
reflection on submit — and never enters the searchable corpus: name-only grep hits carry no actionable
knowledge and would steal the small model's hit budget. Never LLM-generated at runtime.

**Implementation (Phase 1.1 — DONE: machinery built and the corpus filled, 439 cards, `validate`
449/449 clean):** `util/corpus_update.ps1` — subcommands
`update` (reflection skeleton, offline), `check` (unfilled counts), `validate` (text gates +
static checks + sandboxed execution, all under `pwsh.exe` per D11), `author` (LLM slot-filling
via the pi harness: `pi -p --model <M>`, one cmdlet card or recipe per run, `result.json`
contract, script-side mechanical re-validation is the hard gate; `-Limit`/`-Model`/`-TempDir`
required). Curated source lives in `util/corpus/*.jsonl` (repo-resident, machine-independent);
the per-machine runtime merge is §1.2. `util/validate.ps1` gained a `-Json` verdict mode and is
the static-check engine. Examples carry an optional dev-time `fixture`; dangerous ones are
`static_only` (script-enforced denylist + relative-path confinement; forcing is a note, not a
failure). Hard-won authoring facts baked into the machinery: per-name reflection fallback for
not-yet-imported modules (bulk enumeration yields empty parameter metadata); skeleton dedupe
(pwsh + Windows PowerShell module paths double-list commands); execution plumbing lives outside
the sandbox dir (an open `_output.txt` inside it pollutes dir-enumerating examples); completeness
gate (unfilled non-common parameter descriptions block `verified`); one retry for transient file
locks; `-Force` never overwrites `reviewed` (human-curated) items; `author` defaults to built-in
cmdlets. **Scope is a tier-1 whitelist** (in-box Microsoft modules — the 382 PS7-shipped commands
plus the 57 networking query commands of D12): `update` prunes everything else from the curated
source — exotic Windows modules, dev tools, profile/session junk, the tool's own functions,
5.1-only modules, and stale-manifest phantoms (CimCmdlets lists Export/Import-BinaryMiLog, absent
from the PS7 binary — dropped by a post-autoload resolvability check). Tier-2 = whatever local modules exist beyond the whitelist — never curated and (D13) never searched:
they enter only the validator's existence universe via lazy per-name reflection on submit. Rationale: the small model's grep budget (~300 tokens / 3 searches)
must not be stolen by irrelevant hits; "normal PowerShell" is the in-box surface an admin actually
works with. Four authoring facts came out of the fill — the first two are now stated in the task
prompt, the last two are recorded here and in the hands-on docs: an example must not call a function
it defines itself (the static gate reports the call as an unknown command); an example of a cmdlet
that *declares* an error (`Write-Error`) can never execute, because the sandbox runs with
`$ErrorActionPreference = 'Stop'` (such examples are `static_only` by definition); the text gate
resolves parameter **names but not aliases**, so a *correct* mention of a documented alias (`-Suffix`
on `Get-DnsClient`) is rejected as unresolved — reword, or teach the gate aliases; and `-WhatIf` /
`-Confirm` are not common parameters for the completeness gate, so every write-side card must
describe them (the same trap fired on 1 of the 30 write-side D12 cards). Current state (**step 1.1
done**, 2026-12-03): **439/439 tier-1 cards curated** (434 `verified` + 5 hand-corrected `reviewed`:
`Move-Item`, `Get-PSCallStack`, `Write-Error`, `Get-DnsClient`, `Set-DnsClient`), **10/10 recipes
verified** — the `port-owner` explanation is back to its explicit `Get-NetTCPConnection -LocalPort
-State Listen` wording, which resolves only because D12 curated that cmdlet — and `validate` reports
**449/449 clean**. D12 cost: 57 cards, 76 min, $0.66 (79.9 s/item). Nothing is left in step 1.1; the
next corpus work is machine-state lines inside the §1.2 runtime merge. Full utility docs + probe
results: `util/corpus/README.md`.

### 1.2 Engine integration shape

- `psw` spawns and manages a **resident `llama-server`** child process (PrismML fork build,
  `--jinja` for tool parsing, prefix cache / KV retention, MTP `--spec-draft-n-max 2` where the model
  has a head, thinking per the D5/Phase 3 outcome).
  **Lifecycle: two modes** — clean exit when `psw` exits, or resident with a configurable TTL and an
  explicit offload command (e.g. `psw --local-stop`). Plus: single-instance lock, port selection /
  conflict handling, health check + crash restart, cold-start load time measured into the latency
  envelope. This honors the "no daemons beyond what the tool itself starts" goal.
- **Engine delivery for dev (decided, done 2026-12-02):** a pinned CPU build is vendored in-repo at
  `engine/win-x64-cpu/` via Git LFS — `kapojko/llama.cpp` `ptq1-cpu` @ `6e8cc2cea`, base
  `PrismML-Eng/llama.cpp` `prism` @ `43f31f400`, built with `GGML_NATIVE=OFF`, explicit `/arch:AVX2`,
  OpenMP left On, `--target llama-server`; 8 llama.cpp files + 4 VC++ runtime DLLs (`vcomp140`
  included), ~15.5 MiB, SHA256 and flags in `manifest.json`. OpenMP is deliberately on: with it off,
  speculative decoding collapses (4B PQ2_0 + `draft-mtp` runs 2.8 t/s instead of ~23.7), and dropping
  the `vcomp140.dll` dependency is not worth that. The binaries are in the repo so every rig runs the same engine
  with zero setup; the reproduce recipe and the runtime switches (notably `GGML_PQ2_REPACK_AVX2=1` for
  PQ2_0 models without spec decoding, which psw must set on the child process) are in the repo README. A Vulkan profile is
  added in Phase 3; Phase 5 turns the hand-copied set into a build script + a dist artifact.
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
  Phase 3 scoring.
- New `internal/powershell` package: environment probing, knowledge corpus, validator invocation
  (the shell abstraction seam; bash sibling comes in the deferred Linux phase).

#### 1.2.1 Implementation milestones (progress tracking)

Scope decided in the §1.2 planning session (full vertical slice: engine + provider + all
three modes + harness). The provider is named **`builtin`** (not "local" — "local" collides
with the user's own standalone llama instances, which stay out of scope). Model IDs match the
HF model cards: **`ternary-bonsai-2-4b`**, **`ternary-bonsai-2-9b`** (both PTQ1_0, CPU, AVX2
fast path; `auto`/default = the 4b model).

**Decisions (this session):**

| # | Decision | Rationale |
|---|---|---|
| E1 | Three **modes for every provider**: `harness` (default), `command`, `question` | harness = native tool calling (search/submit + repair loop); command/question keep the current XML / free-text protocol. Orthogonal to provider — harness may also run against cloud providers (the tools are psw-side, so a cloud model + local corpus is valid). |
| E2 | Engine lifecycle = **both modes via a `kill_on_exit` config flag**; default **clean-exit** (revised 2026-12-03 after REPORT §13 measured the cold start at 2-4 s — parking 2-5 GB of RAM between sessions buys little) | clean-exit = psw owns the engine via a Windows job object and kills it on psw exit (pays cold-start each run); resident-warm = psw detaches the engine so it survives across invocations, stopped by `psw engine stop` / TTL. psw is a short-lived CLI, so resident-warm cannot rely on kill-on-close job handles across invocations (unlike llama-swappy, which is a resident daemon holding the handle). |
| E3 | Own-engine recognition = **lock file + PID + exe-path verification** | psw writes `%APPDATA%/psw/engine.lock.json` with the PID; before any stop it resolves that PID's executable path and compares it to the recorded builtin engine path. Never terminates a PID whose path differs — this protects the user's other `llama-server` instances without renaming the binary. |
| E4 | TTL helper = **Go subcommand `psw engine run --ttl`**, **request-refreshed** TTL | Every psw invocation refreshes `last_active` in the lock after a successful request; the watchdog stops the engine when `now - last_active > ttl` and exits. Without the watchdog, TTL degrades to lazy enforcement on the next `Ensure()`. |
| E5 | Models are **external** during dev; config `model_dir` (e.g. `D:/Models`) | psw scans `model_dir` for the two supported PTQ1_0 GGUF basenames. Bundle model packaging is a Phase 5 concern. |
| E6 | Engine is called **in-repo** from `engine/win-x64-cpu/llama-server.exe` (Git LFS) | `engine_dir` config defaults to `<exe_dir>/engine/win-x64-cpu`. |

**`builtin` provider config** (`config.json`):

```json
"builtin": {
  "enabled": true,
  "model_dir": "D:/Models",
  "model": "auto",
  "port": 8137,
  "ttl_seconds": 1800,
  "kill_on_exit": true,
  "threads": 0,
  "extra_args": [],
  "engine_dir": ""
}
```

`model`: `auto` | `ternary-bonsai-2-4b` | `ternary-bonsai-2-9b` (or an explicit `.gguf` path);
`auto` = smallest PTQ1_0 found (the 4b). `kill_on_exit`: unset = clean-exit (default;
set `false` for resident-warm). `threads`: `0` = auto. PTQ1_0-CPU start args:
`--jinja -c 4096 -np 1 -t <n>` (no MTP/repack — those are PQ2_0-only).

**Milestones** (each compiles + is runnable before the next starts):

| Milestone | Scope | Status |
|---|---|---|
| **A — Engine slice** | Config (`builtin` section) + `internal/engine` lifecycle (lock / discover / `Ensure` / `Stop` / `Status` / port-conflict / crash-restart) + `builtin` provider + `psw engine start\|stop\|status` subcommands + docs. **command mode on builtin works offline** (`psw -m builtin/ternary-bonsai-2-4b "..."`). Validates lifecycle + recognition + stop before any harness work. | **DONE** (verified offline: status/start/stop path-verified, auto-spawn + attach, command-mode query on `ternary-bonsai-2-4b`, TTL `last_active` refresh, resident-warm + `kill_on_exit` clean-exit) |
| **B — Harness** | LLM seam tool-calling extension + corpus search (tier-1: grep the shipped `util/corpus/*.jsonl`) + `internal/harness` loop (search cap 3, repair cap 2, `submit_command`→validator, nearest-match rejection rendering, final-answer extraction) + `--mode` flag (harness default). **Default `psw "..."` works offline end-to-end** (the §1.4 "done when"). | **DONE** (tool-calling seam on `builtin`; `internal/tools` corpus search + nearest-match; `internal/harness` loop + provisional AST validator via `powershell.Analyze`; `--mode harness\|command\|question`, harness default w/ graceful fallback; `powershell.Analyze` PS5.1-safe `CommandElements`/`CommandParameterAst`; verified offline on `ternary-bonsai-2-4b`: `Get-Process ... WorkingSet64 ...` and `Get-ChildItem -File -Recurse \| Where-Object ... 100MB` accepted; unit tests reject `-Top` hallucination + unknown cmdlet with nearest-match) |
| **C — Machine knowledge (split indexes, D13)** | (a) Machine-state lines (installed modules, drives, services keyed on invariant `Name`) → small per-machine cache in the config dir, appended to the shipped baseline for `search`; (b) validator existence universe = tier-1 + lazy targeted `Get-Command <name>` reflection on submit for names missing from tier-1 (never grepped; nearest-match degrades to plain "unknown command" for tier-2 names). **No bulk tier-2 merge, no module-change invalidation of a big corpus.** D14 shell resolution (pwsh-first, warn + 5.1 fallback) belongs to this milestone. | **DONE** (D14: `internal/powershell/shell.go`; machine-state cache `<configdir>/index/machine-state.json` with 7-day TTL (`machine.go`), tier-1 modules excluded from the lines; lazy fallback `ReflectCommands` (`reflect.go`, structured params + aliases) wired through `ValidateCommandWithResolver` with a per-run cache (`harness.go`); verified offline on `ternary-bonsai-2-4b`: tier-2 `Get-Printer` accepted via machine line + lazy resolve, hallucinated param on a tier-2 cmdlet rejected, unknown names plain; unit tests cover resolver + search + TTL paths) |
| **D — TTL watchdog** | `psw engine run --ttl` request-refreshed TTL helper (E4). | **DONE** (watchdog polls the lock 1/s; stops the path-verified engine when `now - last_active > ttl`, exits when the engine is gone externally; Ctrl+C stops the engine. `--ttl` is a Go duration, default `builtin.ttl_seconds`. Verified live: idle expiry at TTL with lock removed; a query during the run refreshed `last_active` and extended the lifetime; attach + fresh idle clock on start) |

`docs/CODE.md` is updated at each step (repo rule) and the README gains an engine-usage
section (folded into A/B, not a separate milestone).

### 1.3 Tools (OpenAI function-calling schema, per D4/D9 — frozen, verified at 4B)

**Two tools only.** The design driver is the prefill/round-trip envelope (REPORT §9.1): the dev laptop
has **681 cmdlets** — names alone ≈ 3.9k tokens (≈18 s prefill on Arc PTQ1_0, ≈34 s CPU), names +
synopses ≈ 15–17k (70–80 s Arc), one full manual 2–4k. None of that can enter context. The corpus lives
on disk (§1.1); only capped grep slices (~150–300 tokens) are injected. Every round-trip also costs
decode (~25–60 tokens per tool call at 29–60 t/s), so the tool set minimizes **rounds**, not just tokens.

| tool | purpose | notes |
|---|---|---|
| `search(pattern, before=0, after=0)` | regex grep over the knowledge corpus (§1.1): command index, parameter lines, recipes | case-insensitive; plain-text result lines (grep prior, not JSON); **auto-expand**: a pattern matching exactly one command name gets that command's parameter lines appended (capped ~250 tokens) — collapses "search index → read card" into one round-trip; hard cap ~20 lines / ~300 tokens, then `[N more matches — refine pattern]`; identical repeat searches return the cached result + a note; harness caps at 3 searches/request, then nudges to submit. Regex alternation (`Get-Process\|Get-Service`) covers several cmdlets in one call |
| `submit_command(command, explanation?)` | **the only exit** — deliver the final command; the harness runs the validator (§2.1) on every submit | errors → returned as the tool result, model fixes and re-submits (the repair loop, §1.4); OK → command delivered to the user, loop ends; warnings (risk flags) are surfaced to the user, not looped on. Validation is **structural, not prompt-mandated** — it cannot be skipped or faked. Saves a round-trip and the double decode of the command vs. a separate `validate_command` + final turn |

This replaces the earlier `list_commands` / `get_help` / `validate_command` trio. The grep shape is
deliberate: local models already have a strong grep/regex/context-lines prior from coding-agent
training data (observed in the pi-vcc-mini fork), so the tool leverages existing behavior instead of
teaching a query DSL. **Result ranking (v1 scope, D13):** the search corpus is the shipped baseline only — tier-1 cards,
recipes and the small machine-state lines; tier-2 local-module names are validator-only and never
grepped, so the ~300-token hit cap is never spent on name-only noise.
The schema is frozen as of the D4 verification check — teacher data in Phase 4
is generated against exactly this format. **Frozen schema ≠ frozen rendering (D15):** result
*rendering* — hit ranking, cap accounting, limit/no-match messages, rejection text — is explicitly
iterable inside the Phase 2.5 loop. Tool output is most of what a small model reads; a wording
change there is a prompt change and is measured like one.

**System prompt** (~200 tokens, static prefix; **fully procedural** — no rule may depend on the model
assessing its own confidence, which is poorly calibrated at 4B: it hallucinates confidently, so
"don't invent" is unenforceable by the model, "search each cmdlet you will use" is an action):

```
You are psw. Output: one PowerShell command.

Tools:
- search(pattern): regex grep over the PowerShell knowledge base (commands,
  parameters, recipes). Case-insensitive. Optional: before, after (context lines).
- submit_command(command): deliver the command. The harness validates it.
  Errors -> fix and submit again. OK -> stop.

Steps:
1. Choose the cmdlets for the task.
2. search each of them. Use names and parameters from the results.
3. Write one command. No filters the user did not ask for.
4. submit_command.

Think in 1-3 sentences before acting. Max 3 searches.
```

- Search policy: **grounded-mandatory** ("search each cmdlet you will use") is the default hypothesis;
  the encouraged variant ("prefer searching over guessing", submit-gate as safety net) is the A/B arm
  in §3.2. Caps (3 searches, 2 repairs) are enforced by the harness, never trusted to the prompt.
- **Environment block stays tiny** (~40 tokens: PS version/edition, OS build). Module list, drives,
  services live in the searchable corpus (§1.1), not the prompt — a prompt-injected module list costs
  200+ tokens for something the model can grep.
- **Prefix-cache ordering**: `[static prompt + tool schemas] → [machine env, stable per machine] →
  [cwd + user request]`. Volatile tokens last, so the resident server's prefix cache (§1.2) hits
  maximally; per-request prefill is only the new suffix (request + tool results + repair rounds).

### 1.4 Verify → repair loop (driven by submit rejections)

On validator failure the `submit_command` call is rejected: the harness returns the problems as the
tool result (native tool-call round-trip, the format the model was trained on); the model fixes and
re-submits. Max 2 repair rounds, then fall back to presenting candidates / a clarifying question
instead of a confident wrong command. Identical re-submits after rejection count as a repair round;
two identical rejections break to the fallback early.

**Provisional validator during Phase 1:** the existing `util/validate.ps1` checks (syntax parse +
cmdlet/parameter existence) drive the loop until the full layered validator lands in Phase 2.1 —
the loop mechanics are built and debugged against it, then the validator is swapped underneath.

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
codes, §2.1) is kept alongside for scoring and stays locale-proof on ru-RU machines.

**Done when**: the full chain (env block + tools + search + validate/repair) runs end-to-end on the
dev candidate (D10) on the dev laptop, on a handful of smoke prompts from the observed failure
families. No scoring gates here — those live in Phases 2–3.

## Phase 2 — Validation toolchain + execution suite (built and tested inside the harness)

The harness exists, so nothing is tested outside it: the validator is developed against the live
repair loop, and the suite's harness mode *is* the Phase 1 chain. Bare mode survives only as the
runner's attribution baseline.

### 2.1 Static validator — inside psw, one code path

Build the layered validator **inside psw** (`internal/powershell`), not as a standalone script:
the PowerShell logic (AST + metadata) lives in a `go:embed`-ed script shipped inside `psw.exe`;
Go owns process spawn, JSON schema, timeouts, the engine (`pwsh.exe` — PowerShell 7, D11)
and the index cache. Expose it as a utility flag/subcommand
(e.g. `psw --validate-json <command>`) so bench and the suite runner call **the exact same code the
runtime repair loop uses** — scoring must measure what ships. It replaces the provisional
`util/validate.ps1` in the loop (§1.4); the old script becomes a thin dev wrapper or is retired.
Performance: pwsh.exe spawn costs ~0.5–1 s, so the embedded script supports a **batch mode**
(JSONL in → JSONL out, one process) for scoring runs, and per-command checks read the tier-1 cache first, falling back to targeted per-name
`Get-Command` reflection only for names outside the baseline (D13) — never a full re-enumeration.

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
  behavior (PS7 semantics, D11);
- **machine-readable JSON**: `{id, syntax, cmdlets[], parameters[], properties[], identifiers[],
  warnings[], risky[]}` — consumed by the bench runner and the harness repair loop. Problems are
  **structured codes we generate ourselves** (`{cmdlet, parameter, problem}`), never localized
  PowerShell error strings — the repair loop stays locale-proof on ru-RU machines;
- **regression fixtures**: known-bad commands from the legacy 4B/9B runs and REPORT §8 as
  `util/validation_cases.jsonl`, run as Go tests against the embedded validator;
- optional `PSScriptAnalyzer` integration when installed, degrade gracefully;
- deferred: parameter-set validity, executing the command inside the validator.

### 2.2 Execution suite (the trustful 30+ task validation)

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
- **harness** — the full chain that ships: env block + tools + validate/repair loop (Phase 1).

Same tasks, same asserts, same seed in both modes → paired per-task comparison. **All ship /
training / escalation decisions are judged on harness-mode metrics** (that is the user experience);
bare mode shows where a gain came from (harness vs model).

1. create a fresh temp `$WorkDir` per task; run `fixture.ps1`;
2. obtain the candidate command in the selected mode (the runner is model-agnostic);
3. static-validate first (2.1) — a static failure is scored without executing;
4. execute inside a `Start-Job` with the task timeout, cwd = `$WorkDir`, no elevation,
   dangerous-verb denylist as a safety net;
5. run `assert.ps1`; record `{task, mode, command, static_json, executed, exit, assert_json,
   repairs, first_shot_ok, final_ok, latency}` into `util/results/<run-id>/results.jsonl` —
   the harness's speed cost is measured, not assumed. **Full conversation traces are persisted
   alongside** (`traces.jsonl`: system prompt, user request, every assistant turn incl. reasoning,
   every tool call with arguments, every tool *result* verbatim, validator rejections, per-turn
   timings) — Phase 2.5 triage reads these, not console scrollback. Per-turn counters distinguish
   searches *issued* vs *executed* vs *limit-rejected* (a parallel-call turn can exhaust the budget
   invisibly; the run summary must not hide that).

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
Every task must be fixture-able without admin rights; families that can't be fixtured stay
`static_only` and coverage is tracked per family.

**Prompts are English-only; the environment is ru-RU Windows** — locale robustness, not ru prompts:
service display names, error text and date formats are localized, while cmdlet/parameter/property
names and service `Name` are invariant. Asserts and fixtures key on invariant names (`Spooler`,
never the localized display name), never on output text; the knowledge corpus keys on `Name`;
validator problems are structured codes (2.1), so tool round-trips are locale-proof.

Every run pins sampler settings + seed (bench already uses seed 42) and records them, so scores
are reproducible.

**Done when**: re-scoring the two legacy runs (4B×3, 9B×13) through the suite reproduces the
human-review verdicts on all mechanically-decidable rows, with zero human input.

## Phase 2.5 — Trace → triage → harness iteration (the improvement loop, D15)

Between the suite (Phase 2) and model selection (Phase 3). Rationale: for a weak model the
harness + knowledge share dominates easy-tier results (working split ~60 % model / 30 % harness /
10 % prompting, task-dependent — at the easy tier of a narrow-domain tool the harness/knowledge
share is larger; the model dominates the medium-tier *ceiling*). The two founding traces
(2026-12-04, `ternary-bonsai-2-4b`) failed entirely on harness/knowledge grounds while the model's
agentic mechanics were clean. The loop exhausts mechanical fixes before any failure is attributed
to the model.

### 2.5.1 Trace recording (first deliverable)

Every suite run (both modes) persists full traces per §2.2 step 5. Interactive `-v` runs are
debugging aids, not the record; triage works from `util/results/<run-id>/traces.jsonl`.

### 2.5.2 Failure triage (attribution before fixing)

Each failed or degraded task is classified from its trace into one primary bucket:

| bucket | example (observed) | fix route |
|---|---|---|
| **knowledge gap** | no CIM-class/GPU/VRAM knowledge anywhere in the corpus; `Win32_PhysicalMemory` vs `Win32_OperatingSystem` trap | corpus recipe / card text (§1.1 pipeline, execution-verified) |
| **harness mechanic** | parallel tool calls burned the 3-search budget in one turn; the one good pattern was limit-rejected, never executed | loop/cap/accounting change (§1.3/§1.4) |
| **validator scope** | `-ExpandProperty a, b` (array into `[string]`) false-accepted; deprecated `Get-WmiObject` accepted via a WindowsCompatibility proxy function | new validator layer (§2.1) or resolver policy |
| **prompt / tool wording** | "Compose from what you have" after zero useful searches instructed hallucination; no-match results gave no vocabulary guidance | rendering/prompt change, measured as an A/B arm |
| **model reasoning** | genuine composition failure with adequate knowledge and budget | stays attributed to the model → Phase 3/4 input |

The triage report (counts per bucket per family) is a run artifact. A task may carry secondary
buckets, but the primary one decides the fix route. The 60/30/10 split is a triage heuristic,
not a constant.

### 2.5.3 Iteration loop and convergence gate

1. Pick the highest-count fixable family from the triage report; implement **one** change
   (corpus recipe, harness mechanic, validator layer, or rendering).
2. Re-run the **frozen suite** (same tasks, seed, sampler; harness revision recorded) and
   re-triage. Record the per-family delta — a fix that moves only its triggering anecdote
   and regresses another family is reverted.
3. Repeat until the **convergence gate**: easy tier ~100 % on the dev candidate, and two
   consecutive iterations with no family-level gain on medium. Remaining failures are then
   model-attributed by construction, and Phase 3 comparison is meaningful.

Guardrails: every change ties to an observed failure family (no speculative machinery); D1
holds — triage is analysis of deterministic traces, never an LLM judge in scoring; the eval
slice stays instance-disjoint and frozen (§4.2), with real user traces feeding the taxonomy
the same way REPORT §8 did: **real trace → family → suite task → fix → verify**. That pipeline
is what keeps the loop from overfitting the harness to the suite.

### 2.5.4 Iteration-1 backlog (from the two founding traces)

- **Search ranking + installer corpus** (`.exe`-search trace): substring noise (`ls`/`dir` inside
  "Controls"/"SddlString"/"rmdir") buried the target cmdlet past the 20-line cap; aliases were not
  searched; the auto-expand card was appended last, cutting `-Filter`/`-Recurse`. **Fixed in v1.2**
  (word-boundary name/alias ranking, card-first expansion, non-common parameters first; installer
  ships the corpus next to `psw.exe`). Kept here as the loop's first closed example.
- **Per-turn search accounting** (VRAM/RAM trace): the model emits 3 searches per turn; the cap
  counted calls, so round 1 spent the budget on unmatchable WMI-class patterns and round 2's
  `Get-CimInstance` was never executed. Candidate fixes: count a turn as one search, coalesce
  parallel calls, or raise the cap — measured, not guessed.
- **Corpus knowledge**: RAM/GPU/CIM-class recipes (free RAM via `Win32_OperatingSystem`;
  GPU info via `Win32_VideoController`; free VRAM honestly encoded — perf counters or vendor
  tools, `AdapterRAM` is total-only and uint32-wrapped). Class-name hints on `Get-CimInstance`.
- **Validator**: single-value-parameter arity check (`-ExpandProperty a, b`); policy for
  WindowsCompatibility proxy functions (accept/flag/steer to the PS7 cmdlet).
- **Rendering**: limit message when all searches returned no matches (vocabulary hint instead of
  "compose from what you have"); no-match guidance (the corpus indexes cmdlets, not WMI classes).
- **Task coverage**: the submitted command silently dropped the VRAM half of the request —
  investigate a coverage check or prompt rule as a later iteration.

## Phase 3 — Model selection & measurements (the decision point; entry gated on Phase 2.5 convergence)

The dev candidate throughout Phases 1–2 is **4B PTQ1_0** (D10, revised): it is the CPU-first v1 format, and
PQ2_0-MTP is carried as the second arm for the GPU and desktop paths. This phase decides whether one of
them (or another ready model) ships, or whether Phase 4 (training) is needed at all.
**Entry condition (D15)**: the Phase 2.5 convergence gate is met — model comparison runs on the
converged harness, so a ready model is never judged through fixable harness failures.

### 3.1 Baselines and format choice (no training)

- Dev candidate 4B PTQ1_0 on the full suite, paired bare/harness — the reference number. Re-run the
  tool-calling sanity check (`util/toolcheck.ps1`) on it first: D4 was verified on 4B PQ2_0-MTP, and the
  head is not what makes tool calls work, but the check is cheap and it is the one unverified step.
- 4B PQ2_0-MTP on the same suite: the arm to beat on latency, and the only one with a spec head;
- 4B PTQ1_0 vs 4B Q8_0/BF16 on the full suite → quantization gap at 4B;
- 9B PTQ1_0 and 9B PQ2_0-MTP on the full suite → the untrained ceiling;
- **CPU MTP, three machines** (REPORT §4.3): +16…20 % (4B) and +7…10 % (9B) on the Ryzen 5 6600H, against
  the 5900X session's +23 %/+57 % (single session, not reproduced). Measured head-to-head on the 6600H in
  one session, MTP does not beat plain PTQ1_0 decode (4B 23.7–24.3 vs 24.2–24.6, 9B 13.3–13.7 vs 15.2),
  and the opt-in repack adds nothing on top of MTP. This is why D10 moved to PTQ1_0.
  Still ship `--spec-draft-n-max 2` as the default wherever MTP exists (fork default 3 costs 30–45 % of
  the gain);
- every artifact evaluated **paired bare/harness**; trained artifacts (Phase 4) are judged on harness
  mode (bare optionally, to see raw capability gain);
- correctness spot-checks on the edge laptop (CPU-only) — acceptance there is correctness only,
  no latency gate; latency is still recorded.

### 3.2 A/B arms and thinking (measured inside the harness, on the suite)

- **Thinking on/off** (D5, the old Phase 0.1): same suite, same seed, both arms, on the dev candidate
  and the 9B. Output: ship config (possibly adaptive — off for trivial requests, on for hard ones;
  evaluate that only if the plain arms show a clear split). Thinking tokens are 50–70 % of today's
  wait (REPORT §9.1) — this is the strongest latency lever, independent of model choice.
- **Search policy**: grounded-mandatory vs encouraged (§1.3).
- Record in `util/results/` with machine id, mode, **harness revision**, sampler settings and seed; report first-shot and
  post-repair separately, and the latency/repair cost of the harness vs bare.
- Optional engine lever, only if the latency envelope demands it: batched PTQ1_0 GEMM (Vulkan
  `mul_mm`, CPU K-tiled multi-token path — REPORT §9.1/§11.2), worth ~0.3 s/request today but
  1.5–4.4 s once harness prompts reach 500–1500 prefill tokens.

### 3.3 Probe other ready models — only if the dev candidate is unsatisfactory

Candidates already measured for speed (REPORT §5–8), ranked by the hint-level 3-prompt results:
Nemotron-3.5-E4B Q4_K_M + DFlash (3/3, mid-pack latency), Ornith-1.5-9B Q4_K_M + MTP,
Bonsai-2.5-27B PTQ1_0-mtp (watch the thinking token cap), Qwen3.5-4B Q4_K_M. Each is run on the
**same frozen suite**, paired bare/harness, with a tool-calling sanity check first (`util/toolcheck.ps1`). No new formats or engines are built for this — ready GGUFs only.

**Gate (harness mode)**: easy tier at ~100 % and acceptable medium-tier results with a ready model →
**Phase 4 is skipped** and the best model ships. If no ready model is both speedy and good → Phase 4.

## Phase 4 — LoRA / training (conditional: no ready model is speedy and good)

### 4.1 Just-in-time research and the ternarization spike (only now, not before)

- **Dense base lineage** (the old Phase 0.4): determine what dense weights Bonsai-2-4B derives from
  (Qwen3.5-4B per PrismML docs) and whether they're obtainable for LoRA. Also research the
  GGUF-LoRA-runtime-adapter route (precedent: AtomicChat's PTQ1_0 GGUF LoRA) and QLoRA-on-GGUF
  training (unsloth-style). **Small-specialist candidates**: 0.5–2B dense bases (incl. whatever
  Bonsai-2-2B derives from) for full finetune or LoRA-merge, shipped as Q4_K_M/Q8_0 with no
  ternarization — the best-supported training path, deletes the re-ternarization risk.
  Output: ranked training options for §4.3. If the first candidate base is bad, probe alternatives
  here before any training spend.
- **Ternarization round-trip spike (no LoRA) — only if a ternary rung is pursued.** First verify the
  fork actually ships dense → PTQ1_0 conversion tooling (and its calibration needs). Then run a small
  dense model through an OpenBonsai-style pipeline (github.com/esokullu/openbonsai), compare quality
  against PrismML's own PTQ1_0 of the same model. Prefer the real Bonsai dense lineage — a round-trip
  on a *different* model is weak evidence about reproducing Prism's rotated basis for Bonsai
  specifically. **Gate for D6**: if the round-trip degrades badly or the tooling can't reproduce the
  rotated basis, trained models ship as Q4_K_M GGUF and ternary stays only for untrained models.

### 4.2 Data pipeline (the expensive part; runs on this laptop + teacher wherever it lives)

- Seeds: real `psw` usage + the suite's task families (never the suite tasks themselves —
  the eval slice is **instance-disjoint, family-balanced, and frozen**).
- Teacher: **Qwen3.8-Flash-Next** generates SFT samples **in the harness format frozen at the D4
  verification / Phase 1** — i.e. including the tool-call round-trips (`search` / `submit_command` /
  repair rejections), so the student learns to use the harness, not to replace it.
  Multiple samples per prompt for diversity.
- **Teacher gates before mass generation**: (a) teacher scores ≥95 % on the Phase 2 suite in harness
  format — capability on *this* task, not benchmark adjectives; (b) a 50-sample pilot estimates
  throughput and dataset wall-clock (IQ3 of a 180B MoE is ~70 GB of weights — it fits the teacher box
  only with expert offload, and speed decides whether "a few thousand multi-turn samples" is days
  or weeks); (c) **verify the actual license text** on using outputs for training — the assertion
  "teacher output is data" must be checked, not assumed.
- **Filter = the Phase 2 toolchain**: keep only samples whose final command passes static validation
  *and* the task's execution assertions (fixture-built ad-hoc tasks for generated prompts).
  Validity beats volume. Filtering guarantees validity, not elegance: few-shot canonical recipes
  from the hand-written corpus exemplars (§1.1) seed the teacher's style; spot-review a sample of
  each family against style drift.
- Volume: a few thousand pairs for format/idiom; balance families; dedup; hold out ~10 %.
- Reproducibility: dataset, filter version, and eval results versioned alongside the adapter.

### 4.3 Training (on the training box, per D7)

Route decided by §4.1. The **small specialist** (0.5–2B dense, full finetune or LoRA-merge,
Q4_K_M/Q8_0, no ternarization) is a first-class route — best-supported tooling, feasible on the
existing GPUs, and it deletes the re-ternarization risk. LoRA routes in preference order:

1. dense base (Qwen3.5-4B lineage) → QLoRA → merge → **Q4_K_M GGUF artifact** (ships even if §4.4 fails);
2. GGUF-LoRA adapter trained on the Bonsai base directly (AtomicChat precedent), applied at runtime;
3. fallback: no ternary for the trained model (D6 gate failed) — Q4/Q8 is the shipped artifact.

Training rig: Xeon + RX 7800 XT over ROCm/HIP (already installed), per D7. **Gate: a one-day QLoRA
smoke test (4B base, 2k ctx) before the data pipeline is scaled up** — RDNA3 gfx1101 support is
partial and two 16 GB cards don't pool for one run; if RDNA3 tooling fails, fall back to the
RTX 3090 Ti (CUDA) or a rented RTX 6000 Ada-class GPU.

### 4.4 Ternarization (gated by §4.1)

Merged dense/LoRA model → PTQ1_0 via the validated pipeline. Evaluate **both** artifacts on the suite:
Q4_K_M-merged and PTQ1_0. Ship PTQ1_0 only if the quality delta is inside noise *and* the CPU decode
speedup (AVX2 kernels + ~half the memory bandwidth) is worth it on the target machines.

### 4.5 Escalation ladder

1. **Harness + ready models, no training** (Phase 3). Easy tier at ~100 % here means training is only
   about the medium tier, latency, and the edge story.
2. **Small specialist**: 0.5–2B dense base, SFT or LoRA-merge on the filtered PowerShell data,
   shipped Q4_K_M/Q8_0 — no ternary, no rotated basis, standard tooling. Lower risk and cheaper than
   ternarizing a LoRA'd 4B; likely non-thinking, which is where CPU latency comes from.
3. **LoRA-4B** → Q4_K_M ships first; ternary only if the §4.1 gate passed.
4. **Plain 9B in harness** → the untrained ceiling.
5. **LoRA-9B** → different base model.

One rung at a time, each measured on the same frozen suite. Caveats on rung 2: small models are
weaker at tool calling (run the D4 check on the small base first) and at novel medium-tier tasks —
the frozen instance-disjoint eval is what catches overfitting to the training families.

## Phase 5 — psw integration — **DONE**

Scope settled to the dev-machine install path; the redistributable offline bundle moved to
Phase 6, so the original bundle checklist items (reproducible engine build scripts, license /
NOTICE bundle, bundle layout + version manifest, offline first-run test, Vulkan backend
selection, CLI long-wait UX, edge-laptop acceptance) are **dropped from this phase**.

- [x] **Dev installer**: `build_install.ps1` + `models.psd1` (manifest of the two supported
      PTQ1_0 basenames + SHA256, so no hashes are hardcoded in the script). `pwsh
      build_install.ps1 [-ModelDir D:\Models] [-Copy]`: recursive scan of `-ModelDir` for the
      manifest's models, requires ≥1 of {4b, 9b} PTQ1_0, SHA256-verifies every model found
      (mismatch/absence = error + stop), builds `psw.exe` (`-trimpath -ldflags "-s -w"`), installs
      it to `C:\Programs\Util\psw.exe` (same path convention as dscli) and the vendored engine to
      `C:\Programs\Util\engine\win-x64-cpu` (psw's default engine resolution — no `engine_dir`
      config needed). With `-Copy` the found models are copied to `%LOCALAPPDATA%\psw\models` and
      `builtin.model_dir` is set there; without it the source `-ModelDir` is configured. The
      script merges `builtin.enabled=true` + `builtin.model_dir` into `%APPDATA%\psw\config.json`
      (always overwrites those two keys). `pwsh build_install.ps1 -Uninstall` best-effort-stops
      the engine and removes `psw.exe` + the engine dir + the app-data models dir;
      `%APPDATA%\psw` (user config) is untouched.
- [x] **Runtime model-dir fallback**: `builtin.model_dir` unset → `%LOCALAPPDATA%\psw\models`
      (`engine.DefaultModelDir`, unit-tested); `auto` model selection picks the smallest model
      present (the 4b) without saving anything to the config.
- [x] `docs/CODE.md` + README updated (repo rule).

Verified on the dev machine: full install → uninstall → reinstall cycle, SHA256 verification
against `D:\Models`, config round-trip preserving all other keys, installed `psw.exe` runs
(`--help`, `engine status`), `go build ./...` + `go test ./...` green.

## Phase 6 — Redistributable bundle

No design yet. The proper redistributable offline bundle (the original "fat offline zip first"
idea) was deferred here from Phase 5; content and scope to be designed later.
