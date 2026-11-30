#!/usr/bin/env bash
# CMP-494 仅端口模式 AVD 验收（AVD 上的硬门，跑在 avd-verify.sh 之后，此时 App 已 force-stop、模式为默认 VPN）：
#   1) 切「仅端口模式」→ 风险确认 → 内核监听 0.0.0.0:1081 且不建 tun0
#   2) PortOnlyService 是前台服务，页面显示局域网 IPv4:1081（不显示 127.0.0.1）
#   3) HOME + am kill 后仍监听（前台保活）
#   4) 应用「断开」（同通知「停止」的 ACTION_STOP）后内核与监听一起释放
#   5) 切回 VPN 模式后内核回到 127.0.0.1:1081 且 tun0 接管（原 VPN 流程不变）
# 判据口径与 avd-verify.sh 一致：/proc/net/tcp 里 00000000:0439 = 0.0.0.0:1081。
set -uo pipefail

# 自测复用性：AVD_VERIFY_FAST=1 跳过所有等待
[ "${AVD_VERIFY_FAST:-0}" = "1" ] && sleep() { :; }

PKG=com.callacat.ccspeed
PORT_HEX=0439
say() { echo "=== $* ==="; }

FAILURES=()
fail() { echo "FAIL: $*"; FAILURES+=("$*"); }

# 通配监听（IPv4 0.0.0.0 或 Go 双栈 [::]，后者 v6only=0 同样接受 IPv4 局域网连接）
lan_listen_line() {
    local t4 t6
    t4=$(adb shell "cat /proc/net/tcp 2>/dev/null" | tr -d '\r' \
        | awk -v p="00000000:$PORT_HEX" '$2 == p && $4 == "0A" { print }')
    t6=$(adb shell "cat /proc/net/tcp6 2>/dev/null" | tr -d '\r' \
        | awk -v p="00000000000000000000000000000000:$PORT_HEX" '$2 == p && $4 == "0A" { print }')
    if [ -n "$t4" ]; then echo "$t4"; return 0; fi
    if [ -n "$t6" ]; then echo "$t6"; return 0; fi
    return 1
}

