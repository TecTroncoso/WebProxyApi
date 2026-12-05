# Completa Antigravity OAuth relayando la URL de callback localhost a CLIProxyAPI.
# No instala nada. Requiere MANAGEMENT_PASSWORD. Compatible con Windows PowerShell 5.1 y PowerShell 7.
param([string]$FullUrl)

if (-not $FullUrl) {
  $FullUrl = Read-Host 'Pega la URL COMPLETA (http://localhost:51121/oauth-callback?...code...&state...)'
}
if (-not $FullUrl) { throw 'falta el link completo' }

if ($env:MANAGEMENT_BASE_URL) {
  $base = $env:MANAGEMENT_BASE_URL
} elseif ($env:RENDER_EXTERNAL_URL) {
  $base = $env:RENDER_EXTERNAL_URL
} elseif ($env:PORT) {
  $base = "http://127.0.0.1:$($env:PORT)"
} else {
  $base = 'http://127.0.0.1:8317'
}
$base = $base.TrimEnd('/')

if (-not $env:MANAGEMENT_PASSWORD) { throw 'exporta MANAGEMENT_PASSWORD' }
$secret = $env:MANAGEMENT_PASSWORD

$body = @{ provider = 'antigravity'; redirect_url = $FullUrl } | ConvertTo-Json -Compress

Invoke-RestMethod -Method Post -Uri "$base/v8/management/oauth/callback" `
  -ContentType 'application/json' `
  -Headers @{ Authorization = "Bearer $secret" } `
  -Body $body

Invoke-RestMethod -Method Get -Uri "$base/v8/management/oauth/status" `
  -Headers @{ Authorization = "Bearer $secret" }
