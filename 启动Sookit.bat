@echo off
rem ============================================
rem  Sookit Launcher (source version)
rem  Equivalent to: cd /d "%~dp0"
rem                 set CGO_ENABLED=0
rem                 go run .
rem  Restarts itself in a minimized window on first run.
rem ============================================
setlocal
cd /d "%~dp0"

rem First run: verify Go while the console is still visible, then relaunch minimized.
if not defined SOOKIT_MINIMIZED (
    where go >nul 2>nul
    if errorlevel 1 (
        echo [ERROR] go not found in PATH. Install Go 1.27.5 or later first: https://go.dev/dl/
        pause
        exit /b 1
    )
    set "SOOKIT_MINIMIZED=1"
    start "" /min cmd /c "%~f0"
    exit /b 0
)

title Sookit (source)
set "CGO_ENABLED=0"
go run .
if errorlevel 1 (
    echo.
    echo [ERROR] Sookit failed to start. See messages above.
    pause
)
endlocal
