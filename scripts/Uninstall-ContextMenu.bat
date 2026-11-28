@echo off
rem Uninstall-ContextMenu.bat — removes the per-user (HKCU) GConverter context-menu entries.
rem Works from dist folder OR scripts\ folder.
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
"%EXE%" --unregister-shell-extension "%EXE%"
echo [GConverter] context menu unregistered for the current user (exit %errorlevel%).
exit /b %errorlevel%
