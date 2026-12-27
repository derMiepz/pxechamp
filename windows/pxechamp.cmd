@echo off
rem Runs in WinPE before setup: network and share. When it ends, winpeshl.ini starts pxechamp-screen.exe,
rem and that setup from the share. Without a share it stays open.
cd /d %SYSTEMROOT%\System32
md X:\drivers
expand drivers.cab -F:* X:\drivers >nul
for /r X:\drivers %%i in (*.inf) do drvload "%%i"
wpeinit
if exist pxechamp-screen.exe start pxechamp-screen.exe
echo Connecting to PXEChamp ...
set n=0
:map
net use {{.Share}}{{if ne .Port "445"}} /tcpport:{{.Port}}{{end}} /user:pxechamp {{.Password}} >X:\share.txt 2>&1 && goto setup
set /a n+=1
rem Without a card ipconfig has a title only, in any language: no colon
if %n% equ 3 ipconfig | find ":" >nul || goto fail
if %n% geq 30 goto fail
rem After error 53 Windows says the same for 30 seconds without a new try, unless its SMB client starts
rem again. Such a try takes 16 seconds, so it counts for five.
find " 53 " X:\share.txt >nul && (set /a n+=4& net stop workstation /y& net start workstation) >nul 2>&1 || ping -n 3 127.0.0.1 >nul
goto map
:setup
if exist pxechamp-screen.exe exit
{{.Setup}}
wpeutil reboot
:fail
ipconfig /all
echo.
echo Cannot reach {{.Share}}, port {{.Port}}. Windows says:
type X:\share.txt
rem The Ethernet cards on the PCI bus that no driver runs
set pci=HKLM\SYSTEM\CurrentControlSet\Enum\PCI
set none=
for /f "tokens=6,7 delims=\" %%a in ('reg query %pci% /s /f CC_0200 /d ^| find "HKEY_"') do (
  reg query "%pci%\%%a\%%b" /v Service >nul 2>&1 || (set none=1& echo Windows has no driver for this network card: PCI\%%a)
)
if not defined none goto :eof
echo Put its driver for this Windows, a folder with .inf, .sys and .cat files, into the folder
echo drivers in the data directory of PXEChamp, and start this machine again.
echo More about it: the page Windows in the guide of PXEChamp.
