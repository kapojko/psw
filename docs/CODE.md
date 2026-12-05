# psw Code Structure

## Directory Layout

```
psw/
├── cmd/psw/main.go           # Application entry point
├── internal/
│   ├── cli/                  # Command-line interface handling
│   │   ├── flags.go          # Flag definitions
│   │   ├── config.go         # Interactive configuration wizard
│   │   ├── clipboard.go      # Clipboard functionality
│   │   ├── engine.go         # 'psw engine <start|stop|status|run>' subcommand
│   │   ├── progress.go       # stderr-only "phase... Ns" progress indicator
│   │   ├── root.go           # Root command and execution logic
│   │   └── version.go        # cli.Version constant (single place to bump; see AGENTS.md)
│   ├── config/               # Configuration management
│   │   ├── config.go         # Config struct, load/save
│   │   ├── providers.go      # Provider types and configuration
│   │   └── paths.go          # Config file path resolution
│   ├── llm/                  # LLM client implementations
│   │   ├── client.go         # Client interface + NewClient factory
│   │   ├── tools.go          # ToolSpec/ToolCall/ToolResponse/Timings + ToolCallingClient interface
│   │   ├── openrouter.go     # OpenRouter provider
│   │   ├── openai-compatible.go  # OpenAI Compatible provider
│   │   ├── stepfun.go        # StepFun provider
│   │   └── builtin.go        # Builtin local-engine provider (spawns/attaches engine; tool-calling)
│   ├── engine/               # Builtin offline llama.cpp engine lifecycle
│   │   ├── engine.go         # Engine (Ensure/Stop/Status), spawn + readiness
│   │   ├── discover.go       # Supported-model discovery under model_dir (+ DefaultModelDir fallback)
│   │   ├── discover_test.go  # model_dir fallback (app-data models dir) tests
│   │   ├── lock.go           # engine.lock.json state record (PID/port/model)
│   │   └── process.go        # tasklist/taskkill/Get-Process helpers
│   ├── harness/              # Harness mode: tool-calling search->compose->submit->repair loop
│   │   ├── harness.go        # Run loop + system prompt + Result/Options
│   │   └── validator.go      # ValidateCommand: syntax + cmdlet/param existence + nearest-match
│   ├── tools/                # Harness tool definitions + corpus search + nearest-match
│   │   ├── tools.go          # Definitions() (search + submit_command schemas) + LocateCorpusDir
│   │   ├── corpus.go         # CorpusIndex + LoadCorpus + Search (regex grep + auto-expand)
│   │   └── index.go          # FindCommand/HasParam/ClosestCommands/ClosestParams + levenshtein
│   ├── powershell/           # PowerShell interaction (no script execution)
│   │   ├── shell.go          # Shell()/ShellWarning(): pwsh-first resolution, 5.1 fallback (D14)
│   │   ├── syntax.go         # Syntax validation via Parser API
│   │   ├── analyze.go        # AST-based command/param extraction (validator foundation)
│   │   ├── env.go            # EnvironmentBlock: PS version/edition + OS for the harness prompt
│   │   ├── machine.go        # Machine-state reflection + per-machine cache (D13 machine knowledge)
│   │   ├── reflect.go        # ReflectCommands: lazy per-name Get-Command fallback (D13)
│   │   └── execute.go        # Command execution with output streaming
│   └── prompt/               # Prompt construction
│       └── system.go         # System prompt and message building
├── docs/
│   └── CODE.md               # This file
├── util/                     # Local-inference rig + knowledge corpus source (corpus JSONL installed next to psw.exe)
│   ├── bench/                # Go bench runner (bare-mode latency/quality measurement)
│   ├── results/              # Bench run outputs (jsonl)
│   ├── validate.ps1          # Static command filter (parser + cmdlet/parameter existence), -Json verdict mode
│   ├── toolcheck.ps1         # D4 tool-calling verification against llama-server
│   ├── corpus_update.ps1     # Knowledge corpus maintenance: update | check | validate | author
│   └── corpus/               # Curated corpus source (repo-resident, machine-independent)
│       ├── cmdlets.jsonl     # One record per cmdlet: skeleton + description slots + examples + status
│       ├── recipes.jsonl     # Canonical one-liners with fixture/assert (execution-verified)
│       ├── recipe_seeds.jsonl# Hand-written recipe tasks (failure families from REPORT §8)
│       └── author_log.jsonl  # Per-item authoring log: model, seconds, tokens, cost, result
├── build_install.ps1         # Windows installer/uninstaller (build + install to C:\Programs\Util)
├── models.psd1               # Model manifest (basenames + SHA256) used by build_install.ps1
├── AGENTS.md                 # Project overview for agents
├── README.md                 # User documentation
├── go.mod                    # Go module definition
└── go.sum                    # Dependency checksums
```

