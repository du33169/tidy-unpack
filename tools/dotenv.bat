@echo off
rem pixi activation script: load the optional, git-ignored .env of the project.
rem Lines are KEY=VALUE; lines starting with # are comments; %VAR% in values
rem is expanded (e.g. %PIXI_PROJECT_ROOT%). Without a .env nothing happens.
if not exist "%PIXI_PROJECT_ROOT%\.env" exit /b 0
for /f "usebackq eol=# tokens=1,* delims==" %%a in ("%PIXI_PROJECT_ROOT%\.env") do call set "%%a=%%b"
