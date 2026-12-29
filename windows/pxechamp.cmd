@echo off
rem Runs in WinPE before setup: network and share. When it ends, winpeshl.ini starts setup from
rem the share. Without a share it stays open.
cd /d %SYSTEMROOT%\System32
{{- if .NoTPM}}
rem A PC without TPM 2.0 is mostly too old for the other two, too. Setup goes on checking memory and disk.
for %%i in (TPM SecureBoot CPU) do reg add HKLM\SYSTEM\Setup\LabConfig /v Bypass%%iCheck /t REG_DWORD /d 1 /f >nul
{{- end}}
md X:\drivers
expand drivers.cab -F:* X:\drivers >nul
for /r X:\drivers %%i in (*.inf) do drvload "%%i"
wpeinit
if exist pxechamp-screen.exe start pxechamp-screen.exe
echo Connecting to PXEChamp ...
set n=0
:map
net use {{.Share}}{{if ne .Port "445"}} /tcpport:{{.Port}}{{end}} /user:pxechamp {{.Password}} >X:\share.txt 2>&1 && {{if .Unattended}}goto unattended{{else}}exit{{end}}
set /a n+=1
rem Without a card ipconfig has a title only, in any language: no colon
if %n% equ 3 ipconfig | find ":" >nul || goto fail
if %n% geq 30 goto fail
rem After error 53 Windows says the same for 30 seconds without a new try, unless its SMB client starts
rem again. Such a try takes 16 seconds, so it counts for five.
find " 53 " X:\share.txt >nul && (set /a n+=4& net stop workstation /y& net start workstation) >nul 2>&1 || ping -n 3 127.0.0.1 >nul
goto map
{{if .Unattended}}:unattended
cls
echo Unattended: open this page and pick this machine.
echo {{.Page}}
start /wait pxechamp-screen.exe ask
exit
{{end}}:fail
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
echo Add its driver in the web UI of PXEChamp, Images, Windows, and start this machine again.
echo More about it: the page Windows in the guide of PXEChamp.
