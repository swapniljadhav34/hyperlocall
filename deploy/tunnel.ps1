# HyperLocall live test on this Windows computer behind a Cloudflare Tunnel.
#   powershell -File deploy/tunnel.ps1 up       start (named tunnel on your domain), build the API first
#   powershell -File deploy/tunnel.ps1 quick    start with a random trycloudflare.com address (no domain)
#   powershell -File deploy/tunnel.ps1 status   what is running, and the API's health
#   powershell -File deploy/tunnel.ps1 logs     follow the API's log (Ctrl+C to stop)
#   powershell -File deploy/tunnel.ps1 down     stop everything (data is kept)
#   powershell -File deploy/tunnel.ps1 backup   save the database to deploy/backups/
#   powershell -File deploy/tunnel.ps1 secret   print a long random value for deploy/.env
param([Parameter(Position = 0)][string]$Command = "status")

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$envFile = Join-Path $here ".env"
$base = @("compose", "-f", (Join-Path $here "compose.prod.yml"), "-f", (Join-Path $here "compose.tunnel.yml"), "--env-file", $envFile)

function Invoke-Compose([string[]]$extra) {
    & docker @($base + $extra)
    if ($LASTEXITCODE -ne 0) { throw "docker compose failed (exit $LASTEXITCODE)" }
}

function Test-Ready {
    $problems = @()
    if (-not (Test-Path $envFile)) { throw "Missing deploy/.env: copy deploy/.env.example to deploy/.env and fill it in." }
    $lines = Get-Content $envFile | Where-Object { $_ -match '^[A-Z0-9_]+=' }
    $left = $lines | Where-Object { $_ -match 'CHANGE_ME' } | ForEach-Object { ($_ -split '=', 2)[0] }
    if ($left) { $problems += "deploy/.env still has CHANGE_ME in: " + ($left -join ", ") }
    foreach ($line in $lines) {
        $m = [regex]::Match($line, '^HL_SET_PUSH__FCM_SERVICE_ACCOUNT_JSON_FILE=/run/secrets/(.+)$')
        if ($m.Success -and -not (Test-Path (Join-Path $here ("secrets/" + $m.Groups[1].Value.Trim())))) {
            $problems += "Firebase key file missing: save it as deploy/secrets/" + $m.Groups[1].Value.Trim()
        }
    }
    $net = "bike"
    foreach ($line in $lines) {
        $m = [regex]::Match($line, '^OSRM_MOTOR_NETWORK=(.+)$')
        if ($m.Success) { $net = $m.Groups[1].Value.Trim() }
    }
    if (-not (Test-Path (Join-Path $here "osrm/data/$net/region.osrm.mldgr"))) {
        $problems += "Road data not built: run in Git Bash (Docker running):  CITY_BBOXES=\"73.70,18.40,74.05,18.70;74.78,19.40,75.10,19.68\" bash deploy/osrm/prepare.sh western-zone $net"
    }
    if ($problems) { throw ("Not ready:`n - " + ($problems -join "`n - ")) }
}

switch ($Command) {
    "up" {
        Test-Ready
        Invoke-Compose @("--profile", "tunnel", "up", "-d", "--build", "--remove-orphans")
        Write-Output "Started. Waiting for the API..."
        foreach ($i in 1..40) {
            Start-Sleep -Seconds 3
            try { $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 3 "http://127.0.0.1:8088/readyz"; if ($r.StatusCode -eq 200) { Write-Output "API is ready. Public address: see PUBLIC_BASE_URL in deploy/.env"; return } } catch {}
        }
        Write-Output "The API is not ready after 2 minutes. Its log:"
        Invoke-Compose @("logs", "--tail", "60", "api")
    }
    "quick" {
        Test-Ready
        Invoke-Compose @("--profile", "quick", "up", "-d", "--build", "--remove-orphans")
        Start-Sleep -Seconds 8
        $log = & docker @($base + @("logs", "cloudflared-quick")) 2>&1 | Out-String
        $m = [regex]::Match($log, 'https://[a-z0-9-]+\.trycloudflare\.com')
        if ($m.Success) {
            Write-Output ("Quick tunnel address: " + $m.Value)
            Write-Output "Put it in deploy/.env as PUBLIC_BASE_URL, then run:  powershell -File deploy/tunnel.ps1 up-again"
        } else { Write-Output "No address yet; run: docker compose ... logs cloudflared-quick" }
    }
    "up-again" { Invoke-Compose @("--profile", "quick", "--profile", "tunnel", "up", "-d", "api") }
    "status" {
        Invoke-Compose @("--profile", "tunnel", "--profile", "quick", "ps")
        try { $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 3 "http://127.0.0.1:8088/readyz"; Write-Output ("API readyz: " + $r.StatusCode) } catch { Write-Output "API readyz: not answering" }
    }
    "logs" { Invoke-Compose @("logs", "-f", "--tail", "100", "api") }
    "down" { Invoke-Compose @("--profile", "tunnel", "--profile", "quick", "--profile", "watch", "down") }
    "backup" {
        $dir = Join-Path $here "backups"
        New-Item -ItemType Directory -Force $dir | Out-Null
        $name = "hyperlocall-" + (Get-Date -Format "yyyyMMdd-HHmm") + ".dump"
        $file = Join-Path $dir $name
        # The dump is written inside the container and copied out, so no bytes pass through PowerShell.
        Invoke-Compose @("exec", "-T", "postgres", "pg_dump", "-U", "hyperlocall", "-Fc", "-f", "/tmp/$name", "hyperlocall")
        Invoke-Compose @("cp", "postgres:/tmp/$name", $file)
        Invoke-Compose @("exec", "-T", "postgres", "rm", "-f", "/tmp/$name")
        Write-Output "Saved $file (keep a copy off this computer)"
    }
    "secret" {
        $bytes = New-Object byte[] 36
        [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        Write-Output ([Convert]::ToBase64String($bytes) -replace '[+/=]', '')
    }
    default { throw "Unknown command '$Command'. Use up, quick, status, logs, down, backup or secret." }
}
