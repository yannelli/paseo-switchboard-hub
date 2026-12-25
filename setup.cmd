@echo off
setlocal EnableExtensions DisableDelayedExpansion
set "mode="
if "%~1"=="" set "mode=install"
if /i "%~1"=="install" set "mode=install"
if /i "%~1"=="upgrade" set "mode=upgrade"
if /i "%~1"=="repair" set "mode=repair"
if not "%~2"=="" set "mode="
if not defined mode (
    echo Choose install, upgrade or repair. 1>&2
    pause
    exit /b 1
)

rem An emulated x64 process can report AMD64 on an ARM64 machine.
set "cpu=%PROCESSOR_ARCHITECTURE%"
if defined PROCESSOR_ARCHITEW6432 set "cpu=%PROCESSOR_ARCHITEW6432%"
for /f "tokens=1,3" %%A in ('""%SystemRoot%\System32\reg.exe" query "HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment" /v PROCESSOR_ARCHITECTURE"') do (
    if /i "%%A"=="PROCESSOR_ARCHITECTURE" set "cpu=%%B"
)
set "target="
if /i "%cpu%"=="ARM64" set "target=arm64"
if /i "%cpu%"=="AMD64" set "target=amd64"
if /i "%cpu%"=="X64" set "target=amd64"
if not defined target (
    echo Use an x64 or ARM64 computer. 1>&2
    pause
    exit /b 1
)

for %%D in ("%~dp0.") do set "kit=%%~fD"
set "exe=%kit%\dist\windows-%target%\switchboard.exe"
if not exist "%exe%" (
    echo Extract the full setup ZIP first. 1>&2
    pause
    exit /b 1
)
"%exe%" %mode% "%kit%"
set "status=%errorlevel%"
pause
exit /b %status%
