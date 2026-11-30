# 架构说明

一句话：**一个 Go 单文件包编出的零依赖客户端**，对外是一个 SOCKS5 服务 + 一个内嵌
Web 控制台；Android 薄壳只负责「启停 + TUN 接管 + 打开控制台」，不复制业务逻辑。

- 语言/依赖：Go 1.22，模块 `ccspeed`，`go.mod` 无第三方 require；Kotlin 仅 Android 壳。
- 产物：`ccspeed`（windows/amd64、linux/amd64、linux/arm64）+ debug APK。
- 真相源顺序：本文件描述**代码当前实现**；协议常量与行为以源码为准，
  `README.md` 是用户视角，`docs/handover.md` 是接手视角。

## 1. 模块职责

| 文件 | 职责 | 关键符号 |
|---|---|---|
| `main.go` | 启动参数、节点来源选择、测速、状态结构、SOCKS5 服务端（TCP）、隧道帧与 XOR 流、DNS 解析策略 | `main`、`state`、`fetchAPINodes`、`fetchNodesURL`、`loadNodes`、`pickFastest`、`probeLatency`、`handle`、`sendConnect`、`xorCopy`、`resolveIPv4` |
| `web.go` | 日志 ring buffer、`ccspeed.json` 读写、地区名映射、HTTP API、内嵌控制台托管、打开浏览器 | `ringLog`、`configFile`、`configPath`、`regionOf`、`apiStatus`/`apiNodes`/`apiSelect`/`apiLogs`/`apiConfig`、`startWeb` |
| `ui.go` | 内嵌单页控制台（HTML+CSS+原生 fetch，零前端依赖） | `uiHTML` |
| `udp.go` | SOCKS5 UDP ASSOCIATE、UDP 网关帧、DNS over TCP 隧道 | `handleUDP`、`parseSocksUDP`、`dnsOverTCP`、`dnsExchange`、`udpNodes` |
| `secrets.go` | 默认凭据（空）+ 内置节点池 | `defaultAPIAuth`、`defaultAPIComm`、`fallbackNodes` |
| `android/` | Kotlin 薄壳 + hev-socks5-tunnel JNI + 打包资源 | 见 §1.1 |
| `windows/` | Windows 分应用代理 B 方案（sing-box TUN + 进程级分流） | `install.ps1`、`sing-box.json`、`README.md` |
| `.github/workflows/build.yml` | lint / 三平台构建 / APK / AVD 验收 / tag 发布 | jobs: `vet`、`build`、`android`、`android-emulator`、`release` |
| `.github/workflows/test.yml` | 占位 workflow（仅回显 hello），不是测试套件 | — |

### 1.1 Android 子模块

| 文件 | 职责 |
|---|---|
| `MainActivity.kt` | 主界面（Material 3）：启动/停止、状态圆点、三格加速指标（延迟/丢包/出口地区，5s 轮询 `/api/status`）、地区横选卡片（`/api/nodes` + `/api/select {"group"}`）、会话时长/流量（`/api/stats`，每秒）、「切换线路」BottomSheet、崩溃日志、电池白名单引导、分应用入口 |
| `Appearance.kt` | 外观三档（跟随系统/白天/夜间）持久化 + `CcspeedApp` 启动应用；控制台 WebView 同步 `data-theme` |
| `Regions.kt` | 地区分组 → 国旗 emoji 展示映射 |
| `CcspeedRuntime.kt` | 按 `Build.SUPPORTED_ABIS` 从 assets 解压对应 `ccspeed-linux-<abi>` 到 `filesDir`，`chmod 700` 后 `ProcessBuilder` 启动，`HOME=filesDir`；常量 `LISTEN=127.0.0.1:1081`、`WEB=127.0.0.1:28981` |
| `CcspeedVpnService.kt` | 前台 `VpnService`：建 TUN、写 hev 配置、拉起 `libhev-socks5-tunnel`、通知栏停止、`onRevoke`/`onTaskRemoved` 处理、分应用白名单、排除自身与内网路由 |
| `ConsoleActivity.kt` | 内嵌 WebView 打开 `http://127.0.0.1:28981/`，带返回栏与错误兜底 |
| `PerAppConfig.kt` | 分应用模式与包名集合持久化（SharedPreferences `perapp`） |
| `PerAppProxyActivity.kt` | 应用选择页；变更后重启 VPN 生效 |
| `hev/htproxy/TProxyService.kt` | `libhev-socks5-tunnel.so` 的 JNI 声明（与上游 AAR 同一 `RegisterNatives` 路径） |
| `android/avd-verify.sh` | AVD 装机验收链：授权 → 硬门 → 停止释放 → 零凭据复核 |
| `android/test-avd-verify.sh` | 用假 adb/curl 自测门禁逻辑（8 场景，秒级，不联网） |

## 2. 数据流

### 2.1 节点来源优先级链（启动时）

```text
-nodes-url / ccspeed.json nodes_url          ① 用户自建订阅（最高）
      │ 失败则静默回退
      ▼
-node / -nodes-file / -api-base ''           ② 本地固定节点或本地列表
      │ 都没有
      ▼
API（需要 CC_AUTH/CC_COMM）                   ③ 采样 -api-scan-groups 个随机 group
      │ 拉不到 / 401 / 到时
      ▼
fallbackNodes（secrets.go 内置，零凭据）      ④ 兜底
      │
      ▼
非 rotate 且非 -node：pickFastest 并发探测（16 并发）
 → active = [最快节点]；rotate=true 时 active = 全部候选，按连接随机
```

