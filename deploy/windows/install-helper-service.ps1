param(
    [string]$BinaryPath = "C:\Program Files\WhySignage\whysignage-helper.exe",
    [string]$ServiceName = "WhySignageHelper"
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $BinaryPath)) {
    throw "whysignage-helper binary not found at $BinaryPath"
}

$existing = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($existing) {
    Stop-Service -Name $ServiceName -Force -ErrorAction SilentlyContinue
    sc.exe delete $ServiceName | Out-Null
    Start-Sleep -Seconds 1
}

sc.exe create $ServiceName binPath= "`"$BinaryPath`"" start= auto DisplayName= "WhySignage Supervisor Helper" | Out-Null
sc.exe description $ServiceName "WhySignage Store-Safe Supervisor Daemon (CAS, NTP Sync, HDMI-CEC/DDC-CI & Watchdog)" | Out-Null
sc.exe failure $ServiceName reset= 86400 actions= restart/5000/restart/5000/restart/15000 | Out-Null

Start-Service -Name $ServiceName
Write-Host "$ServiceName installed and started."
