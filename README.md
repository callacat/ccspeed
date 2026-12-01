# ccspeed

纯 Go 单包 stdlib、零第三方依赖的 CC 加速器 SOCKS5 客户端 + 内嵌 Web 控制台。
启动时从客户端 API 随机采样节点，并发测延迟选最快；Web 控制台可以改凭据、
选节点、看日志、开 SOCKS5 用户名口令鉴权。交叉编译 Windows / Linux /
Linux-ARM64（Termux Android）零障碍，不需要 cgo。

## 1. 文件

```text
main.go      # API 拉节点、测速、SOCKS5 TCP、state 运行时状态
udp.go       # SOCKS5 UDP ASSOCIATE
secrets.go   # 默认凭据（默认空，勿提交本地值）
web.go       # 内嵌 Web 控制台 + 6 个 API + 配置文件读写
ui.go        # 内嵌单页 uiHTML（原生 fetch，零 JS 依赖）
windows/     # Windows 辅助：set-proxy.ps1 系统代理、sing-box TUN 分应用代理
go.mod
```

## 2. 编译

需要 Go 1.22+。

```bash
go build -o ccspeed .
```

交叉编译（CI 里也做，见 `.github/workflows/build.yml`）：

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o ccspeed.exe .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o ccspeed-windows-amd64-gui.exe .
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o ccspeed-linux-amd64 .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -o ccspeed-linux-arm64 .
```

`-H=windowsgui` 把 PE 子系统改成 GUI，双击不弹控制台窗口（区别见 5b 节）。

## 3. 启动

```bash
./ccspeed -listen 127.0.0.1:1081
```

启动后会自动打开浏览器访问 `http://127.0.0.1:28981`（Web 控制台可以关，
服务在后台继续跑；关 tab ≠ 停服务）。

首次使用需要在控制台或环境变量里提供 API 凭据：

```bash
export CC_AUTH='...'      # Authorization 头（等价 -api-auth）
export CC_COMM='...'      # comm 头（等价 -api-comm）
```

凭据也可以由控制台表单写入 `<可执行文件>.json`（权限 600，路径见控制台
「凭据 / 控制台端口」卡片底部）。

`-api-base` 走默认 API 路径拉节点时会带上 `CC_AUTH`/`CC_COMM`（CC 加速器账号
登入态）。凭据未填、失效或过期都不会退出：节点拉取失败会自动回退内置节点
（状态卡片显示「凭据无效：…（已回退内置节点）」）。零凭据可用路径：
`-node host:port` 固定节点，或 `-api-base '' -nodes-file nodes.txt` 本地列表。

### 如何获取 API 凭据

凭据用于从 CC 服务端拉取节点列表；不填也能用（内置节点兜底）。

1. 登录 CC 官方客户端，打开安装目录下的 `CCGame.log`。
2. 日志里能拿到两样东西（有多条时取**最后一条**）：
   - `refresh_token`：36 位 UUID，在
     `https://desktop.ccspeed.cn/api/auth/oauth/token?...refresh_token=<UUID>` 这一行；
   - `comm`：形如 `"comm":"<base64>"` 的较长 base64 串。
3. `refresh_token` **不能直接当 Authorization 填**，要先换成 `access_token`：
   把日志里那行完整的 `oauth/token?...` URL 原样请求一次，返回 JSON 里的
   `access_token` 才是要填的值。

   ```bash
   # Linux / macOS / Git Bash
   url=$(grep -o 'https://desktop\.ccspeed\.cn/api/auth/oauth/token?[^]]*' CCGame.log | tail -1)
   curl -s "$url" | python3 -c 'import sys,json;print(json.load(sys.stdin)["access_token"])'  # Authorization
   grep -o '"comm":"[A-Za-z0-9+/=]\{40,\}"' CCGame.log | tail -1                             # comm
   ```

   ```powershell
   # Windows PowerShell
   $url = (Select-String -Path CCGame.log -Pattern 'https://desktop\.ccspeed\.cn/api/auth/oauth/token\?[^\]]*' -AllMatches).Matches[-1].Value
   (Invoke-RestMethod $url).access_token   # Authorization
   ```

