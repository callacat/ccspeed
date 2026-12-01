# Changelog

本项目的重要变更记录于此。格式基于
[Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循
[SemVer](https://semver.org/lang/zh-CN/)。

变更范围 = 上一个 tag 到本 tag 之间的提交。发版前必须先在本文件写好对应小节并提交，
再打 tag（流程见 `AGENTS.md`「发版」）。裸版本号不带 `v`，与 tag 名 `v1.0.16` 对应。

## [Unreleased]

## [1.0.22] - 2026-12-01

### Changed
- **主界面 4 处 UI 微调**（CMP-510）：缩小占用过大的元素、放大不好点的入口。
  连接/停止大圆开关 176→120dp、字号 22→18sp、圆角 88→60dp；地区横选卡
  92×104→76×88dp、内边距 12→8dp、旗帜 24→20sp、内部间距收紧；版本号入口
  14→17sp、内边距 8/4→12/6dp；主题/外观入口 12→15sp、上下内边距 8→12dp。
  两个文字入口均补 `minHeight=48dp` 保证触摸高度。其余控件与逻辑零改动。
- **仅端口看门狗降耗电**（东哥实测：白名单后不再断，但掉电明显）：
  闹钟从 `ELAPSED_REALTIME_WAKEUP` 改为 `ELAPSED_REALTIME`（**非唤醒**，不打断 Doze），
  间隔 10min → 30min。看门狗只是兜底，主力是「前台服务 + 白名单」，没必要频繁唤醒 CPU。
  代价：内核被系统收掉后，恢复时间从分钟级变成 30 分钟级（Doze 期间可能更久）。

### Added
- **Android 仅端口模式保活**（CMP-495）：仅端口模式的内核是 App 主进程的
  ProcessBuilder 子进程，ColorOS 收掉主进程时内核跟着掉（东哥实测「切后台一会儿
  内核就掉」）。补两件事：① `AlarmManager` 看门狗（`PortKeepaliveReceiver`），
  `setExactAndAllowWhileIdle` 每 10 分钟检查 `CcspeedRuntime.running`，掉了且模式
  仍是仅端口就重新拉起内核（不依赖 App 主进程存活），用户主动停止/切回 VPN 时
  同步取消闹钟；开机自启走 `BOOT_COMPLETED`。② 首次切到仅端口模式时的一次性引导：
  电池优化白名单（复用 CMP-434 的 `ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`）+
  「多任务界面下拉锁定 App」文字提示（ColorOS 专属），prefs 标记只弹一次。
  force-stop 会清掉挂起闹钟（系统行为），重新打开 App 时 `onResume` 补挂。
  VPN 模式逻辑零改动；AVD 硬门同步补「引导框只出现一次、点『以后再说』关闭」步骤。
- **Android 仅端口模式**（CMP-494）：新增模式开关，开启后只起 Go 内核监听
  `0.0.0.0:1081`（前台服务保活，普通 Service 不是 VpnService），不建 TUN、不接管本机流量，
  页面显示本机局域网可连地址（枚举私有网段 IPv4，不显示 127.0.0.1）；首页常驻风险提示，
  首次开启弹确认框（无鉴权 SOCKS5 暴露整个局域网）。模式存 SharedPreferences，默认仍是
  **VPN 模式**，老用户行为不变；切模式时先停旧服务/内核再起新的（内核换监听地址必须重启）。
  CI 的 AVD 验收新增 `android/port-only-verify.sh` 硬门：`0.0.0.0:0439` 监听、无
  tun0、PortOnlyService 前台、页面显示局域网地址、HOME+`am kill` 后仍监听、停止后释放，
  并覆盖「切回 VPN 后内核回到 127.0.0.1:1081、tun0 接管」的回归。

## [1.0.21] - 2026-11-30

### Fixed
- **检查更新在未连 VPN 时永远失败**：`fetchUpdate()` 只拉核心
  `http://127.0.0.1:28981/api/update`，而核心由 `CcspeedVpnService` 启动——用户没连 VPN
  时核心根本没跑，10 次重试（20s）全部失败后放弃，界面永远不显示新版本（实测装了 round341
  和 1.0.19 都看不到 1.0.20）。改为核心不可达时**直连 GitHub Release API**
  （`HttpURLConnection` + `User-Agent`，4s/8s 超时），并补了 Kotlin 版 `cmpVersion`
  逐段数字比较。

### Added
- **点击版本号手动检查更新**：无更新时点版本号触发一次重查（只重试 2 次，约 4s，
  避免用户干等 20s）；检查中显示「检查中…」，两次都失败显示「检查失败，点击重试」。
- **版本号字号 12sp → 14sp**，加 `selectableItemBackground` 点击反馈与 8dp 内边距。

## [1.0.20] - 2026-11-30

### Changed
- **分应用列表显示包名**：同名应用（如「抖音」国内版/国际版、双开应用）只显示 label 无法
  分辨——改为名称一行 + 包名小字一行（`RelativeSizeSpan(0.78f)` +
  `colorOnSurfaceVariant`），搜索仍同时匹配名称与包名。实现抄自 ourplay-cli `2dc79ee`。

### Added
- **连接与界面动效**（对齐 ourplay-cli 的手感，全部纯 `ObjectAnimator`/`ValueAnimator`，
  无新依赖）：
  - 连接后按钮呼吸脉冲：1.0↔1.05 往复，900ms，断开自动归位
  - 状态圆点颜色过渡 200ms（绿/黄/灰不再硬切）
  - 延迟数字滚动计数 400ms（每 5s 刷新不再硬跳；丢包/地区是字符串不滚动）
  - 地区卡片选中态缩放 150ms（选中 1.03 / 未选 1.0）
  - 控制台 / 分应用页面切换淡入淡出（`overridePendingTransition`）

### Fixed
- **线路切换弹层下滑误收**：弹层用系统 `ListView`（不是 `NestedScrollingChild`），
  `BottomSheetBehavior` 收不到滚动事件，把任意下滑都解释成「收起弹层」——用户想把列表
  往回滚时整个弹层被关掉。修法：`setOnShowListener` 里把 `behavior.isDraggable` 置 false。
- **VPN 被其他应用顶掉后界面卡死**：`ACTION_VPN_REVOKED` 广播只在 `MainActivity` 前台
  （receiver 已注册）时能收到；其他 VPN 顶掉 ccspeed 或系统回收常发生在后台，广播丢失后
  `wantVpn` 永久为 `true`，界面显示「未连接 + 断开按钮」，点断开又被告知未连接，进退两难。
  改为 `onResume` 时以 `runningFlow` 实际值校正：点了连接但超过 `START_GRACE_MS`（5s）
  仍未跑起来，就认定意图失效并清 `wantVpn`；两个广播分支（CONFLICT / REVOKED）也统一
  走 `renderRunning()`，不再手动拼状态文案。
- **Android 主界面状态与按钮不同步**：点「连接」后按钮已变「断开」，但状态卡片仍显示
  「未连接 / 点击下方按钮开始加速」——因为 `onStartClicked()` 只刷按钮不刷状态，且按钮用
  `wantVpn || running`、状态只用 `running` 两套口径。改为三态渲染（已连接 / 连接中 /
  未连接）：`wantVpn` 为真但 VPN 未起来（等授权、启动中）时显示「连接中 · 正在建立连接…」
  且标题用主色；授权被拒时同样回到一致状态。按钮与状态自此共用 `wantVpn || running` 口径。

### Added
- **上游 SOCKS5 模式**（`-upstream` / `CC_UPSTREAM`）：配置后不走 CC 节点与私有协议，
  全部 TCP 原样交给上游 SOCKS5（域名 ATYP=domain 由上游解析），支持
  `[socks5://][user:pass@]host:port` 与 RFC 1929 用户名口令认证；UDP ASSOCIATE 回
  `0x07`。用于把 ccspeed 全平台客户端接到 `ourplay-gw` 等自建网关
  （`fallback.go` 的 `dialSocks5` 泛化为 `dialSocks5Auth` + `handleViaProxy`）。
- 上游配置持久化：`ccspeed.json` 的 `upstream` 字段（Android 壳只传
  `-listen/-web`，写文件即生效，不必改 Kotlin）、`POST /api/config` 可写、
  `GET /api/config` 返回 `upstream_set`；upstream 模式跳过节点测速
  （`pickFastest` 短路，启动不再等 12 个 CC 节点逐个超时）。
- 控制台「凭据 / 控制台端口」卡片加上游 SOCKS5 输入框（回显 + 保存到
  `ccspeed.json` 的 `upstream`），手机/桌面都在网页里直接配置，不必改命令行。
- 检查更新（CMP-477）：`GET /api/update` 服务端拉 GitHub Release API
  （`/releases/latest`，带 `User-Agent`，3s 超时、失败静默、成功结果缓存
  6 小时、限流保护，失败不缓存以便下次重试），`tag_name` 去掉 `v` 后按 `x.y.z` 数字逐段比较，跳转 `html_url`；
  控制台 header 显示当前版本，有新版本时显示
  `v旧 → v新`，新版本号蓝色可点、新标签页打开下载地址（拉取失败时如实标注「未能获取最新版本」，
  不误报「已是最新」）；APK 首页版本号每次进入前台查一次
  （核心未就绪时自动重试至多 20s），有新版本时同样显示并可点（`Intent.ACTION_VIEW`）。
- 分应用代理页搜索框（CMP-477）：按应用名 / 包名不区分大小写过滤，过滤重建列表时从
  `PerAppConfig` 回读选中集合保住勾选，清空搜索恢复全量。
- Android 主界面**加速面板三格指标**（CMP-489）：延迟 / 丢包 / 出口地区，跟随 `/api/status`
  每 5s 刷新；延迟与地区取核心已有字段，丢包率由核心后台每 10s 对当前节点做 5 次 TCP 握手
  统计（`GET /api/status` 新增 `loss_pct`，-1 = 未测/过期/节点已切换），一律实测；
  未连接、接口失败、节点未选定或线路整体不可用（丢包 100%）时显示 `—`，不编数字。
- Android 主界面**「切换线路」入口**（CMP-489）：右上角按钮弹出 Material 3 BottomSheet，
  复用 `/api/nodes` 列表与 `/api/select` 切换；当前节点带「（当前）」标注，点选后立即刷新
  三格指标，不必再开 Web 控制台。未引入新依赖（ListView + SimpleAdapter）。
- Android 主界面**地区横选**（CMP-489）：`加速地区` 横向滚动卡片（国旗/地区名/延迟）+ 分页点，
  分组来自 `/api/nodes` 的 group，点选即切；`POST /api/select` 新增 `{"group":"日本"}` 入参，
  在该地区内用 `pickFastest` 并发测速选最快节点。当前地区高亮，切换后 5s 内三格指标同步变化；
  节点列表缓存到 SharedPreferences，冷启动未连接时也能先显示地区卡片。
- Android **会话时长 + 流量**（CMP-489）：连接后每秒刷新「`00:12:34 · ↑ 1.2 MB ↓ 8.4 MB`」；
  核心新增 `GET /api/stats`（连接数 / 上下行字节 / 运行时长，TCP 全链路 + UDP 载荷计数），
  取不到时显示 `—`，断开后归零。
- Android **状态圆点**（CMP-489）：主界面状态标题前置圆点，绿=已连接 / 黄=连接中 / 灰=未连接。
- Android **外观切换**（CMP-489）：浅色 / 深色 / 跟随系统三选（`Appearance` 持久化到
  SharedPreferences，`CcspeedApp` 启动时应用），选中后即时重建 Activity，重启 App 仍生效；
  控制台 WebView 打开时按该选择同步 `data-theme`，与 Web 控制台主题变量保持一致。

### Changed
- Android 内核构建注入版本号（此前恒为 `dev`），`/api/update` 的 `current` 与 APK `versionName`
  同源，避免 App 永远提示有新版本。

## [1.0.18] - 2026-11-29

### Added
- Windows GUI 版**系统托盘**（`tray_windows.go`，纯 Win32 / 标准库 `syscall`，零 cgo）：
  通知区图标 + 右键菜单「打开控制台 / 复制 SOCKS5 地址 / 退出」，左键双击打开控制台；
  「退出」摘托盘、关 SOCKS5 监听并结束进程（无窗口版唯一的关闭入口）。图标内嵌
  `assets/ccspeed.ico`；只在不带控制台的进程里启用，控制台版不起托盘。

### Changed
- CI 新增 `windows-smoke` job（windows-latest）：起 gui 版 → 跨进程找到托盘窗口 →
  发 `WM_COMMAND` 走「复制 SOCKS5 / 退出」→ 断言进程退出与端口释放；
  console 版断言不起托盘。`release` 依赖该 job。
- README 5b 补托盘菜单说明与「GUI 版怎么关」的入口。

## [1.0.17] - 2026-11-29

### Added
- Windows 无控制台版 `ccspeed-windows-amd64-gui.exe`（`-ldflags -H=windowsgui`）：
  双击不弹 CMD 窗口，启动后自动打开 Web 控制台；控制台版继续随 Release 提供用于排错。
- `windows/set-proxy.ps1`：一键设置 / 还原 WinINET 系统代理（`socks=127.0.0.1:1081`），
  给 Chrome/Edge 等跟随系统代理的应用用；`-Off` 按备份还原。
- `-fallback-proxy` / `CC_FALLBACK_PROXY` 与 `-fallback-domains`：CC 链路对
  `www.google.com`、`www.youtube.com` 等域名做 SNI/Host 拦截（解析到真实 IP 也被重置），
  这些域名可改走本地 SOCKS5 上游；未配置时行为不变。
- `-dns` / `CC_DNS`：可信本地 DNS，隧道解析失败时兜底。

### Changed
- Windows 打开浏览器改用 `rundll32 url.dll,FileProtocolHandler`，不再 `cmd /c start`
  闪一下控制台窗口。
- README 增补「Windows 上 exe 在跑但浏览器没走代理」的根因与决策树
  （SOCKS5 ≠ 系统代理；Chrome 启动参数 / set-proxy.ps1 / TUN 三档路径），
  并说明 Firefox、Telegram 等需在应用内单独配 SOCKS5。
- `GET /api/latency?addr=`：单点测速接口，只探测不改选中态（复用 `probeLatency`）。
- 控制台节点行「测速」按钮与延迟显示（`xx ms` / 超时 / 失败，结果自带缓存）。
- 控制台暗/亮主题切换：CSS 变量拆成两套，选择存 `localStorage`，首屏前置应用防闪白。
- 展开一个节点分组不再把同排其他分组拉成等高（`.groups { align-items:start }`）。
- README 增补「如何获取 API 凭据」：从 `CCGame.log` 取 `refresh_token` / `comm`，
  先换 `access_token` 再填控制台；并更正「无凭据启动即退出」的旧说明（实际回退内置节点）。
- CI 新增 `changelog` 门禁：改动行为面源码（Go 核心 / Android）必须同提交更新本文件，
  确属无需记录时在 commit message 加 `[skip-changelog]` 显式豁免。

### Fixed
- 域名解析改为优先经节点隧道（`resolveIPv4ViaTunnel`）：本地 DNS 被污染时
  （CT103 上 223.5.5.5 把 `www.google.com` 答成 Facebook IP）仍能拿到真实 A 记录；
  结果按 TTL 缓存，隧道失败时回退可信本地 DNS / 公共 DNS。
- `publicResolvers` 顺序：223.5.5.5 提到最前，1.1.1.1/8.8.8.8 后置（国内 TCP 53 被 reset，
  先试只会白等超时）。

## [1.0.16] - 2026-11-29

### Added
- 通用版：内置 12 个逐个实测过出口 IP 的公开节点，零凭据开箱可用
  （`secrets.go` 的 `fallbackNodes`、`udp.go` 的 `udpNodes`）。
- 用户自建订阅：`-nodes-url` 启动参数 / 控制台 `nodes_url` 配置，支持
  `["ip:port"]` 与 `[{"addr":"ip:port","name":"..."}]` 两种 JSON。
- `/api/status` 增加 `cred_state`（none/ok/invalid）、`cred_error`、`nodes_source`
  （builtin/subscription/api），凭据是否有效不再靠猜。

### Changed
- 节点来源优先级：用户订阅 > API（需凭据）> 内置节点。
- 内置节点按 name 关键字映射地区名显示。

### Fixed
- 凭据失效 / 上游返回 401 时回退内置节点并标记 `cred_state=invalid`，
  不再直接「api returned no nodes」退出。
- `POST /api/config` 的 `nodes_url` 用指针区分「未传」与「传空=清除订阅」。
- 控制台绑定收尾：修复 1.0.15 未清除的兼容分支，回环地址不再被改绑。

### Removed
- 移除 Web 控制台把 `127.0.0.1` 自动改写为 `0.0.0.0` 的兼容逻辑
  （1.0.6 / 1.0.8 为 AVD 浏览器访问引入），控制台只绑回环。

## [1.0.15] - 2026-11-29

### Changed
- 忽略 AVD 验收截图产物；修正 `android/.gitignore` 被拼行的 `screenshots` 规则。

### Fixed
- 控制台状态区在手机宽度下改单列，长值不再逐字符断行。
- 控制台状态区 / 节点信息 / 展开区被轮询刷新时自动收起。
- 系统撤销 VPN 授权（`onRevoke`）后主界面自动回到「未连接」。
- 控制台只绑回环（补正 1.0.6 / 1.0.8 的 0.0.0.0 绑定）。

## [1.0.14] - 2026-11-29

### Added
- Android：Material 3 主界面 + 控制台返回栏（CMP-446）。
- Android：分应用代理白名单，含应用选择页与持久化，走
  `VpnService.addAllowedApplication`（CMP-447）。
- Android：ColorOS 后台保活引导 + `onTaskRemoved` 保活，电池白名单引导移到
  VPN 启动之后（CMP-450）。
- Windows：分应用代理 B 方案 —— sing-box TUN + 进程级分流，见
  `windows/README.md`（CMP-456）。
- CI：调试构建版本号单源（versionName / versionCode / APK 文件名 / 首页同源，
  CMP-457）；固定 debug keystore + CI 注入递增 `versionCode`（CMP-441）；
  AVD 核心探针升硬门并增加「经 SOCKS5 从外部服务取真实出口 IP」判据（CMP-442）。
- `AGENTS.md` 落地分支纪律：卡 done 的定义包含「代码在 main 上」。

### Changed
- DNS 改走节点 TCP 隧道（节点 UDP 转发不可用），`minSdk` 提到 33。
- release job 复用 emulator 已验证的同一 APK，避免发布过期 jniLibs。
- 控制台截图探针移到停止段之前，并加 `--tries=1` 避免 CI 空耗。

### Deprecated
- CC 节点 UDP 转发路径：实测不可用（CMP-444），DNS 改走 TCP 隧道；
  非 53 端口 UDP 仅保留尽力而为，不再作为可靠通道。

### Fixed
- 修复白名单模式与 `addDisallowedApplication` 混用、`IpPrefix` 编译错误。
- 停止操作改为同步 teardown（native 进程 / TUN / 端口）。
- App 自身排除出 VPN，并排除 LAN/CGNAT 路由。
- 替换已失效的内置回退节点。
- 出口门给 75 秒建链窗口，节点不可达时显式 SKIP 而不是假绿。

### Removed
- 移除 Android `protectSocket` 跨进程 fd IPC（SCM_RIGHTS）死代码，
  改由 VpnService 自身排除 + 路由排除实现同等效果。

## [1.0.13] - 2026-11-26

### Fixed
- Android：新增 `network_security_config`，允许 localhost 明文流量。

## [1.0.12] - 2026-11-25

### Fixed
- Android：`ConsoleActivity` WebView 错误处理，失败时回退 `10.0.2.2`。

## [1.0.11] - 2026-11-25

### Fixed
- Android：允许内嵌 WebView 使用明文 HTTP。

## [1.0.10] - 2026-11-25

### Added
- Android：控制台始终使用内嵌 WebView 打开。

## [1.0.9] - 2026-11-25

### Fixed
- Android：`MainActivity` 改用 AppCompat 主题。

## [1.0.8] - 2026-11-25

### Added
- 控制台状态区移动端适配。

### Fixed
- `udp.go`：UDP 中继补上 XOR 编解码（CMP-427）。
- Android：用 `VpnService.protect(Socket)` 直接保护 ADB socket（CMP-425）。
- Android：按钮文案随运行状态同步（CMP-426）。
- Web 控制台在指定 `127.0.0.1` 时绑定 `0.0.0.0`，供模拟器浏览器访问
  （该行为已在 1.0.15/1.0.16 回退为只绑回环）。

## [1.0.7] - 2026-11-24

### Fixed
- Android 14 崩溃：广播接收器显式 `RECEIVER_NOT_EXPORTED`；`versionCode` 递增。

## [1.0.6] - 2026-11-24

### Fixed
- 按钮切换文案；版本号显示去重 `v` 前缀。
- Web 绑定 `0.0.0.0` 以便 VPN 内部访问（后于 1.0.15 回退）。

## [1.0.5] - 2026-11-24

### Changed
- 更新 `android/.../jniLibs` 二进制（带 `-version` 标志，对应 v1.0.4）。

## [1.0.4] - 2026-11-23

### Fixed
- Android 14 `SecurityException`（`MainActivity.kt:42`）。

## [1.0.3] - 2026-11-23

### Added
- 无凭据模式：内置 fallback 节点列表。
- Android：`ProcessBuilder.start` 加 `runCatching`、VPN 冲突检测、
  崩溃日志展示、内核版本展示。

### Fixed
- 一批 Kotlin 编译错误（`BuildConfig` 生成、`Nullable` 依赖、`filesDir`、
  导入与继承关系）。
- `avd-verify.sh` 的 `head -1` bug、APK 路径容错、端口等待重试与失败诊断。
- CI workflow 语法与触发条件修复（`github.sha` 截断、特殊字符、gofmt 非阻断）。

## [1.0.2] - 2026-11-22

### Added
- Android 薄壳 APK：`VpnService` + 内嵌 `ccspeed-linux-<abi>` +
  hev-socks5-tunnel 转译层。
- 文档：说明 API 路径必须自带 `CC_AUTH`/`CC_COMM`，以及零凭据可用路径。

### Fixed
- Android 三个编译错误。
- CI 账号 artifact 配额打满：APK 改走 Release 附件。

## [1.0.1] - 2026-11-21

### Fixed
- `-web` 端口超出范围时给出可读提示，兼容 `:port` 与 `host:port` 两种形态。

## [1.0.0] - 2026-11-21

### Added
- 首个发布：Go 单包零第三方依赖的 SOCKS5 客户端 + 内嵌 Web 控制台
  （节点 API 拉取与测速、SOCKS5 用户名口令、日志、三平台交叉编译）。

[v1.0.18]: https://github.com/callacat/ccspeed/compare/v1.0.17...v1.0.18
[v1.0.17]: https://github.com/callacat/ccspeed/compare/v1.0.16...v1.0.17
[v1.0.16]: https://github.com/callacat/ccspeed/compare/v1.0.15...v1.0.16
[v1.0.15]: https://github.com/callacat/ccspeed/compare/v1.0.14...v1.0.15
[v1.0.14]: https://github.com/callacat/ccspeed/compare/v1.0.13...v1.0.14
[v1.0.13]: https://github.com/callacat/ccspeed/compare/v1.0.12...v1.0.13
[v1.0.12]: https://github.com/callacat/ccspeed/compare/v1.0.11...v1.0.12
[v1.0.11]: https://github.com/callacat/ccspeed/compare/v1.0.10...v1.0.11
[v1.0.10]: https://github.com/callacat/ccspeed/compare/v1.0.9...v1.0.10
[v1.0.9]: https://github.com/callacat/ccspeed/compare/v1.0.8...v1.0.9
[v1.0.8]: https://github.com/callacat/ccspeed/compare/v1.0.7...v1.0.8
[v1.0.7]: https://github.com/callacat/ccspeed/compare/v1.0.6...v1.0.7
[v1.0.6]: https://github.com/callacat/ccspeed/compare/v1.0.5...v1.0.6
[v1.0.5]: https://github.com/callacat/ccspeed/compare/v1.0.4...v1.0.5
[v1.0.4]: https://github.com/callacat/ccspeed/compare/v1.0.3...v1.0.4
[v1.0.3]: https://github.com/callacat/ccspeed/compare/v1.0.2...v1.0.3
[v1.0.2]: https://github.com/callacat/ccspeed/compare/v1.0.1...v1.0.2
[v1.0.1]: https://github.com/callacat/ccspeed/compare/v1.0.0...v1.0.1
[v1.0.0]: https://github.com/callacat/ccspeed/releases/tag/v1.0.0
