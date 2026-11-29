#Requires -Version 5.1
<#
.SYNOPSIS
  ccspeed 一键系统代理（WinINET）：让 Chrome/Edge 这类跟随系统代理的程序走本地
  SOCKS5 127.0.0.1:1081。

.DESCRIPTION
  只写当前用户注册表（HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings），
  不需要管理员；写完用 InternetSetOption 通知系统刷新。

  开启前会把原有代理设置备份到 %LOCALAPPDATA%\ccspeed\system-proxy-backup.json，
  -Off 时按备份还原（没有备份则只关闭开关）。

  适用边界：只对遵循 WinINET 系统代理的应用生效（Chrome / Edge / 部分国产浏览器）。
  Firefox、Telegram 等自带代理设置的应用要在各自设置里单配 SOCKS5；
  需要进程级/全局接管时用同目录的 sing-box TUN 方案（install.ps1）。

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File set-proxy.ps1
  powershell -ExecutionPolicy Bypass -File set-proxy.ps1 -Off
#>
param(
  [switch]$Off,
  [string]$SocksAddr = '127.0.0.1:1081'
)

$ErrorActionPreference = 'Stop'
$Key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$StateDir = Join-Path $env:LOCALAPPDATA 'ccspeed'
$Backup = Join-Path $StateDir 'system-proxy-backup.json'

# 37 = INTERNET_OPTION_REFRESH，39 = INTERNET_OPTION_SETTINGS_CHANGED
if (-not ('CcspeedWinInet' -as [type])) {
  Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class CcspeedWinInet {
  [DllImport("wininet.dll", SetLastError = true)]
  public static extern bool InternetSetOption(IntPtr hInternet, int dwOption, IntPtr lpBuffer, int dwBufferLength);
}
'@
}

function Update-SystemProxy {
  [void][CcspeedWinInet]::InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0)
  [void][CcspeedWinInet]::InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0)
}

$cur = Get-ItemProperty -Path $Key -ErrorAction SilentlyContinue
$curEnable = if ($null -ne $cur -and $null -ne $cur.ProxyEnable) { [int]$cur.ProxyEnable } else { 0 }
$curServer = if ($null -ne $cur -and $null -ne $cur.ProxyServer) { [string]$cur.ProxyServer } else { '' }

if ($Off) {
  if (Test-Path $Backup) {
    $b = Get-Content $Backup -Raw | ConvertFrom-Json
    Set-ItemProperty -Path $Key -Name ProxyEnable -Value ([int]$b.ProxyEnable) -Type DWord
    if ([string]$b.ProxyServer) {
      Set-ItemProperty -Path $Key -Name ProxyServer -Value ([string]$b.ProxyServer) -Type String
    } else {
      Remove-ItemProperty -Path $Key -Name ProxyServer -ErrorAction SilentlyContinue
    }
    Remove-Item $Backup -Force
    Write-Host "已还原开启前的系统代理（ProxyEnable=$($b.ProxyEnable) ProxyServer='$($b.ProxyServer)'）"
  } else {
    Set-ItemProperty -Path $Key -Name ProxyEnable -Value 0 -Type DWord
    Write-Host '没有找到备份文件，已直接关闭系统代理（ProxyEnable=0）'
  }
  Update-SystemProxy
  exit 0
}

New-Item -ItemType Directory -Force -Path $StateDir | Out-Null
@{ ProxyEnable = $curEnable; ProxyServer = $curServer } |
  ConvertTo-Json | Set-Content -Path $Backup -Encoding UTF8
Write-Host "原设置已备份到 $Backup"

# socks= 是 WinINET 的 SOCKS 键；只写 socks= 时所有协议的 URL 都交给它。
Set-ItemProperty -Path $Key -Name ProxyServer -Value "socks=$SocksAddr" -Type String
Set-ItemProperty -Path $Key -Name ProxyEnable -Value 1 -Type DWord
Update-SystemProxy

Write-Host "系统代理已指向 SOCKS5 $SocksAddr（WinINET 应用生效；Chrome/Edge 一般无需重启，未生效就重开浏览器）"
Write-Host '验证：浏览器打开 https://ifconfig.me/ip ，显示节点出口 IP 即成功'
Write-Host '撤销：powershell -ExecutionPolicy Bypass -File set-proxy.ps1 -Off'
