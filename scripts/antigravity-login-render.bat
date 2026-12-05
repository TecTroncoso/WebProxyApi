@echo off
setlocal
REM Antigravity OAuth -> CLIProxyAPI en Render. TODO EN UNO. No instala nada.
REM Wrapper sobre PowerShell integrado de Windows + antigravity-login-render.ps1.
REM Requiere MANAGEMENT_PASSWORD. Setea MANAGEMENT_BASE_URL (o se pregunta).
REM Solo tienes que PEGAR el link completo localhost:51121 en el prompt.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0antigravity-login-render.ps1" %*
echo.
echo (revisa arriba la respuesta; si dice ERROR, pasa el mensaje sin code/state/tokens)
pause
