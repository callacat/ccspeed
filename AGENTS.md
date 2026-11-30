# ccspeed 开发约定（所有 agent 必读）

## 分支纪律（2026-11-29 东哥点名，硬规则）

**卡做完必须合入 `main`（或开 PR 并盯到合并）。分支不能「躺着」。**

起因：UI 改版 / 分应用代理 / 保活都做在独立分支没合，CI 只构建 `main`，
东哥装的 APK 把已经做好的界面优化「覆盖」回旧界面 —— 代码没丢，但交付物是旧的。

执行：
```bash
# 接卡第一步：有未合并提交说明上一个活没闭环，先合再干新活
git log --oneline origin/main..HEAD

# 收尾必查：输出必须为空
git log --oneline origin/main..HEAD   # 空 = 已合入 main
```
- 不为空 → 开 PR → 等 CI 绿 → 合入 → 才能把卡置 done。
- **「卡 done」= 代码在 main 上。** 只在自己分支上不算完成。
- 多人并行改同一文件时，合入前 `git fetch && git rebase origin/main` 自己解冲突，别甩给下游。

## 构建

```bash
go build -o ccspeed .          # 本机（Go 1.22+，无第三方依赖）
go build ./...                 # 只编译不产物

# 交叉编译（CI 同款）
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ccspeed.exe .
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ccspeed-linux-amd64 .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ccspeed-linux-arm64 .
```

Android 薄壳（需要 JDK 17 + Android SDK 34）：

```bash
cd android && ./gradlew assembleDebug
# 产物 android/app/build/outputs/apk/debug/ccspeed-<versionName>-debug.apk
```

CI 的 `android` job 会先用 `go build`（普通静态 ELF，不编 c-shared）生成
arm64 / x86_64 两份 `libccspeed.so` 放进 `jniLibs`，再打 APK。

## 本地预览控制台

```bash
./ccspeed -web 127.0.0.1:28991    # 换端口避免和常驻实例冲突
# 浏览器开 http://127.0.0.1:28991/，DevTools 设备模拟选 390px 宽
```

控制台无鉴权，只允许绑回环；`-web ''` 可禁用。UI 源码是 `ui.go` 的 `uiHTML` 常量，
改完重新 `go build` 即生效。

## 测试

- `go vet ./...` —— 必过（CI `vet` job）。
- `go test ./...` —— Go 单测（`loss_test.go`：丢包测量口径/时效）；CI `vet` job 会跑。
- `go build ./...` —— 编译验证。
- `bash android/test-avd-verify.sh` —— AVD 门禁逻辑自测（假 adb/curl，秒级，不需要模拟器）。
- `.github/workflows/test.yml` 只是占位 workflow，不要当测试覆盖。功能验证以 CI
  `android-emulator` 硬门或 README §5b 的 A1–A6 手工取证为准。
- 改隧道/协议后最低验证：经 SOCKS5 从**外部服务**取到的出口 IP ≠ 直连出口 IP。

## 文档

- `CHANGELOG.md` —— 每版变更（Keep a Changelog）。**每次发版必须同步更新，否则不许打 tag。**
  **CI 已强制**（`changelog` job）：改 `main/web/ui/udp/secrets.go` 或 `android/**/*.kt|*.gradle`
  但没同提交改 `CHANGELOG.md` → 红。确属无需记录的改动在 commit message 加 `[skip-changelog]`（进 git log，可审计）。
- `docs/architecture.md` —— 模块职责表 + 三条数据流（节点来源 / TCP 隧道 / Android VpnService）。
- `docs/handover.md` —— 其他 AI/新人的 5 分钟上手路径与已知坑。
- `README.md` —— 用户视角：全部参数、控制台 API、APK/Windows 用法。

## 发版

0. **先更新 `CHANGELOG.md`**：把 `[Unreleased]` 内容归入新版本小节并写日期，
   随代码一起提交到 `main`（`docs:` 提交）。
1. `main` 的 CI 全绿后再打 tag。
2. tag 打 `v*` 才触发 release job（跨平台二进制 + APK 一起发布）。
3. Release 产物必须来自 **tag 那次 CI 构建**，不要用更早的 artifact（CMP-442 修的坑）。

## APK 交付

- 固定 debug keystore（`android/keystore/ccspeed-debug.jks`）+ `versionCode` 由 CI 注入 `github.run_number`，
  保证覆盖安装可升级（CMP-441）。
- 内置节点列表（`secrets.go` fallbackNodes / `udp.go` udpNodes）会随 CC 服务端下线而失效，
  改这里之前先跑 `/root/ccspeed/cc-node-sync.py --dry-run`（CT103）确认节点活着。

## 验收

- 出口 IP 只能来自**外部服务**（ifconfig.me / httpbin），`/api/status` 的 node-ip 是节点地址，禁止当出口证据。
- 功能坏 CI 必须变红：`android/avd-verify.sh` 的核心探针是硬门，不要把它改回 WARN。