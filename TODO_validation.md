# TODO: sharpen `util/validate.ps1` (generated-command validation)

Status: task list, not started. Owner: whoever picks it up. Context: `TODO_local_bundle.md`.

## Why

`validate.ps1` today checks two things: `[Parser]::ParseInput` (syntax) and, for every `CommandAst`,
that the cmdlet exists and each `-Parameter` is a known (possibly abbreviated) parameter of it.

On the measured runs that caught only part of the truth:

| run | validate.ps1 | human review | what it missed |
|---|---|---|---|
| 4B, 3 prompts | 3/3 clean | 1/3 correct | `$_.PSIsDirectory` (real name `PSIsContainer`), directory `Length` used as size, `Sort-Object Size` on a renamed property, inverted `(Get-Date) -lt $_.LastWriteTime` |
| 9B, 13 prompts | 10/13 clean | 9/13 correct | `Restart-Service PrintSpooler` (no such service; the name is `Spooler`) |

So the blind spots are: **property names**, **bare identifiers that are not cmdlets** (service names,
process names, module names, drive names), and **semantic** mistakes (inverted comparison, sorting on a
property the pipeline never produced). Syntax and parameter errors are already covered.

## Tasks, in order of value per effort

1. **Property existence** (`$_.Foo` where `Foo` does not exist on the pipeline object).
   - Build a small cmdlet → sample-object map for the commands that matter here: `Get-ChildItem` →
     `FileInfo`/`DirectoryInfo`, `Get-Process` → `Process`, `Get-Service` → `ServiceController`,
     `Get-Item` → `FileSystemInfo`, `Get-Content` → `string`, `Get-ChildItem | Select-Object` → the
     selected shape.
   - Resolve `MemberName` via `Get-Member` on one representative object; allow common `PSObject`
     members (`PSIsContainer`, `PSPath`, `PSParentPath`, …).
   - If the preceding command in the pipeline can't be resolved, skip (do not guess).
2. **Bare-identifier existence** for cmdlets whose arguments name OS objects:
   - `Restart-Service`/`Start-Service`/`Stop-Service`/`Set-Service`/`Get-Service` → `Get-Service -Name`
     (note: takes service *name*, not display name, and display names are localized);
   - `Stop-Process`/`Get-Process` → `Get-Process -Name`;
   - `Import-Module`/`Get-Module` → `Get-Module -ListAvailable`;
   - `Get-PSDrive`/drive letters → `Get-PSDrive`;
   - Skip wildcards and `$variables`.
3. **Pipeline-shape lint** (the `Sort-Object` class of bug):
   - `Sort-Object <Prop>` / `Where-Object { $_.Prop }` where `Prop` is never produced by the pipeline
     (e.g. `Select-Object @{N='Size (MB)';E=…}` then `Sort-Object Size`);
   - detect `Select-Object -Property X` followed by a reference to a name that differs.
   - This is a heuristic; report as warning, not failure.
4. **Risk flags** (not errors): destructive commands without `-WhatIf`/`-Confirm`
   (`Remove-Item -Recurse -Force`, `Stop-Process -Force`, `Format-Volume`, `Clear-Disk`), and writes
   outside the current directory. `psw` has an `-e`-style execution path, so this is user-facing.
5. **Semantic sanity heuristics** worth the few lines each:
   - `(Get-Date) -lt <something in the past>` — almost always inverted intent; suggest `-gt`;
   - `Get-ChildItem … | Sort-Object Length` where the intent was directory sizes (directories have no
     meaningful `Length`);
   - `-Encoding UTF8` on PS 5.1 writes a BOM (relevant for "keep a backup" tasks).
6. **Machine-readable output**: `-Json` producing `{id, syntax, cmdlets[], parameters[], properties[],
   identifiers[], warnings[], risky[]}` so the bench runner can score runs automatically and the human
   only reviews failing rows.
7. **Regression fixtures**: keep the known-bad commands from the 4B/9B runs as a test set
   (`util/validation_cases.jsonl` + a `-SelfTest` switch) so improvements can't silently regress.
8. **Optional**: integrate `PSScriptAnalyzer` if installed (`Invoke-ScriptAnalyzer -ScriptDefinition`) —
   it catches some of this for free; must degrade gracefully when the module is absent.
9. **Deferred**: parameter-*set* validity (`Get-ChildItem -File -Directory` is impossible), `$PSVersionTable`
   differences, and anything that needs actually executing the command (unsafe by definition).

## Out of scope

- Judging whether the command does what the user *meant* — that stays a human/LLM review; this file is
  about making the cheap mechanical classes automatic so the review can focus on intent.