要点：
- 订阅成功即**完全替代** API 与内置（`nodesSource=subscription`）。
- 凭据填了但无效时不退出：拉不到节点则 `cred_state=invalid` 并回退内置。
- 测速是真实隧道探测：对每个节点 `sendConnect` 到 `example.com:443`，跑完
  TLS 握手 + `GET /` 读至少 1 字节才算健康（`probeLatency`）。
- UDP 网关地址与 TCP 节点来源**独立**：`-udp-node` 或用 `udp.go` 内置随机；
  CC API 不提供 UDP 端口字段（CMP-444），该地址从未被验证为可用。
- 运行期 `POST /api/select` 只影响新连接（改 `active`/`chosen`），老连接不断。

### 2.2 TCP 隧道 + SOCKS5（每个客户端连接）

```text
应用 ──SOCKS5(TCP 127.0.0.1:1081)──> ccspeed
  1. RFC1928 方法协商：默认 no-auth；配置了 -socks-user 则要求 RFC1929 用户名/口令
  2. 请求解析：CONNECT(0x01) 或 UDP ASSOCIATE(0x03)，支持 IPv4/域名/IPv6
  3. 目标解析：net.ParseIP 或公共 DNS（1.1.1.1 / 223.5.5.5 / 8.8.8.8，
     TCP 优先，再 UDP，最后系统 DNS）；拒绝 198.18.0.0/15 假地址
  4. dialNode：随机起点轮询 active 列表，8s 超时
  5. sendConnect：隧道 CONNECT 帧（client id + 混淆头 + 目标 IP:port）
  6. 回 SOCKS 成功，双向搬运
  7. 每个方向按 32KiB 分块 XOR 0x41
```

- 隧道协议细节在 `main.go` 顶部注释：CONNECT 帧
  `0a 01 00 01 | id_len | id | ... | ip4 | port2`，数据明文 XOR `0x41` 双向。
- 先回 SOCKS 成功再开始转发；节点侧一般不会先发数据。
- `-rotate` 每连接换节点；非 rotate 时固定启动时选中的最快节点。

### 2.3 Android：VpnService + hev

```text
其他 App ──> TUN (VpnService, CcspeedVpnService)
                 │  分应用白名单：未选中的 App 不进 TUN（addAllowedApplication）
                 ▼
       libhev-socks5-tunnel.so（JNI: hev/htproxy/TProxyService）
                 │  TCP CONNECT
                 │  UDP → SOCKS5 UDP ASSOCIATE（DNS 在 ccspeed 侧再改走 TCP 隧道）
                 ▼
       127.0.0.1:1081（APK assets 解压出的 ccspeed ELF，HOME=app filesDir）
                 │
                 ▼
             CC 节点  ──> 目标站点

控制面：MainActivity / ConsoleActivity(WebView) ──> http://127.0.0.1:28981/ ──> /api/*
```

要点：
- APK 不打包凭据；控制台写入的 `ccspeed.json` 落在 app-internal（权限 600）。
- ccspeed 自身走 `addDisallowedApplication` 排除在 VPN 外，回环访问不受影响。
- 停止要同步 teardown：杀 native、关 TUN、释放 1081/28981 端口。
- DNS 不走 UDP 网关：`udp.go` 把 53 端口的 UDP 查询改写成「经节点 TCP 隧道」的
  RFC1035 两字节长度前缀报文（`dnsOverTCP`），失败回退 114.114.114.114。
- AVD 验收硬门（`android/avd-verify.sh`）：tun0 接管、native 进程存活、
  1081 监听、经 SOCKS5 从**外部服务**取真实出口 IP 且 ≠ 直连出口。
  `/api/status` 的 `node-ip` 是节点地址，不是出口证据。

## 3. 配置与运行时

- 配置文件：`$HOME/ccspeed.json`（Android 由 `CcspeedRuntime` 设 `HOME=filesDir`），
  否则 `<可执行文件>.json`；权限 600，已在 `.gitignore`。
- 字段：`api_auth`、`api_comm`、`api_base`、`socks_user`、`socks_pass`、
  `web_addr`、`nodes_url`。
- HTTP API：`GET /api/status`、`GET /api/nodes`、`POST /api/select`（`{"addr"}` 或 `{"group"}`）、
  `GET /api/stats`、`GET /api/logs`、`GET|POST /api/config`、`GET /`（内嵌控制台）。
- 日志：同时写 stderr（`-quiet=false` 时）与 500 行 ring buffer，供 `/api/logs`。
- 版本：`main.version` 由 CI `-ldflags -X main.version=<tag>` 注入；`-version` 打印。

## 4. 构建与发布（详见 `AGENTS.md`）

```text
push main / PR → vet → build（三平台）→ android（APK）→ android-emulator（AVD 硬门）
push tag v*    → 上述全绿后 release job 复用同一 APK + 交叉编译 + GitHub Release
```

CI 只对 `main` 和 `v*` tag 构建；分支上的提交必须合入 `main` 才会进发布链路。
