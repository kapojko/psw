# psw - PowerShell What?

A CLI utility that helps you with PowerShell commands. Ask a question in natural language and get the correct PowerShell command.

## Installation

```bash
go install github.com/kapojko/psw/cmd/psw@latest
```

Or build from source:

```bash
git clone https://github.com/kapojko/psw.git
cd psw
go build ./cmd/psw
```

## Quick Start

1. Run setup wizard:
   ```powershell
   psw -s
   ```

2. Ask questions:
   ```powershell
   psw "./dir1" get used size
   psw list all files in current directory
   psw how to zip a folder
   ```

## Usage

```
psw [flags] [prompt...]
```

### Flags

- `-s, --setup` - Run interactive setup wizard
- `-c, --copy` - Copy command to clipboard
- `-q, --question` - General question mode (not PowerShell-specific)
- `-m, --model string` - Override default model (format: `provider/model`)
- `--mode string` - Operation mode: `harness` (default), `command`, or `question`
- `-d, --device string` - Inference device for the builtin engine: `auto` (default — pick by free memory + priority), `cpu`, or a Vulkan device name (see `--list-devices`)
- `--list-devices` - Probe devices available to the builtin engine (Vulkan build) and exit
- `-h, --help` - Show help

### Modes

psw has three operation modes (all providers):

- **harness** (default) - the model *searches a built-in PowerShell knowledge base*, composes a command,
  *submits* it, and the harness *validates* it (syntax + real cmdlets/parameters) and sends back problems to
  fix. This is the most correct path; it is what psw uses by default.
- **command** - the classic single-shot path: one LLM call returns `<command>` + `<explanation>` XML, no tools.
- **question** - general Q&A, not PowerShell-specific (the old `-q`).

Providers that cannot do tool-calling (OpenRouter, OpenAI-compatible, StepFun) automatically fall back to
`command` mode with a note, so `--mode harness` never errors on them.

### Examples

```powershell
# Get disk usage
psw "./dir1" get used size

# List files
psw list all files recursively

# Copy command to clipboard
psw -c "list files in current directory"

# Copy last command to clipboard (no prompt needed)
psw -c

# General question (not PowerShell-specific)
psw -q "what is GOPATH?"

# Use specific model
psw -m openrouter/anthropic/claude-3.5-sonnet how to rename multiple files
```

## Configuration

Run `psw -s` to set up:

