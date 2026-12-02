# Knowledge corpus — curated source for psw's offline harness

Maintained by **`util/corpus_update.ps1`** (PLAN_local_bundle.md §1.1, Phase 1.1).

This directory holds the **curated source** of the PowerShell knowledge corpus: repo-resident,
machine-independent, authored once, shipped frozen in the bundle later. The per-machine runtime
cache (reflection skeleton + curated merge + machine-state lines) is a separate later step
(§1.2) — nothing here is built per machine at runtime, and **no LLM is anywhere near the runtime
path**. The only LLM use is the explicit, dev-time `author` subcommand.

Target engine: **PowerShell 7** everywhere (PLAN decision **D11** — the 5.1 compatibility
requirement was dropped: it taxes small models without addressing any observed failure class,
and Win11 24H2's backported 5.1 makes a 5.1 verdict machine-ambiguous). All static and execution
verdicts are produced by `pwsh.exe`.

## Requirements

- `pwsh` 7 in PATH (the script itself also runs under Windows PowerShell 5.1).
- `pi` in PATH — **only for `author`** (the pi coding-agent harness runs the LLM).
- A writable temp root, passed as **`-TempDir`** (mandatory for `author`/`validate`), e.g.
  `D:\Temp`. Short, predictable paths matter: the pi harness works inside these directories.

## Quick start

```powershell
pwsh -File util/corpus_update.ps1 update                      # reflect this machine -> skeleton (offline)
pwsh -File util/corpus_update.ps1 check                       # how much is unfilled
pwsh -File util/corpus_update.ps1 author -Limit 20 -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp   # re-run all mechanical gates
```

## Subcommands

| subcommand | what it does |
|---|---|
| `update` (default) | Reflects `Get-Command` into `cmdlets.jsonl` — **tier-1 whitelist only** (built-in Microsoft modules, 382 PS7-available commands): names, types, aliases, module, common parameters. Adds missing cmdlets with **empty description slots**; refreshes skeletons without losing curation (parameters unioned by name); **prunes** records absent from the skeleton (out-of-scope modules, junk, phantoms). Per-name re-lookup fills metadata for not-yet-imported modules and drops stale-manifest phantoms. Syncs `recipe_seeds.jsonl` → `recipes.jsonl`. Purely mechanical, offline. |
| `check` | Unfilled counts by status and scope (built-in Microsoft vs all), parameter slots, examples, recipes. |
| `validate` | Mechanical gates on all filled items (below). Clean pass promotes `filled → verified`; problems are recorded on the item and demote `verified → filled`. `-TempDir` required. |
| `author` | Fills unfilled items with an LLM via the pi harness, one cmdlet card (or recipe) per run. Requires `-Limit N`, `-Model <provider/model>`, `-TempDir <dir>`. |

### Scope: tier-1 whitelist

The curated source ships **only built-in Microsoft modules** (382 PS7-available commands) plus
recipes — "normal PowerShell". `update` excludes and prunes everything else: exotic Windows
modules (Storage, NetSecurity, Dism…), dev tools (Pester), profile/session functions, the tool's
own functions, 5.1-only modules, and stale-manifest phantoms (e.g. CimCmdlets' BinaryMiLog pair).
Rationale: the runtime model's grep budget (~300 tokens / 3 searches per request) must not be
stolen by irrelevant hits. Other local modules stay discoverable at runtime via name-only
reflection lines (tier-2, PLAN §1.1 coverage fallback), ranked below curated lines in search.

### `author` flags

| flag | meaning |
|---|---|
| `-Limit N` | max items this run (required) |
| `-Model <id>` | pi model id, e.g. `neuralwatt/deepseek-v4.1-flash` (required) |
| `-TempDir <dir>` | work roots `<dir>\psw-corpus\...` (required) |
| `-Only a,b,c` | name wildcards to target specific cmdlets/recipes (comma list or array) |
| `-Recipes` | author recipes instead of cmdlet cards |
| `-Force` | re-author `filled`/`verified` items too (`reviewed` is never touched) |
| `-RetryFailed` | re-author only `filled` items with problems or unfilled non-common parameter descriptions (never `verified`/`reviewed`) |
| `-IncludeNonBuiltin` | widen scope beyond built-in Microsoft modules (default: built-ins only) |
| `-Thinking <level>` | pass-through to pi (`off|minimal|low|medium|high|...`); default: pi's own default |
| `-TimeoutSec N` | per-item pi timeout (default 600; local models may need 1800) |
| `-ExampleTimeoutSec N` | per-example execution timeout (default 30) |
| `-Clean` | delete workdirs of verified items (default: keep everything for inspection) |

Selection without `-Only`: first N unfilled **built-in** cmdlets, alphabetical (`-RetryFailed`
instead selects problem items). For a full fill,
just repeat `author -Limit 50 ...` — it is **abort-safe and resumable** (see below).

## Files

| file | content |
|---|---|
| `cmdlets.jsonl` | tier-1 (built-in whitelist) records only; one record per cmdlet: `name, command_type, module, module_version, builtin, aliases, description, parameters[{name,type,aliases,common,description}], examples[{title,command,fixture,static_only}], status, filled_by, filled_at, problems[]` |
| `recipes.jsonl` | canonical one-liners for the REPORT §8 failure families: `id, family, task, command, fixture, assert, explanation, static_only, status, ...` |
| `recipe_seeds.jsonl` | hand-written recipe tasks (10 families); `update` syncs them into `recipes.jsonl`, preserving filled records |
| `author_log.jsonl` | append-only per-item log: model, seconds, tokens in/out, reasoning, cost, result, problems, workdir |

Status flow: **`empty → filled → verified → reviewed`**. `filled` = LLM output merged;
`verified` = all mechanical gates passed; `reviewed` = human spot-review (set manually;
`author` never overwrites it). All files are UTF-8 with BOM (PS 5.1 reads them correctly),
written atomically (`.tmp` + move), sorted by name for diffability.

## Mechanical gates (no LLM in the scoring loop)

1. **Text gates** — descriptions must be one line, ≤ 200 chars; every Verb-Noun token with an
   approved verb must resolve against the skeleton (hallucinated cmdlet names rejected); every
   `-Parameter` mention must resolve against the owning cmdlet, common/risk parameters, or a
   cmdlet mentioned in the same text.
2. **Static command checks** — `util/validate.ps1 -Json` under `pwsh.exe`: syntax parse +
   cmdlet/parameter existence (with prefix matching).
3. **Execution** — each safe example runs in a **fresh sandbox directory** (job + timeout);
   recipes run the full **fixture → command → assert** chain (assert must `exit 0`). Execution
   is the real gate: property-level hallucinations fail at runtime regardless of static checks.
4. **Execution safety (script-enforced, not prompt-trusted)** — destructive-verb denylist
   (`Remove-/Stop-/Start-/Invoke-/...`, with narrow safe exceptions like `Set-Content`,
   `New-Item`, `Clear-Content`, `Clear-Variable`), relative paths only (no absolute, `..`,
   `$env:`, `~`, provider-drive paths like `env:`/`hklm:`), no side-effect .NET types,
   no native system commands. Violations force `static_only` — recorded as a **note**, not a
   failure: the item still verifies, its example is simply never executed. Fixtures are
   safety-checked too.

Examples may carry an optional dev-time **`fixture`** (setup script); the shipped command stays
a clean idiomatic one-liner. Examples without a fixture must work in an empty directory.

## Authoring contract (pi harness)

Per item: a workdir `<TempDir>\psw-corpus\author-<kind>-<name>-<timestamp>\` is created with
`task.md` (rules + reflection skeleton + en-US `Get-Help` text when available) and a `sandbox\`
subdir. pi runs as `pi -p --model <M> --mode json --no-session --no-context-files --no-skills
--no-prompt-templates --no-mcp` with `task.md` attached; extensions stay enabled (custom
providers like neuralwatt/llama-swappy come from packages). pi writes **`result.json`**; the
script merges it, then **re-validates mechanically — that is the hard gate**, pi's own testing
is only a convenience. Unknown parameter names in the result are rejected; unfilled slots are
reported. Token/cost accounting is parsed from pi's json events (`message_end.usage`).

**Abort safety**: each item is saved atomically right after its merge + validation. Killing the
script at any moment preserves finished items, drops the in-flight one without pollution
(no partial descriptions can land), and leaves at most a stale `.tmp` plus inspectable workdirs.
Resume = run `author` again; failed items stay `filled` with `problems[]` and can be retried
with `-Force -Only <name>`.

**Metrics caveats**: token sums are per-turn (billed-style), not unique prompt size. Models
served by the **Strata engine** (llama-swappy) report `reasoning=0` — thinking tokens are
included in `output` (thinking level is visible per message in `pi-events.jsonl`). Local-server
**model swaps cost 30–120 s** on the first item after a switch; judge items 2+.

## Probe runs (2026-12-02, dev laptop, Win11 24H2, pwsh 7.7)

22 items authored: 21 cmdlet cards + 1 recipe (`dir-sizes`). Full `validate`: **20 clean,
2 correctly flagged**. Different cmdlet sets per model (deliberate, time-saving) — the
comparison is **directional, not paired**; samples are small (5–6 items/model).

| model | items | gate pass | avg s/item | out tokens/item | cost/item | frontier review |
|---|---|---|---|---|---|---|
| `neuralwatt/deepseek-v4.1-flash` (API) | 5 | 5/5 | **65** | ~8.5k | ~$0.012 | **Excellent** — best guidance density, all 34 `Where-Object` operators correct, PS7 flags correct, zero errors found |
| `minimax/MiniMax-M3.1-Flash` (API) | 6 + 1 recipe | 7/7 | 62–221 | ~8k | ~$0.012 | **Very good** — clean idioms; the tightened prompt (batch tests, test once) cut time ~2.5× (153 → 62 s on `Get-Content`) |
| `llama-swappy/swift-1.5-qwen3.8-flash-next` (local, IQ3_XSS 180B MoE, Strata) | 5 | 3/5 | 213 | ~10k incl. thinking | $0 | **Good text, 2 real errors caught by gates**: invented `-Recurse` mention on `Move-Item`; flaky pipeline-rename example (file-in-use) |
| `llama-swappy/daisyrose-27b` (local, Strata) | 5 | 5/5 | 156 (excl. swap-in item 1) | ~5.5k incl. thinking | $0 | **Gate-clean but 2 factual errors found in review**: `Get-Command -TotalCount` described as "returns the number" (returns the first N); `Get-Member -View` values "Default, Extended, All" (real: Extended, Adapted, Base, All) |

Per-item detail (seconds): deepseek 57/85/60/48/76 · swift 167/132/264/261/239 ·
daisyrose 205*/217/117/154/138 (*includes model swap) · minimax 212/113/115/221/108 (early
prompt) and 62 (tightened prompt) + recipe 123.

**Key insight**: gate-pass ≠ semantic correctness — daisyrose passed 5/5 yet produced two wrong
descriptions; swift failed 2/5 but its errors were *caught*. For frozen curated text, semantic
accuracy is what matters; human/frontier spot-review per family remains necessary (PLAN §1.1
step 4: validity ≠ elegance).

**Extrapolation to 384 built-in cmdlets (serial)**: deepseek ≈ 7 h / ~$4.7 · minimax ≈ 7–13 h /
~$5 · daisyrose ≈ 17 h / $0 · swift ≈ 23 h / $0. Recommendation: bulk-fill with
**deepseek-v4.1-flash**; local models are the offline fallback story.

**Cleanup status (done)**: the probe's flagged items are resolved — `Move-Item` manually corrected
(`-Include` description) and marked `reviewed`; `Rename-Item`, `Get-Command`, `Get-Member` and the
11 reflection-gap items re-authored with deepseek-v4.1-flash, all `verified`. Current state:
**71/1726 cmdlet cards curated (70 verified + 1 reviewed), 10/10 recipes execution-verified,
`validate` 81/81 clean.** Remaining: bulk-fill the remaining built-in cards, morning `update`
(refresh + prune), then `check` + `validate`.

**Bulk-run recovery**: if items fail (gate problems, or descriptions dropped by an early
machinery bug — e.g. the reflection gap, fixed since), re-author them without picking names:

```powershell
pwsh -File util/corpus_update.ps1 author -Limit 100 -RetryFailed -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp -Clean
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp
```

`-RetryFailed` selects `filled` items with recorded problems **or** unfilled non-common
parameter descriptions (the latter matters because `validate` clears the `problems` array).
Repeat until clean; an item failing twice usually needs a manual look, not a third blind retry.

`validate` enforces completeness: a filled item with any unfilled non-common parameter
description cannot reach `verified`. Transient sandbox file locks (AV/indexer) are retried once.

## Bulk fill workflow

```powershell
# bulk fill: repeat in chunks, or one big -Limit overnight; abort-safe and resumable at any point
pwsh -File util/corpus_update.ps1 author -Limit 500 -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp -Clean
# morning: refresh skeletons + prune out-of-scope/junk/phantom records, then report
pwsh -File util/corpus_update.ps1 update
pwsh -File util/corpus_update.ps1 check
# recipes (10 seeds):
pwsh -File util/corpus_update.ps1 author -Limit 10 -Model neuralwatt/deepseek-v4.1-flash -Recipes -TempDir D:\Temp
# after the bulk run: full re-check, then retry whatever failed (repeat until clean)
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp
pwsh -File util/corpus_update.ps1 author -Limit 100 -RetryFailed -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp -Clean
# final gate + spot-review per family, then mark reviewed manually
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp
```
