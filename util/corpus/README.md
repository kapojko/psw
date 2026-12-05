# Knowledge corpus — curated source for psw's offline harness

Maintained by **`util/corpus_update.ps1`** (PLAN_local_bundle.md §1.1, Phase 1.1).

This directory holds the **curated source** of the PowerShell knowledge corpus: repo-resident,
machine-independent, authored once, shipped frozen in the bundle later. The per-machine runtime
cache (machine-state lines only, PLAN D13) is a separate later step
(§1.2) — nothing here is built per machine at runtime, and **no LLM is anywhere near the runtime
path**. The only LLM use is the explicit, dev-time `author` subcommand.

Target engine: **PowerShell 7** everywhere (PLAN decision **D11** — the 5.1 compatibility
requirement was dropped: it taxes small models without addressing any observed failure class,
and Win11 24H2's backported 5.1 makes a 5.1 verdict machine-ambiguous). All static and execution
verdicts are produced by `pwsh.exe`.

## Requirements

- `pwsh` 7 in PATH (the script itself also runs under Windows PowerShell 5.1). **Windows**: `update`
  must run on Windows — the D12 modules (`NetTCPIP`/`NetConnection`/`DnsClient`) are in-box Windows
  modules, and their absence elsewhere would make the prune step delete those 57 cards.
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
| `update` (default) | Reflects `Get-Command` into `cmdlets.jsonl` — **tier-1 whitelist only** (in-box Microsoft modules: the 382 PS7-shipped commands plus the 57 networking query commands of `NetTCPIP`/`NetConnection`/`DnsClient`, PLAN D12): names, types, aliases, module, common parameters. Adds missing cmdlets with **empty description slots**; refreshes skeletons without losing curation (parameters unioned by name); **prunes** records absent from the skeleton (out-of-scope modules, junk, phantoms). Per-name re-lookup fills metadata for not-yet-imported modules and drops stale-manifest phantoms. Syncs `recipe_seeds.jsonl` → `recipes.jsonl`. Purely mechanical, offline — but **run it on Windows** (see Scope). |
| `check` | Unfilled counts by status and scope (built-in Microsoft vs all), parameter slots, examples, recipes. |
| `validate` | Mechanical gates on all filled items (below). Clean pass promotes `filled → verified`; problems are recorded on the item and demote `verified → filled`. `-TempDir` required. |
| `author` | Fills unfilled items with an LLM via the pi harness, one cmdlet card (or recipe) per run. Requires `-Limit N`, `-Model <provider/model>`, `-TempDir <dir>`. |

### Scope: tier-1 whitelist

The curated source ships **in-box Microsoft modules only** — the 382 commands that ship with
PowerShell 7 itself, plus the 57 networking query commands of `NetTCPIP`, `NetConnection` and
`DnsClient` (PLAN decision **D12**). D12 was added because of a real gate failure: the canonical
port→owner answer `Get-NetTCPConnection` (NetTCPIP) had no card, so the curated-text gate rejected
it as an unresolved name and the `port-owner` recipe was unshippable. The module allowlist lives in
`Get-BuiltinFlag` (`util/corpus_update.ps1`).

`update` excludes and prunes everything else: exotic Windows modules (Storage, NetSecurity, Dism…),
dev tools (Pester), profile/session functions, the tool's own functions, 5.1-only modules, and
stale-manifest phantoms (e.g. CimCmdlets' BinaryMiLog pair). `NetAdapter` (78 commands) and
`NetSecurity` (106) are deliberately **still out**: mostly configuration/RDMA/QoS/firewall surfaces
whose read-only members are rare in the observed question families — 184 more cards for little
likely gain. Promoting one later is a one-line change in `Get-BuiltinFlag` + `update` + `author`
(`-IncludeNonBuiltin` is not the lever here; the module allowlist is).

Rationale for a whitelist at all: the runtime model's grep budget (~300 tokens / 3 searches per
request) must not be stolen by irrelevant hits. Other local modules are **not searched at all**
(PLAN D13): they enter only the validator's existence universe via lazy per-name reflection on
submit, so a correct command using an installed-module cmdlet is accepted, but name-only lines
never compete for the model's hit budget.

**Run `update` only on Windows.** The three D12 modules are in-box *Windows* modules; on a Linux or
macOS box the reflection skeleton has none of them and the prune step deletes their 57 cards from the
curated source.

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
`author` never overwrites it). `cmdlets.jsonl` and `recipes.jsonl` are UTF-8 **with** BOM (PS 5.1
reads them correctly), written atomically (`.tmp` + move) and sorted by name for diffability;
`author_log.jsonl` (append-only) and `recipe_seeds.jsonl` carry no BOM. Line endings are pinned in
`.gitattributes`: LF in the index, **CRLF in the worktree** for `util/corpus/*.jsonl` (what
`[IO.File]::WriteAllLines` produces on every run) and for `*.ps1` — so a clone on any machine sees
the same bytes and no `core.autocrlf` warning.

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

### Authoring traps that no retry can fix

The first three are reflected in the task prompt; the last two are gate/scope facts you must know
before the next run:

- **Self-defined helper functions in an example** — `function Show-Outer { … }; Show-Outer` is
  reported as `unknown command: Show-Outer`: the static gate resolves every command name against the
  real cmdlet index. Examples must use only real cmdlets and expressions.
