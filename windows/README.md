# ccspeed Windows 分应用代理（B 方案）

只让**名单里的进程**走 CC 加速器，其余进程直连。
TUN 由 [sing-box](https://github.com/SagerNet/sing-box) 建立，进程识别用它的
`process_name` / `process_path_regex` 规则（Windows 上走 `GetExtendedTcpTable` +
`QueryFullProcessImageNameW`）；出口是 ccspeed 的 SOCKS5 `127.0.0.1:1081`。

> CMP-456。A 方案（PAC + 各客户端填 SOCKS5）见 CMP-445/CMP-448 的报告与附件；
> 本目录是**进程级**补充，覆盖 A 方案够不着的 Discord / Steam / 游戏（TCP 部分）。

## 0. 两个脚本，先选对

| 需求 | 用哪个 | 要管理员吗 |
|---|---|---|
| 只想让浏览器（Chrome/Edge）走节点 | `set-proxy.ps1`：写 WinINET 系统代理 `socks=127.0.0.1:1081`，`-Off` 还原 | 否 |
| 让名单进程（游戏/Discord/Steam）走节点 | `install.ps1`：sing-box TUN + 进程规则 | 是 |

`set-proxy.ps1` 只管「跟随系统代理」的应用；Firefox / Telegram 有各自代理设置，
需要在应用里单独填 SOCKS5 `127.0.0.1:1081`（详见根 README 5a 节）。

## 1. 为什么是「全量进 TUN + 用户态按进程分流」

Windows 没有「TUN 级进程筛选」。sing-box 在 Windows 上把**全部**流量收进 TUN，
再用 `GetExtendedTcpTable` 反查每条连接的 PID → 进程名/路径，命中名单的去
`ccspeed` 出站，其余走 `direct`。这与 v2rayN / Clash Verge / mihomo 的做法同源。
（WFP callout 驱动能更早拦截，但要签名驱动，成本 15–25 人日，不在本方案内。）

## 2. 安装

前置：Windows 10/11 x64，**管理员 PowerShell**。

```powershell
# 1) 把 ccspeed-windows-amd64.exe 与本目录两个文件放到同一文件夹
# 2) 用管理员 PowerShell
cd <该文件夹>
powershell -ExecutionPolicy Bypass -File install.ps1
```

脚本会：

1. 拷 `ccspeed.exe` / `sing-box.exe` 到 `%LOCALAPPDATA%\ccspeed-b`
   （sing-box 未预置则从 GitHub releases 下 v1.14.6）
2. 生成 `<Root>\ccspeed.env` 凭据模板
3. 注册两个**开机自启、需要提权**的计划任务：
   `ccspeed-b-ccspeed`、`ccspeed-b-singbox`
4. 跑 `sing-box check` 校验配置后启动两者

**填凭据**（二选一，都不入库）：

- 编辑 `%LOCALAPPDATA%\ccspeed-b\ccspeed.env`，填 `CC_AUTH=` / `CC_COMM=`，然后
  `schtasks /End /TN ccspeed-b-ccspeed & schtasks /Run /TN ccspeed-b-ccspeed`
- 或保持 env 为空，启动后打开 <http://127.0.0.1:28981> 在 Web 控制台填
  （写同目录 `ccspeed.json`）

### 自检 / 卸载

```powershell
powershell -ExecutionPolicy Bypass -File install.ps1 -Verify       # 进程/监听/TUN/分流/出口
powershell -ExecutionPolicy Bypass -File install.ps1 -Uninstall    # 停服务删任务，保留文件
```

## 3. 改名单

编辑 `%LOCALAPPDATA%\ccspeed-b\sing-box.json` 的 `route.rules`，重启
`ccspeed-b-singbox` 生效（`-Verify` 会重跑）。规则是**自上而下首个匹配即生效**，
所以「`ccspeed.exe`/`sing-box.exe` 走直连」「内网 CIDR 走直连」必须排在名单之前
——否则 ccspeed 连自己节点会被自己兜住。

模板里给了四种写法：

| 写法 | 例 | 用途 |
|---|---|---|
| `process_name` | `["Discord.exe","Steam.exe"]` | 进程名精确匹配（不区分大小写） |
| `process_path` | `["C:\\Games\\A\\a.exe"]` | 绝对路径精确匹配 |
| `process_path_regex` | `["(?i).*\\\\SteamApps\\\\common\\\\.*"]` | 整个 Steam 库目录 |
| `ip_cidr` / `ip_is_private` | | 内网、Tailscale、局域网直连 |

`route.final` 决定默认去向。模板是 `direct`（只加速名单）——这就是「分应用」。

## 4. UDP 行为（重要，别当 TCP 一样用）

实测（beiling / Win11 26300 + sing-box 1.14.6，2026-11-29）：

| 项 | 结果 |
|---|---|
| TUN 收 UDP 包、识别 UDP 流所属进程 | ✅ 日志 `inbound/tun[tun-in]: inbound packet connection` + `router: found process path: ...\nslookup.exe` |
| UDP 规则命中 `ccspeed` 出站 | ✅ 规则生效，包送到 `outbound/socks[ccspeed]` |
| ccspeed 的 UDP 数据面 | ❌ **不可用**：SOCKS5 UDP ASSOCIATE 握手与 relay 地址返回正常，`sendto` 后 10s 无回包（CT103 上 1081/1084 复现，与 CMP-444 结论一致——CC 节点 UDP 转发未验证/已老化） |
| 同一 UDP 目标走 `direct` | ✅ STUN `stun.l.google.com:19302` / `stun.cloudflare.com:3478` 正常回包 |

**因此模板里每个名单规则都带 `"network": "tcp"`**：TCP 命中后走 `ccspeed`，
UDP 落到 `route.final: direct` 直连。不加这个限制的话，UDP 也会被送进
`ccspeed` 的 SOCKS UDP ASSOCIATE，然后 10s 超时（实测日志确认）。

对游戏/语音的影响：**TCP 部分（登录、商店、部分游戏流量）走加速；UDP 部分
（实时对战、语音、QUIC）走直连**。这是当前 CC 节点能力的硬限制，不是分流逻辑的问题。

DNS 不走 ccspeed：`dns.final = local-dns (223.5.5.5)` 直连解析，避免污染与超时。

## 5. 实测证据（beiling 100.64.0.3，Win11 26300 amd64）

产物：`ccspeed.exe` sha256 `bfd22c4d55f1c687d81663b228c6ebcab82391c05bc3592a94d2461bc22b724a`（本分支交叉编译，`GOOS=windows GOARCH=amd64`），
`sing-box.exe` v1.14.6 sha256 `FC8CCBF26EA9D351EC3D7484E6420427513ACA2B3D9520B5D68F23EFA2F7D419`（官方 release，`install.ps1` 内置同样校验）。

```
install.ps1 -Verify（同一脚本自检，beiling 实跑）
  ccspeed : RUNNING pid=10016   sing-box: RUNNING pid=8216
  LISTEN 127.0.0.1:1081 pid=10016
  adapter=tun0 ifIndex=27   default -> 172.19.0.2 ifIndex=27
  SOCKS5 出口 (期望值)  : 103.49.62.108
  curl.exe 经 TUN        : 103.49.62.108   → PASS 列表内进程走 ccspeed
  powershell.exe 经 TUN  : 122.191.133.80  → PASS 未列表进程走直连
  结论：基础链路 PASS

# 手工对照（同上，逐条 curl）
# 进程级分流：curl.exe 在名单里，powershell(.NET WebClient) 不在
A 直连 SOCKS5 出口（期望值）   curl --socks5h 127.0.0.1:1081 https://api.ipify.org → 103.49.62.108
B curl.exe 走 TUN              curl https://api.ipify.org                        → 103.49.62.108   ✅ 命中名单
C .NET WebClient 走 TUN        http://ifconfig.me/ip                             → 122.191.133.80  ✅ 直连
D sing-box 日志                router: found process path: C:\Windows\System32\nslookup.exe
                               inbound/tun[tun-in]: inbound connection to ...
                               outbound/socks[ccspeed]: ... / outbound/direct[direct]: ...
```

> A 与 B 同值、B ≠ C，说明「名单内→代理、名单外→直连」成立。
> `122.191.133.80` 是该机宽带出口；节点出口 `103.49.62.108`（香港）。

## 6. 限制与风险

| 项 | 说明 |
|---|---|
| 进程识别只对 **TCP** 可靠 | Windows `GetExtendedTcpTable` 查得到 TCP 连接归属；UDP 依赖 sing-box 的 UDP NAT 映射，实测能识别，但 ccspeed 侧没有 UDP 数据面（见 §4） |
| 需要管理员 | 建 TUN 适配器 + 计划任务 |
| 与其它 VPN 冲突 | 已有 VPN/Tailscale 时 `auto_route` 会抢默认路由。模板把 `100.64.0.0/10`（Tailscale）与内网段显式 `direct`，仍建议装前关掉别的全隧道 VPN |
| 未签名 | 与本仓其它 Windows 产物一致，SmartScreen 首次提示「仍要运行」（README §6） |
| 无凭据时 | ccspeed 退回内置 fallback 节点列表，该列表会随 CC 服务下线老化（已开 CMP-458） |
| 杀软 | TUN 适配器 + 未签名 exe 可能被拦；被拦时给 `%LOCALAPPDATA%\ccspeed-b` 加白名单 |
| IPv6 | 模板 `strategy: ipv4_only`，IPv6 不走隧道 |
| 单实例 | 两个计划任务 `MultipleInstances IgnoreNew`，重复启动不会起第二份 |

## 7. 与 Android 白名单的对应

Android 用 `VpnService.addAllowedApplication`（内核级 UID 白名单）；
Windows 这里是**用户态 PID→进程名**分流，语义等价但更靠上：
Android 未选应用**完全不进** TUN；Windows 所有流量都进 TUN 再从 `direct` 出去，
所以「未选应用」的流量多绕一跳本地栈（实测无感，但理论上多一次拷贝）。
