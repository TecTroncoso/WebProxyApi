@echo off
title OpenCode - Proyecto

set "PROJECT=%~dp0"
set "BASH=C:\Program Files\Git\bin\bash.exe"

if not exist "%BASH%" (
    echo ERROR: No se encontro Git Bash.
    pause
    exit /b 1
)

"%BASH%" --login -c "cd '%PROJECT%' && opencode"

pause