## Package Descriptions

### cmd/psw
Entry point. Imports and executes the CLI package.

### internal/cli
Handles all user interaction:
- **flags.go**: Defines CLI flags (--setup, --copy, --model, --exec, --help, --verbose; --device/-d and --list-devices for builtin-engine backend selection — empty/"auto" means automatic device selection; plus cobra-provided --version from `cli.Version`)
- **config.go**: Interactive setup wizard with 6 steps:
  0. Proxy setup (optional HTTP proxy for OpenRouter)
  1. OpenRouter API key setup
  2. OpenAI Compatible endpoint / API key
  3. StepFun API key setup
  4. Builtin setup (local offline engine): enable/disable, `model_dir`, model selection (`auto` / supported id / explicit `.gguf` path) with a filesystem scan of the model dir (warns but never blocks on missing models; advanced fields stay hand-editable in config.json)
  5. Default model selection (fetches available models; for the enabled builtin provider the locally present models are listed by filesystem scan without starting the engine)
- **clipboard.go**: Copy command to Windows clipboard using PowerShell
- **engine.go**: `psw engine <start|stop|status|run|list-devices>` subcommands driving the builtin engine lifecycle. `start`/`run` accept `-d/--device` (`auto`/empty = automatic selection, `cpu` = CPU engine build, any other name = Vulkan engine build; passed to `engine.New`; the post-start printout shows the engine's *resolved* backend/device). `list-devices` probes the Vulkan build's `llama-server.exe --list-devices` live (no cache — devices and free memory come from the same ~220 ms probe) and prints each device with its class (dgpu/igpu), total/free memory, plus the device auto selection would pick for the configured model. `run [--ttl]` is the request-refreshed idle-TTL watchdog (PLAN §1.2 E4): it starts or attaches to the engine, refreshes `last_active` (fresh session = fresh idle clock), then polls the lock once a second via `engine.Engine.Watch` and stops the engine (path-verified) once it has served no request for `--ttl` (default `builtin.ttl_seconds`). Ctrl+C stops the engine too. `status` shows the recorded backend/device.
- **progress.go**: `progress` renders long waits on **stderr only** (stdout stays pipeable): on a TTY a single line is rewritten in place once a second (`model thinking... 12s`), on non-TTY stderr a line is printed per phase change; `done in Ns` is printed when the wait was >= 2 s. Used around the harness run, the single-shot LLM call (all providers) and `engine start`/`run` model-load waits, plus the one-time "local engine is not running — starting it" notice in root.go.
- **root.go**: Main command execution - parses args, loads config, creates LLM client, resolves the operation mode, and dispatches to the harness loop or the single-shot path. Hosts the `engine` subcommand and the clean-exit teardown (builtin + `kill_on_exit`). `--list-devices` short-circuits before config/provider handling; `-d/--device` is copied onto the in-memory `BuiltinConfig.Device` (`json:"-"`, never persisted) for this run only.
  - **Operation modes** (`--mode`, default `harness`): 
    - `harness` (default): the tool-calling search→compose→submit→repair loop (§1.3). Used when the client implements `llm.ToolCallingClient`; otherwise gracefully falls back to `command`.
    - `command`: the original single-shot XML `<command>/<explanation>` path.
    - `question`: general Q&A (the old `-q` behavior).
    - Precedence: explicit `--mode` > `-q` (→ question) > default harness.
  - The shared `deliver()` tail handles `-c` copy / `-e` exec / plain print for both harness and command modes.
  - In harness/command mode it prints a one-time stderr warning when `pwsh` is absent and psw falls back to Windows PowerShell 5.1 (PLAN D14).
  - `--verbose`/`-v` (harness mode): wires `printTrace` into `harness.Options.Trace`, rendering the run's fine-grained events ("thinking" model text, "tool-call" invocations with arguments, "rejected" validator problems, "timings" prefill/decode tok/s from the builtin engine) in grey (`color.FgHiBlack`) on **stderr** — one line per source line — so stdout stays pipeable. `[DEBUG]` lines (model used, search/repair counts, teardown errors) are printed regardless of the trace.

### internal/config
Manages application configuration:
- **config.go**: Main Config struct with Load/Save methods. Config stored in `%APPDATA%/psw/config.json`
- **providers.go**: Provider types (OpenRouter, OpenAI Compatible, StepFun, Builtin), ModelRef type with parsing. `BuiltinConfig` carries the engine settings incl. `device_priority` — the class order for automatic device selection (default `dgpu > igpu > cpu`; remove an entry to disable that class, `cpu` is always appended as the guaranteed fallback)
- **paths.go**: Cross-platform config directory resolution

### internal/llm
LLM client abstraction:
- **client.go**: `Client` interface (ChatCompletion, ListModels, ChatCompletionWithTools), `Message` (with optional `ToolCalls`/`ToolCallID` for the tool loop and `Reasoning` — the assistant thinking text echoed back to the builtin engine), and the `NewClient` factory
- **tools.go**: `ToolSpec`/`ToolCall`/`ToolResponse` types + the `ToolCallingClient` interface (the harness-mode subset of providers)
- **openrouter.go**: OpenRouter implementation using go-openai library with direct HTTP for model listing
- **openai-compatible.go**: OpenAI Compatible implementation (local server)
- **stepfun.go**: StepFun implementation using go-openai library (API key only, hardcoded endpoint)
- **builtin.go**: Builtin provider. On each request it calls `engine.Ensure()` to start or attach to the in-repo llama.cpp engine, then issues an OpenAI-compatible chat request to `127.0.0.1:<port>/v1` and refreshes the engine idle timestamp (`MarkActive` — the request-refresh side of the E4 TTL). Implements `ToolCallingClient` (`ChatCompletionWithTools`) so the local PTQ1 model can drive the harness tool loop. `EngineRunning()` lets the CLI warn about the one-time model-load cost. A `snifferRT` RoundTripper captures the raw response body so the non-standard llama-server `timings` field (prefill/decode tok/s) — which go-openai drops — can be parsed into `ToolResponse.Timings`, along with the message's `reasoning_content` (→ `ToolResponse.Reasoning`). The harness echoes that reasoning back on assistant messages (`Message.Reasoning` → go-openai `ReasoningContent` → `reasoning_content` in the request): the GGUF jinja template re-renders the original think block for turns after the last user query, so the model keeps seeing its own reasoning and the rendered prompt stays token-identical to the previous generation — preserving the llama-server KV-cache prefix (no re-prefill of earlier rounds; verified: later rounds prefill only the new tool-result tokens).

### internal/harness
Harness mode (PLAN §1.3/§1.4) - the tool-calling loop that produces a validated command:
- **harness.go**: `Run(ctx, client, model, request, Options)` drives `search -> compose -> submit_command -> (repair)`. Owns the conversation history (echoing each assistant turn's `Reasoning` back so the builtin engine's chat template and KV-cache prefix stay intact), executes the two tools, enforces the search (3) and repair (2) caps and the round cap (8). Returns a `Result` (command, explanation, accepted, problems, counts, fallback flag). The system prompt is the fully procedural §1.3 prompt + a short environment block. `Options.Note(label)` is an optional progress hook the loop feeds phase labels into ("model thinking", "searching corpus (k/3)", "validating command", "repairing (k/2)") — the harness itself never prints. `Options.Trace(kind, text)` is the verbose hook receiving fine-grained run events: "thinking" (the model's reasoning alongside a tool call — `content`, plus the engine's `reasoning_content` when present), "tool-call" (rendered `search(pattern=...)` / `submit_command(command=..., explanation=...)`), "rejected" (the validator's problems block) and "timings" (provider-reported prefill/decode tok/s, currently only the builtin llama-server engine). The CLI wires it from `--verbose`.
- **validator.go**: `ValidateCommand(command, idx)` is the provisional validator - runs `powershell.Analyze` (AST) and checks syntax + cmdlet existence + parameter existence against the corpus universe, each with a nearest-match suggestion. The corpus (not a hardcoded list) is the universe; single-word / `$`-prefixed tokens are skipped to avoid false positives. `ValidateCommandWithResolver(command, idx, resolver)` adds the PLAN D13 lazy fallback: names missing from the tier-1 corpus are batched to a `CommandResolver` (one call per submit); resolved names are accepted with their parameters checked against the reflected metadata, unresolvable names degrade to a plain "Unknown command" (no nearest-match for tier-2 names). `ValidateCommand` = the same function with a nil resolver (old behavior, used by unit tests).

### internal/tools
Tool definitions + the searchable corpus (PLAN §1.3):
- **tools.go**: `Definitions()` returns the two frozen tool schemas (`search`, `submit_command`); `LocateCorpusDir()` finds `util/corpus` (exe-dir — the copy installed by `build_install.ps1` — then CWD for dev runs from the repo).
- **corpus.go**: `CorpusIndex` (commands + recipes + by-name map + `MachineLines`), `LoadCorpus(dir)` (reads the JSONL), `AttachMachineLines` / `LoadMachineStateLines` (the per-machine D13 cache lines), and `Search(pattern)` - case-insensitive regex grep with ranked results under a shared 20-line (~300 token) cap: word-boundary name/alias matches outrank substring matches (short fragments like `ls`/`dir` otherwise flood the cap with boilerplate and unrelated names containing them); a pattern matching exactly one cmdlet (name or alias) auto-expands its card at the top (non-common parameters before common boilerplate, so `-Filter`/`-Recurse` survive the cap); then other name/alias headers, substring-name/description headers, recipes, parameter lines (matched commands first) and machine lines.
- **index.go**: lookup + nearest-match helpers (`FindCommand`, `HasParam`, `ClosestCommands`, `ClosestParams`) and the Levenshtein distance used for "closest" suggestions.

### internal/engine
Lifecycle of the single builtin (in-repo) offline `llama-server.exe` (PLAN §1.2):
- **engine.go**: `Engine` with `Ensure(ctx, model)` (attach to a healthy recorded engine, else stop/replace or spawn a new one and wait for readiness), `Stop()` (path-verified terminate), `Status()`, `MarkActive()`, and `Watch(ctx, ttl)` — the E4 watchdog loop (1 s lock poll; stops the engine on idle > ttl, exits when the engine is gone externally, `ctx.Err()` on cancel). Spawns the engine detached (it survives psw exit unless clean-exit stops it — the default, PLAN §1.2 E2) and records an `engine.lock.json`. Two engine builds exist: `ResolveBackend(device)` maps `cpu` → the CPU build (`engine/win-x64-cpu`, `cfg.EngineDir` override) and any other device name → the Vulkan build (`engine/win-x64-vk`, `cfg.EngineDirVK` override); `EngineDirFor` resolves the directory. A Vulkan launch adds `--device <name> -ngl all` (fit only adjusts unset args, so `extra_args` `-ngl auto` is the small-VRAM escape hatch). Backend switching reuses the existing path-mismatch logic in `Ensure`: a recorded engine from the other build is stopped (path-verified) before the new one spawns. Auto device selection (`DeviceAuto`, the default when `-d` is empty/`auto`): `New` defers backend/exe resolution; `Ensure` resolves the model first, then `AutoSelectDevice` probes the Vulkan devices, estimates the model's memory need and applies the `builtin.device_priority` policy before the exe path is known (so the lock's path check sees the right build). Probe failure (no Vulkan build) falls back to CPU.
- **devices.go**: Automatic device selection. `listDevicesRaw`/`ProbeDevices` run the Vulkan build's `--list-devices` (no cache — devices and free memory come from the same probe) and `ParseListDevices` parses `Vulkan<N>: <desc> (<total> MiB, <free> MiB free)`. `ClassifyDevice` maps descriptions to dgpu/igpu by name patterns (RTX/GTX/Radeon RX/Arc A|B → dgpu; Radeon(TM) Graphics/UHD/Iris/Vega/Arc(TM) Graphics → igpu; **unknown defaults to dgpu** — open item pending statistics from more machines). `EstimateVRAMMiB` returns the measured peak VRAM for known models (4B: 1500, 9B: 2400 MiB — psw-style ~8k-context workloads on the 3050 Ti, `bench-vram.ps1`) and falls back to `fileSize x 1.2 + 300 MiB` for user-overridden models (0 = unstatable → fit check skipped). `AutoSelect` walks the priority list (default dgpu > igpu > cpu, `builtin.device_priority` config) and picks the first class whose largest-free device fits the model; CPU is the unconditional fallback (RAM sufficiency is the user's concern, not the app's). iGPU free memory is the unified/shared pool as reported — no special handling.
- **discover.go**: (Auto device selection resolves the model before probing devices — see engine.go/devices.go.) Resolves a model selection (`auto`, a supported id like `ternary-bonsai-2-4b`, or a `.gguf` path) to an absolute GGUF path under `model_dir`. Supported dev models are the two PrismML Ternary-Bonsai PTQ1_0 CPU variants. `DefaultModelDir()` returns the per-user models dir used when `builtin.model_dir` is unset (`%LOCALAPPDATA%\psw\models` on Windows - the `build_install.ps1 -Copy` target); `DiscoverModel` falls back to it instead of erroring, and `auto` selection then picks the smallest model present (the 4b) without saving anything to the config.

## build_install.ps1 (Phase 5 dev installer)

Windows installer/uninstaller, modeled on the dscli one. From a cloned repo:
`pwsh build_install.ps1 [-ModelDir D:\Models] [-Copy]` scans `-ModelDir` recursively for the GGUF
basenames listed in `models.psd1` (basenames + SHA256, so no hashes are hardcoded in the script),
requires at least one supported model (4b/9b PTQ1_0) and verifies the SHA256 of every model found,
then builds `psw.exe` (`-trimpath -ldflags "-s -w"`), copies it to `C:\Programs\Util\psw.exe` and the
vendored engines to `C:\Programs\Util\engine\win-x64-cpu` and `C:\Programs\Util\engine\win-x64-vk`
(psw's default engine locations, so no `engine_dir` config is needed; the Vulkan one is skipped with
a warning when absent from the repo), and installs the runtime knowledge corpus (`util/corpus/cmdlets.jsonl`
+ `recipes.jsonl`) to `C:\Programs\Util\util\corpus` — the exe-dir location `LocateCorpusDir()`
checks first, so the installed binary works from any CWD (without it the harness only works when
run from the repo root and otherwise fails with `locate corpus`). With `-Copy` the found models are copied to
`%LOCALAPPDATA%\psw\models` and `builtin.model_dir` is set there; without it the source `-ModelDir`
is configured. The script updates `%APPDATA%\psw\config.json` (merge, always overwrites
`builtin.enabled=true` + `builtin.model_dir`). `-Uninstall` removes `psw.exe`, both engine dirs, the
installed corpus dir and the app-data models dir (after a best-effort `psw engine stop`); `%APPDATA%\psw` is untouched.
- **lock.go**: `Lock` record (PID, port, model id/file, engine exe path, backend + device, timestamps) persisted in the config dir; this is how psw recognizes "its own" engine across invocations without killing a user's foreign llama-server, and shows which build a running engine belongs to.
- **process.go**: Windows process helpers — `tasklist` liveness, PowerShell `Get-Process` path lookup, `taskkill /F /T` terminate.

Engine launch args (PTQ1_0 CPU): `-m <gguf> --jinja -c 8192 -np 1 --port <port>` + the HF-card thinking-mode sampling (`--temp 1.0 --top-p 0.95 --top-k 20 --min-p 0 --presence-penalty 1.0 --repeat-penalty 1.0 --repeat-last-n 64`; explicit because `presence_penalty` has no GGUF metadata key) + `[-t <threads>]` + `[--device <name> -ngl all]` (Vulkan backend only) + `extra_args` (last, so they can override). `-c 8192` gives thinking room (the cards warn 3,000+ thinking tokens are possible; context-shift is off). Flash-attention stays at the engine default `auto`: an on/off CPU benchmark on the 4B PTQ1_0 showed no difference (~62 tok/s prefill, ~21 tok/s decode both ways).

### internal/powershell
PowerShell interaction utilities — syntax validation and command execution. All shell spawns go through `Shell()` (PLAN D14): `pwsh` (PowerShell 7) preferred — the PS7 parser accepts 5.1-style code but not vice versa (ternary, `??`, `&&`/`||` are PS7-only syntax) — with a warned fallback to Windows PowerShell 5.1 when `pwsh` is not in PATH:
- **shell.go**: `Shell()` resolves the executable once (`exec.LookPath("pwsh")`, else `powershell`); `ShellWarning()` returns the one-line install-hint warning when fallen back (empty otherwise). The CLI prints it once per run outside question mode.
- **syntax.go**: Validates PowerShell command syntax using `[System.Management.Automation.Language.Parser]::ParseInput()` without executing scripts
- **analyze.go**: `Analyze(command)` parses the command with the Parser API and returns `{syntax, syntax_errors, commands[{name, params}]}`. Uses `CommandAst.CommandElements` + `CommandParameterAst` (works in Windows PowerShell 5.1 and PS7 - `GetCommandElement()` is PS7-only, keeping the fallback path working) and reads stdout via `.Output()` so error text can never corrupt the JSON. Feeds the harness validator.
- **env.go**: `EnvironmentBlock()` returns a short (~15 token) "PS version/edition; OS" string for the harness system prompt, probed from the resolved shell (the engine that will actually execute the command)
- **machine.go** (PLAN D13 machine knowledge): `ReflectMachineState()` reflects installed modules (deduped, highest version), filesystem drives and services in ONE shell call; `EnsureMachineStateFile()` caches the record at `%APPDATA%/psw/index/machine-state.json`, rebuilding only when missing or older than 7 days (fresh files are read without a shell spawn); `MachineStateLines()` renders plain searchable lines (`module Pester 3.4.0 — installed`, `drive C: NTFS …`, `service Spooler — … (use Get-Service -Name)` — services keyed on the invariant `Name`, never the localized display name), excluding modules already covered by the tier-1 corpus baseline.
- **reflect.go** (PLAN D13 lazy validator fallback): `ReflectCommands(names)` resolves names missing from the tier-1 corpus with a targeted per-name `Get-Command` in ONE shell process (PS7 discovers not-yet-imported module cmdlets). Returns existence + parameters with aliases; unresolvable names are simply absent. These names are never part of the searchable corpus.
- **execute.go**: Executes PowerShell commands with real-time output streaming to host console, under the resolved shell

### internal/prompt
Prompt construction and response parsing:
- **system.go**: Default system prompt with structured XML output format, response parser

### util/corpus_update.ps1 (Phase 1.1 knowledge corpus, PLAN_local_bundle.md)
Maintains the **curated source** of the offline PowerShell knowledge corpus. The per-machine
runtime cache (reflection + curated merge + machine state) is a later step (§1.2). Target engine
is **PowerShell 7** everywhere (PLAN decision D11); all verdicts run under `pwsh.exe`.

Subcommands:
- **update** (default): reflects `Get-Command` (Cmdlet+Function) into `corpus/cmdlets.jsonl` —
  **tier-1 whitelist only** (in-box Microsoft modules, 439 PS7-available commands after PLAN D12:
  the pwsh-shipped ones plus `NetTCPIP`/`NetConnection`/`DnsClient`, listed in `Get-BuiltinFlag`):
  skeleton
  records (names/types/aliases/module, common parameters marked + boilerplate) with empty
  description slots. Per-name re-lookup fills parameter metadata for not-yet-imported modules
  (bulk enumeration yields it empty) and drops stale-manifest phantoms unresolvable after
  autoload; duplicate listings (pwsh + Windows PowerShell module paths) are deduped keeping the
  richest metadata. Refreshes skeletons without losing curation (parameter union by name) and
  **prunes** records absent from the skeleton (out-of-scope modules, profile/session junk, the
  tool's own functions, phantoms). Syncs `recipe_seeds.jsonl` → `recipes.jsonl`. Purely
  mechanical, offline.
- **check**: unfilled counts by status/scope (built-in Microsoft vs all).
- **validate**: mechanical gates on filled items — one-line/length text gates; every mentioned
  cmdlet name (approved-verb tokens) and `-Parameter` mention must resolve against the skeleton
  (parameter *names* only — aliases are not in the universe, so a correct `-Suffix` mention fails;
  `WhatIf`/`Confirm` are `$RiskParams` for the text gate but still need descriptions for
  completeness);
  static command checks via `util/validate.ps1 -Json`; sandboxed execution of safe examples
  (fresh dir per example, job timeout) and recipes (fixture → command → assert, exit-code gated).
  Execution safety is script-enforced: destructive-verb denylist (narrow safe exceptions incl.
  `Set-Content`, `New-Item`, `Clear-Content`/`Clear-Variable`), relative paths only, no
  `$env:`/absolute/parent/provider-drive (`env:`, `hklm:`…) paths, no side-effect .NET types;
  violations force `static_only` — recorded as a **note**, not a failure. Completeness gate:
  unfilled non-common parameter descriptions block `verified`. Execution plumbing (command/
  fixture/assert scripts, output, verdict) lives in a sibling `meta-*` dir, keeping the sandbox
  pristine; transient "file in use" failures are retried once in fresh dirs.
  Clean pass: `filled` → `verified`; problems are recorded on the item, never shipped as verified.
- **author**: LLM slot-filling via the **pi harness** (dev-time only, requires `pi` in PATH):
  `pi -p --model <M> --mode json --no-session ...` per item in a `-TempDir` workdir, `task.md`
  attached, pi writes `result.json`; the script merges it and re-validates mechanically (the hard
  gate). Requires `-Limit`, `-Model`, `-TempDir`; optional `-Only` (name wildcards), `-Recipes`,
  `-Force` (re-author non-reviewed items), `-RetryFailed` (re-author only `filled` items with
  problems or unfilled non-common parameter descriptions), `-IncludeNonBuiltin` (default scope: built-in Microsoft
  cmdlets), `-Thinking`, `-TimeoutSec`. Examples may carry a
  dev-time `fixture`. Status flow: `empty → filled → verified → reviewed` (reviewed is manual,
  never overwritten). The generated task text carries the two example-level traps found during the
  fill: an example must not call a function it defines itself (the static gate reports it as an
  unknown command), and examples of a cmdlet whose job is declaring an error (`Write-Error`) can
  never execute under the sandbox's `$ErrorActionPreference = 'Stop'`, so they are `static_only`.
  Token/cost accounting parsed from pi's json events (Strata-served models
  report reasoning inside `output`, `reasoning=0` means "not reported").

`util/validate.ps1` exposes `Test-PswCommandText` and a `-Json` mode (one `{id,status,problems[]}`
per row) consumed by `corpus_update.ps1`; its original bench-filter behavior is unchanged.

## Key Interfaces

### llm.Client
```go
type Client interface {
    ChatCompletion(ctx context.Context, model string, messages []Message) (string, error)
    ChatCompletionWithTools(ctx context.Context, model string, messages []Message, tools []ToolSpec) (*ToolResponse, error)
    ListModels(ctx context.Context) ([]Model, error)
}
```

### llm.ToolCallingClient
The harness-mode subset. A provider that can drive the tool loop:
```go
type ToolCallingClient interface {
    ChatCompletionWithTools(ctx context.Context, model string, messages []Message, tools []ToolSpec) (*ToolResponse, error)
}
```
`llm.Message` carries optional `ToolCalls []ToolCall` (assistant turn) and `ToolCallID string` (role=tool result turn). Currently only the **builtin** provider implements it; the CLI falls back to `command` mode for non-tool providers.

## Harness Mode (default)

Harness mode replaces the single-shot XML exchange with a tool-calling loop
(`internal/harness`):

```
user request
   |   (system prompt is fully procedural + ~15-token env block)
   v
LLM picks a tool:
   search(pattern)        -> corpus regex grep (<=3 per request, capped ~300 tokens)
   submit_command(command) -> ValidateCommand() against the corpus universe
         |                        |
         v                        v
   more search / submit      REJECTED (problems + nearest-match) -> repair
                                 or OK -> deliver, loop ends
```

- Caps: 3 searches, 2 repairs, 8 rounds total. Over cap / no clean accept =
  *fallback* (the last command is still delivered, shown as invalid with its
  problems).
- The provisional validator checks syntax + cmdlet existence + parameter
  existence with nearest-match suggestions (the REPORT §8 failure families).
- **Machine knowledge (PLAN D13, split indexes)**: before the loop, `Run`
  loads the per-machine state cache (`powershell.EnsureMachineStateFile`,
  `%APPDATA%/psw/index/machine-state.json`, 7-day TTL) and appends its
  searchable lines (installed modules beyond tier-1, drives, services)
  to the corpus under the same search hit cap — best-effort, a reflection
  failure degrades to the shipped baseline. On submit, names outside the
  tier-1 corpus go through the lazy resolver (`powershell.ReflectCommands`,
  one batched pwsh call, cached per run): a cmdlet from an installed module
  (e.g. `Get-Printer`) is accepted and its parameters are checked against
  the reflected metadata, so correct commands using module cmdlets are
  never false-rejected. Tier-2 names are never grepped.
- Non-tool providers (openrouter/openai-compatible/stepfun) cannot run the loop,
  so `psw` warns and falls back to `command` mode.

### config.ProviderConfig
```go
type ProviderConfig interface {
    GetType() ProviderType
    IsEnabled() bool
    GetDisplayName() string
}
```

## Response Format

LLM responses use structured XML format:
```xml
<command>
Get-ChildItem -Recurse
</command>
<explanation>
Lists all files recursively in the current directory
</explanation>
```

## Adding a New Provider

1. Create `internal/llm/newprovider.go` implementing the `Client` interface
2. Add provider config struct in `internal/config/providers.go`
3. Update `ProvidersConfig` struct and `GetProvider()` method
4. Update `llm.NewClient()` factory function
5. Update `cli/config.go` to add provider configuration step

## Configuration Format

```json
{
  "proxy": {
    "enabled": true,
    "url": "http://proxy:8080"
  },
  "providers": {
    "openrouter": {
      "api_key": "sk-..."
    },
    "openai-compatible": {
      "api_key": "sk-...",
      "base_url": "http://127.0.0.1:1234/v1"
    },
    "stepfun": {
      "api_key": "sk-step-..."
    },
    "builtin": {
      "enabled": true,
      "model_dir": "D:/Models",
      "model": "auto",
      "port": 8137,
      "ttl_seconds": 1800,
      "kill_on_exit": true,
      "device_priority": ["dgpu", "igpu", "cpu"]
    }
  },
  "default_model": {
    "provider": "openrouter",
    "model_id": "anthropic/claude-3.5-sonnet"
  }
}
```

## Dependencies

- **cobra**: CLI framework
- **go-openai**: OpenAI-compatible API client
