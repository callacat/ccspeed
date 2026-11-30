package com.callacat.ccspeed

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.res.ColorStateList
import android.net.Uri
import android.net.VpnService
import android.os.Bundle
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import com.google.android.material.button.MaterialButton
import com.google.android.material.color.MaterialColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

/**
 * 主界面：连接/断开 + 节点状态 + 控制台入口。
 * 业务 UI 仍在 Web 控制台，这里只展示运行状态并提供入口。
 */
class MainActivity : AppCompatActivity() {
    private lateinit var statusTitle: TextView
    private lateinit var statusDetail: TextView
    private lateinit var toggleButton: MaterialButton
    private lateinit var crashText: TextView
    private lateinit var versionText: TextView

    private var wantVpn = false
    /** 最近一次发起连接的时刻（uptimeMillis），用于区分「正在启动」与「被顶掉」。 */
    private var lastStartAt = 0L
    private var statusJob: Job? = null
    /** 每次进入前台只查一次更新，避免来回切页反复请求。 */
    private var updateChecked = false
    private var updateJob: Job? = null

    private val vpnStateReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                CcspeedVpnService.ACTION_VPN_CONFLICT -> runOnUiThread {
                    wantVpn = false
                    renderRunning(CcspeedRuntime.runningFlow.value)
                    statusDetail.text = getString(R.string.vpn_conflict)
                    Toast.makeText(this@MainActivity, R.string.vpn_conflict, Toast.LENGTH_LONG).show()
                }
                // 用户从系统状态栏/设置断开 VPN：壳要自己回到未连接态，不能等用户手动点
                CcspeedVpnService.ACTION_VPN_REVOKED -> runOnUiThread {
                    wantVpn = false
                    renderRunning(CcspeedRuntime.runningFlow.value)
                    statusDetail.text = getString(R.string.main_status_idle_hint)
                    Toast.makeText(this@MainActivity, R.string.vpn_revoked, Toast.LENGTH_SHORT).show()
                }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Thread.setDefaultUncaughtExceptionHandler { _, throwable ->
            try {
                CcspeedRuntime.crashLogFile.writeText(throwable.stackTrace.joinToString("\n") { it.toString() })
            } catch (_: Throwable) {}
        }
        setContentView(R.layout.activity_main)

        statusTitle = findViewById(R.id.statusTitle)
        statusDetail = findViewById(R.id.statusDetail)
        toggleButton = findViewById(R.id.toggleButton)
        crashText = findViewById(R.id.crashText)
        versionText = findViewById(R.id.versionText)
        versionText.text = getString(R.string.main_version, currentVersion())

        toggleButton.setOnClickListener {
            if (wantVpn || CcspeedRuntime.runningFlow.value) onStopClicked() else onStartClicked()
        }
        findViewById<MaterialButton>(R.id.consoleButton).setOnClickListener {
            startActivity(Intent(this, ConsoleActivity::class.java))
        }
        findViewById<MaterialButton>(R.id.appsButton).setOnClickListener {
            startActivity(Intent(this, PerAppProxyActivity::class.java))
        }

        showCrashLogIfAny()
        registerReceiver(
            vpnStateReceiver,
            IntentFilter().apply {
                addAction(CcspeedVpnService.ACTION_VPN_CONFLICT)
                addAction(CcspeedVpnService.ACTION_VPN_REVOKED)
            },
            Context.RECEIVER_NOT_EXPORTED,
        )

