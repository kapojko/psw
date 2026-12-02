# util — local-inference evaluation harness for `psw`

Throwaway-free measurement rig for the "run a small local model instead of an API" question.
It reuses psw's **real** system prompt (`internal/prompt.GetSystemPrompt`) and the **real**
response parser (`internal/prompt.ParseResponse`), so the numbers and the failures are the ones
psw would actually see.

Related documents:
- `../PLAN_local_bundle.md` — the plan of record (phases, decisions, targets)
- `../REPORT_model_bench.md` — measurement record: engine kernels, CPU/GPU throughput, model results
- `corpus/README.md` — the knowledge corpus utility (`corpus_update.ps1`): curated source, authoring via pi, mechanical gates, model probe results
- `D:\Github\llama-prism\README_ptq1-avx2-windows.md` — the patched llama.cpp fork (PTQ1_0 kernels)
- `toolcheck.ps1` — D4 tool-calling verification: starts a server, runs the search→submit loop, prints each `tool_calls` turn

## What it measures

Per prompt, on a streaming request:

| Field | Meaning |
|---|---|
| `first_token_sec` | time to the first streamed token (≈ prefill + HTTP) |
| `command_close_sec` | time until `</command>` arrives — **the point where the command is runnable** |
| `total_sec` | until the stream ends (command + explanation) |
| `prompt_n` / `pred_n` | token counts from the server's `timings` |
| `prompt_per_sec` / `pred_per_sec` | server-side prefill/decode rates |
| `command` / `explanation` | what psw's `ParseResponse` would hand to the user |

`chat_template_kwargs.enable_thinking=false` is sent with every request. Bonsai/Qwen reason by
default, and 3k thinking tokens at 25 tok/s would dominate everything.

## Run it

1. Start a server (patched CPU build shown; add `-ngl 99 -dev Vulkan1` for the Arc):

```powershell
$b = "D:\Github\llama-prism\build-ptq1\bin\Release"
$m = "D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf"
& "$b\llama-server.exe" -m $m -c 4096 -t 6 -ngl 0 -fa on --jinja `
    --host 127.0.0.1 --port 8081 --chat-template-kwargs '{"enable_thinking":false}'
```

2. Run the bench from the repo root:

```powershell
go run ./util/bench -base http://127.0.0.1:8081 -label cpu-4b-ptq1 -out util/results/cpu-4b-ptq1.jsonl
```

3. Automated quality filter (syntax + cmdlet/parameter existence), then a human reads the commands:

```powershell
pwsh -File util/validate.ps1 -Results util/results/cpu-4b-ptq1.jsonl -ShowCommands
```

## Prompts

`prompts.jsonl`, one JSON object per line: `{id, lang, prompt}`. They are terse, psw-style
requests — the kind typed into a shell — deliberately including things small models usually get
wrong: `-Recurse` on the wrong cmdlet, `Get-ChildItem -Size` (does not exist), `Sort-Object` on a
computed property, port→PID→process chains, `Compress-Archive` exclusions, and Russian input.

## Why not `llama-bench`

`llama-bench` measures synthetic pp/tg with no template, no system prompt and no streaming, so it
cannot answer "how long until I can run the command". It was used for the engine A/B (prompt reading vs
decoding speed); those numbers live in `../REPORT_model_bench.md`.

## Results

`util/results/*.jsonl` — one file per run, `label` says which engine/model produced it. These are
the evidence behind any decision about the local provider; keep them.
