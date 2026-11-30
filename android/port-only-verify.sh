#!/usr/bin/env bash
# CMP-494 仅端口模式 AVD 验收（AVD 上的硬门，跑在 avd-verify.sh 之后，此时 App 已 force-stop、模式为默认 VPN）：
#   1) 切「仅端口模式」→ 风险确认 → 内核监听 0.0.0.0:1081 且不建 tun0
#   2) PortOnlyService 是前台服务，页面显示局域网 IPv4:1081（不显示 127.0.0.1）
#   3) HOME + am kill 后仍监听（前台保活）
#   4) stopservice 后内核与监听一起释放
# 判据口径与 avd-verify.sh 一致：/proc/net/tcp 里 00000000:0439 = 0.0.0.0:1081。
set -uo pipefail

# 自测复用性：AVD_VERIFY_FAST=1 跳过所有等待
[ "${AVD_VERIFY_FAST:-0}" = "1" ] && sleep() { :; }

PKG=com.callacat.ccspeed
PORT_HEX=0439
say() { echo "=== $* ==="; }

FAILURES=()
fail() { echo "FAIL: $*"; FAILURES+=("$*"); }

# 0.0.0.0:1081 的 LISTEN 行（awk 按第 2 列本地地址精确匹配；grep 会被尾部 00000000:00000000 误命中）
lan_listen_line() {
    adb shell "cat /proc/net/tcp 2>/dev/null" | tr -d '\r' \
        | awk '$2 == "00000000:0439" && $4 == "0A" { print; f = 1 } END { exit !f }'
}

# 失败/定位用现场信息：前台 Activity、服务记录、原生进程、核心日志
diag() {
    echo "--- diag: $* ---"
    echo "resumed: $(adb shell dumpsys activity activities 2>/dev/null | grep -E 'ResumedActivity' | head -1 | tr -d '\r')"
    adb shell "dumpsys activity services $PKG" 2>/dev/null | grep -E 'ServiceRecord|isForeground=|foregroundId' | head -8 | tr -d '\r'
    adb shell "ps -A 2>/dev/null | grep -E 'libccspeed|ccspeed-linux' | grep -v grep" | tr -d '\r'
    adb logcat -d -s ccspeed-port:D ccspeed-runtime:D AndroidRuntime:E 2>/dev/null | tail -25 | tr -d '\r'
}

dump_ui() { # $1 = 文件名（不含扩展名），落到 /tmp/$1.xml
    adb shell uiautomator dump "/sdcard/$1.xml" >/dev/null 2>&1
    adb pull "/sdcard/$1.xml" "/tmp/$1.xml" >/dev/null 2>&1
}

tap_text() { # usage: tap_text <dump名> <文案...>；任一文案命中即点击并返回 0
    local dump="$1"; shift
    dump_ui "$dump"
    python3 - "$dump" "$@" <<'PY'
import re, subprocess, sys
dump = sys.argv[1]
try:
    xml = open(f'/tmp/{dump}.xml', encoding='utf-8').read()
except OSError:
    sys.exit(1)
for txt in sys.argv[2:]:
    m = re.search(rf'text="{re.escape(txt)}"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"', xml)
    if m:
        x = (int(m.group(1)) + int(m.group(3))) // 2
        y = (int(m.group(2)) + int(m.group(4))) // 2
        print(f"tap {txt} at ({x},{y})")
        subprocess.run(["adb", "shell", "input", "tap", str(x), str(y)], check=True)
        sys.exit(0)
print(f"not found among {sys.argv[2:]}")
sys.exit(1)
PY
}

say "前置：App 停止，1081 不在监听（模式应为默认 VPN）"
adb shell am force-stop "$PKG" >/dev/null 2>&1
adb shell am stopservice -n "$PKG/.CcspeedVpnService" >/dev/null 2>&1 || true
sleep 2
[ -z "$(lan_listen_line)" ] || fail "前置状态异常：1081 已在监听"

say "启动 App，切到仅端口模式"
# 预授通知权限：Android 13+ 未授权会弹系统对话框挡住页面（正式产品在首次开启时申请）
adb shell pm grant "$PKG" android.permission.POST_NOTIFICATIONS >/dev/null 2>&1 || true
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
sleep 4
SWITCHED=0
for i in 1 2 3; do
    if tap_text "ui_port_$i" "仅端口模式（局域网 SOCKS5）"; then SWITCHED=1; break; fi
    sleep 2
done
[ "$SWITCHED" = "1" ] || fail "未找到「仅端口模式」开关"

say "首次切换必须弹风险确认框并确认"
RISK=0
for i in 1 2 3; do
    if tap_text "ui_port_risk_$i" "我已了解风险，继续"; then RISK=1; break; fi
    sleep 2
done
[ "$RISK" = "1" ] || fail "风险确认框未出现或确认按钮未命中"

