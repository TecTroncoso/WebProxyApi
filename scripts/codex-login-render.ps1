# Codex (ChatGPT/OpenAI) OAuth -> CLIProxyAPI on Render. All-in-one. Installs nothing.
# Compatible with Windows PowerShell 5.1 and PowerShell 7. Requires MANAGEMENT_PASSWORD.
# Flow: start the OAuth session, open the OpenAI authorize URL, then paste the full
# http://localhost:1455/auth/callback?...code...&state... URL that the browser could not load.
param([string]$FullUrl)

# --- management password ---
if (-not $env:MANAGEMENT_PASSWORD) {
  $env:MANAGEMENT_PASSWORD = Read-Host 'Pega MANAGEMENT_PASSWORD'
}
if (-not $env:MANAGEMENT_PASSWORD) { throw 'falta MANAGEMENT_PASSWORD' }
$secret = $env:MANAGEMENT_PASSWORD

# --- CLIProxyAPI base URL on Render ---
if ($env:MANAGEMENT_BASE_URL) {
  $base = $env:MANAGEMENT_BASE_URL
} elseif ($env:RENDER_EXTERNAL_URL) {
  $base = $env:RENDER_EXTERNAL_URL
} else {
  $base = Read-Host 'URL de Render (https://TU-SERVICIO.onrender.com)'
}
if (-not $base) { throw 'falta MANAGEMENT_BASE_URL' }
$base = $base.TrimEnd('/')

$headers = @{ Authorization = "Bearer $secret" }

try {
  # --- start the OAuth session unless a callback URL was passed ---
  if (-not $FullUrl) {
    $startBody = @{ provider = 'codex' } | ConvertTo-Json -Compress
    $started = Invoke-RestMethod -Method Post -Uri "$base/v8/management/oauth/auth-url" `
      -ContentType 'application/json' -Headers $headers -Body $startBody
    if (-not $started.url) { throw 'el servidor no devolvio la URL de autorizacion' }

    Write-Host ''
    Write-Host 'Abrí esta URL, iniciá sesión con tu cuenta de ChatGPT/OpenAI:'
    Write-Host $started.url
    try { Start-Process $started.url } catch { }

    Write-Host ''
    Write-Host 'Al terminar, el navegador va a intentar abrir http://localhost:1455/auth/callback y'
    Write-Host 'probablemente diga que no se puede conectar. Eso es esperado: copiá la URL COMPLETA'
    Write-Host 'de la barra de direcciones (con code y state) y pegala acá.'
    $FullUrl = Read-Host 'Pega la URL COMPLETA (http://localhost:1455/auth/callback?...code...&state...)'
  }
  if (-not $FullUrl) { throw 'falta el link completo' }

  # PowerShell handles &, %, ! and quotes natively; ConvertTo-Json escapes JSON.
  $body = @{ provider = 'codex'; redirect_url = $FullUrl } | ConvertTo-Json -Compress

  $r = Invoke-RestMethod -Method Post -Uri "$base/v8/management/oauth/callback" `
    -ContentType 'application/json' `
    -Headers $headers `
    -Body $body
  Write-Host 'Callback enviado. Respuesta:'
  $r | ConvertTo-Json -Compress | Write-Host

  Write-Host '--- Estado ---'
  Invoke-RestMethod -Method Get -Uri "$base/v8/management/oauth/status" `
    -Headers $headers | ConvertTo-Json -Compress | Write-Host
} catch {
  Write-Host ("ERROR: " + $_.Exception.Message)
  exit 1
}

Write-Host 'Listo. Verifica /v1/models con tu API key del proxy.'