1. **Proxy** - Optional HTTP proxy for OpenRouter API
2. **OpenRouter** - Enter API key from [openrouter.ai](https://openrouter.ai)
3. **OpenAI Compatible** - Configure endpoint (and optional API key) for a local OpenAI-compatible server
4. **StepFun** - Enter API key from [platform.stepfun.ai](https://platform.stepfun.ai)
5. **Default Model** - Select from available models

Press ENTER at any prompt to keep the existing value.

Config is saved to `%APPDATA%/psw/config.json`

### Providers

| Provider | Setup |
|----------|-------|
| OpenRouter | API key from openrouter.ai |
| OpenAI Compatible | Local OpenAI-compatible server |
| StepFun | API key from platform.stepfun.ai (hardcoded endpoint) |
| **Builtin** | Offline - in-repo `llama.cpp` + an external GGUF model (no API key) |

### Builtin provider (offline)

The **Builtin** provider uses the engine below to answer questions fully offline. It loads an
**external** GGUF model from a local directory (models are not in this repo) and serves it on a local
port. Configure it in `%APPDATA%/psw/config.json`:

```json
"builtin": {
  "enabled": true,
  "model_dir": "D:/Models",
  "model": "auto",
  "port": 8137,
  "ttl_seconds": 1800,
  "kill_on_exit": true
}
```

- `model_dir` - directory (searched recursively) holding GGUF files. When unset, psw falls back
  to its own app-data models dir (`%LOCALAPPDATA%\psw\models` - where `build_install.ps1 -Copy`
  puts the models). Dev models: `ternary-bonsai-2-4b` and `ternary-bonsai-2-9b`
  (PrismML Ternary-Bonsai PTQ1_0, CPU).
- `model` - `auto` (smallest available = the 4b, used as the runtime default without being
  saved anywhere), a model id, or a path to a `.gguf`.
- `port` - local OpenAI-compatible port (default `8137`).
- `ttl_seconds` - idle time before the engine should be unloaded (default `1800`). Enforced by
  `psw engine run` (see below); without it, an idle engine simply stays resident-warm.
- `kill_on_exit` - `true` (default, clean-exit: psw stops the engine it started when it exits; the
  cold start costs only ~2-4 s) or `false` (resident-warm: the engine stays up ~`ttl_seconds`
  between calls).

Ask it (harness mode is the default, and the builtin provider supports it):

```powershell
psw -m builtin/ternary-bonsai-2-4b "show top 5 processes by memory"
```

The model searches the corpus, composes a command, submits it, and the harness validates it against real
cmdlets/parameters before it is shown. Force the classic path with `--mode command`; general questions with
`-q` (or `--mode question`). psw auto-starts the engine on first use and attaches to it afterwards.

Manual control:

```bash
psw engine start [model]   # start (or attach) the engine
psw engine status          # show whether it is running (incl. backend)
psw engine run [--ttl 30m] # start/attach + idle-TTL watchdog (stops the engine after --ttl without requests)
psw engine stop            # stop it (only kills psw's own engine, verified by path)
psw engine list-devices    # list Vulkan devices (GPU/iGPU) of the Vulkan engine build
```

### Device selection (auto, CPU vs Vulkan)

The builtin engine has **two builds**: a CPU build (`engine/win-x64-cpu`) and a Vulkan
build (`engine/win-x64-vk`). By default psw **selects the device automatically** on every
run (nothing is persisted): it probes the Vulkan devices live, classifies them (dGPU /
iGPU by name), estimates the model's memory need, and walks a priority list —
**dGPU → iGPU → CPU** by default — picking the first class whose device has enough free
memory. The CPU engine is the unconditional fallback. Tune the order (or disable a
class) with `builtin.device_priority` in the config:

```json
"builtin": { "device_priority": ["dgpu", "igpu", "cpu"] }
```

```powershell
psw engine list-devices                 # probe devices; also prints what auto would pick
psw "list files"                        # auto selection (default)
psw -d Vulkan0 -m builtin/ternary-bonsai-2-4b "list files"   # pin a device instead
psw engine start -d cpu                 # pin the CPU build (replaces a running Vulkan engine)
```

- `auto` (the default, also `-d auto`): automatic selection as described above. Device
  names and free memory come from one `llama-server --list-devices` probe (~0.2 s), so
  there is no device cache to go stale. Memory need: measured peaks for the known
  PTQ1_0 models, a file-size estimate for user-supplied GGUFs.
- `-d cpu` launches the **CPU** engine build.
- Any other device name launches the **Vulkan** engine build with `--device <name> -ngl all`
  (all layers on the device). `--fit` stays on but only adjusts *unset* arguments, so on a
  genuinely small-VRAM dGPU `-ngl all` can run out of memory; override gracefully with
  `"builtin": {"extra_args": ["-ngl", "auto"]}` in the config (appended last, it wins).
- Switching devices replaces the running engine: the lock records the engine's backend and
  executable, and `psw engine start`/queries stop a recorded engine whose build or model
  differs before starting the new one (`psw engine status` shows the backend).

`psw engine run` is the idle-unload helper: it starts (or attaches to) the engine and then watches
the lock file — every successful psw request refreshes the engine's idle clock, and when no request
has come for `--ttl` (default: `ttl_seconds` from the config) the watchdog stops the engine and
exits. Ctrl+C stops the engine and exits.

A lock file (`engine.lock.json` in the config dir) records the engine PID, port, model and executable
path, so `psw engine stop` never kills a llama-server you started yourself.

### Local install (Windows, from a cloned repo)

`build_install.ps1` builds `psw.exe`, installs it to `C:\Programs\Util` (next to the engine at
`C:\Programs\Util\engine\win-x64-cpu`, which is psw's default engine location) and configures the
builtin provider in `%APPDATA%\psw\config.json` (`builtin.enabled=true` + `builtin.model_dir`):

```powershell
# use the models in place (model_dir points at the given directory)
pwsh build_install.ps1 [-ModelDir D:\Models]

# copy the models to %LOCALAPPDATA%\psw\models and point model_dir there
pwsh build_install.ps1 -ModelDir D:\Models -Copy

# remove psw.exe + engine dir + the app-data models dir (user config untouched)
pwsh build_install.ps1 -Uninstall
```

The script scans `-ModelDir` recursively for the models listed in `models.psd1` (alongside the
script), requires at least one of the 4b/9b PTQ1_0 models, and stops with an error if a found
model's SHA256 does not match the manifest.

## Local engine (bundled llama.cpp)

Two pinned builds of [kapojko/llama.cpp](https://github.com/kapojko/llama.cpp) branch `ptq1-cpu`
(base `PrismML-Eng/llama.cpp` branch `prism`, `43f31f400`, same commit `6e8cc2cea`):

- `engine/win-x64-cpu/` - CPU-only build carrying the AVX2 `PTQ1_0` ternary kernels and the opt-in
  AVX2 `PQ2_0` path. The default; fastest for PTQ1_0 on most CPUs.
- `engine/win-x64-vk/` - Vulkan build (`-DGGML_VULKAN=ON`, SPIR-V shaders embedded in
  `ggml-vulkan.dll`; the `vulkan-1.dll` loader ships with the GPU driver). psw launches it with
  `--device <name> -ngl all` for GPU/iGPU device selections (see *Device selection* above). The
  Vulkan build needs a working Vulkan driver at runtime, and for PTQ1_0 models it can be slower
  than the CPU build when the GPU's dedicated memory is small - hence the two builds.

The binaries live in Git LFS:

```powershell
git lfs install          # once per machine
git clone https://github.com/kapojko/psw.git
cd psw; git lfs pull     # fetches engine/*.exe and engine/*.dll (~75 MiB)
```

Provenance, exact build flags and per-file SHA256 are in each directory's `manifest.json`
(`engine/win-x64-cpu/manifest.json`, `engine/win-x64-vk/manifest.json`). The CPU build needs an
**AVX2 + FMA + F16C** CPU (Haswell 2013 / Excavator 2015 or newer); there is no baseline build
without AVX2 yet. Model files (GGUF) are **not** in this repo. Both engines link the VC++ runtime,
so each directory carries `msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll` and
`vcomp140.dll`; do not delete them, and do not rebuild with `GGML_OPENMP=OFF` (see below).

`llama-server --version` prints the commit it was built from - compare it with `manifest.json` before
trusting any measurement.

### Runtime switches

The engine reads these from the environment of the process that starts it, so psw must set them on the
child process rather than depend on the user's shell:

| variable | when | value |
|---|---|---|
| `GGML_PTQ1_FAST` | PTQ1_0 models | leave unset - the default `7` *is* the fast path |
| `GGML_PQ2_REPACK_AVX2` | PQ2_0 models **without** spec decoding | `1` - the default is off, and off means the stock fork kernel |
| `PQ2_SGEMM` | never in normal use | leave unset; `0` is a deliberately slow A/B arm |

Serving a PQ2_0 model without `GGML_PQ2_REPACK_AVX2=1` silently costs speed: 35.5 / 19.8 instead of
50.1 / 26.5 t/s (pp512 / tg64, 4B, Ryzen 5 6600H). With MTP on, the variable changes nothing (24.0 vs
23.75 t/s at 4B), so do not add it to a speculative-decoding path. Never set it in a Vulkan build - there
it regresses CPU decode. MTP is not an env var: it is the `--spec-type draft-mtp --spec-draft-n-max 2`
argument pair, and v1 ships PTQ1_0 on CPU, so neither variable is needed on the default path.

### Rebuilding the engine

```powershell
git clone https://github.com/kapojko/llama.cpp
cd llama.cpp; git checkout 6e8cc2cea
cmake -S . -B build-engine-cpu -DGGML_NATIVE=OFF -DGGML_VULKAN=OFF `
      -DGGML_CUDA=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF `
      "-DCMAKE_C_FLAGS=/arch:AVX2" "-DCMAKE_CXX_FLAGS=/arch:AVX2"
cmake --build build-engine-cpu --target llama-server --config Release -j 14
```

Vulkan build (needs the Vulkan SDK to build, and a Vulkan driver at runtime):

```powershell
cmake -S . -B build-engine-vk -DGGML_NATIVE=OFF -DGGML_VULKAN=ON `
      -DGGML_CUDA=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF
cmake --build build-engine-vk --target llama-server --config Release -j 14
```

Copy from `build-engine-cpu/bin/Release` into `engine/win-x64-cpu/`, and from
`build-engine-vk/bin/Release` into `engine/win-x64-vk/` (the Vulkan set additionally carries
`ggml-vulkan.dll`): `llama-server.exe`, `llama-server-impl.dll`, `llama-common.dll`, `llama.dll`,
`ggml.dll`, `ggml-base.dll`, `ggml-cpu.dll`, `mtmd.dll`. `mtmd.dll` is imported by
`llama-server-impl.dll`; without it the exe exits with `0xC0000135` before printing anything. Then
add the four VC++ runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`,
`vcomp140.dll`) so each directory is self-contained, refresh the hashes in `manifest.json`, and
update `version_string`. Two flags are not optional for a redistributable binary:
`GGML_NATIVE=OFF`, because with it ON MSVC picks `/arch:AVX2` or `/arch:AVX512` from the *build
host*; and **OpenMP left on**, because `GGML_OPENMP=OFF` makes speculative decoding collapse
(4B PQ2_0 + `draft-mtp` runs 2.8 t/s instead of ~23.7), which is why `vcomp140.dll` is vendored.
On the Vulkan build never set `GGML_PQ2_REPACK_AVX2` - there it regresses CPU decode.

## How It Works

**Harness mode** (default): your question goes to the LLM with two tools. The model searches the bundled
PowerShell knowledge base (`util/corpus`), composes a command, and calls `submit_command`. The harness
validates the command (syntax parse + cmdlet/parameter existence against the corpus) and either delivers it
or returns the problems so the model fixes and resubmits. The result (command + brief explanation) is
shown; `-c` copies it, `-e` offers to run it.

**Command / question modes**: your input is combined with a system prompt, sent to the configured provider,
and the response (PowerShell command + brief explanation, or a plain answer) is displayed.

### Thinking is extracted — and put back (builtin engine)

With `-v` you see the model's thinking. The engine returns it **separately** from the answer, in the
non-standard `reasoning_content` field, and psw **echoes it back** on every assistant message of the
tool loop. That is not cosmetic:

- the model keeps seeing its own earlier reasoning while it searches and repairs;
- the re-rendered prompt stays token-identical to what the model actually generated, so llama-server
  reuses its KV cache. Without the echo the template renders an *empty* think block, the prompt
  diverges from the cache, and **every round re-prefills the whole conversation** — dead slow on CPU.

This behavior depends on the model's **chat template**, not on psw. The bundled Ternary-Bonsai
(Qwen3-style) template re-inserts `reasoning_content` for assistant turns after the last user query —
exactly the tool-loop case. Other templates differ: newer Qwen templates strip historical thinking
unless given `preserve_thinking` / `preserve_reasoning` (engine flag `--reasoning-preserve`, on by
default in the bundled build), and some ignore the field entirely. If you switch the builtin model,
re-check this — e.g. watch the `timings` prefill token counts across rounds with `-v`: later rounds
should prefill only the new tool results, not the whole history.

## License

MIT