4. 打开控制台（默认 `http://127.0.0.1:28981/`）→「凭据 / 控制台端口」→
   `access_token` 填 **Authorization**、base64 串填 **comm** → 保存 → 重启 ccspeed。

凭据失效会自动回退内置节点，不影响使用；按上面步骤重新换一次即可。

### 全部参数

```text
-listen       SOCKS5 监听地址        默认 127.0.0.1:1081
-web          Web 控制台监听地址     默认 127.0.0.1:28981（空=禁用）支持 host:port 与 :port 两种形态；端口须在 0-65535
-socks-user   SOCKS5 用户名          默认空 = no-auth（保持原行为）
-socks-pass   SOCKS5 口令            默认空 = no-auth
-node         固定 CC 节点 host:port 空 = API 拉取+测速选最快
-api-base     CC API 基址            空 = 用 -nodes-file 本地列表
-api-game-id / -api-group-id / -api-group-min / -api-group-max
-api-scan-groups 采样 group 数        默认 30
-rotate       每连接随机节点            默认 false
-id           隧道 client id          默认随机 9 字符
-udp-node     UDP 网关               空 = 内置随机
-nodes-file   本地节点文件路径        -api-base '' 时使用
-dns          可信本地 DNS           host:port；隧道解析失败时兜底（或 CC_DNS）
# -fallback-proxy / -fallback-domains：私有部署用，通用用户无需关心，不传即关闭
-fallback-proxy  被链路拦截的域名改走此 SOCKS5 上游  host:port；空=关闭（或 CC_FALLBACK_PROXY）
-fallback-domains 走 fallback 的域名后缀          逗号分隔（或 CC_FALLBACK_DOMAINS）
# -upstream：不走 CC 节点/私有协议，全部 TCP 原样交给上游 SOCKS5（如 ourplay-gw）
-upstream     全流量上游 SOCKS5        [socks5://][user:pass@]host:port（或 CC_UPSTREAM）；UDP 回 0x07 拒绝
-quiet        隐藏日志                默认 true（Web 控制台始终可见）
```

### 上游 SOCKS5 模式（对接 ourplay-gw 等）

`-upstream` 设置后本程序不再碰 CC 节点与私有协议，只做一个带鉴权的
SOCKS5 转发层：域名直接交给上游解析（ATYP=domain，绕开本地 DNS 污染），
UDP ASSOCIATE 统一回 `0x07 Command not supported`（上游只转 TCP）。

```bash
./ccspeed -upstream 'socks5://ourplay:***@100.64.0.9:18001' -listen 127.0.0.1:1081
# 上游多地区 = 多实例/多端口，客户端换端口即换地区
```

上游由 `ourplay-gw` 提供（CT110 常驻 systemd `ourplay-gw-{hk,jp,tw,us}`，
端口 18001-18004，认证在 `/etc/ourplay/gw.env`）。

## 4. Web 控制台

控制台默认只监听 `127.0.0.1`，不对外。API 一览：

```text
GET  /api/status   listen/node/latency/loss_pct/候选数/SOCKS5 是否需鉴权
                   （loss_pct：当前节点 5 次 TCP 握手丢包率，-1=未测/过期/节点已切换）
GET  /api/nodes    候选节点列表（addr/name/group 分组）
POST /api/select   {"addr":"host:port"}  切换节点（只影响新连接，老连接不断）
                   {"group":"日本"}         在指定地区内并发测速选最快节点
GET  /api/stats    会话统计：started_at/uptime_s/conns_active/conns_total/bytes_up/bytes_down
GET  /api/logs     最近 200 行日志
GET  /api/config   凭据是否设置、控制台端口、配置文件路径
POST /api/config   写凭据/SOCKS5 账号/控制台端口到 ccspeed.json
GET  /             单页控制台
```

