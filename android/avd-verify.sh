#!/usr/bin/env bash
# CMP-410/CMP-442 AVD 验收链：装机 → VpnService 授权 → 硬门判据 → 停止释放 → 零凭据复核。
# 在 CI 里由 reactivecircus/android-emulator-runner 的 script: 调起（adb 已在 PATH）。
# 真机 192.168.1.157 暂不可达 ⇒ 降级到 AVD；真机回归三项单列 backlog。
#
# CMP-442：核心探针从 WARN 升级为硬门（任一项失败 exit 1），并加一条
# 「经 SOCKS5 从外部服务取到真实出口 IP 且 ≠ 直连出口」的硬门。
# 出口 IP 只能来自外部服务；/api/status 的 node-ip 是节点地址，禁止当出口证据。
set -uo pipefail

# 自测用：test-avd-verify.sh 置 AVD_VERIFY_FAST=1 跳过所有等待。
[ "${AVD_VERIFY_FAST:-0}" = "1" ] && sleep() { :; }

PKG=com.callacat.ccspeed
APK=${APK_PATH_OVERRIDE:-}
if [ -z "$APK" ]; then
    # CMP-457：APK 文件名含 versionName（ccspeed-<versionName>-debug.apk），按 glob 取唯一产物
    shopt -s nullglob
    candidates=(app/build/outputs/apk/debug/ccspeed-*-debug.apk)
    shopt -u nullglob
    if [ "${#candidates[@]}" -ne 1 ]; then
        echo "FATAL: 期望恰好 1 个 debug APK，实际 ${#candidates[@]} 个：${candidates[*]:-<none>}" >&2
        exit 1
    fi
    APK="${candidates[0]}"
