# TODO: making `psw`'s local model actually reliable (harness, LoRA, distillation)

Status: idea parking lot, nothing started. Context: `TODO_local_bundle.md` (measurements),
`TODO_validation.md` (mechanical checks). Related: `LOG_local_bundle.md`.

## The target, stated honestly

`psw -e` should hand the user a command that runs **unmodified**. That is not a property any small
model has today; the realistic goal is "high first-shot validity on routine requests, and a safety
valve for the rest". So the success metric is not vibes, it is:

> **first-shot validity** = the command parses, every cmdlet/parameter/property/identifier it names
> exists on this machine, and it does what the request asked. Measured on our own prompt set,
> expanded from 13 to a few hundred over time.

Baseline to beat (measured, human review): 9/13 correct, of which 3 of 4 failures were mechanical
(invalid syntax, invented parameter, invented service name), not conceptual.

## Order of work (cheapest first)

1. **Harness** — no training, biggest gain per day of work.
2. **Model choice by measurement** — repeat the 13-prompt run on a handful of *current* small-class
   instruct models, chosen at the time (not fixed in this file), plus the local large models in
   "slow mode". Cheap, decide by first-shot validity and latency.
3. **Training** — only if 1 and 2 plateau. Data prep is the real cost; training is the cheap part.

## Harness ideas (no weights involved)

- **Local knowledge index**, built once per machine: every cmdlet with its parameter names and
  aliases, module list, PS/OS version, drive list. Inject the 50-150 relevant tokens per request
  instead of letting the model guess. This is the direct fix for invented parameters/identifiers.
- **Selective help injection**: `Get-Help <cmdlet> -Parameter *` trimmed to the parameters the request
  implies; never dump whole pages (prefill is the latency).
- **Environment block** in the system prompt: OS build, PS version, installed modules, cwd. The model
  currently guesses; guessing is where half the failures come from.
- **Few-shot canonical recipes** for recurring families (size sorting, port → PID → process, archive
  exclusions, service restart). Two examples per family beat 400 tokens of prose.
- **Verify → repair → ask**: parser + existence checks (see `TODO_validation.md`); on failure, one
  retry with the error text; still failing, emit two candidates or a clarifying question instead of a
  confident wrong command.
- **`-WhatIf` preview** for destructive verbs before offering `-e`. Free, and it catches "would have
  deleted the wrong thing".
- Keep every run recorded (`util/bench` + `util/results/`) so each harness change is measured, not
  argued about.

## Training: what it is, when it is worth it

- **LoRA** = freeze the base model, train small low-rank adapters on selected projections (~0.1-1% of
  parameters); **QLoRA** = same with the base loaded in 4-bit. Output is a tiny adapter that patches
  the base and can be merged and re-quantized.
- **Full fine-tuning is out of scope** at 4-9B on any hardware we own; it is not obviously better than
  LoRA for a narrow style/idiom job anyway.
- **What training can fix**: terseness, output shape, PowerShell idiom ("no invented flags, prefer
  `-Directory` over filtering"), refusal/clarification behaviour, and the task families we actually see.
- **What it will not fix**: rare cmdlets and machine-specific facts. Those are the harness's job —
  train on top of the harness, not instead of it.

### Data (the expensive part)

- **Teacher-generated SFT**: sample our own local large models over a seed set of task families
  (mine real `psw` usage for the seeds), several samples per prompt for diversity.
- **Programmatic filtering is the label quality gate**: keep only samples that parse, whose every
  cmdlet/parameter/property/identifier resolves on a real machine, and — where a dry run exists —
  that survive `-WhatIf` or a sandboxed execution. Discard the rest. Validity beats volume.
- Volume: a few thousand pairs is enough for format/style/idiom; tens of thousands for robustness
  across families. Dedup, balance families, hold out ~10% as the eval slice.
- Then, later: **DPO** on (accepted, rejected) pairs harvested from real `-e` usage; preference
  training is cheaper and safer than RL. Reinforcement learning is a third step, not a first.

### Hardware reality

- Local 32 GB VRAM / 64 GB RAM: enough for QLoRA on a 4-9B model at 2-4k context, not enough for
  full fine-tuning of 8B (weights + gradients + optimizer state ≈ 80-100 GB).
- Cloud rental (large single GPU) is possible but is the **last** step: the expensive part of this
  project is the dataset and the eval loop, not the GPU hours, and it should not be rented before the
  data pipeline produces something worth training on.
- Disk and reproducibility matter more than raw speed: keep the exact dataset, filter version and
  eval results alongside the adapter.

### One trap worth remembering

The low-bit/ternary GGUF format we run today **cannot** be LoRA-trained. Training happens on an
unquantized base; the quantized artifact is produced afterwards with the format's own tooling. If the
shipped engine ends up on a GPU, the extreme-compression format is not needed for the trained model at
all — plain mid-bit quantization is fine and keeps re-quantization out of the loop.

## Not now

- Any training run, any dataset generation at scale, any cloud rental.
- Changing `psw` beyond adding a local provider and the verification/repair loop.
