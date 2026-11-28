@echo off
rem Install-ContextMenu.bat — per-user (HKCU) GConverter context-menu registration.
rem Requires NO elevation (HKCU only). Works from dist folder OR scripts\ folder.
rem Usage: Install-ContextMenu.bat [path\to\gconverter.exe]
setlocal
set "EXE=%~1"
if "%EXE%"=="" (
  if exist "%~dp0gconverter.exe" (
    set "EXE=%~dp0gconverter.exe"
  ) else if exist "%~dp0..\build\bin\gconverter.exe" (
    set "EXE=%~dp0..\build\bin\gconverter.exe"
  ) else (
    set "EXE=%~dp0gconverter.exe"
  )
)
if not exist "%EXE%" (
  echo [GConverter] exe not found: "%EXE%"
  exit /b 3
)
"%EXE%" --register-shell-extension "%EXE%"
echo [GConverter] context menu registered for the current user (exit %errorlevel%).
exit /b %errorlevel%