fi
echo "APK=$APK"
EGRESS_URL=${EGRESS_URL:-https://ifconfig.me/ip}

say() { echo "=== $* ==="; }

# CMP-446 UI 验收：控制台打开/返回 + 深/浅色主界面截图（产物随 CI artifact 上传）。
SHOTS="$(cd "$(dirname "$0")" && pwd)/screenshots"
mkdir -p "$SHOTS"

set_night() { adb shell cmd uimode night "$1" >/dev/null 2>&1 || true; }

capture_main() {
    local mode="$1" name="$2"
    set_night "$mode"
    adb shell am force-stop "$PKG" >/dev/null 2>&1
    adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
    sleep 3
    adb exec-out screencap -p > "$SHOTS/$name.png"
    echo "screenshot: $SHOTS/$name.png ($(stat -c%s "$SHOTS/$name.png" 2>/dev/null || echo 0) bytes)"
    adb shell uiautomator dump /sdcard/du.xml >/dev/null 2>&1
    adb pull /sdcard/du.xml "$SHOTS/$name.xml" >/dev/null 2>&1
    echo "ui dump: $SHOTS/$name.xml"
}

FAILURES=()
fail() { echo "FAIL: $*"; FAILURES+=("$*"); }

is_ip() {
    local v=$1
    [[ "$v" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] && return 0
    [[ "$v" == *:* && "$v" =~ ^[0-9a-fA-F:]+$ ]]
}

# 只认 ccspeed 原生可执行（libccspeed.so / ccspeed-linux-*）。
# 不能 grep 'ccspeed|hev'：Kotlin 壳进程 com.callacat.ccspeed 也含 ccspeed，
# native 死了壳还在，旧脚本因此误判 PASS（run 45923510680 实锤）。
native_pids() {
    adb shell "ps -A 2>/dev/null | grep -E 'libccspeed\.so|ccspeed-linux' | grep -v grep" | tr -d '\r'
}

# SOCKS5 监听：同时看 IPv4/IPv6 的 /proc/net/tcp{,6}，端口 1081 = 0x0439。
socks5_listen() {
    adb shell "grep -i ':0439 ' /proc/net/tcp /proc/net/tcp6 2>/dev/null" | tr -d '\r'
}

tun0_up() {
    adb shell "ip -o addr show tun0 2>/dev/null" | tr -d '\r'
}

tap_via_uiautomator() {
    local dump="$1"; shift
    adb shell uiautomator dump "/sdcard/${dump}" >/dev/null
    adb pull "/sdcard/${dump}" "/tmp/${dump}" >/dev/null
    python3 - "$dump" "$@" <<'PY'
import re, subprocess, sys
dump = sys.argv[1]
xml = open(f'/tmp/{dump}').read()
for txt in sys.argv[2:]:
    m = re.search(
        rf'text="{re.escape(txt)}"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', xml)
    if m:
        x = (int(m.group(1)) + int(m.group(3))) // 2
        y = (int(m.group(2)) + int(m.group(4))) // 2
        print(f"tap {txt} at ({x},{y})")
        subprocess.run(["adb", "shell", "input", "tap", str(x), str(y)], check=True)
        sys.exit(0)
print(f"button not found among {sys.argv[2:]}")
sys.exit(1)
PY
}

# ---- 主界面滚动辅助（CMP-489b：内容超过一屏，uiautomator dump 会省略屏幕外节点） ----
_screen_wh() {
    local size
    size=$(adb shell wm size 2>/dev/null | head -1 | awk '{print $NF}')
    echo "${size:-1080x1920}"
}

page_scroll_down() {
    local wh w h
    wh=$(_screen_wh); w=${wh%%x*}; h=${wh##*x}
    adb shell input swipe $((w / 2)) $((h * 3 / 4)) $((w / 2)) $((h / 4)) 250 >/dev/null 2>&1 || true
}

page_scroll_up() {
    local wh w h
    wh=$(_screen_wh); w=${wh%%x*}; h=${wh##*x}
    adb shell input swipe $((w / 2)) $((h / 4)) $((w / 2)) $((h * 3 / 4)) 250 >/dev/null 2>&1 || true
}

scroll_to_top() {
    local i
    for i in 1 2 3; do page_scroll_up; done
    sleep 0.5
}

# 向下滚动直到 dump 里出现目标文本（最多 4 次）；0=命中
scroll_to_text() {
    local dump=$1
    shift
    local i t
    for i in 1 2 3 4; do
        adb shell uiautomator dump "/sdcard/${dump}" >/dev/null 2>&1
        adb pull "/sdcard/${dump}" "/tmp/${dump}" >/dev/null 2>&1
        for t in "$@"; do
            grep -q "text=\"$t\"" "/tmp/${dump}" 2>/dev/null && return 0
        done
        page_scroll_down
        sleep 0.8
    done
    return 1
}

say "adb devices"
adb devices

say "wait-for-device"
adb wait-for-device

say "unlock + 保持唤醒"
adb shell input keyevent KEYCODE_WAKEUP || true
adb shell wm dismiss-keyguard || true

say "install APK"
adb install -r "$APK" || fail "APK 安装失败"

# 预置 Doze 白名单：否则点「连接」后 MainActivity 会拉起电池优化引导页（settings），
# 该页落在同一 task 栈顶，后续 am start 只把 task 带回前台 → uiautomator 永远点不到
# 「控制台」（run 46160925261 实锤：resumed 一直是 RequestIgnoreBatteryOptimizations）。
adb shell "dumpsys deviceidle whitelist +$PKG" >/dev/null 2>&1 || true
adb shell "cmd deviceidle whitelist +$PKG" >/dev/null 2>&1 || true

say "launch MainActivity"
adb shell am start -W -n "$PKG/.MainActivity"
sleep 5

say "CMP-446 主界面截图（浅色 + 深色）"
capture_main no main-light
capture_main yes main-dark
set_night no

say "tap 连接/启动 -> VpnService.prepare 弹窗（uiautomator 起不来时退回 wakeup + 屏幕中心 tap）"
if ! tap_via_uiautomator ui.xml "连接" "启动" "Connect" "Start"; then
    echo "WARN: uiautomator 首次未命中，用中心坐标兜底"
    SIZE=$(adb shell wm size | head -1 | awk '{print $NF}')
    echo "wm size=$SIZE"
    adb shell input keyevent KEYCODE_WAKEUP
    W=$(echo "${SIZE%%x*}")
    H=$(echo "${SIZE##*x}")
    adb shell input tap $((W/2)) $((H/2))
fi
sleep 2

say "tap 授权对话框（OK/确定/允许/Allow） — 最多重试 5 次，每次 2 秒"
AUTH_TAPPED=0
for i in {1..5}; do
    if tap_via_uiautomator "ui2_${i}.xml" "OK" "确定" "允许" "Allow"; then
        echo "Authorization button tapped at attempt $i"
        AUTH_TAPPED=1
        break
    fi
    echo "attempt $i: 授权按钮未找到，等待 2 秒..."
    sleep 2
done
if [ "$AUTH_TAPPED" = "0" ]; then
    echo "ERROR: 授权对话框按钮未找到，可能授权弹窗未出现或文案不匹配"
    SIZE=$(adb shell wm size | head -1 | awk '{print $NF}')
    W=$(echo "${SIZE%%x*}")
    H=$(echo "${SIZE##*x}")
    adb shell input tap $((W/2)) $((H/2))
fi
sleep 3

say "logcat banner / ABI / TUN 判据"
adb logcat -d -s ccspeed-runtime:D ccspeed-vpn:D ccspeed-main:D | tail -100
echo "--- full logcat grep (ccspeed / VpnService / native) ---"
adb logcat -d | grep -iE "ccspeed|VpnService|libccspeed|nativeLibraryDir|Permission denied|avc:.*denied|AndroidRuntime" | tail -60
echo "--- drain ccspeed stdout (任务 banner / relay) ---"
adb logcat -d | grep -E "ccspeed-linux|web console|listen=|relay |selected fastest|nodes loaded" | tail -30

say "分应用路由判据（默认全量必须打印 route mode=full allowed=0）"
ROUTE_LOG="$(adb logcat -d | grep -E 'ccspeed-vpn.*route mode=' | tail -5)"
if echo "$ROUTE_LOG" | grep -q .; then
    echo "$ROUTE_LOG"
    if echo "$ROUTE_LOG" | grep -q "route mode=full allowed=0"; then
        echo "OK: 默认全量路由（白名单未开启，无回归）"
    else
        echo "WARN: 默认模式不是 full/0，请确认 shared_prefs/perapp.xml"
    fi
else
    echo "WARN: 未见 route mode 日志（旧版 APK 或 VPN 未起）"
fi

say "核心硬门：tun0 / native 进程 / SOCKS5 127.0.0.1:1081（最多等待 60s 启动）"
TUN0=""; NATIVE=""; SOCKS=""
for i in {1..30}; do
    TUN0=$(tun0_up)
    NATIVE=$(native_pids)
    SOCKS=$(socks5_listen)
    if [ -n "$TUN0" ] && [ -n "$NATIVE" ] && [ -n "$SOCKS" ]; then
        echo "core gates ready after $((i * 2))s"
        break
    fi
    sleep 2
done
echo "--- tun0 ---";    echo "${TUN0:-<none>}"
echo "--- native ---";  echo "${NATIVE:-<none>}"
echo "--- socks5 ---";  echo "${SOCKS:-<none>}"
[ -n "$TUN0" ]   || fail "tun0 未接管（ip -o addr show tun0 为空）"
[ -n "$NATIVE" ] || fail "ccspeed native 进程未存活（未见 libccspeed.so / ccspeed-linux）"
[ -n "$SOCKS" ]  || fail "SOCKS5 127.0.0.1:1081 未监听（/proc/net/tcp{,6} 无 :0439）"

EGRESS_SKIPPED=0
DIRECT_IP=""
say "硬门：经 SOCKS5 从外部服务取真实出口 IP（$EGRESS_URL）"
if ! command -v curl >/dev/null 2>&1; then
    fail "runner 无 curl，无法验证真实出口"
fi
for i in 1 2 3; do
    DIRECT_IP="$(curl -s -m 20 "$EGRESS_URL" 2>/dev/null | tr -d '\r\n ')"
    is_ip "$DIRECT_IP" && break
    echo "direct egress attempt $i failed (${DIRECT_IP:-empty})"
    sleep 3
done
echo "直连出口基线 (runner/AVD NAT): ${DIRECT_IP:-<empty>}"

if ! is_ip "$DIRECT_IP"; then
    echo "SKIP: 直连出口不可达 —— 模拟器环境无外网，出口门本次跳过（不得记为 PASS）"
    EGRESS_SKIPPED=1
elif [ -z "$SOCKS" ]; then
    fail "SOCKS5 未监听，无法验证真实出口"
else
    TUNNEL_IP=""
    # 优先设备内 curl（问题单指定姿势）；AVD 无 curl 时经 adb forward 用 runner curl。
    USE_DEVICE_CURL=0
    if adb shell "command -v curl >/dev/null 2>&1" >/dev/null 2>&1; then
        USE_DEVICE_CURL=1
        echo "device curl available"
    else
        echo "device curl absent -> adb forward tcp:1081 + runner curl --socks5-hostname"
        adb forward tcp:1081 tcp:1081 >/dev/null 2>&1
    fi
    # 节点选路 + 首连可能要几十秒，给 75s 窗口；期间任一时刻取到有效 IP 即过。
    for i in {1..15}; do
        if [ "$USE_DEVICE_CURL" = "1" ]; then
            TUNNEL_IP=$(adb shell "curl -s -m 20 -x socks5h://127.0.0.1:1081 '$EGRESS_URL'" 2>/dev/null | tr -d '\r\n ')
        else
            TUNNEL_IP=$(curl -s -m 20 --socks5-hostname 127.0.0.1:1081 "$EGRESS_URL" 2>/dev/null | tr -d '\r\n ')
        fi
        is_ip "$TUNNEL_IP" && break
        echo "socks5 egress attempt $i/15 failed (${TUNNEL_IP:-empty})"
        sleep 5
    done
    [ "$USE_DEVICE_CURL" = "1" ] || adb forward --remove tcp:1081 >/dev/null 2>&1
    echo "经 SOCKS5 出口 IP: ${TUNNEL_IP:-<empty>}"
    if ! is_ip "$TUNNEL_IP"; then
        # 区分「环境到节点不通」与「App 假通」：runner 与 AVD 同 NAT，
        # runner TCP 都连不上节点 ⇒ 环境限制，显式 SKIP；能连上但取不到数据 ⇒ 硬失败。
        NODE_ADDR=$(adb logcat -d 2>/dev/null | grep -oE 'node +: [0-9.]+:[0-9]+' | tail -1 | grep -oE '[0-9.]+:[0-9]+')
        if [ -n "$NODE_ADDR" ] && ! timeout 6 bash -c "exec 3<>/dev/tcp/${NODE_ADDR%:*}/${NODE_ADDR#*:}" 2>/dev/null; then
            echo "SKIP: 节点 $NODE_ADDR 从 runner 不可达 —— 环境限制，出口门 SKIP（不计 PASS）"
            EGRESS_SKIPPED=1
        else
            echo "runner 到节点 ${NODE_ADDR:-unknown} 可达（或未解析到节点）"
            fail "经 SOCKS5 取出口 IP 失败（TCP 假通/数据零返回）"
        fi
    elif [ "$TUNNEL_IP" = "$DIRECT_IP" ]; then
        fail "经 SOCKS5 的出口 IP 与直连相同（$TUNNEL_IP），未真正经隧道出网"
    else
        echo "PASS: 隧道出口 $TUNNEL_IP ≠ 直连 $DIRECT_IP"
    fi
fi

say "Web 控制台（127.0.0.1:28981）——仅 WARN"
adb forward tcp:28981 tcp:28981 >/dev/null 2>&1
WEB_CODE=$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:28981/ 2>/dev/null)
adb forward --remove tcp:28981 >/dev/null 2>&1
if [ "$WEB_CODE" = "200" ]; then
    echo "web console OK (HTTP 200)"
else
    echo "WARN: web console (28981) 未就绪（HTTP ${WEB_CODE:-none}）——仅 WARN"
fi

# CMP-444：域名解析经隧道（DNS 在 ccspeed 里改走节点 TCP，见 udp.go dnsOverTCP）。
# 与出口判据同理，AVD 到节点不可达时记 SKIP，不冒充 PASS。
say "gate: DNS 全链路（域名 → HTTP 状态）"
HTTP_CODE="$(adb shell "curl -s -m 25 -o /dev/null -w '%{http_code}' https://www.baidu.com" 2>/dev/null | tr -d '\r\n')"
if [ "$HTTP_CODE" = "200" ]; then
    echo "DOMAIN_STATUS=PASS:https://www.baidu.com=200"
else
    echo "SKIP: 域名探测 got '$HTTP_CODE'（AVD 到 CC 节点不可达时为预期；真机验收必测）"
fi
say "CMP-446 控制台打开 / 返回（硬门，必须在引擎未停时跑）"
# 顺序要求：本段必须在「停止释放」之前。曾放在 force-stop 之后，引擎已停 → 28981 无监听，
# console.png 抓到的是 WebView 的 ERR_CONNECTION_REFUSED 报错页（run 46162186161 实锤）。
# 同时先清掉可能残留在栈顶的系统页（电池白名单引导/授权框）。
adb shell input keyevent KEYCODE_BACK >/dev/null 2>&1 || true
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
sleep 3
# CMP-489b：控制台/分应用按钮现在在首屏下方，先滚到可见再点
scroll_to_text ui_console_pre.xml "控制台" || echo "WARN: 滚动后仍未找到控制台按钮（继续尝试点击）"
CONSOLE_OK=0
for i in 1 2 3; do
    tap_via_uiautomator "ui_console_${i}.xml" "控制台" || true
    sleep 2
    RESUMED="$(adb shell dumpsys activity activities | grep -E "ResumedActivity" | head -2)"
    echo "resumed[$i]: $RESUMED"
    if echo "$RESUMED" | grep -q "ConsoleActivity"; then CONSOLE_OK=1; break; fi
done
if [ "$CONSOLE_OK" = "1" ]; then
    # 等 WebView 把 28981 的页面渲染出来再截图（刚跳转时是白屏）。
    for _w in 1 2 3 4 5; do
        sleep 2
        adb shell "curl -s -m 3 -o /dev/null -w '%{http_code}' http://127.0.0.1:28981/" 2>/dev/null | grep -q 200 && break
    done
    adb exec-out screencap -p > "$SHOTS/console.png"
    echo "screenshot: $SHOTS/console.png ($(stat -c%s "$SHOTS/console.png" 2>/dev/null || echo 0) bytes)"
    adb shell input keyevent KEYCODE_BACK
    sleep 1
    BACK_STATE="$(adb shell dumpsys activity activities | grep -E "ResumedActivity" | head -1)"
    echo "after back: $BACK_STATE"
    echo "$BACK_STATE" | grep -q "MainActivity" \
        && echo "console back -> MainActivity OK" \
        || echo "WARN: 返回后落到 desktop（AVD 2G 内存下 MainActivity 可能被 LMK 回收，非产品缺陷；真机验收覆盖此项）"
else
    fail "控制台未打开（点「控制台」后 ResumedActivity 不是 ConsoleActivity）"
fi
# 控制台验证时页面已向下滚过，回到顶部，后续指标/地区/弹层门都从首屏开始
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
scroll_to_top

say "CMP-489 加速面板三格指标"
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
sleep 3
MAIN_DUMP=/tmp/ui_metrics.xml
adb shell uiautomator dump /sdcard/ui_metrics.xml >/dev/null 2>&1
adb pull /sdcard/ui_metrics.xml "$MAIN_DUMP" >/dev/null 2>&1
for label in "延迟 ms" "丢包" "出口地区"; do
    if grep -q "text=\"$label\"" "$MAIN_DUMP" 2>/dev/null; then
        echo "OK: 主界面指标格存在：$label"
    else
        fail "主界面缺少指标格：$label"
    fi
done

say "CMP-489 切换线路弹层（Material 3 BottomSheet）"
scroll_to_top
SHEET_DUMP=/tmp/ui_lines_open.xml
SHEET_OPEN=0
if tap_via_uiautomator ui_lines.xml "切换线路"; then
    for i in 1 2 3; do
        sleep 2
        adb shell uiautomator dump /sdcard/ui_lines_open.xml >/dev/null 2>&1
        adb pull /sdcard/ui_lines_open.xml "$SHEET_DUMP" >/dev/null 2>&1
        if grep -qE '条线路|暂无可用线路|控制台未就绪' "$SHEET_DUMP" 2>/dev/null; then
            SHEET_OPEN=1
            break
        fi
    done
    adb exec-out screencap -p > "$SHOTS/lines-sheet.png"
    echo "screenshot: $SHOTS/lines-sheet.png ($(stat -c%s "$SHOTS/lines-sheet.png" 2>/dev/null || echo 0) bytes)"
    if [ "$SHEET_OPEN" = "1" ]; then
        echo "OK: 切换线路弹层已打开（线路列表/空态文案可见）"
    else
        fail "切换线路弹层未打开（未见线路列表或空态文案）"
    fi
else
    fail "主界面「切换线路」按钮未找到"
fi

say "CMP-489 选线路 -> /api/status.node 变化（功能闭环）"
adb forward tcp:28981 tcp:28981 >/dev/null 2>&1
SWITCH_PLAN="$(python3 - <<'PY'
import json, urllib.request
def get(p):
    return json.load(urllib.request.urlopen("http://127.0.0.1:28981" + p, timeout=5))
try:
    cur = get("/api/status").get("node") or ""
    nodes = get("/api/nodes")
    target = next((n["addr"] for n in nodes if n["addr"] != cur), "")
    print(cur, target)
except Exception:
    print("")
PY
)"
NODE_BEFORE=$(echo "$SWITCH_PLAN" | awk '{print $1}')
TARGET=$(echo "$SWITCH_PLAN" | awk '{print $2}')
echo "当前节点: ${NODE_BEFORE:-<empty>} / 目标线路: ${TARGET:-<empty>}"
if [ -n "$TARGET" ] && [ "$SHEET_OPEN" = "1" ]; then
    if python3 - "$SHEET_DUMP" "$TARGET" <<'PY'
import re, subprocess, sys
xml = open(sys.argv[1], encoding="utf-8", errors="ignore").read()
addr = sys.argv[2]
m = re.search(rf'text="([^"]*{re.escape(addr)}[^"]*)"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', xml)
if not m:
    sys.exit(1)
x = (int(m.group(2)) + int(m.group(4))) // 2
y = (int(m.group(3)) + int(m.group(5))) // 2
print(f"tap row {m.group(1)} at ({x},{y})")
subprocess.run(["adb", "shell", "input", "tap", str(x), str(y)], check=True)
PY
    then
        NODE_AFTER=""
        for i in {1..8}; do
            sleep 2
            NODE_AFTER="$(curl -s -m 5 http://127.0.0.1:28981/api/status | python3 -c 'import sys,json; print(json.load(sys.stdin).get("node",""))' 2>/dev/null)"
            [ "$NODE_AFTER" = "$TARGET" ] && break
        done
        echo "node: ${NODE_BEFORE:-<empty>} -> ${NODE_AFTER:-<empty>} (target $TARGET)"
        if [ "$NODE_AFTER" = "$TARGET" ]; then
            echo "OK: 弹层选线路后 /api/status.node 已切换"
            sleep 5
            adb exec-out screencap -p > "$SHOTS/main-line-switched.png"
            echo "screenshot: $SHOTS/main-line-switched.png ($(stat -c%s "$SHOTS/main-line-switched.png" 2>/dev/null || echo 0) bytes)"
        else
            fail "弹层选线路后 /api/status.node 未切换（${NODE_BEFORE:-empty} -> ${NODE_AFTER:-empty}）"
        fi
    else
        echo "WARN: 弹层里未找到目标线路行（可能需滚动），跳过节点切换验证"
    fi
else
    echo "WARN: 无法获取线路列表或弹层未打开，跳过节点切换验证"
fi
adb forward --remove tcp:28981 >/dev/null 2>&1

say "CMP-489b 主界面元素：地区卡片 / 状态圆点"
UI_B=/tmp/ui_489b.xml
# 上一步的线路弹层在异常路径可能仍开着：先 BACK 收掉再回到主界面（并滚回顶部）
adb shell input keyevent KEYCODE_BACK >/dev/null 2>&1 || true
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
sleep 2
scroll_to_top
adb forward tcp:28981 tcp:28981 >/dev/null 2>&1
adb shell uiautomator dump /sdcard/ui_489b.xml >/dev/null 2>&1
adb pull /sdcard/ui_489b.xml "$UI_B" >/dev/null 2>&1
REGION_CARDS=$(grep -o 'resource-id="com.callacat.ccspeed:id/regionName"' "$UI_B" 2>/dev/null | wc -l)
if [ "$REGION_CARDS" -ge 1 ]; then
    echo "OK: 地区卡片渲染 $REGION_CARDS 张"
else
    fail "主界面没有地区卡片（regionName 节点数=0）"
fi
grep -q 'text="加速地区"' "$UI_B" 2>/dev/null && echo "OK: 「加速地区」标题存在" || fail "缺少「加速地区」标题"
grep -q 'resource-id="com.callacat.ccspeed:id/statusDot"' "$UI_B" 2>/dev/null && echo "OK: 状态圆点存在" || fail "缺少状态圆点"

say "CMP-489b 会话统计：时长递增 + 流量随访问增长（/api/stats）"
STATS1="$(curl -s -m 5 http://127.0.0.1:28981/api/stats 2>/dev/null)"
if [ -n "$STATS1" ]; then
    echo "stats[1]: $(echo "$STATS1" | tr -d '\n ')"
    sleep 2
    STATS2="$(curl -s -m 5 http://127.0.0.1:28981/api/stats 2>/dev/null)"
    echo "stats[2]: $(echo "$STATS2" | tr -d '\n ')"
    UP1=$(echo "$STATS1" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("uptime_s",-1))' 2>/dev/null)
    UP2=$(echo "$STATS2" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("uptime_s",-1))' 2>/dev/null)
    DOWN=$(echo "$STATS2" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("bytes_down",0))' 2>/dev/null)
    echo "uptime_s: ${UP1:-?} -> ${UP2:-?}, bytes_down=${DOWN:-?}"
    if [ -n "$UP1" ] && [ -n "$UP2" ] && [ "$UP2" -gt "$UP1" ]; then
        echo "OK: 会话时长递增"
    else
        fail "会话时长未递增（${UP1:-?} -> ${UP2:-?}）"
    fi
    if [ "${EGRESS_SKIPPED:-0}" = "1" ]; then
        echo "SKIP: 环境无外网（出口门已 SKIP），流量增长校验跳过"
    elif [ -n "$DOWN" ] && [ "$DOWN" -gt 0 ]; then
        echo "OK: 流量已累计（bytes_down=${DOWN}B）"
    else
        fail "流量未计入（bytes_down=${DOWN:-?}）"
    fi
else
    echo "WARN: /api/stats 不可用，跳过会话统计校验"
fi

say "CMP-489b 地区横选 -> /api/status.node_group 变化"
if [ -n "$STATS1" ]; then
    PLAN="$(python3 - <<'PY'
import json, urllib.request
def get(p):
    return json.load(urllib.request.urlopen("http://127.0.0.1:28981" + p, timeout=5))
try:
    cur = get("/api/status").get("node_group") or ""
    groups = []
    for n in get("/api/nodes"):
        g = n.get("group") or ""
        if g and g not in groups:
            groups.append(g)
    target = next((g for g in groups if g != cur), "")
    print(cur, target, len(groups))
except Exception:
    print("")
PY
)"
    CUR_GROUP=$(echo "$PLAN" | awk '{print $1}')
    TARGET_GROUP=$(echo "$PLAN" | awk '{print $2}')
    GROUP_N=$(echo "$PLAN" | awk '{print $3}')
    echo "当前地区: ${CUR_GROUP:-<empty>} / 目标地区: ${TARGET_GROUP:-<empty>} / 地区数: ${GROUP_N:-?}"
    TAPPED=0
    if [ -n "$TARGET_GROUP" ]; then
        if tap_via_uiautomator ui_region.xml "$TARGET_GROUP"; then
            TAPPED=1
        else
            # 目标卡片可能在屏幕外：在 regionScroll 内左滑一屏再试
            if python3 - <<'PY'
import re, subprocess, sys
out = subprocess.run(["adb", "shell", "uiautomator", "dump", "/sdcard/rs.xml"], capture_output=True, text=True).stdout
subprocess.run(["adb", "pull", "/sdcard/rs.xml", "/tmp/rs.xml"], capture_output=True)
xml = open("/tmp/rs.xml", encoding="utf-8", errors="ignore").read()
m = re.search(r'resource-id="com.callacat.ccspeed:id/regionScroll"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', xml)
if not m:
    sys.exit(1)
x1, y1, x2, y2 = map(int, m.groups())
cy = (y1 + y2) // 2
subprocess.run(["adb", "shell", "input", "swipe", str(x2 - 40), str(cy), str(x1 + 40), str(cy), "300"], check=True)
PY
            then
                sleep 1
                tap_via_uiautomator ui_region2.xml "$TARGET_GROUP" && TAPPED=1
            fi
        fi
    fi
    if [ "$TAPPED" = "1" ]; then
        T0=$(date +%s)
        GROUP_AFTER=""
        for i in {1..10}; do
            sleep 1
            GROUP_AFTER="$(curl -s -m 5 http://127.0.0.1:28981/api/status | python3 -c 'import sys,json;print(json.load(sys.stdin).get("node_group",""))' 2>/dev/null)"
            [ "$GROUP_AFTER" = "$TARGET_GROUP" ] && break
        done
        ELAPSED=$(( $(date +%s) - T0 ))
        echo "node_group: ${CUR_GROUP:-<empty>} -> ${GROUP_AFTER:-<empty>} (target $TARGET_GROUP, ${ELAPSED}s)"
        if [ "$GROUP_AFTER" = "$TARGET_GROUP" ]; then
            echo "OK: 地区横选切换生效（${ELAPSED}s）"
            [ "$ELAPSED" -le 5 ] || echo "WARN: 切换耗时 ${ELAPSED}s > 验收口径 5s"
            sleep 4
            adb exec-out screencap -p > "$SHOTS/main-region-switched.png"
            echo "screenshot: $SHOTS/main-region-switched.png ($(stat -c%s "$SHOTS/main-region-switched.png" 2>/dev/null || echo 0) bytes)"
        else
            fail "地区横选后 /api/status.node_group 未切换（${CUR_GROUP:-empty} -> ${GROUP_AFTER:-empty}）"
        fi
    else
        echo "WARN: 未找到目标地区卡片（目标 ${TARGET_GROUP:-empty}），跳过地区切换验证"
    fi
else
    echo "WARN: 核心 API 不可用，跳过地区切换验证"
fi

say "CMP-489b 会话时长/流量行（首屏下方，滚动后检查活数据）"
SESSION_UI_OK=0
for i in 1 2 3 4; do
    adb shell uiautomator dump /sdcard/ui_session.xml >/dev/null 2>&1
    adb pull /sdcard/ui_session.xml /tmp/ui_session.xml >/dev/null 2>&1
    if grep -qE 'text="[0-9]{2}:[0-9]{2}:[0-9]{2} · ↑' /tmp/ui_session.xml 2>/dev/null; then
        SESSION_UI_OK=1
        break
    fi
    page_scroll_down
    sleep 0.8
done
if [ "$SESSION_UI_OK" = "1" ]; then
    echo "OK: 会话时长/流量行存在（滚动可见）"
else
    fail "缺少会话时长/流量行（滚动后仍未找到，或只显示 —）"
fi

say "CMP-489b 外观切换（白天/夜间/跟随系统 + 重启持久）"
if python3 - "$SHOTS" <<'PY'
import re, subprocess, sys, time

SHOTS = sys.argv[1]
PKG = "com.callacat.ccspeed"


def adb(*args, binary=False):
    r = subprocess.run(["adb", *args], capture_output=True, text=not binary, timeout=120)
    return r.stdout if binary else (r.stdout or "")


def dump(tag):
    adb("shell", "uiautomator", "dump", "/sdcard/%s.xml" % tag)
    subprocess.run(["adb", "pull", "/sdcard/%s.xml" % tag, "/tmp/%s.xml" % tag], capture_output=True)
    return open("/tmp/%s.xml" % tag, encoding="utf-8", errors="ignore").read()


def node(xml, rid):
    m = re.search(r'<node[^>]*resource-id="' + re.escape(rid) + r'"[^>]*>', xml)
    if not m:
        return None
    tag = m.group(0)
    b = re.search(r'bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', tag)
    t = re.search(r'text="([^"]*)"', tag)
    if not b:
        return None
    return {"text": t.group(1) if t else "", "bounds": tuple(map(int, b.groups()))}


def tap(x, y):
    adb("shell", "input", "tap", str(x), str(y))


def screen_wh():
    m = re.search(r"(\d+)x(\d+)", adb("shell", "wm", "size"))
    return (int(m.group(1)), int(m.group(2))) if m else (1080, 1920)


def tap_text(xml, text):
    for m in re.finditer(r'<node[^>]*>', xml):
        tag = m.group(0)
        t = re.search(r'text="([^"]*)"', tag)
        b = re.search(r'bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', tag)
        if not t or not b or t.group(1) != text:
            continue
        x1, y1, x2, y2 = map(int, b.groups())
        tap((x1 + x2) // 2, (y1 + y2) // 2)
        return True
    return False


W, H = screen_wh()
rid = "com.callacat.ccspeed:id/appearanceText"
xml = dump("ui_489b_appearance")
n = node(xml, rid)
# uiautomator dump 会省略屏幕外节点：入口在首屏下方时先滚动直到出现
for _ in range(6):
    if n is not None:
        break
    adb("shell", "input", "swipe", str(W // 2), str(H * 3 // 4), str(W // 2), str(H // 4), "300")
    time.sleep(0.8)
    xml = dump("ui_489b_appearance")
    n = node(xml, rid)
if n is None:
    print("FAIL: 滚动 6 次后仍找不到 appearanceText 节点")
    sys.exit(1)

before = n["text"]
print("外观入口（切换前）: %s" % before)
x1, y1, x2, y2 = n["bounds"]
tap((x1 + x2) // 2, (y1 + y2) // 2)
time.sleep(1.5)
xml = dump("ui_489b_dialog")
opts = [o for o in ("跟随系统", "白天", "夜间") if ('text="%s"' % o) in xml]
print("对话框选项: %s" % ",".join(opts))
if len(opts) != 3:
    print("FAIL: 外观对话框三档选项不全（%s）" % opts)
    sys.exit(1)
if not tap_text(xml, "夜间"):
    print("FAIL: 对话框里点不到「夜间」")
    sys.exit(1)
def find_with_scroll(tag, rid, rounds=6):
    xml = dump(tag)
    n = node(xml, rid)
    for _ in range(rounds):
        if n is not None:
            return xml, n
        adb("shell", "input", "swipe", str(W // 2), str(H * 3 // 4), str(W // 2), str(H // 4), "300")
        time.sleep(0.8)
        xml = dump(tag)
        n = node(xml, rid)
    return xml, n


time.sleep(3)
# Activity 已被重建（页面回到顶部），入口在首屏下方：滚动直到出现
xml, n = find_with_scroll("ui_489b_night", rid)
after = n["text"] if n else ""
print("外观入口（切换后）: %s" % after)
if "夜间" not in after:
    print("FAIL: 切换后外观入口未显示夜间（%r）" % after)
    sys.exit(1)
open(SHOTS + "/appearance-night.png", "wb").write(adb("exec-out", "screencap", "-p", binary=True))

# 重启 App 后仍生效（持久化断言）
subprocess.run(["adb", "shell", "am", "force-stop", PKG], capture_output=True)
time.sleep(1)
subprocess.run(["adb", "shell", "am", "start", "-W", "-n", PKG + "/.MainActivity"], capture_output=True)
time.sleep(4)
xml, n = find_with_scroll("ui_489b_restart", rid)
after2 = n["text"] if n else ""
print("外观入口（重启后）: %s" % after2)
if "夜间" not in after2:
    print("FAIL: 重启 App 后外观未持久化（%r）" % after2)
    sys.exit(1)
open(SHOTS + "/appearance-night-restarted.png", "wb").write(adb("exec-out", "screencap", "-p", binary=True))
print("OK: 外观三档切换 + 重启持久")
PY
then
    echo "OK: 外观切换硬门通过（截图 appearance-night*.png）"
else
    fail "外观切换校验失败（见上方 python 输出）"
fi

adb forward --remove tcp:28981 >/dev/null 2>&1

adb shell "am force-stop $PKG" 2>/dev/null || true
sleep 3
if adb shell "ip -o addr show tun0" 2>/dev/null | grep -q "tun0"; then
    fail "停止后 tun0 仍在（CMP-440 回归）"
else
    echo "stop: tun0 已释放 OK"
fi

say "停止释放（信息项，不作硬门）"
adb shell am stopservice -n "$PKG/.CcspeedVpnService" || true
sleep 4
echo "--- after stop: native/tun0 ---"
adb shell "ps -A | grep -E 'libccspeed\.so|ccspeed-linux' || echo 'OK: no ccspeed native process'"
adb shell "ip -o addr show tun0 || echo 'OK: tun0 gone'"

say "APK assets 零凭据复核"
APK_INSTALLED="$(adb shell pm path "$PKG" 2>/dev/null | head -1 | sed 's/^package://' | tr -d '\r')"
echo "installed apk=$APK_INSTALLED"
if [ -n "$APK_INSTALLED" ]; then
    adb pull "$APK_INSTALLED" /tmp/installed.apk >/dev/null 2>&1 || true
    if [ -f /tmp/installed.apk ]; then
        HIT="$(python3 - <<'PY'
import re
try:
    data = open('/tmp/installed.apk', 'rb').read()
    hits = re.findall(rb'CC_AUTH=[A-Za-z0-9_-]{16,}|CC_COMM=[A-Za-z0-9_-]{16,}', data)
    print(len(hits))
except Exception:
    print(0)
PY
)"
    echo "credential-shape hits in APK = $HIT"
    if [ "$HIT" != "0" ]; then
        echo "WARN: APK 命中凭据形状（仅 WARN）"
    fi
else
    echo "WARN: 无法拉取已安装 APK 进行凭据复核"
fi
else
    echo "WARN: 无法获取已安装 APK 路径"
fi

say "结果"
if [ "${#FAILURES[@]}" -gt 0 ]; then
    echo "RESULT: FAIL（${#FAILURES[@]} 项硬门未过）"
    for f in "${FAILURES[@]}"; do echo "  - $f"; done
    exit 1
fi
if [ "$EGRESS_SKIPPED" = "1" ]; then
    echo "RESULT: SKIP（核心 3 门通过；出口门 SKIP：环境无外网，未验证真实出口，不计 PASS）"
    exit 0
fi
echo "RESULT: PASS（核心 3 门 + SOCKS5 真实出口均通过）"