# Antigravity OAuth -> CLIProxyAPI en Render. TODO EN UNO. No instala nada.
# Compatible con Windows PowerShell 5.1 y PowerShell 7. Requiere MANAGEMENT_PASSWORD.
param([string]$FullUrl)

# --- contrasena de management ---
if (-not $env:MANAGEMENT_PASSWORD) {
  $env:MANAGEMENT_PASSWORD = Read-Host 'Pega MANAGEMENT_PASSWORD'
}
if (-not $env:MANAGEMENT_PASSWORD) { throw 'falta MANAGEMENT_PASSWORD' }
$secret = $env:MANAGEMENT_PASSWORD

# --- URL base de CLIProxyAPI en Render ---
if ($env:MANAGEMENT_BASE_URL) {
  $base = $env:MANAGEMENT_BASE_URL
} elseif ($env:RENDER_EXTERNAL_URL) {
  $base = $env:RENDER_EXTERNAL_URL
} else {
  $base = Read-Host 'URL de Render (https://TU-SERVICIO.onrender.com)'
}
if (-not $base) { throw 'falta MANAGEMENT_BASE_URL' }
$base = $base.TrimEnd('/')

# --- link completo del callback (localhost:51121...code...state...) ---
if (-not $FullUrl) {
  $FullUrl = Read-Host 'Pega la URL COMPLETA (http://localhost:51121/oauth-callback?...code...&state...)'
}
if (-not $FullUrl) { throw 'falta el link completo' }

# PowerShell maneja &, %, !, comillas de forma nativa; ConvertTo-Json escapa JSON.
$body = @{ provider = 'antigravity'; redirect_url = $FullUrl } | ConvertTo-Json -Compress

try {
  $r = Invoke-RestMethod -Method Post -Uri "$base/v8/management/oauth/callback" `
    -ContentType 'application/json' `
    -Headers @{ Authorization = "Bearer $secret" } `
    -Body $body
  Write-Host 'Callback enviado. Respuesta:'
  $r | ConvertTo-Json -Compress | Write-Host

  Write-Host '--- Estado ---'
  Invoke-RestMethod -Method Get -Uri "$base/v8/management/oauth/status" `
    -Headers @{ Authorization = "Bearer $secret" } | ConvertTo-Json -Compress | Write-Host
} catch {
  Write-Host ("ERROR: " + $_.Exception.Message)
  exit 1
}

Write-Host 'Listo. Verifica /v1/models con tu API key del proxy.'
