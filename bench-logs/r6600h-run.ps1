param([Parameter(Mandatory)][ValidateSet('stage1','stage2','stage3','stage4')][string]$Stage)

$ErrorActionPreference = 'Stop'

$root   = 'D:\Github\llama-prism'
$bin    = Join-Path $root 'build-ptq1\bin\Release'
$bench  = Join-Path $bin 'llama-bench.exe'
$cli    = Join-Path $bin 'llama-cli.exe'
$logDir = 'D:\Source\psw\bench-logs'
$session = Join-Path $logDir 'r6600h-session.log'

$m = @{
  ptq1_4b  = 'D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PTQ1_0.gguf'
  ptq1_9b  = 'D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf\Ternary-Bonsai-2-9B-PTQ1_0.gguf'
  ptq1_27b = 'D:\Models\prism-ml--Ternary-Bonsai-2.5-27B-GGUF\Ternary-Bonsai-2.5-27B-PTQ1_0-mtp.gguf'
  pq2_4b   = 'D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PQ2_0-MTP-Q8_0.gguf'
  pq2_9b   = 'D:\Models\prism-ml--Ternary-Bonsai-2-9B-gguf\Ternary-Bonsai-2-9B-PQ2_0-MTP-Q8_0.gguf'
}

$switchVars = @('GGML_PTQ1_FAST','GGML_PTQ1_AVX2','GGML_PQ2_REPACK_AVX2','PQ2_SGEMM','GGML_PTQ1_DROP')

function Set-ArmEnv {
  param([hashtable]$Env)
  foreach ($k in $switchVars) {
    if ($Env -and $Env.ContainsKey($k)) { Set-Item -Path "Env:$k" -Value $Env[$k] }
    else { Remove-Item -Path "Env:$k" -ErrorAction SilentlyContinue }
  }
}

function Invoke-Arm {
  param([string]$Name, [string]$Exe, [string[]]$Argv, [hashtable]$Env)

  Set-ArmEnv -Env $Env
  $stamp  = Get-Date -Format 'yyyy-MM-dd HH:mm:ss'
  $envStr = if ($Env) { (($Env.GetEnumerator() | Sort-Object Key | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ' ') } else { '<none>' }
  $file   = Join-Path $logDir "r6600h-$Name.log"
  $header = @(
    "[$stamp] arm=$Name",
    "binary: $Exe",
    "argv:   $($Argv -join ' ')",
    "env:    $envStr"
  )

  Write-Host "--- $Name ---"
  $out = & $Exe @Argv 2>&1 | ForEach-Object { $_.ToString() }
  Set-Content -Path $file -Value ($header + '' + $out)
  Add-Content -Path $session -Value ("=== $Name ===" + "`n" + ($header -join "`n") + "`n" + ($out -join "`n") + "`n")
  $out | ForEach-Object { Write-Host $_ }
}

if ($Stage -eq 'stage1') {
  Add-Content -Path $session -Value ("`n## session stage1 " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss') + "`n" + (& $bench --version 2>&1))
  $common = @('-p','512','-n','64','-r','3','-ngl','0','-fa','on','-o','md')

  Invoke-Arm -Name '4b-ptq1-fast0' -Exe $bench -Argv (@('-m',$m.ptq1_4b,'-t','12') + $common) -Env @{GGML_PTQ1_FAST='0'}
  Invoke-Arm -Name '4b-ptq1-fast7' -Exe $bench -Argv (@('-m',$m.ptq1_4b,'-t','12') + $common) -Env @{GGML_PTQ1_FAST='7'}
  Invoke-Arm -Name '4b-ptq1-fast7-t6' -Exe $bench -Argv (@('-m',$m.ptq1_4b,'-t','6') + $common) -Env @{GGML_PTQ1_FAST='7'}
  Invoke-Arm -Name '9b-ptq1-fast0' -Exe $bench -Argv (@('-m',$m.ptq1_9b,'-t','12') + $common) -Env @{GGML_PTQ1_FAST='0'}
  Invoke-Arm -Name '9b-ptq1-fast7' -Exe $bench -Argv (@('-m',$m.ptq1_9b,'-t','12') + $common) -Env @{GGML_PTQ1_FAST='7'}
}

if ($Stage -eq 'stage2') {
  Add-Content -Path $session -Value ("`n## session stage2 " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
  Invoke-Arm -Name '27b-ptq1-fast7' -Exe $bench -Argv @('-m',$m.ptq1_27b,'-p','512','-n','64','-r','3','-t','12','-ngl','0','-fa','on','-o','md') -Env @{GGML_PTQ1_FAST='7'}
  Invoke-Arm -Name '27b-ptq1-fast0-short' -Exe $bench -Argv @('-m',$m.ptq1_27b,'-p','128','-n','32','-r','1','-t','12','-ngl','0','-fa','on','-o','md') -Env @{GGML_PTQ1_FAST='0'}
  Invoke-Arm -Name '27b-ptq1-fast7-short' -Exe $bench -Argv @('-m',$m.ptq1_27b,'-p','128','-n','32','-r','1','-t','12','-ngl','0','-fa','on','-o','md') -Env @{GGML_PTQ1_FAST='7'}
}

if ($Stage -eq 'stage3') {
  Add-Content -Path $session -Value ("`n## session stage3 " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
  $common = @('-p','512','-n','64','-r','3','-t','12','-ngl','0','-fa','on','-o','md')

  Invoke-Arm -Name '4b-pq2-stock'   -Exe $bench -Argv (@('-m',$m.pq2_4b) + $common) -Env @{}
  Invoke-Arm -Name '4b-pq2-repack'  -Exe $bench -Argv (@('-m',$m.pq2_4b) + $common) -Env @{GGML_PQ2_REPACK_AVX2='1'}
  Invoke-Arm -Name '9b-pq2-stock'   -Exe $bench -Argv (@('-m',$m.pq2_9b) + $common) -Env @{}
  Invoke-Arm -Name '9b-pq2-repack'  -Exe $bench -Argv (@('-m',$m.pq2_9b) + $common) -Env @{GGML_PQ2_REPACK_AVX2='1'}
}

if ($Stage -eq 'stage4') {
  Add-Content -Path $session -Value ("`n## session stage4 (CPU MTP, llama-cli) " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
  $prompt = 'List three PowerShell cmdlets that return file sizes.'
  $base = @('-p',$prompt,'-n','128','-st','--temp','0','-t','12','-ngl','0','-fa','on','--no-warmup')
  $spec = @('--spec-type','draft-mtp','--spec-draft-n-max','2')

  foreach ($r in 1,2) {
    Invoke-Arm -Name "4b-pq2-nospec-r$r" -Exe $cli -Argv (@('-m',$m.pq2_4b) + $base) -Env @{}
    Invoke-Arm -Name "4b-pq2-mtp-r$r"    -Exe $cli -Argv (@('-m',$m.pq2_4b) + $base + $spec) -Env @{}
    Invoke-Arm -Name "9b-pq2-nospec-r$r" -Exe $cli -Argv (@('-m',$m.pq2_9b) + $base) -Env @{}
    Invoke-Arm -Name "9b-pq2-mtp-r$r"    -Exe $cli -Argv (@('-m',$m.pq2_9b) + $base + $spec) -Env @{}
  }
}
