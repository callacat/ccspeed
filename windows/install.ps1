#Requires -Version 5.1
<#
.SYNOPSIS
  ccspeed Windows 分应用代理（B 方案：TUN + 进程级分流）安装/卸载/自检。

.DESCRIPTION
  落两个开机自启的计划任务：
    ccspeed-b-ccspeed  —— SOCKS5 上游，监听 127.0.0.1:1081
    ccspeed-b-singbox  —— TUN 入站 + 进程规则，把名单内进程的 TCP 送进 ccspeed

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File install.ps1
  powershell -ExecutionPolicy Bypass -File install.ps1 -Verify
  powershell -ExecutionPolicy Bypass -File install.ps1 -Uninstall
#>
param(
  [switch]$Uninstall,
  [switch]$Verify,
  [string]$Root = (Join-Path $env:LOCALAPPDATA 'ccspeed-b'),
  [string]$SingBoxVersion = '1.14.6'
)

$ErrorActionPreference = 'Stop'
$TASK_CC  = 'ccspeed-b-ccspeed'
$TASK_SB  = 'ccspeed-b-singbox'
# v1.14.6 windows-amd64 官方 release 的 sing-box.exe sha256；换版本时同步改。
$SingBoxSHA256 = 'FC8CCBF26EA9D351EC3D7484E6420427513ACA2B3D9520B5D68F23EFA2F7D419'

