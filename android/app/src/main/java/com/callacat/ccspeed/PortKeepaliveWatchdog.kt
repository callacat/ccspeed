package com.callacat.ccspeed

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.util.Log

private const val TAG = "ccspeed-keepalive"

/**
 * 仅端口模式保活看门狗（CMP-495）。
 *
 * 内核是 App 主进程的 ProcessBuilder 子进程，前台服务被 ColorOS 收掉时内核跟着掉。
 * 用 AlarmManager 每 10 分钟一次检查兜底：掉了且模式仍是「仅端口」才重新拉起，
 * 不依赖 App 主进程是否活着；切回 VPN 模式则取消闹钟，绝不与 VpnService 抢端口。
 *
 * force-stop 会清掉挂起的闹钟（系统行为，无解），因此 MainActivity.onResume 会补挂；
 * 开机自启走 BOOT_COMPLETED。
 */
class PortKeepaliveReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED -> {
                Log.i(TAG, "boot completed: mode=${ProxyMode.mode(context)}")
                if (ProxyMode.mode(context) == ProxyMode.MODE_PORT) {
                    checkAndRestart(context)
                    PortKeepaliveWatchdog.arm(context)
                }
            }
            PortKeepaliveWatchdog.ACTION_CHECK -> {
                checkAndRestart(context)
                PortKeepaliveWatchdog.arm(context)
            }
        }
    }

    /** 仅端口模式下内核不在跑了就重新拉起；不是仅端口模式则停表。 */
    private fun checkAndRestart(context: Context) {
        val app = context.applicationContext
        if (ProxyMode.mode(app) != ProxyMode.MODE_PORT) {
            PortKeepaliveWatchdog.cancel(app)
            return
        }
        if (CcspeedRuntime.running) return
        Log.w(TAG, "watchdog: kernel not running, restarting port-only")
        // 精确闹钟广播里允许起前台服务（用户开启仅端口模式的延续动作）；
        // 被 ROM 拒了（ForegroundServiceStartNotAllowed）也别崩，退回只拉内核。
        runCatching { PortOnlyService.start(app) }
            .onFailure {
                Log.w(TAG, "restart service failed: $it, kernel-only fallback")
                runCatching { CcspeedRuntime.start(app, PortOnlyService.LISTEN) }
                    .onFailure { e -> Log.w(TAG, "kernel-only restart failed: $e") }
            }
    }
}

object PortKeepaliveWatchdog {
    const val ACTION_CHECK = "com.callacat.ccspeed.action.PORT_KEEPALIVE_CHECK"
    private const val INTERVAL_MS = 30 * 60 * 1000L

    private fun pendingIntent(context: Context): PendingIntent =
        PendingIntent.getBroadcast(
            context,
            0,
            Intent(context, PortKeepaliveReceiver::class.java).setAction(ACTION_CHECK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

    /** 幂等：重复调用只替换同一个挂起闹钟。 */
    fun arm(context: Context) {
        val app = context.applicationContext
        runCatching {
            val am = app.getSystemService(AlarmManager::class.java)
            val at = SystemClock.elapsedRealtime() + INTERVAL_MS
            // 不用 _WAKEUP：「检查内核是否还活着」不需要立刻执行，非唤醒闹钟不打断 Doze，
            // 系统能进深度睡眠（东哥实测 WAKEUP + 10min 组合很耗电，这是主因）。
            // 选 ELAPSED_REALTIME 而非 RTC：不受用户改系统时钟影响；elapsedRealtime 重启归零
            // 只会让那次检查自然延后，不会造成集中唤醒。
            try {
                am.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME, at, pendingIntent(app))
                Log.i(TAG, "armed(exact, no-wakeup) +${INTERVAL_MS}ms")
            } catch (se: SecurityException) {
                // Android 13+ 精确闹钟要用户单独授权（SCHEDULE_EXACT_ALARM 默认拒）：
                // 退 setAndAllowWhileIdle 不需任何权限，Doze 期间还会合并到维护窗口执行。
                am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME, at, pendingIntent(app))
                Log.w(TAG, "armed(inexact, no-wakeup, exact-alarm denied) +${INTERVAL_MS}ms")
            }
        }.onFailure { Log.w(TAG, "arm failed: $it") }
    }

    fun cancel(context: Context) {
        val app = context.applicationContext
        runCatching {
            app.getSystemService(AlarmManager::class.java).cancel(pendingIntent(app))
            Log.i(TAG, "cancelled")
        }
    }
}