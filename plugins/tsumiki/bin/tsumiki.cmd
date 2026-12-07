@echo off
rem Launcher of the tsumiki program, part of the Tsumiki plugin for Claude Code
rem (Windows). Runs the tsumiki program whose version is the plugin's version
rem (.claude-plugin\plugin.json); scripts\install.ps1 downloads it on first use
rem of a version. See the launcher "tsumiki" next to this file for the details
rem and the variables TSUMIKI_BIN and TSUMIKI_DOWNLOAD_URL. stdout belongs to
rem the program (MCP messages).
setlocal EnableExtensions DisableDelayedExpansion
if defined TSUMIKI_BIN goto custom

set "ROOT=%~dp0.."
set "VERSION="
for /f "usebackq tokens=2 delims=:, " %%v in (`findstr /c:"\"version\"" "%ROOT%\.claude-plugin\plugin.json"`) do if not defined VERSION set "VERSION=%%~v"
if defined VERSION goto version_ok
>&2 echo tsumiki (plugin launcher): no version in "%ROOT%\.claude-plugin\plugin.json"
exit /b 1
:version_ok

set "HOMEDIR=%USERPROFILE%\.tsumiki"
if defined TSUMIKI_HOME set "HOMEDIR=%TSUMIKI_HOME%"
set "EXE=%HOMEDIR%\bin\%VERSION%\tsumiki.exe"
if exist "%EXE%" goto run

set "EXE="
rem With an empty PSModulePath, Windows PowerShell loads its own modules and
rem not those of PowerShell 7 (when that started Claude Code).
set "PSModulePath="
for /f "usebackq delims=" %%p in (`powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "%ROOT%\scripts\install.ps1" "%VERSION%"`) do set "EXE=%%p"
if not exist "%EXE%" exit /b 1

:run
"%EXE%" %*
exit /b

:custom
"%TSUMIKI_BIN%" %*
exit /b