function Assert-Admin {
  $id = [Security.Principal.WindowsIdentity]::GetCurrent()
  if (-not (New-Object Security.Principal.WindowsPrincipal $id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw '需要管理员权限：右键 PowerShell →「以管理员身份运行」后重跑。TUN 适配器与计划任务都必须提权。'
  }
}

function Get-SingBox {
  $dir = Join-Path $Root 'sing-box'
  $exe = Join-Path $dir 'sing-box.exe'
  if (Test-Path $exe) { return $exe }
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $zip = Join-Path $env:TEMP "sing-box-$SingBoxVersion-windows-amd64.zip"
  $url = "https://github.com/SagerNet/sing-box/releases/download/v$SingBoxVersion/sing-box-$SingBoxVersion-windows-amd64.zip"
  Write-Host "下载 sing-box v$SingBoxVersion ..."
  # Invoke-WebRequest 在部分网络下卡 TLS，用 curl.exe（Win10+ 自带）
  & curl.exe -fL --retry 3 -o $zip $url
  if ($LASTEXITCODE -ne 0) { throw "下载失败：$url" }
  Expand-Archive -Path $zip -DestinationPath $dir -Force
  $inner = Get-ChildItem $dir -Directory -Filter "sing-box-$SingBoxVersion-windows-amd64" | Select-Object -First 1
  if ($inner) {
    Copy-Item (Join-Path $inner.FullName 'sing-box.exe') $exe -Force
    Copy-Item (Join-Path $inner.FullName 'libcronet.dll') $dir -Force -ErrorAction SilentlyContinue
  }
  Remove-Item $zip -Force -ErrorAction SilentlyContinue
  if (-not (Test-Path $exe)) { throw "解压后找不到 sing-box.exe：$dir" }
  $got = (Get-FileHash $exe -Algorithm SHA256).Hash
  if ($got -ne $SingBoxSHA256) { throw "sing-box.exe 哈希不符（期望 $SingBoxSHA256，实得 $got），可能下载被篡改或版本不匹配" }
  return $exe
}

function Write-CredEnv {
  # 凭据从 <Root>\ccspeed.env（KEY=VALUE）读取，转成启动脚本里的环境变量。
  # Web 控制台（http://127.0.0.1:28981）也写同一个 exe 旁边的 ccspeed.json，两处任选其一。
  $envFile = Join-Path $Root 'ccspeed.env'
  if (-not (Test-Path $envFile)) {
    @(
      'CC_AUTH=',
      'CC_COMM='
    ) | Set-Content $envFile -Encoding ASCII
    Write-Host "已生成凭据模板：$envFile"
    Write-Host '  请填入 CC_AUTH / CC_COMM（或启动后用 Web 控制台 http://127.0.0.1:28981 填写）'
  }
  $kv = @{}
  foreach ($line in [IO.File]::ReadAllLines($envFile)) {
    $m = [regex]::Match($line, '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$')
    if ($m.Success) { $kv[$m.Groups[1].Value] = $m.Groups[2].Value.Trim() }
  }
  return $kv
}

function Install-All {
  Assert-Admin
  New-Item -ItemType Directory -Force -Path $Root | Out-Null

  $cc = Join-Path $Root 'ccspeed.exe'
  if (-not (Test-Path $cc)) {
    $src = Join-Path $PSScriptRoot 'ccspeed-windows-amd64.exe'
    if (Test-Path $src) { Copy-Item $src $cc -Force }
    else { throw "缺少 ccspeed.exe：把 ccspeed-windows-amd64.exe 放到 $Root 或本脚本同目录。" }
  }

  $sb = Get-SingBox
  $cfg = Join-Path $Root 'sing-box.json'
  $srcCfg = Join-Path $PSScriptRoot 'sing-box.json'
  if ((Resolve-Path $srcCfg).Path -ne (Join-Path (Resolve-Path $Root).Path 'sing-box.json')) {
    Copy-Item $srcCfg $cfg -Force
  } elseif (-not (Test-Path $cfg)) {
    throw "缺少 sing-box.json：$cfg"
  }

  # 配置自检：写错规则就地报错，不要等到开机静默失败
  & $sb check -c $cfg
  if ($LASTEXITCODE -ne 0) { throw "sing-box 配置校验失败：$cfg" }

  $kv = Write-CredEnv

  # 启动脚本（ASCII 无 BOM，避免 PowerShell 5.1 把 BOM 当命令）
  $runCc = Join-Path $Root 'run-ccspeed.ps1'
  @(
    ('$env:CC_AUTH = "' + $kv['CC_AUTH'] + '"'),
    ('$env:CC_COMM = "' + $kv['CC_COMM'] + '"'),
    ('& "' + $cc + '" -listen 127.0.0.1:1081 -web 127.0.0.1:28981 -quiet=false')
  ) | Set-Content $runCc -Encoding ASCII

  $runSb = Join-Path $Root 'run-singbox.ps1'
  @(
    ('$out = "' + $Root + '\sing-box.out.log"'),
    ('$err = "' + $Root + '\sing-box.err.log"'),
    ('& "' + $sb + '" run -c "' + $cfg + '" *>> $out 2>> $err')
  ) | Set-Content $runSb -Encoding ASCII

  $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
    -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew `
    -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)

  # RunLevel Highest：TUN 适配器创建需要提权
  Register-ScheduledTask -TaskName $TASK_CC -Force -RunLevel Highest -Settings $settings `
    -Action (New-ScheduledTaskAction -Execute 'powershell.exe' `
      -Argument ('-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File "' + $runCc + '"')) | Out-Null
  Register-ScheduledTask -TaskName $TASK_SB -Force -RunLevel Highest -Settings $settings `
    -Action (New-ScheduledTaskAction -Execute 'powershell.exe' `
      -Argument ('-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File "' + $runSb + '"')) | Out-Null

  schtasks /Run /TN $TASK_CC  | Out-Null
  Start-Sleep -Seconds 8   # 等 ccspeed 从 API 拉节点并测速
  schtasks /Run /TN $TASK_SB  | Out-Null
  Start-Sleep -Seconds 5

  Write-Host ''
  Write-Host "已安装到 $Root"
  Write-Host '  编辑名单：改 sing-box.json 的 route.rules，然后重启两个计划任务'
  Write-Host '  自检：    powershell -ExecutionPolicy Bypass -File install.ps1 -Verify'
  Write-Host '  卸载：    powershell -ExecutionPolicy Bypass -File install.ps1 -Uninstall'
}

function Uninstall-All {
  Assert-Admin
  foreach ($t in $TASK_CC, $TASK_SB) {
    schtasks /End /TN $t 2>$null | Out-Null
    schtasks /Delete /TN $t /F 2>$null | Out-Null
  }
  Get-Process sing-box, ccspeed -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep -Seconds 1
  Write-Host "已停止并删除计划任务（$Root 下文件保留）"
  Get-NetAdapter | Where-Object { $_.Name -match '^(tun0|sing-box)' } | Select-Object Name, Status | Format-Table -AutoSize
}

function Invoke-Verify {
  $cc = Join-Path $Root 'ccspeed.exe'
  $ok = $true
  Write-Host '=== 1. 进程 ==='
  $pCc = Get-Process ccspeed -ErrorAction SilentlyContinue
  $pSb = Get-Process sing-box -ErrorAction SilentlyContinue
  Write-Host ("  ccspeed : " + $(if ($pCc) { "RUNNING pid=$($pCc.Id)" } else { 'NOT RUNNING'; $ok = $false }))
  Write-Host ("  sing-box: " + $(if ($pSb) { "RUNNING pid=$($pSb.Id)" } else { 'NOT RUNNING'; $ok = $false }))

  Write-Host '=== 2. 监听 127.0.0.1:1081 ==='
  $l = Get-NetTCPConnection -LocalPort 1081 -State Listen -ErrorAction SilentlyContinue
  if ($l) { Write-Host "  LISTENING pid=$($l[0].OwningProcess)" } else { Write-Host '  NOT LISTENING'; $ok = $false }

  Write-Host '=== 3. TUN 适配器与默认路由 ==='
  $tun = Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.Name -match '^(tun0|sing-box)' -and $_.Status -eq 'Up' }
  if ($tun) { Write-Host "  adapter=$($tun.Name) ifIndex=$($tun.ifIndex)" } else { Write-Host '  TUN adapter MISSING'; $ok = $false }
  $def = Get-NetRoute -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Sort-Object RouteMetric, InterfaceMetric | Select-Object -First 1
  if ($def) { Write-Host "  default -> $($def.NextHop) ifIndex=$($def.ifIndex)" }

  Write-Host '=== 4. 出口 IP：列表内进程 vs 未列表进程 ==='
  # 判据依赖「curl.exe 在名单里、powershell.exe 不在」。用户改过名单就可能不成立，先看模板实际内容。
  $cfgPath = Join-Path $Root 'sing-box.json'
  $cfgObj = Get-Content $cfgPath -Raw | ConvertFrom-Json
  $curlListed = [bool]($cfgObj.route.rules | Where-Object { $_.process_name -contains 'curl.exe' -and $_.outbound -eq 'ccspeed' })
  if (-not $curlListed) { Write-Host '  (名单里没有 curl.exe → 跳过第 4 项的分流判据，只报 SOCKS5 出口)' }

  # 出口查询用 http://ifconfig.me/ip：部分内网/运营商对 HTTPS 直连重置，HTTP 才稳（CMP-445 实测）。
  # SOCKS5 首连偶发空返回（节点首包慢），重试 3 次再判 FAIL。
  $directProxy = ''
  foreach ($i in 1..3) {
    $directProxy = (& curl.exe -s -m 25 -x socks5h://127.0.0.1:1081 http://ifconfig.me/ip 2>$null) -join ''
    if ($directProxy) { break }
    Start-Sleep -Seconds 2
  }
  Write-Host "  SOCKS5 出口 (期望值)  : $directProxy"
  if (-not $directProxy) { Write-Host '  → FAIL SOCKS5 出口取不到（节点不可达？查 ccspeed 日志）'; $ok = $false; return }

  if ($curlListed) {
    $viaTun = (& curl.exe -s -m 25 http://ifconfig.me/ip 2>$null) -join ''
    Write-Host "  curl.exe 经 TUN        : $viaTun"
    if ($viaTun -and $viaTun -eq $directProxy) { Write-Host '  → PASS 列表内进程走 ccspeed' }
    else { Write-Host '  → FAIL 列表内进程未走 ccspeed'; $ok = $false }
  }

  # 未列表进程：用 .NET（进程名 powershell.exe）直取
  $plain = ''
  foreach ($u in 'http://ifconfig.me/ip', 'http://icanhazip.com') {
    try {
      $wc = New-Object System.Net.WebClient
      $wc.Proxy = $null
      $plain = $wc.DownloadString($u).Trim()
      if ($plain) { break }
    } catch { $plain = '' }
  }
  Write-Host "  powershell.exe 经 TUN  : $plain"
  if ($plain -and $plain -ne $directProxy) { Write-Host '  → PASS 未列表进程走直连' }
  elseif ($plain) { Write-Host '  → WARN 未列表进程出口与代理相同（本机直连与代理同 IP 时属正常）' }
  else { Write-Host '  → WARN 取不到直连出口（该机 HTTP 直连也不通，需人工确认）' }

  Write-Host '=== 5. UDP ==='
  Write-Host '  ccspeed 的 UDP 网关未验证可用（CMP-444），UDP 一律由 direct 出站，见 README「UDP 行为」。'

  Write-Host ''
  if ($ok) { Write-Host '结论：基础链路 PASS' } else { Write-Host '结论：存在 FAIL 项，检查上面输出与日志'; exit 1 }
}

if ($Uninstall) { Uninstall-All }
elseif ($Verify) { Invoke-Verify }
else { Install-All }
