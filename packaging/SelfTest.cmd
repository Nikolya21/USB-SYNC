@echo off
start "" /wait "%~dp0USB-SYNC.exe" --self-test
exit /b %errorlevel%
