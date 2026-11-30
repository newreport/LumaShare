@echo off
cd /d "%~dp0"
"%~dp0LumaShare.exe" -stop
timeout /t 2 /nobreak >nul