        lifecycleScope.launch {
            CcspeedRuntime.runningFlow.collect { renderRunning(it) }
        }
    }

    override fun onResume() {
        super.onResume()
        // 以实际运行状态为准：VPN 可能在 App 不在前台时被其他 VPN 顶掉或被系统回收，
        // 那时 receiver 已注销、ACTION_VPN_REVOKED 广播被丢掉，wantVpn 会永久卡在 true，
        // 界面就会出现「按钮=断开 / 状态=未连接」。超过启动宽限期仍未跑起来就认定意图失效。
        val running = CcspeedRuntime.runningFlow.value
        if (wantVpn && !running &&
            SystemClock.elapsedRealtime() - lastStartAt > START_GRACE_MS
        ) {
            wantVpn = false
        }
        renderRunning(running)
        if (!updateChecked) {
            updateChecked = true
            checkUpdate()
        }
    }

    override fun onPause() {
        super.onPause()
        updateChecked = false
        updateJob?.cancel()
        updateJob = null
    }

    private fun currentVersion(): String = BuildConfig.VERSION_NAME.trimStart('v')

    /** 走本机核心 /api/update（6h 缓存）；核心未启动时重试数次，全失败则静默保持当前版本号。 */
    private fun checkUpdate() {
        updateJob = lifecycleScope.launch {
            repeat(UPDATE_RETRIES) { attempt ->
                val info = withContext(Dispatchers.IO) { runCatching { fetchUpdate() }.getOrNull() }
                if (info != null) {
                    renderUpdate(info)
                    return@launch
                }
                if (attempt < UPDATE_RETRIES - 1) delay(UPDATE_RETRY_DELAY_MS)
            }
        }
    }

    private fun renderUpdate(info: UpdateInfo) {
        if (info.hasUpdate && info.latest.isNotBlank()) {
            versionText.text = getString(
                R.string.main_version_update,
                currentVersion(),
                info.latest.trimStart('v'),
            )
            versionText.setTextColor(
                MaterialColors.getColor(versionText, com.google.android.material.R.attr.colorPrimary),
            )
            if (info.url.isNotBlank()) {
                versionText.isClickable = true
                versionText.setOnClickListener { openExternal(info.url) }
            }
        } else {
            versionText.text = getString(R.string.main_version, currentVersion())
        }
    }

    private fun fetchUpdate(): UpdateInfo? {
        val conn = (URL("http://127.0.0.1:28981/api/update").openConnection() as HttpURLConnection).apply {
            connectTimeout = 800
            readTimeout = 5000
        }
        return try {
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val json = JSONObject(body)
            UpdateInfo(
                latest = json.optString("latest"),
                hasUpdate = json.optBoolean("has_update"),
                url = json.optString("url"),
            )
        } finally {
            conn.disconnect()
        }
    }

    private fun openExternal(url: String) {
        runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }
            .onFailure { Log.w(TAG, "open $url failed: $it") }
    }

    private data class UpdateInfo(val latest: String, val hasUpdate: Boolean, val url: String)

    private fun showCrashLogIfAny() {
        try {
            val crashFile = CcspeedRuntime.crashLogFile
            if (!crashFile.exists()) return
            val preview = crashFile.readText().trim().split("\n").take(2).joinToString(" | ")
            if (preview.isNotEmpty()) {
                crashText.text = getString(R.string.main_crash, preview)
                crashText.visibility = TextView.VISIBLE
                Log.w(TAG, "crash log found: $preview")
            }
        } catch (_: Throwable) {}
    }

    /** 按钮跟随「意图或实际运行」：授权弹窗/启动失败时也能点断开收尾。 */
    private fun renderToggle() {
        val active = wantVpn || CcspeedRuntime.runningFlow.value
        toggleButton.text =
            getString(if (active) R.string.main_btn_disconnect else R.string.main_btn_connect)
        val bgAttr =
            if (active) com.google.android.material.R.attr.colorError
            else com.google.android.material.R.attr.colorPrimary
        val fgAttr =
            if (active) com.google.android.material.R.attr.colorOnError
            else com.google.android.material.R.attr.colorOnPrimary
        toggleButton.backgroundTintList =
            ColorStateList.valueOf(MaterialColors.getColor(toggleButton, bgAttr))
        toggleButton.setTextColor(MaterialColors.getColor(toggleButton, fgAttr))
    }

    private fun renderRunning(running: Boolean) {
        renderToggle()
        // 三态：已连接 / 连接中（点了连接但 VPN 还没起来：等授权、启动中）/ 未连接。
        // 按钮用 wantVpn||running，状态必须用同一口径，否则会出现「按钮写着断开、状态写着未连接」。
        val pending = !running && wantVpn
        statusTitle.text = getString(
            when {
                running -> R.string.main_status_connected
                pending -> R.string.main_status_pending
                else -> R.string.main_status_disconnected
            },
        )
        statusTitle.setTextColor(
            MaterialColors.getColor(
                statusTitle,
                if (running || pending) com.google.android.material.R.attr.colorPrimary
                else com.google.android.material.R.attr.colorOnSurface,
            ),
        )

        if (!running) {
            statusDetail.text =
                getString(
                    if (pending) R.string.main_status_pending_hint
                    else R.string.main_status_idle_hint,
                )
            statusJob?.cancel()
            statusJob = null
            return
        }
        statusDetail.text = getString(R.string.main_status_connecting)
        startStatusPolling()
    }

    /** 轮询本机 Web 控制台 /api/status，展示当前节点、地区与延迟。 */
    private fun startStatusPolling() {
        if (statusJob?.isActive == true) return
        statusJob = lifecycleScope.launch {
            while (isActive) {
                val info = withContext(Dispatchers.IO) { runCatching { fetchNodeStatus() }.getOrNull() }
                if (!CcspeedRuntime.runningFlow.value) break
                statusDetail.text = when {
                    info == null -> getString(R.string.main_status_no_info)
                    info.name.isBlank() -> getString(R.string.main_status_picking)
                    else -> getString(
                        R.string.main_status_detail,
                        info.name,
                        info.group,
                        info.latencyMs,
                    )
                }
                delay(5000)
            }
        }
    }

    private fun fetchNodeStatus(): NodeStatus? {
        val conn = (URL("http://127.0.0.1:28981/api/status").openConnection() as HttpURLConnection).apply {
            connectTimeout = 800
            readTimeout = 1500
        }
        return try {
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val json = JSONObject(body)
            NodeStatus(
                name = json.optString("node_name"),
                group = json.optString("node_group"),
                latencyMs = json.optInt("latency_ms"),
            )
        } finally {
            conn.disconnect()
        }
    }

    private data class NodeStatus(val name: String, val group: String, val latencyMs: Int)

    override fun onDestroy() {
        super.onDestroy()
        statusJob?.cancel()
        try { unregisterReceiver(vpnStateReceiver) } catch (_: Throwable) {}
    }

    private fun onStartClicked() {
        val intent: Intent? = VpnService.prepare(this)
        wantVpn = true
        lastStartAt = SystemClock.elapsedRealtime()
        // 必须同时刷状态：只刷按钮会出现「按钮=断开 / 状态=未连接」的矛盾（东哥截图报过）
        renderRunning(CcspeedRuntime.runningFlow.value)
        if (intent != null) {
            startActivityForResult(intent, REQ_VPN)
        } else {
            startVpn()
        }
    }

    private fun onStopClicked() {
        wantVpn = false
        CcspeedVpnService.stop(this)
        CcspeedRuntime.stop()
        renderToggle()
        Log.i(TAG, "user stopped")
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == REQ_VPN) {
            if (resultCode == RESULT_OK) {
                wantVpn = true
                lastStartAt = SystemClock.elapsedRealtime()
                startVpn()
            } else {
                wantVpn = false
                renderRunning(CcspeedRuntime.runningFlow.value)
                statusDetail.text = getString(R.string.vpn_auth_denied)
            }
        }
        super.onActivityResult(requestCode, resultCode, data)
    }

    private fun startVpn() {
        CcspeedVpnService.start(this)
        // 放在 VPN 拉起之后：先走完 VpnService 授权弹窗，再引导电池白名单，避免两层对话框叠加。
        if (!isIgnoringBatteryOptimizations()) {
            Log.i(TAG, "not whitelisted, prompting battery optimization whitelist")
            requestIgnoreBatteryOptimizations()
        }
    }

    /** ColorOS 等 ROM 会清理后台 service 导致 VPN 中断，引导用户加白。 */
    private fun isIgnoringBatteryOptimizations(): Boolean = runCatching {
        getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
    }.getOrDefault(true)

    private fun requestIgnoreBatteryOptimizations() {
        runCatching {
            startActivity(
                Intent(
                    Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                    Uri.parse("package:$packageName"),
                ),
            )
        }.onFailure { Log.w(TAG, "battery exemption request failed: $it") }
    }

    companion object {
        private const val TAG = "ccspeed-main"
        private const val REQ_VPN = 1001
        // 冷启动时核心可能还没起来：重试 10 次 / 2s 间隔，覆盖约 20s 启动窗口
        private const val UPDATE_RETRIES = 10
        private const val UPDATE_RETRY_DELAY_MS = 2000L
        /** 点了连接后给 VPN 启动留的宽限期；超过这个时间还没跑起来就认定意图失效（被顶掉/启动失败）。 */
        private const val START_GRACE_MS = 5000L
    }
}