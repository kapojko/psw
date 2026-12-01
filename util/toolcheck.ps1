$ErrorActionPreference = 'Stop'
$bin = 'D:\Github\llama-prism\build-ptq1-vk\bin\Release'
$model = 'D:\Models\prism-ml--Ternary-Bonsai-2-4B-gguf\Ternary-Bonsai-2-4B-PQ2_0-MTP-Q8_0.gguf'
$port = 8137
$log = "$env:TEMP\psw-toolcheck-server.log"

$srv = Start-Process -FilePath "$bin\llama-server.exe" -WorkingDirectory $bin -PassThru -WindowStyle Hidden `
  -ArgumentList @('-m', $model, '--jinja', '-ngl', '99', '-dev', 'Vulkan1', '-c', '4096', '-np', '1',
                  '--port', $port, '-t', '6', '--spec-type', 'draft-mtp', '--spec-draft-n-max', '2') `
  -RedirectStandardError $log -RedirectStandardOutput "$env:TEMP\psw-toolcheck-server.out.log"
try {
  $ready = $false
  foreach ($i in 1..60) {
    Start-Sleep -Seconds 2
    try { $h = Invoke-WebRequest -Uri "http://127.0.0.1:$port/health" -UseBasicParsing -TimeoutSec 3
          if ($h.StatusCode -eq 200) { $ready = $true; break } } catch {}
    if ($srv.HasExited) { throw "server exited early, see $log" }
  }
  if (-not $ready) { throw 'server not ready in 120 s' }
  Write-Host "server ready after ~$($i*2) s"

  $tools = @(
    @{ type='function'; function=@{ name='search'; description='regex grep over the PowerShell knowledge base (commands, parameters, recipes). Case-insensitive.'
        parameters=@{ type='object'; properties=@{ pattern=@{type='string'}; before=@{type='integer'}; after=@{type='integer'} }; required=@('pattern') } } },
    @{ type='function'; function=@{ name='submit_command'; description='deliver the final PowerShell command. The harness validates it. Errors -> fix and submit again. OK -> stop.'
        parameters=@{ type='object'; properties=@{ command=@{type='string'}; explanation=@{type='string'} }; required=@('command') } } }
  )
  $sys = @'
You are psw. Output: one PowerShell command, PS 5.1-compatible.

Tools:
- search(pattern): regex grep over the PowerShell knowledge base (commands,
  parameters, recipes). Case-insensitive. Optional: before, after (context lines).
- submit_command(command): deliver the command. The harness validates it.
  Errors -> fix and submit again. OK -> stop.

Steps:
1. Choose the cmdlets for the task.
2. search each of them. Use names and parameters from the results.
3. Write one command. No PS7 syntax (?:, ??, -Parallel). No filters the user
   did not ask for.
4. submit_command.

Think in 1-3 sentences before acting. Max 3 searches.
'@
  $messages = @(
    @{ role='system'; content=$sys },
    @{ role='user'; content='show the 5 processes using the most memory' }
  )
  $searchResult = @'
Get-Process [Management] : gets the processes running on the local computer
Get-Process -Name <String[]> : specifies processes by process name
Get-Process -Id <Int32[]> : specifies processes by process ID
Get-Process | Sort-Object WorkingSet64 -Descending | Select-Object -First 5 : top 5 processes by memory
'@
  $submitted = $false
  foreach ($round in 1..4) {
    $body = @{ model='local'; messages=$messages; tools=$tools; tool_choice='auto'
               max_tokens=1024; temperature=0; seed=42 } | ConvertTo-Json -Depth 12
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $r = Invoke-RestMethod -Uri "http://127.0.0.1:$port/v1/chat/completions" -Method Post -Body $body -ContentType 'application/json' -TimeoutSec 180
    $sw.Stop()
    $ch = $r.choices[0]
    $msg = $ch.message
    Write-Host ("--- round {0}: finish={1}, {2:N1}s, tokens={3}" -f $round, $ch.finish_reason, $sw.Elapsed.TotalSeconds, $r.usage.completion_tokens)
    if ($msg.content) { Write-Host ("content: " + ($msg.content -replace "`n",' ' | ForEach-Object { $_.Substring(0, [Math]::Min(300, $_.Length)) })) }
    $asst = @{ role='assistant'; content=$(if ($msg.content) { $msg.content } else { '' }) }
    if ($msg.tool_calls) { $asst.tool_calls = $msg.tool_calls }
    $messages += $asst
    if ($msg.tool_calls) {
      foreach ($tc in $msg.tool_calls) {
        Write-Host ("TOOL_CALL id={0} name={1} args={2}" -f $tc.id, $tc.function.name, $tc.function.arguments)
        if ($tc.function.name -eq 'search') { $res = $searchResult }
        elseif ($tc.function.name -eq 'submit_command') { $res = 'OK'; $submitted = $true }
        else { $res = 'unknown tool' }
        $messages += @{ role='tool'; tool_call_id=$tc.id; content=$res }
      }
    } else { Write-Host 'NO tool_calls in this turn' }
    if ($submitted -or -not $msg.tool_calls) { break }
  }
  Write-Host ("RESULT: submitted={0}" -f $submitted)
} finally {
  if (-not $srv.HasExited) { Stop-Process -Id $srv.Id -Force }
}
