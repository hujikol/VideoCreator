$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $ScriptDir

$VenvPython = Join-Path $ScriptDir ".venv\Scripts\python.exe"
if (-not (Test-Path $VenvPython)) {
    Write-Error "Virtual environment not found at $VenvPython. Run .\setup_windows.ps1 first."
    exit 1
}

$Port = if ($env:ABC_SYNTH_PORT) { $env:ABC_SYNTH_PORT } else { "8765" }
Write-Host "Starting Local ABC Ambient Synthesizer Studio on http://127.0.0.1:$Port ..."
& $VenvPython -m uvicorn backend.main:app --host 127.0.0.1 --port $Port