- **Cmdlets that declare an error** — the sandbox executes examples with
  `$ErrorActionPreference = 'Stop'`, so every `Write-Error` call terminates the example and the
  verdict reads `ERR: <the error text>`. No model can ever pass that gate; such examples are
  `static_only` by definition (the card still verifies through the text + static gates).
- **Curated text naming an out-of-scope cmdlet** — a real but uncurated name is rejected as
  "unresolved" (the text gate's universe is the corpus, not the machine). Fix the scope (as D12
  did for NetTCPIP) or drop the name from the text. This is exactly why the gate is worth more than
  the model's own testing: it caught a scope gap, not a hallucination.
- **Aliases are not in the text gate's universe** — `Test-TextGates` allows parameter *names* only,
  so a correct mention of a documented alias (`-Suffix` for `Get-DnsClient -ConnectionSpecificSuffix`,
  confirmed on MS Learn) fails as `unresolved parameter mention`. Reword, or add the two lines that
  also collect `$p.aliases`. Cost so far: one card.
- **`-WhatIf` / `-Confirm` are not common parameters** — the skeleton marks as common only the 12
  `$CommonParamDescriptions` entries; `WhatIf`/`Confirm` sit in `$RiskParams` (allowed by the text
  gate) but the completeness gate still wants a description. Every write-side card must write both;
  1 of the 30 write-side D12 cards forgot, and the gate caught it. Do **not** "fix" this by adding
  them to `$CommonParamDescriptions`: `update` would then overwrite the 172 hand-written
  descriptions already in the corpus.

Hand-repaired items, never by another `author` round: `Move-Item`, `Get-PSCallStack`, `Write-Error`,
`Get-DnsClient` (alias), `Set-DnsClient` (WhatIf/Confirm) and the `port-owner` recipe (explanation
restored after D12 — see `339d54c` and the D12 commit for the per-item reasoning).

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

**Fill complete (2026-12-03)**: **439/439 tier-1 cards curated** (434 `verified` + 5 hand-corrected
`reviewed`: `Move-Item`, `Get-PSCallStack`, `Write-Error`, `Get-DnsClient`, `Set-DnsClient`),
**10/10 recipes verified**, and a full `validate` reports **449 items checked, 449 clean, 0
problems**. `author_log.jsonl` holds the per-item record of both fills: 508 runs (498 cmdlet + 10
recipe), 434 `verified`, 69 `filled-with-problems` (retried later), 5 `failed`; **80 s/item average**,
$6.61 total — `neuralwatt/deepseek-v4.1-flash` (477), `neuralwatt/glm-5.3` (11),
`neuralwatt/kimi-k3.1-pro` (2), `minimax/MiniMax-M3.1-Flash` (8), `llama-swappy/*` (10).
The D12 slice alone: 57 cards, 76 min, $0.66, 2 hand-fixed.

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

## Workflows

### Historical: the full fill (done 2026-12-03, kept as the reference recipe)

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

### D12: the 57 networking cards (done 2026-12-03)

`Get-BuiltinFlag` allows `NetTCPIP`, `NetConnection` and `DnsClient`, so `update` added their
skeletons as `empty` records (57 = 34 + 2 + 21, all PS7-resolvable, parameter metadata present).
Result: **55 of 57 gate-verified on the first pass**, 2 needed a hand fix (`Get-DnsClient` —
correct alias mention the text gate cannot see; `Set-DnsClient` — `WhatIf`/`Confirm` slug left
empty), **76 min / $0.66** at 79.9 s/item. The commands are kept as the reference for the next
module promotion (`update` → `check` → `author` → `validate` → `-RetryFailed` → `validate`):

```powershell
pwsh -File util/corpus_update.ps1 update                    # +57 empty cards, prune stays at 0
pwsh -File util/corpus_update.ps1 check                     # expect: empty=57, verified=379, reviewed=3
pwsh -File util/corpus_update.ps1 author -Limit 60 -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp -Clean
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp
# repeat the retry pass until clean (a card that fails twice needs a manual look)
pwsh -File util/corpus_update.ps1 author -Limit 100 -RetryFailed -Model neuralwatt/deepseek-v4.1-flash -TempDir D:\Temp -Clean
pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp            # 449 items, all clean
```

Notes:

- 30 of the 57 are write-side (16 `Set-`, 6 `Remove-`, 4 `New-`, 2 `Add-`, plus `Register-` and
`Clear-DnsClientCache`): their examples are `static_only` by construction (deny verbs), so those
cards only need accurate text. The 27 read-side ones (`Get-*`, `Find-NetRoute`, `Resolve-DnsName`,
`Test-NetConnection`) are the ones that carry knowledge.
- `Get-NetTCPConnection`, `Get-NetUDPEndpoint`, `Test-NetConnection`, `Get-NetIPConfiguration`,
`Get-NetRoute`, `Get-NetIPAddress`, `Get-NetConnectionProfile`, `Resolve-DnsName`,
`Get-DnsClientServerAddress` are the ones that answer real questions — worth a manual read first.
- The `port-owner` recipe's explanation is **back to the explicit wording**
(`Get-NetTCPConnection with -LocalPort and -State Listen`), which resolves now that the cmdlet is
curated. That is the D12 payoff in one line: a canonical answer that used to be rejected.
- Authoring on this machine needs the modules to be loadable but not admin: all 57 are read
operations except the write-side ones, which are never executed.
