# 接手指南（面向其他 AI / 新同事）

目标：**5 分钟内跑起来，10 分钟内改对第一处代码，发版不踩已知坑。**

## 1. 5 分钟上手

```bash
git clone https://github.com/callacat/ccspeed.git && cd ccspeed
go build -o ccspeed .                     # Go 1.22+，无第三方依赖
./ccspeed -web 127.0.0.1:28981            # 控制台固定回环；不传 -web 也是这个默认值
# 打开 http://127.0.0.1:28981/
curl --socks5-hostname 127.0.0.1:1081 https://example.com/
```

- 没有 CC 凭据也能跑：启动后用 `secrets.go` 的 `fallbackNodes`（内置公开节点），
  启动时会并发测速选最快。凭据填了但失效也会回退内置节点，不会起不来。
- 未启动代理前的直连出口 vs 经 SOCKS5 的出口，用外部服务对比：
  ```bash
  curl -s https://ifconfig.me/ip                     # 直连
  curl -s --socks5-hostname 127.0.0.1:1081 https://ifconfig.me/ip   # 走隧道
  ```
  两者不同才说明隧道生效。`/api/status` 的 `node-ip` 是**节点地址**，不是出口 IP。

阅读顺序：

1. 本文件（坑）
2. `AGENTS.md`（分支/发版/验收硬规则）
3. `docs/architecture.md`（模块职责 + 三条数据流）
4. `CHANGELOG.md`（这版改了什么）
5. 需要细节再读 `README.md`（用户视角全量参数）和源码

## 2. 代码在哪

| 要改什么 | 看哪里 |
|---|---|
| 节点拉取 / 优先级 / 测速 | `main.go`（`fetchAPINodes`、`fetchNodesURL`、`pickFastest`） |
| SOCKS5 协议 / 隧道帧 | `main.go`（`handle`、`socksHandshake`、`sendConnect`、`xorCopy`） |
| 控制台 UI | `ui.go` 的 `uiHTML`（原生 fetch，改完直接重启二进制） |
| HTTP API / 配置读写 | `web.go` |
| UDP / DNS 行为 | `udp.go`（DNS 实际走 TCP 隧道） |
| 内置节点池 | `secrets.go`（`fallbackNodes`）与 `udp.go`（`udpNodes`） |
| Android 壳 | `android/app/src/main/java/com/callacat/ccspeed/` |
| CI | `.github/workflows/build.yml` |
| Windows 分应用 | `windows/` |

## 3. 本地预览控制台

```bash
./ccspeed -web 127.0.0.1:28991   # 换端口避免和正在跑的实例冲突
```

浏览器开 `http://127.0.0.1:28991/`，DevTools 设备模拟选 **390px 宽**（手机宽度）
检查状态区是否单列、长值是否断行。控制台无鉴权，所以代码里**只允许绑回环**。

## 4. 测试怎么跑（注意：Go 侧没有单元测试）

- `go vet ./...` —— CI `vet` job 的唯一硬检查。
- `go build ./...` —— 编译验证。
- `bash android/test-avd-verify.sh` —— AVD 门禁逻辑自测（假 adb/curl，秒级）。
- `.github/workflows/test.yml` 是占位（只 echo hello），**不要把它当测试覆盖**。
- 真实功能验证靠 CI `android-emulator` job 的 AVD 硬门，或按
  `README.md` §5b 的 A1–A6 模板手工取证。

改协议/隧道相关代码时，最低限度要证明「经 SOCKS5 从外部服务拿到的出口 IP
≠ 直连出口 IP」，否则等于没验证。

## 5. 发版流程

```bash
# 1) 先合入 main（见 AGENTS.md 分支纪律）
git checkout main && git pull
# 2) 更新 CHANGELOG.md：把 [Unreleased] 内容归到新版本小节，写上日期
# 3) 提交 CHANGELOG（docs: 类型，不需要 Task trailer）
git add CHANGELOG.md && git commit -m "docs: 更新 CHANGELOG 到 v<version>"
git push origin main
# 4) 等 main 的 CI 全绿后再打 tag（release job 只在 v* tag 触发）
git tag v<version> && git push origin v<version>
```

- Release 产物必须来自 **tag 那次 CI 构建**；不要手工上传或复用旧 artifact。
- APK 的 versionName/versionCode/文件名/首页显示由 CI 单源生成
  （分支构建 `0.1.0-round<run_number>`），不要在 gradle 里再写第二份。

## 6. 常见坑（都是踩过的）

| 坑 | 现象 | 处理 |
|---|---|---|
| 把 `127.0.0.1` 改写成 `0.0.0.0` | 同一网段任何人都能改凭据/切节点/看日志 | 历史包袱：1.0.6/1.0.8 为模拟器访问改过，1.0.15 已回退。控制台只绑回环；Android 用 `addDisallowedApplication` 让自身绕过 VPN 访问回环 |
| AVD 只有 2G 内存 | 控制台 WebView 探针偶发失败（LMK 回收） | 该探针保持 WARN，不要为了绿灯把它改成硬门；核心探针（tun0/进程/1081/真实出口）才是硬门 |
| CI 只构建 `main` | 分支上做完的活，装出来的 APK 还是旧界面 | 卡做完必须合 main 或开 PR 盯到合并；`git log --oneline origin/main..HEAD` 为空才算完 |
| 拿旧 artifact 发版 | Release 里的 jniLibs/APK 过期 | release job 复用 emulator 已验证的同一 APK，并交叉编译同 tag 源码 |
| CC 节点 UDP 转发不可用 | UDP ASSOCIATE 握手正常但 10s 无回包 | DNS 已改走 TCP 隧道；非 53 端口 UDP 属尽力而为，Windows 分应用模板对名单规则加 `"network":"tcp"` |
| 198.18.0.0/15 假 DNS | 解析出 198.18.x.x，发给节点必然失败 | `resolveIPv4` 显式拒绝该网段，最多再试系统 DNS |
| 凭据进仓 | 泄露账号 | `secrets.go` 默认值为空；本地凭据只写 `<exe>.json`（600，已 gitignore）或环境变量 |
| 改节点池凭记忆 | 加进去的节点已死，用户开箱不可用 | 改 `secrets.go`/`udp.go` 前后跑实测脚本（见下） |
| 在控制台 POST `nodes_url: ""` | 以为「没传」，实际是清除订阅 | API 用指针区分；调用方不传字段才是保持原值 |

### 改内置节点池前必跑

节点是租用的，会随 CC 服务端下线。CT103 上有维护脚本（不在本仓）：

```bash
ssh root@192.168.1.150 '/root/ccspeed/cc-node-sync.py --dry-run'   # 只探测不写回
```

确认节点仍能建链、出口 IP 与注释一致后，才改 `secrets.go` 的 `fallbackNodes` /
`udp.go` 的 `udpNodes`，并在提交信息里写 Task/Verify。

## 7. 提交与分支纪律

- Conventional Commits：`feat(scope):` / `fix(scope):` / `docs:` / `ci:` / `chore:`。
  `feat`/`fix` 需要 `Task:` / `Skill:` / `Verify:` trailer（本机 `.git-hooks/commit-msg` 校验）；
  `docs`/`ci`/`chore` 豁免。
- 不绕过 hook（`--no-verify` 会被审计）；冲突自己 rebase 解决。
- 「完成」的定义 = 代码在 `main` 上 + 对应 CI 绿；只在自己分支上不算完成。
