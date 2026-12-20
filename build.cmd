@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"

echo [1/4] 生成管理员权限与图标资源...
rsrc -manifest admin.manifest -ico icon.ico -o rsrc_windows_amd64.syso
if errorlevel 1 goto :err

echo [2/4] 编译...
set GOFLAGS=
for /f %%d in ('powershell -NoProfile -Command "Get-Date -Format yyyy-MM-dd"') do set "BUILD_DATE=%%d"
if not defined BUILD_DATE set "BUILD_DATE=%DATE%"
go build -trimpath -ldflags="-s -w -H=windowsgui -X main.buildDate=%BUILD_DATE%" -o FTPServer-raw.exe .
if errorlevel 1 goto :cleanerr

echo [3/4] UPX 压缩...
del /q FTPServer.exe >nul 2>&1
upx -9 --lzma -o FTPServer.exe FTPServer-raw.exe >nul
if errorlevel 1 (
  echo UPX 压缩失败，改用未压缩版本
  copy /y FTPServer-raw.exe FTPServer.exe >nul
)

echo [4/4] 清理临时文件...
del /q rsrc_windows_amd64.syso FTPServer-raw.exe >nul 2>&1
echo 完成：FTPServer.exe
goto :end

:cleanerr
del /q rsrc_windows_amd64.syso >nul 2>&1
:err
echo 构建失败
exit /b 1

:end
endlocal
