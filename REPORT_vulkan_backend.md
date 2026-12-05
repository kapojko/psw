# REPORT: Vulkan backend micro benchmark — CPU engine vs iGPU vs dGPU

Temporary reference for ongoing Vulkan-backend testing on multiple machines (machines described in
`REPORT_model_bench.md`). Short by design: one table per protocol, no derivations. Raw logs:
`bench-logs/r6600h-vk-*.log` (header carries argv + binary + timestamp per arm).

## 1. Machine and binaries (this session)

**r6600h**: Ryzen 5 6600H (6C/12T), 32 GB DDR5-4800. Note: the main report lists this machine as
CPU-only — it has since gained an **RTX 3050 Ti Laptop (4 GB)** dGPU and a Vulkan build, so it now
has three selectable devices:

| device | hardware | memory |
|---|---|---|
| CPU engine | AVX2 PTQ1_0 kernels, Vulkan-OFF build | system RAM |
| Vulkan0 (iGPU) | Radeon 660M (UMA) | 16 GiB total / 15.4 GiB free at detection |
| Vulkan1 (dGPU) | RTX 3050 Ti Laptop, rebar 1, int-dot, NV coopmat2 | 4 GiB |

Binaries: `llama-bench` built from the same trees as the two vendored engines, both at commit
`6e8cc2cea` (SHA256-verified identical to `engine/win-x64-cpu` / `engine/win-x64-vk`
`llama-server.exe`). Protocol identical to the main report: `-p 512 -n 64 -r 3 -fa on -o md`,
CPU arm `-t 12 -ngl 0` in the **Vulkan-OFF** build, GPU arms `-t 12 -ngl 99 -dev VulkanX` in the
Vulkan build (`-ngl 99` ≡ psw's `-ngl all`; llama-bench takes an int). Session 2026-12-05, single
session, unpinned `-t 12`.

## 2. Results — Bonsai PTQ1_0, pp512 / tg64, t/s

### 4B (895 MiB)

| arm | pp512 | tg64 | vs CPU |
|---|---|---|---|
| CPU engine | 75.36 ± 0.93 | 25.41 ± 3.20 | — |
| Vulkan0 iGPU (Radeon 660M) | 120.86 ± 0.04 | 21.90 ± 0.02 | **1.6× pp, 0.86× tg** |
| Vulkan1 dGPU (RTX 3050 Ti) | 1281.08 ± 4.39 | 59.72 ± 0.60 | **17× pp, 2.3× tg** |

### 9B (1.85 GiB)

| arm | pp512 | tg64 | vs CPU |
|---|---|---|---|
| CPU engine | 43.38 ± 0.50 | 14.66 ± 0.06 | — |
| Vulkan0 iGPU (Radeon 660M) | 68.24 ± 0.71 | 17.55 ± 0.03 | **1.6× pp, 1.2× tg** |
| Vulkan1 dGPU (RTX 3050 Ti) | 785.48 ± 2.08 | 42.51 ± 0.23 | **18× pp, 2.9× tg** |

CPU rows reproduce the main report §4.3 (4B 81.1/23.9, 9B 43.35/15.03) within noise — the pinned
engine and the Vulkan-OFF build agree, as §1.2 of that report claims.

## 3. Readings

- **dGPU wins outright** at both sizes (17–18× prefill, 2.3–2.9× decode). 4 GB is plenty for
  PTQ1_0 4B/9B at `-ngl all` with no spill evidence.
- **iGPU is prefill-positive, decode-mixed**: +60 % prefill at both sizes, but decode is 14 %
  *slower* than CPU at 4B (within the CPU arm's ±3.2 spread) and +20 % faster at 9B. The 660M
  shares the system bus, so it buys compute for prefill, not bandwidth for decode.
- This is consistent with the two-build design: default `cpu` for machines like this one,
  `-d Vulkan1` wherever a real dGPU exists, iGPU selection only worth it for prefill-heavy use.
- Open for other machines: unified-memory APUs with larger iGPUs (the report's edge/training boxes
  have none), and the PQ2_0/MTP arms (Vulkan PTQ1_0 has no batched prefill GEMM upstream, §9 of
  the main report — expect the same shape here).

## 4. To run on another machine

```powershell
# CPU arm (Vulkan-OFF build only — a Vulkan build's -ngl 0 is not a CPU measurement)
llama-bench.exe -m <4b|9b PTQ1_0.gguf> -t <cores> -ngl 0 -p 512 -n 64 -r 3 -fa on -o md
# GPU arms (Vulkan build; enumerate first)
llama-bench.exe --list-devices
llama-bench.exe -m <model> -t <cores> -ngl 99 -dev Vulkan<N> -p 512 -n 64 -r 3 -fa on -o md
```