节点列表按 name 关键字映射到地区分组；节点元数据只有 name 字段，
**name 地域不等于真实出口**，请以实测延迟为准。

## 5. 使用代理

```bash
# 默认 no-auth
curl --socks5-hostname 127.0.0.1:1081 https://example.com/

# 配置了 SOCKS5 用户名口令后
curl --socks5-hostname user:pass@127.0.0.1:1081 https://example.com/
```

浏览器代理填 SOCKS5 `127.0.0.1:1081`；开启鉴权时同时填用户名口令。

SOCKS5 UDP ASSOCIATE 与 TCP CONNECT 都支持；UDP 走内置 UDP 网关。

### 5a. Windows：exe 在跑，为什么浏览器还是本地 IP

ccspeed 只在**本机开一个 SOCKS5 端口**（默认 `127.0.0.1:1081`），它不会自动接管任何
程序的流量——「进程在跑」不等于「全局生效」：

- Windows「设置 → 网络和 Internet → 代理 → 手动设置代理」**只支持 HTTP/HTTPS**，
  不认 SOCKS5；填了 `127.0.0.1:1081` 也没用。
- 系统代理默认关闭；即使开启，浏览器拿到的也是「无代理」。
- Telegram 桌面版有**自己的** SOCKS5 设置，配了就通 → 会出现「Telegram 能上、
  浏览器不行」；Firefox 同理，只认它自己的代理设置
  （设置 → 网络设置 → 手动代理 → SOCKS5 主机 `127.0.0.1`、端口 `1081`，勾选
  「使用 SOCKS v5 时代理 DNS」）。

按目标选做法：

| 想让谁走节点 | 做法 |
|---|---|
| 只有 Chrome / Edge | 启动参数（最稳，不碰系统设置）：<br>`chrome.exe --proxy-server="socks5://127.0.0.1:1081" --proxy-bypass-list="<-loopback>"`<br>持久化：右键桌面快捷方式 → 属性 → 在「目标」末尾加上述参数 |
| 所有跟随系统代理的应用（Chrome/Edge/部分国产浏览器） | Release 附带或仓库 `windows/set-proxy.ps1`：`powershell -ExecutionPolicy Bypass -File set-proxy.ps1`，撤销加 `-Off`（会还原执行前的设置） |
| 名单内进程（游戏 / Discord / Steam 的 TCP） | `windows/` 的 sing-box TUN 方案（`install.ps1`，需管理员 + 虚拟网卡），见 `windows/README.md` |

任何一条配好后，用浏览器打开 <https://ifconfig.me/ip> 验证：显示的是节点出口 IP
（而不是本地运营商 IP）才算成功。

> 注意：`-socks-user/-socks-pass` 开启鉴权后，Chrome 的命令行写法要变成
> `socks5://user:pass@127.0.0.1:1081`；`set-proxy.ps1` 只写 socks= 地址，不支持
> 鉴权（WinINET 的 socks= 键没有口令字段），开鉴权时请用启动参数或 TUN 方案。
>
> `set-proxy.ps1` 请在**已打开的 PowerShell 窗口**里执行，脚本会打印备份路径与结果；
> 双击或右键「使用 PowerShell 运行」时窗口跑完即关，看不到输出（`-Off` 同理），
> 想看结果可在命令后加 `; Read-Host 按回车关闭`。

### 5b. Windows 无控制台版（`ccspeed-windows-amd64-gui.exe`）

Release 里有两个 Windows 二进制：

| 文件 | 行为 | 用途 |
|---|---|---|
| `ccspeed-windows-amd64-gui.exe` | PE 子系统=GUI，双击**不弹 CMD 窗口**；任务栏通知区有**托盘图标**，启动后自动在浏览器打开 Web 控制台 | 日常使用 |
| `ccspeed-windows-amd64.exe` | 带控制台窗口，可看 stdout 日志，不起托盘 | 排错 / 想用 `-quiet=false` 看实时日志 |

