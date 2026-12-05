# TODO: thinking-trim replay fidelity — verify deeper

Status: open question, not a known bug. psw works correctly today (verified); the concern is
whether the analysis generalizes, and whether pi really replays differently.

## What psw does now

`internal/llm/builtin.go` `readResponseExtras()` applies `strings.TrimSpace` to the engine's
`reasoning_content` before the harness echoes it back on assistant messages
(`Message.Reasoning` → go-openai `ReasoningContent`).

## Why the trim currently looks *required* for the bundled engine

Observed on engine b12269-6e8cc2cea (PrismML fork), Ternary-Bonsai-2-4B PTQ1_0, 2026-12-04:

1. Non-streaming responses return `reasoning_content` with **exactly one trailing `\n`**
   (leading whitespace 0; single sample — check more).
2. This fork's minja `trim` filter appears to be a **no-op**: `/apply-template` with
   `reasoning_content = "\n  Foo bar  \n"` rendered it verbatim (spaces and newlines intact),
   despite the template's `reasoning_content|trim`.
3. The template appends a fixed `\n\n\n` after the reasoning. Generation is
   `\n{thoughts}\n` + `\n\n{answer}` (3 newlines total). Verbatim replay of the
   trailing-`\n` field would render 4 → token mismatch at the end of every think block.
   Trimmed replay renders 3 → token-exact.

Evidence psw's trimmed echo is token-exact: engine log `f_keep = 1.000` on every harness round;
later rounds prefill only 33–37 new tokens on a ~2000-token conversation.

## The concern (pi difference)

pi replays thinking **verbatim** (`pi-ai/dist/api/openai-completions.js` ~937–990:
`assistantMsg[field] = nonEmptyThinkingBlocks.map(b => b.thinking).join("\n")`; only *filters*
empty blocks, does not trim). Capture is from **streaming deltas** (~line 322, fields
`reasoning_content` / `reasoning` / `reasoning_text`, see `openai-completions-reasoning.js`).

If verbatim replay broke the cache tail on every turn, it would likely have been noticed by
heavy pi+llama.cpp users. So one of these must hold — find out which:

- (a) the streamed deltas **do not include** the trailing `\n` (server may withhold the boundary
  newline from deltas while including it in the final non-streaming field) → pi's captured text
  is already "trimmed" and matches;
- (b) pi normalizes somewhere else (check `resolveReasoningReplay`, stream accumulation);
- (c) the damage is real but small/unnoticed: only content + tool-call markup + tool results
  re-prefill (the sys/user/think-body prefix still hits) — tens of tokens, easy to miss;
- (d) it is specific to this fork/template (minja `trim` no-op + trailing-`\n` extraction);
  upstream llama.cpp or other templates normalize properly, making raw and trimmed replay
  render identically.

## Verification checklist

- [ ] Stream a completion from this engine (`stream: true`); inspect the **last**
      `reasoning_content` delta — is the trailing `\n` streamed or only in the final field?
- [ ] Run pi against this engine (llama-cpp provider, `http://127.0.0.1:8137/v1`), capture the
      actual request bodies (logging proxy or server-side prompt dump), check trailing whitespace
      of echoed `reasoning_content`; compare `timings.prompt_n` / `f_keep` across tool rounds
      with psw's numbers.
- [ ] Characterize minja `trim` in this build (spaces-only vs newlines; `/apply-template` vs
      completion path) and compare with upstream llama.cpp.
- [ ] Sample several generations: is trailing whitespace always exactly one `\n`? If a model
      ever emits two (blank line before ``), `TrimSpace` over-strips → cache break.
      Consider a narrower rule (strip exactly the boundary newline) or raw echo, per findings.
- [ ] If pi turns out fine: identify why, and decide whether psw should align (robustness when
      switching models — see README "Thinking is extracted — and put back").

## References

- psw: `internal/llm/builtin.go` (`readResponseExtras`, `toOpenAIMessages`),
  `internal/harness/harness.go` (assistant echo), README section, docs/CODE.md.
- pi (v1.8.0): `pi-ai/dist/api/openai-completions.js`, `openai-completions-reasoning.js`.
- Template: GGUF-embedded Qwen3-style template; extract via `GET /props` → `chat_template`.
