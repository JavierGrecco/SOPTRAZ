@echo off
setlocal

echo.
echo SOPTRAZ FIELD RESCUE - Windows PE
echo Initializing network and Plug and Play services...
wpeinit

set "SOPTRAZ_HOME=%SystemDrive%\SOPTRAZ"
set "SOPTRAZ_EXE=%SOPTRAZ_HOME%\soptraz.exe"

if not exist "%SOPTRAZ_EXE%" (
  echo.
  echo SOPTRAZ executable was not found in %SOPTRAZ_HOME%.
  echo This WinPE image may not have been customized with the SOPTRAZ binary.
  echo.
  pause
  exit /b 2
)

"%SOPTRAZ_EXE%" rescue-console
set "SOPTRAZ_EXIT=%ERRORLEVEL%"

echo.
echo SOPTRAZ Field Rescue exited with code %SOPTRAZ_EXIT%.
echo The WinPE command prompt remains available for technician review.
cmd.exe
exit /b %SOPTRAZ_EXIT%
