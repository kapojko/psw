# VRAM pressure probe: load a PTQ1_0 model fully on the Vulkan dGPU (psw arg set),
# fill the context toward -c 8192 with a long prompt, sample nvidia-smi during
# generation, report idle and peak VRAM.
param(
    [Parameter(Mandatory)] [string]$Gguf,
    [string]$Label = '',
    [int]$Port = 8149
)

$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path "$PSScriptRoot\engine\win-x64-vk\llama-server.exe").Path
$dir = Split-Path $exe
$out = "$env:TEMP\psw-vram-$Label.log"
if ($Label -eq '') { $Label = (Get-Item $Gguf).BaseName }

Write-Host "=== $Label : $Gguf"
$p = Start-Process -FilePath $exe -PassThru -WindowStyle Hidden -WorkingDirectory $dir `
    -RedirectStandardOutput $out -RedirectStandardError "$out.err" `
    -ArgumentList @('-m', $Gguf, '--jinja', '-c', '8192', '-np', '1', '--port', "$Port",
                    '--device', 'Vulkan1', '-ngl', 'all',
                    '--temp', '1.0', '--top-p', '0.95', '--top-k', '20')

# wait healthy
$deadline = (Get-Date).AddSeconds(300)
while ((Get-Date) -lt $deadline) {
    try { Invoke-WebRequest -Uri "http://127.0.0.1:$Port/health" -UseBasicParsing -TimeoutSec 2 | Out-Null; break } catch {}
    if ($p.HasExited) { Write-Host "SERVER DIED:"; Get-Content $out -Tail 10; exit 1 }
    Start-Sleep -Milliseconds 1000
}
Start-Sleep -Seconds 2

$idle = [int](nvidia-smi --query-gpu=memory.used --format=csv,noheader,nounits)
Write-Host ("idle VRAM after load : {0} MiB" -f $idle)

# sampler: sample nvidia-smi every 150 ms in a background job
$sJob = Start-Job -ScriptBlock {
    $peak = 0
    while ($true) {
        try {
            $used = [int](nvidia-smi --query-gpu=memory.used --format=csv,noheader,nounits)
            if ($used -gt $peak) { $peak = $used }
        } catch {}
        Start-Sleep -Milliseconds 150
    }
}

# long prompt, trimmed until the server accepts it (context 8192)
$filler = 'the quick brown fox jumps over the lazy dog near a silent river bank while powershell lists files recursively '
$words = 6500
$body = $null
while ($words -ge 3000) {
    $text = -join ((1..$words) | ForEach-Object { $filler })
    $payload = @{
        model = 'local'; messages = @(@{ role = 'user'; content = $text }); max_tokens = 256; temperature = 1.0
    } | ConvertTo-Json -Depth 5
    try {
        $body = Invoke-RestMethod -Uri "http://127.0.0.1:$Port/v1/chat/completions" -Method Post `
            -ContentType 'application/json' -Body $payload -TimeoutSec 600
        break
    } catch {
        $respBody = ''
        if ($_.Exception.Response) {
            $reader = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
            $respBody = $reader.ReadToEnd()
        }
        Write-Host ("prompt of ~$words words failed: " + $_.Exception.Message + " body: " + $respBody)
        $words -= 500
    }
}

Start-Sleep -Seconds 1
$peak = 0
if ($sJob.State -eq 'Running') { Stop-Job $sJob }
$peak = Receive-Job $sJob
Remove-Job $sJob -Force

if ($body) {
    Write-Host ("prompt tokens        : {0}" -f $body.usage.prompt_tokens)
    Write-Host ("completion tokens    : {0}" -f $body.usage.completion_tokens)
    Write-Host ("VRAM peak            : {0} MiB (idle {1}, delta {2})" -f $peak, $idle, ($peak - $idle))
} else {
    Write-Host 'no prompt accepted'
}

if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force }
Wait-Process -Id $p.Id -ErrorAction SilentlyContinue
Write-Host "server stopped"