# 回环监听行（VPN 模式内核应绑 127.0.0.1:1081）
loop_listen_line() {
    adb shell "cat /proc/net/tcp 2>/dev/null" | tr -d '\r' \
        | awk -v p="0100007F:$PORT_HEX" '$2 == p && $4 == "0A" { print }'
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
[ -z "$(lan_listen_line)" ] || fail "前置状态异常：1081 已在通配地址监听"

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
# 保活引导框（CMP-495，仅首次切换出现）：点「以后再说」，不打开系统设置页
GUIDE=0
for i in 1 2 3; do
    if tap_text "ui_port_guide_$i" "以后再说"; then GUIDE=1; break; fi
    sleep 1
done
echo "keepalive guide dismissed=$GUIDE（0=未出现，老用户已看过也放行）"
diag "切模式 + 风险确认后"

say "硬门：仅端口模式监听 0.0.0.0:1081（Go 通配地址可能落为双栈 [::]:1081，IPv4 同样可达；最多等 60s）"
LISTEN=""
for i in $(seq 1 30); do
    LISTEN=$(lan_listen_line)
    [ -n "$LISTEN" ] && break
    sleep 2
done
echo "--- listen ---"; echo "${LISTEN:-<none>}"
[ -n "$LISTEN" ] || fail "1081 未在通配地址监听（/proc/net/tcp{,6} 无 LISTEN :0439）"
diag "监听等待后"

say "硬门：应用取到局域网 IPv4（页面同源枚举）"
adb shell "ip -4 addr show 2>/dev/null | grep inet" | tr -d '\r' | head -6
HINT_LOG=$(adb logcat -d 2>/dev/null | grep 'port hint' | tail -1 | tr -d '\r')
echo "logcat: ${HINT_LOG:-<none>}"

say "硬门：仅端口模式不建 tun0"
TUN0=$(adb shell "ip -o addr show tun0 2>/dev/null" | tr -d '\r')
echo "tun0: ${TUN0:-<none>}"
[ -z "$TUN0" ] || fail "仅端口模式不应建立 tun0"

say "硬门：PortOnlyService 前台运行"
SVC=$(adb shell "dumpsys activity services $PKG" | tr -d '\r')
echo "$SVC" | grep -q 'PortOnlyService' || fail "PortOnlyService 未在运行"
echo "$SVC" | grep -q 'isForeground=true' || fail "PortOnlyService 不是前台服务（isForeground=true 未出现）"

say "硬门：页面显示局域网 IPv4:1081（且不出现 127.0.0.1:1081）"
# 地址行在首屏下方（uiautomator dump 会省略屏幕外节点）：按 resource-id 读 socksHint 文本，
# 找不到就滚动（从状态卡区域起手，避免落在按钮上）最多 6 轮。
SIZE=$(adb shell wm size 2>/dev/null | head -1 | awk '{print $NF}')
W=$(echo "${SIZE:-1080x1920}" | cut -dx -f1)
H=$(echo "${SIZE:-1080x1920}" | cut -dx -f2)
HINT=""
HINT_TEXT=""
for i in 1 2 3 4 5 6; do
    dump_ui "port_page_$i"
    HINT=$(python3 - "$i" <<'PY'
import re, sys
try:
    xml = open('/tmp/port_page_%s.xml' % sys.argv[1], encoding='utf-8').read()
except OSError:
    print('-')
    raise SystemExit(0)
m = re.search(r'<node[^>]*resource-id="com.callacat.ccspeed:id/socksHint"[^>]*>', xml)
txt = ''
if m:
    t = re.search(r'text="([^"]*)"', m.group(0))
    txt = t.group(1) if t else ''
hit = re.search(r'([0-9]{1,3}(?:\.[0-9]{1,3}){3}:1081)', txt)
print((hit.group(1) if hit else '-') + '|' + (txt if txt else '-'))
PY
)
    HINT_TEXT="${HINT#*|}"
    HINT="${HINT%%|*}"
    echo "round $i: socksHint='${HINT_TEXT}'"
    [ -n "$HINT" ] && [ "$HINT" != "-" ] && break
    adb shell input swipe $((W / 2)) $((H * 30 / 100)) $((W / 2)) $((H * 8 / 100)) 400 >/dev/null 2>&1 || true
    sleep 1
done
echo "页面可连地址: ${HINT_TEXT}"
if [ -z "$HINT" ] || [ "$HINT" = "-" ]; then
    echo "--- 页面文本节点（诊断） ---"
    grep -o 'text="[^"]*"' /tmp/port_page_1.xml 2>/dev/null || true
fi
[ -n "$HINT" ] && [ "$HINT" != "-" ] || fail "页面未显示局域网可连地址"
if echo "$HINT_TEXT" | grep -q '127.0.0.1:1081'; then
    fail "页面仍显示 127.0.0.1:1081"
else
    echo "OK: 页面地址不含 127.0.0.1:1081"
fi

say "硬门：前台保活（HOME + am kill 后服务记录与监听都在）"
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
KEEP_SVC=$(adb shell "dumpsys activity services $PKG" | tr -d '\r')
echo "$KEEP_SVC" | grep -q 'PortOnlyService' || fail "am kill 后 PortOnlyService 记录消失"
echo "$KEEP_SVC" | grep -q 'isForeground=true' || fail "am kill 后 PortOnlyService 不再前台"

say "停止：应用「断开」按钮（与通知「停止」同一 ACTION_STOP 路径）后监听释放"
# 回到 App 点「断开」——adbd shell 对 non-exported 服务 stopservice 可能被拒，不拿它当硬门
adb shell am start -W -n "$PKG/.MainActivity" >/dev/null 2>&1
sleep 3
# 之前为找地址行向下滚过，先回到顶部，保证「断开」按钮在屏内
for _ in 1 2 3; do
    adb shell input swipe $((W / 2)) $((H * 10 / 100)) $((W / 2)) $((H * 60 / 100)) 300 >/dev/null 2>&1 || true
done
sleep 1
STOPPED=0
for i in 1 2 3; do
    if tap_text "ui_port_stop_$i" "断开"; then STOPPED=1; break; fi
    sleep 2
done
[ "$STOPPED" = "1" ] || fail "回到 App 后未找到「断开」按钮"
GONE=""
for i in $(seq 1 10); do
    GONE=$(lan_listen_line)
    [ -z "$GONE" ] && break
    sleep 2
done
diag "断开后"
[ -z "$GONE" ] || fail "停止后 1081 仍在通配地址监听"
echo "--- after stop: native ---"
adb shell "ps -A 2>/dev/null | grep -E 'libccspeed\.so|ccspeed-linux' | grep -v grep || echo 'OK: no ccspeed native process'" | tr -d '\r'

say "验收 #3：切回 VPN 模式 → 内核回到 127.0.0.1:1081 且 tun0 接管（原 VPN 流程不变）"
# 当前已断开、模式仍是「仅端口」；拨回 VPN（关闭开关不需要风险确认）
BACK=0
for i in 1 2 3; do
    if tap_text "ui_vpn_$i" "仅端口模式（局域网 SOCKS5）"; then BACK=1; break; fi
    sleep 2
done
[ "$BACK" = "1" ] || fail "切回 VPN：未找到模式开关"
sleep 2
CONNECT=0
for i in 1 2 3; do
    if tap_text "ui_vpn_connect_$i" "连接"; then CONNECT=1; break; fi
    sleep 2
done
[ "$CONNECT" = "1" ] || fail "切回 VPN：未找到「连接」按钮"
# 历史已授权时不会弹 VpnService 授权框；出现则点掉（容忍）
for i in 1 2 3; do
    tap_text "ui_vpn_auth_$i" "OK" "确定" "允许" "Allow" || break
    sleep 1
done
TUN0=""; LOOP=""; WILD=""
for i in $(seq 1 20); do
    TUN0=$(adb shell "ip -o addr show tun0 2>/dev/null" | tr -d '\r')
    LOOP=$(loop_listen_line)
    WILD=$(lan_listen_line)
    if [ -n "$TUN0" ] && [ -n "$LOOP" ]; then break; fi
    sleep 2
done
echo "tun0: ${TUN0:-<none>}"
echo "loopback 1081: ${LOOP:-<none>}"
echo "wildcard 1081: ${WILD:-<none>}"
[ -n "$TUN0" ] || fail "切回 VPN 后 tun0 未建立"
[ -n "$LOOP" ] || fail "切回 VPN 后内核未回到回环监听 127.0.0.1:1081"
[ -z "$WILD" ] || fail "切回 VPN 后 1081 仍在通配地址监听（端口服务未停干净）"
adb shell am force-stop "$PKG" >/dev/null 2>&1 || true
sleep 2
echo "--- after force-stop: tun0/native ---"
adb shell "ip -o addr show tun0 2>/dev/null || echo 'OK: tun0 gone'" | tr -d '\r'
adb shell "ps -A 2>/dev/null | grep -E 'libccspeed\.so|ccspeed-linux' | grep -v grep || echo 'OK: no ccspeed native process'" | tr -d '\r'

say "结果"
if [ "${#FAILURES[@]}" -gt 0 ]; then
    echo "RESULT: FAIL（${#FAILURES[@]} 项硬门未过）"
    for f in "${FAILURES[@]}"; do echo "  - $f"; done
    exit 1
fi
echo "RESULT: PASS（仅端口模式：0.0.0.0:1081 监听 / 无 tun0 / 前台服务 / 地址显示 / 保活 / 停止释放 / 切回 VPN 全过）"