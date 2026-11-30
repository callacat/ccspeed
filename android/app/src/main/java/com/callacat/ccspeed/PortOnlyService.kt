package com.callacat.ccspeed

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.util.Log

/**
 * 仅端口模式：只起 ccspeed 内核（SOCKS5 监听 0.0.0.0:1081），不建 TUN / 不接管流量。
 * 普通前台服务保活，供同局域网其它设备当 SOCKS5 代理用。
 *
 * 0.0.0.0 无鉴权，等于把节点暴露给同网段所有设备——风险确认与常驻提示在 MainActivity。
 * 内核换监听地址不能原地改，调用方必须先 CcspeedRuntime.stop() 再拉起本服务。
 */
class PortOnlyService : Service() {
    override fun onCreate() {
        super.onCreate()
        // 5s 内必须进前台
        startForegroundNotify()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            // 与 VPN 服务同款：停止自包含，不依赖 onDestroy 一定被回调
            Log.i(TAG, "ACTION_STOP: stop foreground + kernel")
            stopForeground(STOP_FOREGROUND_REMOVE)
            CcspeedRuntime.stop()
            isRunning = false
            // 用户主动停止：看门狗一并停表，否则 10 分钟后会把服务拉回来
            PortKeepaliveWatchdog.cancel(this)
            stopSelf()
            return START_NOT_STICKY
        }
        // 内核在这里起而不是 onCreate：stop() 用 ACTION_STOP 拉起服务时不能顺手起内核
        if (!CcspeedRuntime.running) {
            val ok = CcspeedRuntime.start(this, LISTEN)
            Log.i(TAG, "kernel start=$ok listen=$LISTEN")
        }
        // 内核已在跑：挂上看门狗。START_STICKY 只覆盖「服务进程被杀」，
        // ColorOS 连进程带闹钟一起收的场景靠 10 分钟检查兜底。
        PortKeepaliveWatchdog.arm(this)
        isRunning = true
        return START_STICKY
    }

    /** 最近任务划掉 App：前台服务要保持（与 CcspeedVpnService 一致）。 */
    override fun onTaskRemoved(rootIntent: Intent?) {
        Log.i(TAG, "onTaskRemoved: keep port-only service alive")
    }

    override fun onDestroy() {
        // ACTION_STOP 已停过内核时不再重复 stop：切到 VPN 模式会紧接着拉起新内核，
        // 迟到的 onDestroy 若再 stop 会把刚起的内核杀掉。
        Log.i(TAG, "onDestroy isRunning=$isRunning")
        if (isRunning) CcspeedRuntime.stop()
        isRunning = false
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun startForegroundNotify() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = getSystemService(NotificationManager::class.java)
            mgr.createNotificationChannel(
                NotificationChannel(
                    CHANNEL_ID,
                    getString(R.string.port_notification_channel),
                    NotificationManager.IMPORTANCE_LOW,
                ),
            )
        }
        val contentIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val stopIntent = PendingIntent.getService(
            this,
            1,
            Intent(this, PortOnlyService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val n: Notification = Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_vpn_key)
            .setContentTitle(getString(R.string.port_notification_title))
            .setContentText(getString(R.string.port_notification_text))
            .setContentIntent(contentIntent)
            .setOngoing(true)
            .addAction(Notification.Action.Builder(null, "停止", stopIntent).build())
            .build()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                NOTIFICATION_ID,
                n,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
            )
        } else {
            startForeground(NOTIFICATION_ID, n)
        }
    }

    companion object {
        private const val TAG = "ccspeed-port"
        /** 仅端口模式的监听地址：局域网可达。 */
        const val LISTEN = "0.0.0.0:1081"
        const val PORT = 1081
        private const val CHANNEL_ID = "ccspeed_port"
        private const val NOTIFICATION_ID = 1002
        private const val ACTION_STOP = "com.callacat.ccspeed.action.PORT_STOP"

        @Volatile
        var isRunning = false
            private set

        fun start(context: Context) {
            val i = Intent(context, PortOnlyService::class.java)
            context.startForegroundService(i)
        }

        /** 双路停止（ACTION_STOP 自包含 + stopService 兜底），与 CcspeedVpnService 同款。 */
        fun stop(context: Context) {
            runCatching { context.startService(Intent(context, PortOnlyService::class.java).setAction(ACTION_STOP)) }
                .onFailure { Log.w(TAG, "stop via ACTION_STOP failed: $it") }
            runCatching { context.stopService(Intent(context, PortOnlyService::class.java)) }
                .onFailure { Log.w(TAG, "stopService failed: $it") }
        }
    }
}