托盘菜单（右键图标）：

- **打开控制台**：默认浏览器打开 `http://127.0.0.1:<控制台端口>/`
- **复制 SOCKS5 地址**：把 `127.0.0.1:1081` 放进剪贴板，方便贴进 Telegram / 浏览器代理设置
- **退出**：摘掉托盘图标、关闭 SOCKS5 监听并退出进程 —— GUI 版没有窗口可关，
  这是它的正常关闭入口

左键双击托盘图标 = 打开控制台。

托盘是纯 Win32 实现（`Shell_NotifyIconW` + 消息循环，标准库 `syscall` 直接调），
**不引入 cgo**，`CGO_ENABLED=0` 交叉编译与静态构建不变；图标内嵌在 exe 里
（`assets/ccspeed.ico`），不依赖外部文件。是否有托盘按「有没有控制台」自动判断：
`GetConsoleWindow()` 为空才起托盘，所以控制台版不会重复挂图标。

GUI 版启动失败时**不显示任何错误**（没有控制台）；先跑控制台版看报错，或直接看
Web 控制台的日志页（托盘注册结果也会打一行 `tray: ...` 进日志）。两个版本共享同一份
`<exe>.json` 配置，文件名不同所以各有一份——排错后把凭据在 GUI 版控制台里重填一次即可。

## 5c. Android 薄壳 APK（`android/`）

装上即一个「本地 CC 加速器」：APK 只做**启停 + VpnService 流量接管 +
打开 Web 控制台**，真正的节点客户端是 APK 内嵌的 `ccspeed-linux-arm64`
（真机）或 `ccspeed-linux-amd64`（模拟器 / x86_64 设备），与 Release 的
`ccspeed-v1.0.1` 同一产物，sha256 见 CI 的
`Verify embedded binaries` 步骤。凭据填写、节点选择、日志、切换
SOCKS5 端口——**全在 Web 控制台完成，Kotlin 壳不复制任何业务 UI**。

### 用法

1. **安装**：CI 的 `android` job 产出 `ccspeed-<versionName>-debug.apk`
   （版本号规则见下节，例如 `ccspeed-0.1.0-round270-debug.apk`）。
   `adb install ccspeed-0.1.0-round270-debug.apk`
