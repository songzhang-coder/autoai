package desktop

import "fmt"

func renderInstallPS1(origin, wsURL, token string) string {
	// ASCII only；不用 @"..."@（curl|iex 会弄坏 here-string 终止符）。
	return fmt.Sprintf(`param(
  [switch]$NoRestart,
  [switch]$DryRun,
  [string]$ConfigPath = ""
)
$ErrorActionPreference = "Stop"
$Origin = %q
$WsUrl = %q
$Token = %q
$Arch = if ($env:PROCESSOR_ARCHITECTURE -match "ARM") { "arm64" } else { "x64" }
$Dir = Join-Path $env:LOCALAPPDATA "autoai"
$BinDir = Join-Path $Dir "bin"
$Bin = Join-Path $BinDir "autoai-runtime.exe"
$DefaultConfigPath = Join-Path $Dir "config.json"
if ([string]::IsNullOrWhiteSpace($ConfigPath)) { $ConfigPath = $DefaultConfigPath }
if ($ConfigPath -eq $DefaultConfigPath) {
  $PidFile = Join-Path $Dir "runtime.pid"
} else {
  $PidFile = "$ConfigPath.pid"
}
if ($DryRun) {
  Write-Host "autoai-runtime: dry-run: detected windows-$Arch"
  Write-Host "autoai-runtime: dry-run: config would be written to $ConfigPath (existing file backed up to *.bak.<timestamp>)"
  Write-Host "autoai-runtime: dry-run: binary would be installed to $Bin (existing binary backed up)"
  if ($NoRestart) {
    Write-Host "autoai-runtime: dry-run: -NoRestart is set; existing runtime would not be stopped or restarted"
  } else {
    Write-Host "autoai-runtime: dry-run: runtime pid in $PidFile matching $Bin would be stopped and restarted"
  }
  Write-Host "autoai-runtime: dry-run: no files were written and no processes were touched"
  exit 0
}
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
$expectedBin = [System.IO.Path]::GetFullPath($Bin)
function Backup-File([string]$Path) {
  if (Test-Path -LiteralPath $Path) {
    $Bak = "$Path.bak.$Ts"
    Copy-Item -Force -LiteralPath $Path -Destination $Bak
    Write-Host "autoai-runtime: backed up $Path -> $Bak"
  }
}
function Stop-OwnRuntime {
  # Only stop the pid recorded in this config's pidfile, and only if that process is our binary.
  # Never use Get-Process -Name autoai-runtime | Stop-Process (global stop of other configs).
  if (-not (Test-Path -LiteralPath $PidFile)) { return }
  $oldPidText = (Get-Content -LiteralPath $PidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
  $oldPid = 0
  if (-not [int]::TryParse(("$oldPidText").Trim(), [ref]$oldPid)) {
    Write-Host "autoai-runtime: ignoring invalid pidfile $PidFile"
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  $proc = Get-Process -Id $oldPid -ErrorAction SilentlyContinue
  if (-not $proc) {
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  $procPath = ""
  try { $procPath = [System.IO.Path]::GetFullPath($proc.Path) } catch { $procPath = "" }
  if ($procPath -ne $expectedBin) {
    Write-Host "autoai-runtime: pid $oldPid in $PidFile is $procPath (not $expectedBin); leaving it running"
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  Write-Host "autoai-runtime: stopping previous runtime pid $oldPid (config $ConfigPath)"
  Stop-Process -Id $oldPid -Force -ErrorAction SilentlyContinue
  Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
}
$userId = ([Uri]$WsUrl).Query.TrimStart("?") -split "&" | Where-Object { $_ -like "userId=*" } | ForEach-Object { $_.Substring(7) }
$Uri = "$Origin/api/runtime/download?os=windows&arch=$Arch&token=$Token&userId=$userId"
Write-Host "autoai-runtime: downloading windows-$Arch..."
$startup = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup\autoai-runtime.cmd"
$Tmp = Join-Path $BinDir "autoai-runtime.exe.new"
Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $Tmp
# No -f: with -f curl drops the error body, so a missing runtime binary only ended in "download failed: bad size".
# Without -f the gateway error text (for example "runtime binary not found for windows/x64") is saved and printed below.
curl.exe -ksSL $Uri -o $Tmp
$CurlCode = $LASTEXITCODE
if (-not (Test-Path -LiteralPath $Tmp) -or ((Get-Item -LiteralPath $Tmp).Length -lt 1000000)) {
  if (Test-Path -LiteralPath $Tmp) {
    $Bytes = [System.IO.File]::ReadAllBytes($Tmp)
    if ($Bytes.Length -gt 0 -and $Bytes.Length -lt 4096 -and -not ($Bytes -contains 0)) {
      $Detail = [System.Text.Encoding]::UTF8.GetString($Bytes).Trim()
      if ($Detail) { Write-Host "autoai-runtime: download failed: $Detail" }
    }
  }
  if ($CurlCode -ne 0) { Write-Host "autoai-runtime: curl exit code $CurlCode" }
  throw "download failed: bad size"
}
$Ts = Get-Date -Format "yyyyMMdd-HHmmss"
if ($NoRestart) {
  Write-Host "autoai-runtime: -NoRestart: binary and config will be updated; existing runtime not stopped or restarted"
} else {
  Stop-OwnRuntime
  Start-Sleep -Seconds 1
}
Backup-File $ConfigPath
Backup-File $Bin
Move-Item -Force -LiteralPath $Tmp -Destination $Bin
# No BOM: PowerShell 5.1 UTF8 with BOM makes the runtime fail to parse config.json
$json = [ordered]@{ url = $WsUrl; token = $Token; workspaceRoot = $env:USERPROFILE } | ConvertTo-Json
[System.IO.File]::WriteAllText($ConfigPath, $json, [System.Text.UTF8Encoding]::new($false))
$wrapper = Join-Path $Dir "run.cmd"
Set-Content -Path $wrapper -Encoding ASCII -Value @('@echo off', "set AUTOAI_CONFIG=$ConfigPath", "set HOME=$env:USERPROFILE", ('"' + $Bin + '"'))
try { Copy-Item -Force $wrapper $startup } catch { Write-Host "autoai-runtime: startup shortcut skipped" }
if ($NoRestart) {
  Write-Host "autoai-runtime: installing done (-NoRestart) - restart the existing runtime to load the new binary/config"
  exit 0
}
$env:AUTOAI_CONFIG = $ConfigPath
$env:HOME = $env:USERPROFILE
$OutLog = Join-Path $Dir "runtime.out.log"
$ErrLog = Join-Path $Dir "runtime.err.log"
Remove-Item -Force -ErrorAction SilentlyContinue $OutLog, $ErrLog
$StartParams = @{
  FilePath = $Bin
  WorkingDirectory = $Dir
  WindowStyle = "Hidden"
  RedirectStandardOutput = $OutLog
  RedirectStandardError = $ErrLog
  PassThru = $true
}
$Proc = Start-Process @StartParams
Set-Content -LiteralPath $PidFile -Encoding ASCII -Value $Proc.Id
Start-Sleep -Seconds 2
if (-not (Get-Process -Id $Proc.Id -ErrorAction SilentlyContinue)) {
  Write-Host "autoai-runtime: process exited; err log:"
  if (Test-Path -LiteralPath $ErrLog) { Get-Content -LiteralPath $ErrLog -Encoding UTF8 }
  throw "autoai-runtime failed to stay running"
}
Write-Host "autoai-runtime: installing done - binary $((Get-Item -LiteralPath $Bin).Length) bytes (pid $($Proc.Id))"
if (Test-Path -LiteralPath $ErrLog) { Get-Content -LiteralPath $ErrLog -Encoding UTF8 -ErrorAction SilentlyContinue | Select-Object -First 5 }
`, origin, wsURL, token)
}