# 预授权失败时兜底关掉可能的系统通知权限框（不影响已预授的场景）
for i in 1 2; do
    tap_text "ui_port_notif_$i" "允许" "Allow" "确定" || break
    sleep 1
done
diag "切模式 + 风险确认后"

say "硬门：仅端口模式监听 0.0.0.0:1081（最多等 60s）"
LISTEN=""
for i in $(seq 1 30); do
    LISTEN=$(lan_listen_line)
    [ -n "$LISTEN" ] && break
    sleep 2
done
echo "--- listen ---"; echo "${LISTEN:-<none>}"
[ -n "$LISTEN" ] || fail "0.0.0.0:1081 未监听（/proc/net/tcp 无 LISTEN 00000000:0439）"
diag "监听等待后"

say "硬门：仅端口模式不建 tun0"
TUN0=$(adb shell "ip -o addr show tun0 2>/dev/null" | tr -d '\r')
echo "tun0: ${TUN0:-<none>}"
[ -z "$TUN0" ] || fail "仅端口模式不应建立 tun0"

say "硬门：PortOnlyService 前台运行"
SVC=$(adb shell "dumpsys activity services $PKG" | tr -d '\r')
echo "$SVC" | grep -q 'PortOnlyService' || fail "PortOnlyService 未在运行"
echo "$SVC" | grep -q 'isForeground=true' || fail "PortOnlyService 不是前台服务（isForeground=true 未出现）"

say "硬门：页面显示局域网 IPv4:1081（且不出现 127.0.0.1:1081）"
# 地址行在首屏下方（主界面超一屏，uiautomator dump 会省略屏幕外节点），先滚动到可见
SIZE=$(adb shell wm size 2>/dev/null | head -1 | awk '{print $NF}')
W=$(echo "${SIZE:-1080x1920}" | cut -dx -f1)
H=$(echo "${SIZE:-1080x1920}" | cut -dx -f2)
ADDR=""
ADDR_DUMP=""
for i in 1 2 3 4; do
    dump_ui "port_page_$i"
    ADDR=$(python3 - "$i" <<'PY'
import re, sys
try:
    xml = open('/tmp/port_page_%s.xml' % sys.argv[1], encoding='utf-8').read()
except OSError:
    print('')
    raise SystemExit(0)
ips = re.findall(r'((?:10|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}:1081)', xml)
print(','.join(sorted(set(ips))))
PY
)
    if [ -n "$ADDR" ]; then ADDR_DUMP="/tmp/port_page_$i.xml"; break; fi
    adb shell input swipe $((W / 2)) $((H * 3 / 4)) $((W / 2)) $((H / 4)) 250 >/dev/null 2>&1 || true
    sleep 1
done
echo "页面可连地址: ${ADDR:-<none>}"
if [ -z "$ADDR" ]; then
    echo "--- 页面文本节点（诊断） ---"
    grep -o 'text="[^"]*"' /tmp/port_page_1.xml 2>/dev/null | head -30 || true
fi
[ -n "$ADDR" ] || fail "页面未显示局域网可连地址"
if [ -n "$ADDR_DUMP" ] && grep -q '127.0.0.1:1081' "$ADDR_DUMP" 2>/dev/null; then
    fail "页面仍显示 127.0.0.1:1081"
else
    echo "OK: 页面未出现 127.0.0.1:1081"
fi

say "硬门：前台保活（HOME + am kill 后仍监听）"
adb shell input keyevent KEYCODE_HOME >/dev/null 2>&1 || true
sleep 2
adb shell am kill "$PKG" >/dev/null 2>&1 || true
sleep 3
KEEP=""
for i in $(seq 1 10); do
    KEEP=$(lan_listen_line)
    [ -n "$KEEP" ] && break
    sleep 2
done
echo "after am kill listen: ${KEEP:-<gone>}"
[ -n "$KEEP" ] || fail "am kill 后 1081 停止监听（前台服务未保活）"

say "停止：stopservice 后监听释放（内核一起停）"
adb shell am stopservice -n "$PKG/.PortOnlyService" >/dev/null 2>&1 || true
sleep 4
GONE=""
for i in $(seq 1 10); do
    GONE=$(lan_listen_line)
    [ -z "$GONE" ] && break
    sleep 2
done
[ -z "$GONE" ] || fail "停止后 0.0.0.0:1081 仍在监听"
echo "--- after stop: native ---"
adb shell "ps -A 2>/dev/null | grep -E 'libccspeed\.so|ccspeed-linux' | grep -v grep || echo 'OK: no ccspeed native process'" | tr -d '\r'

say "结果"
if [ "${#FAILURES[@]}" -gt 0 ]; then
    echo "RESULT: FAIL（${#FAILURES[@]} 项硬门未过）"
    for f in "${FAILURES[@]}"; do echo "  - $f"; done
    exit 1
fi
echo "RESULT: PASS（仅端口模式：0.0.0.0:1081 监听 / 无 tun0 / 前台服务 / 地址显示 / 保活 / 停止释放 全过）"