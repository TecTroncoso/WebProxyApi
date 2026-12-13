@echo off
setlocal
REM Codex OAuth -> CLIProxyAPI on Render. ALL IN ONE. Installs nothing.
REM Wrapper over Windows built-in PowerShell + codex-login-render.ps1.
REM Requires MANAGEMENT_PASSWORD. Sets MANAGEMENT_BASE_URL (or asks for it).
REM You only have to PASTE the full localhost:1455 callback link at the prompt.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0codex-login-render.ps1" %*
echo.
echo (check the output above; if it says ERROR, share the message without code/state/tokens)
pause
