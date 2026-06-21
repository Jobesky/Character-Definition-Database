@echo off
setlocal
cd /d "%~dp0"
"%~dp0G1R_CharacterDefinitionToolkit.exe"
if errorlevel 1 pause
endlocal