2. **授权**：点「连接」，系统弹 VpnService 授权对话框，同意。
3. **接管**：壳建 TUN 并拉起 tun2socks（[hev-socks5-tunnel](https://github.com/heiher/hev-socks5-tunnel)
   2.20.0 的 `libhev-socks5-tunnel.so`，arm64 + x86_64 两套 JNI），把全流量转发到
   `127.0.0.1:1081` 的 SOCKS5。TCP 走 CONNECT，DNS 与 UDP 走
   UDP ASSOCIATE（`udp.go` 实测支持）。
4. **填凭据**：点「打开控制台」，手机浏览器开
   `http://127.0.0.1:28981/`，在表单里填 CC API 凭据
   （写 `ccspeed.json` 到 app-internal，权限 600）。
   没有独立浏览器时壳内兜底 WebView 打开控制台。
5. **停止**：点「断开」或下拉通知栏「停止」。VpnService 关闭、native
   进程退出、端口释放。

### 仅端口模式（局域网 SOCKS5）

主界面「仅端口模式（局域网 SOCKS5）」开关，**默认关 = VPN 模式**，老用户行为不变：

- **开**：只起内嵌内核监听 `0.0.0.0:1081`（前台服务保活，普通 Service 不是 VpnService），
  不建 TUN、不接管本机流量；页面显示本机局域网可连地址（如 `192.168.1.23:1081`），
  同网段设备按普通 SOCKS5 使用。
- **无鉴权风险**：同网段任何人都能借用本机节点、共享同一出口身份。首页常驻红色提示，
  首次开启需确认。
- **保活**：前台服务 + `AlarmManager` 看门狗兜底拉起内核（`ELAPSED_REALTIME` 非唤醒闹钟，
  30 分钟一次，不打断 Doze；代价是内核被系统收掉后恢复可能到 30 分钟级）。首次开启会
  引导加入电池优化白名单（ColorOS 另建议多任务界面下拉锁定 App）。
- 切模式先停旧服务/内核再起新的；`force-stop` 会清掉挂起闹钟，重开 App 自动补挂。

### 内嵌二进制与 ABI 选择

assets 里带**两套**未压缩 ELF，`CcspeedRuntime` 启动时按
`Build.SUPPORTED_ABIS` 解压对应的一份执行：

| 设备/模拟器 ABI | 选用二进制 | 备注 |
|---|---|---|
| `arm64-v8a` | `ccspeed-linux-arm64` | 真机（含 Termux 生态同款形态） |
| `x86_64` | `ccspeed-linux-amd64` | CI AVD 与 x86_64 Android 设备 |
| 其他 | 回落 `ccspeed-linux-arm64` | 会 `exec format error`，壳不兜底 |

用的是 `GOOS=linux` 静态 ELF 而不是 `GOOS=android` tag：Termux / v2rayNG /
Xray for Android 生态实证静态 linux ELF 能在 Android 直接 exec，
`android` tag 只服务 gomobile c-shared，这边不需要。assets 必须先解压到
`context.filesDir` 再 `chmod 700` + `ProcessBuilder` exec（同 v2rayNG 姿势），
SELinux 无需 root。

`libhev-socks5-tunnel.so` 同样按 JNI 库规则进 `jniLibs/<abi>/`：上游
`hev-socks5-tunnel.aar` 四 ABI（arm64-v8a / armeabi-v7a / x86 / x86_64）
用同一套 `RegisterNatives` 路径注册 `hev/htproxy/TProxyService`，所以 x86_64
上同一个 Kotlin JNI 声明直接可用，无需为 AVD 另写一层。

### 架构

```text
apps ──> TUN (VpnService) ──> hev-socks5-tunnel (libhev-socks5-tunnel.so)
                                   │
                                   ▼
                          127.0.0.1:1081 (SOCKS5)
                                   │
                                   ▼
                    ccspeed-linux-<abi> (assets 解压执行)
                                   │
                                   ▼
                              CC 节点 + Web 控制台 127.0.0.1:28981
```

### 验收：CI 内 Android 模拟器（真机暂不可达）

真机 `192.168.1.157` 暂不可达，装机验收降级到 **CI 内 AVD**：
`.github/workflows/build.yml` 的 `android-emulator` job 跑
`reactivecircus/android-emulator-runner`，AVD = API 34 / x86_64 / google_apis
（GitHub ubuntu runner 自带 KVM 硬件加速），链路：

```text
android job 产出 APK（libccspeed.so 从源码重建）→ boot AVD → adb install → 启动
  → uiautomator dump + input tap 触发 VpnService 授权链
  → adb logcat 抓壳的 ABI banner 与 ccspeed 的 web console banner
  → 硬门①tun0 接管 ②native 进程存活（libccspeed.so）③SOCKS5 127.0.0.1:1081 监听
  → 硬门④经 SOCKS5 从外部服务取真实出口 IP，且 ≠ 直连出口
  → 停止 → 进程/tun 释放 → APK 零凭据复核
```

**硬门与状态**：①~③ 任一失败 `exit 1`，CI 直接红；④ 只有在 runner 自身
无外网、或日志里选中的节点从 runner TCP 不可达时才显式 `RESULT: SKIP`
（永不打印 PASS）。`/api/status` 的 node-ip 是节点地址，不是出口 IP，
禁止作为隧道通网的证据。门禁逻辑自测：
`android/test-avd-verify.sh`（假 adb/curl，8 场景，秒级）。

资产验收判据同步在 CI 里收口：assets 按 ABI 选对（AVD 上跑 amd64）、
amd64 target 单独进 Release、CC_AUTH/CC_COMM 凭据形状 zero-hit。

**验收证据模板（每条判据贴原始命令输出）**

```text
A1 装机   : adb install -r ccspeed-<versionName>-debug.apk -> Success
A2 启动   : adb logcat -d -s ccspeed-runtime -> native binary verified / listen=127.0.0.1:1081
A3 控制台 : curl -s -m 5 -w '%{http_code}' http://127.0.0.1:28981/ -> 200
A4 出口   : 直连基线(外部服务)=<IP-A>；经 SOCKS5(外部服务)=<IP-B>；IP-B 有效且 ≠ IP-A
            出口 IP 来源：外部服务（ifconfig.me/ip）/ 非 node-ip
            node-ip(/api/status)=<IP-N> 仅作配置值，不作出口证据
A5 停止   : adb shell ip -o addr show tun0 -> 空；ps -A | grep libccspeed.so -> 空
A6 凭据   : APK credential-shape hits = 0
```

**真机回归项（收口后 backlog 单列）**：NAT 类型、长时保活、真 4G/5G 网络
下的 CC API——模拟器只能证明「壳 + 转译链 + 控制台 + TUN 接管 + 真实出口」
成立，不代表真机三项 PASS。

### 版本号（单源，CMP-457）

调试构建的 versionName / versionCode / APK 文件名 / 首页显示四处同源，均由 CI
`build.yml` 的「Compute version (single source)」一步生成：

| 场景 | versionName | versionCode |
|---|---|---|
| 分支 / PR 构建 | `0.1.0-round<CI 运行序号>` | 同序号 |
| tag 发布（`v0.1.0`） | `0.1.0`（去 v 前缀） | 运行序号 |

APK 文件名 `ccspeed-<versionName>-debug.apk`，App 首页「未启动 …」与状态栏读同一
`BuildConfig.VERSION_NAME`。根 `build.gradle` 的 `applicationVariants` 负责文件
命名，`defaultConfig.versionName` 负责 `aapt` 与 `BuildConfig`，三者无第二处定义。

### 本地构建

```bash
cd android
./gradlew assembleDebug
# 产物：app/build/outputs/apk/debug/ccspeed-0.1.0-local-debug.apk
```

要求 JDK 17、Android SDK 34（CI 用
`actions/setup-java` + `gradle/actions/setup-gradle`）。

### 安全边界

- APK **不打包任何 CC 凭据**；assets 的 `ccspeed-linux-arm64` 与
  v1.0.1 Release sha256 一致，`ccspeed-linux-amd64` 由 CI 从同 commit
  交叉编译（`go build -trimpath -ldflags='-s -w'`），CI 每次都核对
  （`grep -aoE 'CC_AUTH=…'` zero-hit）。
- SOCKS5 只监听 `127.0.0.1`，Web 控制台只监听 `127.0.0.1`，壳不开对外端口。

## 6. Windows 未签名提示

CI 产出的二进制**没有代码签名证书**。首次运行 Windows 10/11 SmartScreen
会提示「已阻止未知应用」：点「更多信息」→「仍要运行」。这是免费分发
必然的摩擦，不是安全问题；可在文件属性里勾选「解除锁定」后不再提示。

## 7. 停止

```bash
kill "$(cat /tmp/ccspeed.pid)"   # 或直接关终端
```

## 8. 注意

- `secrets.go` 只留空默认值；本地凭据一律走环境变量 / Web 控制台
  写入的 `<exe>.json`（600 权限，**在 `.gitignore` 里，绝不提交**）。
- 节点来自客户端 API，不写本地文件（除非用 `-nodes-file`）。
- `udp.go` 协议逻辑、`sendConnect`、`xorConn` 属于 CC 隧道协议，别改。
- 只支持 TCP 和 SOCKS5 UDP ASSOCIATE；Google 等目标受节点出口策略限制。
- 节点选择和 API 返回有关，账号/地区/VIP 不同可能不同。