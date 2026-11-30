package com.callacat.ccspeed

import android.animation.ArgbEvaluator
import android.animation.ValueAnimator
import android.animation.ObjectAnimator
import android.animation.PropertyValuesHolder
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.res.ColorStateList
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.InsetDrawable
import android.graphics.Typeface
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import android.view.animation.AccelerateDecelerateInterpolator
import android.view.animation.DecelerateInterpolator
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.SimpleAdapter
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import com.google.android.material.bottomsheet.BottomSheetDialog
import com.google.android.material.button.MaterialButton
import com.google.android.material.color.MaterialColors
import com.google.android.material.materialswitch.MaterialSwitch
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale
import kotlinx.coroutines.delay
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.isActive
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject

/**
 * 主界面：连接/断开 + 节点状态 + 控制台入口。
 * 业务 UI 仍在 Web 控制台，这里只展示运行状态并提供入口。
 */
class MainActivity : AppCompatActivity() {
    private lateinit var statusTitle: TextView
    private lateinit var statusDetail: TextView
    private lateinit var statusDot: View
    private lateinit var metricLatency: TextView
    private lateinit var metricLoss: TextView
    private lateinit var metricRegion: TextView
    private lateinit var toggleButton: MaterialButton
    private lateinit var crashText: TextView
    private lateinit var versionText: TextView
    private lateinit var regionScroll: HorizontalScrollView
    private lateinit var regionRow: LinearLayout
    private lateinit var regionDots: LinearLayout
    private lateinit var sessionText: TextView
    private lateinit var appearanceText: TextView
    private lateinit var portModeSwitch: MaterialSwitch
    private lateinit var socksHint: TextView
    private lateinit var portWarnText: TextView
    /** 程序内改 switch 选中态时置位，避免回调把「渲染」当成「用户操作」。 */
    private var syncingPortSwitch = false

    private var wantVpn = false
    /** 连接态呼吸脉冲动画（renderRunning 里按 running 启停）。 */
    private var pulse: ObjectAnimator? = null
    /** 最近一次成功拉到的节点状态；线路弹层/地区卡片用它标注「当前」。 */
    private var lastStatus: NodeStatus? = null
    /** 最近一次发起连接的时刻（uptimeMillis），用于区分「正在启动」与「被顶掉」。 */
    private var lastStartAt = 0L
    private var statusJob: Job? = null
    private var sessionJob: Job? = null
    /** 本次连接是否已拉过节点列表（地区卡片只在连接期间刷新）。 */
    private var regionsLoaded = false

    /** 地区卡片：group → 视图。 */
    private class RegionCard(val group: String, val root: View, val latency: TextView)
    private val regionCards = linkedMapOf<String, RegionCard>()
    private val dotViews = mutableListOf<View>()
    /** 最近一次 /api/nodes 结果（缓存到 SharedPreferences，冷启动也能先显示地区）。 */
    private var nodesCache: List<LineNode> = emptyList()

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
        statusDot = findViewById(R.id.statusDot)
        metricLatency = findViewById(R.id.metricLatency)
        metricLoss = findViewById(R.id.metricLoss)
        metricRegion = findViewById(R.id.metricRegion)
        toggleButton = findViewById(R.id.toggleButton)
        crashText = findViewById(R.id.crashText)
        versionText = findViewById(R.id.versionText)
        regionScroll = findViewById(R.id.regionScroll)
        regionRow = findViewById(R.id.regionRow)
        regionDots = findViewById(R.id.regionDots)
        sessionText = findViewById(R.id.sessionText)
        appearanceText = findViewById(R.id.appearanceText)
        portModeSwitch = findViewById(R.id.portModeSwitch)
        socksHint = findViewById(R.id.socksHint)
        portWarnText = findViewById(R.id.portWarnText)
        portModeSwitch.setOnCheckedChangeListener { _, checked ->
            if (!syncingPortSwitch) onPortModeToggled(checked)
        }
        renderPortUi()
        versionText.text = getString(R.string.main_version, currentVersion())
        // 无更新时可点击手动再查一次（有更新时 renderUpdate 会把点击改成打开浏览器）
        versionText.setOnClickListener { forceCheckUpdate() }

        toggleButton.setOnClickListener {
            if (wantVpn || CcspeedRuntime.runningFlow.value) onStopClicked() else onStartClicked()
        }
        findViewById<MaterialButton>(R.id.linesButton).setOnClickListener {
            showLineSheet()
        }
        appearanceText.setOnClickListener { showAppearanceDialog() }
        regionScroll.setOnScrollChangeListener { _, _, _, _, _ -> updateScrollHint() }

        // 冷启动（未连接时核心不跑）先用上次缓存的节点列表把地区卡片画出来
        nodesCache = loadNodesCache()
        if (nodesCache.isNotEmpty()) buildRegionCards(groupNodes(nodesCache))
        renderAppearance()
        findViewById<MaterialButton>(R.id.consoleButton).setOnClickListener {
            startActivity(Intent(this, ConsoleActivity::class.java))
            overridePendingTransition(android.R.anim.fade_in, android.R.anim.fade_out)
        }
        findViewById<MaterialButton>(R.id.appsButton).setOnClickListener {
            startActivity(Intent(this, PerAppProxyActivity::class.java))
            overridePendingTransition(android.R.anim.fade_in, android.R.anim.fade_out)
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
        renderAppearance()
        renderPortUi()
        // force-stop 会清掉挂起的闹钟：重新打开 App 时补挂看门狗（CMP-495）
        if (ProxyMode.mode(this) == ProxyMode.MODE_PORT) PortKeepaliveWatchdog.arm(this)
        if (running && !regionsLoaded) refreshRegions()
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
    /** 手动触发一次检查（点版本号）：只重试 2 次，避免用户等 20 秒。 */
    private fun forceCheckUpdate() {
        if (updateJob?.isActive == true) return
        versionText.text = getString(R.string.main_version_checking)
        updateJob = lifecycleScope.launch {
            repeat(2) { attempt ->
                val info = withContext(Dispatchers.IO) { runCatching { fetchUpdate() }.getOrNull() }
                if (info != null) {
                    renderUpdate(info)
                    return@launch
                }
                if (attempt < 1) delay(1500)
            }
            versionText.text = getString(R.string.main_version_check_failed)
        }
    }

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
            versionText.setTextColor(
                MaterialColors.getColor(versionText, com.google.android.material.R.attr.colorOnSurfaceVariant),
            )
            versionText.isClickable = true
            versionText.setOnClickListener { forceCheckUpdate() }
        }
    }

    private fun fetchUpdate(): UpdateInfo? {
        // 优先核心（带 6h 缓存，省 GitHub 限流）；核心没起来（未连 VPN 时正常）则直连 GitHub。
        runCatching { fetchUpdateViaCore() }.getOrNull()?.let { return it }
        return runCatching { fetchUpdateDirect() }.getOrNull()
    }

    /** 直连 GitHub Release API：不依赖核心，App 一打开就能查。 */
    private fun fetchUpdateDirect(): UpdateInfo? {
        val conn = (URL("https://api.github.com/repos/callacat/ccspeed/releases/latest")
            .openConnection() as HttpURLConnection).apply {
            connectTimeout = 4000
            readTimeout = 8000
            setRequestProperty("User-Agent", "ccspeed-android")
            setRequestProperty("Accept", "application/vnd.github+json")
        }
        return try {
            if (conn.responseCode != 200) return null
            val json = JSONObject(conn.inputStream.bufferedReader().use { it.readText() })
            val latest = json.optString("tag_name").trim().trimStart('v', 'V')
            if (latest.isEmpty()) return null
            UpdateInfo(
                latest = latest,
                hasUpdate = cmpVersion(latest, currentVersion()) > 0,
                url = json.optString("html_url"),
            )
        } finally {
            conn.disconnect()
        }
    }

    /** 版本号逐段数字比较（10.0.0 > 9.0.0，字符串比会错）。 */
    private fun cmpVersion(a: String, b: String): Int {
        fun parts(v: String) = v.trimStart('v', 'V').split('.').map { seg ->
            seg.takeWhile { it.isDigit() }.toIntOrNull() ?: 0
        }
        val pa = parts(a)
        val pb = parts(b)
        for (i in 0 until maxOf(pa.size, pb.size)) {
            val x = pa.getOrElse(i) { 0 }
            val y = pb.getOrElse(i) { 0 }
            if (x != y) return x.compareTo(y)
        }
        return 0
    }

    private fun fetchUpdateViaCore(): UpdateInfo? {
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
        updatePortHint()
        // 连接态呼吸脉冲：对齐 ourplay-cli 的 startPulse（按钮 1.0→1.05 往复）
        if (running) startPulse() else stopPulse()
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
        // 状态圆点：绿=已连接 / 黄=连接中 / 灰=未连接（颜色过渡 200ms）
        animateDotColor(
            ContextCompat.getColor(
                this,
                when {
                    running -> R.color.state_connected
                    pending -> R.color.state_connecting
                    else -> R.color.state_idle
                },
            ),
        )

        if (!running) {
            statusDetail.text =
                getString(
                    if (pending) R.string.main_status_pending_hint
                    else R.string.main_status_idle_hint,
                )
            lastStatus = null
            regionsLoaded = false
            renderMetrics(null)
            renderRegionCards()
            sessionJob?.cancel()
            sessionJob = null
            // 断开后会话计数归零（核心进程随之退出，这里直接显示零值）
            sessionText.text = getString(R.string.session_idle)
            statusJob?.cancel()
            statusJob = null
            return
        }
        statusDetail.text = getString(R.string.main_status_connecting)
        startStatusPolling()
        startSessionTicker()
        if (!regionsLoaded) refreshRegions()
    }

    // ---------------------------------------------------------------- 动效

    /** 连接态按钮呼吸脉冲（对齐 ourplay-cli）：1.0 ↔ 1.05，900ms 往复。 */
    private fun startPulse() {
        if (pulse?.isStarted == true) return
        pulse = ObjectAnimator.ofPropertyValuesHolder(
            toggleButton,
            PropertyValuesHolder.ofFloat(View.SCALE_X, 1f, 1.05f),
            PropertyValuesHolder.ofFloat(View.SCALE_Y, 1f, 1.05f),
        ).apply {
            duration = 900
            repeatCount = ObjectAnimator.INFINITE
            repeatMode = ObjectAnimator.REVERSE
            interpolator = AccelerateDecelerateInterpolator()
            start()
        }
    }

    private fun stopPulse() {
        pulse?.cancel()
        pulse = null
        toggleButton.scaleX = 1f
        toggleButton.scaleY = 1f
    }

    /** 状态圆点颜色过渡（200ms），避免绿/黄/灰硬切。 */
    private fun animateDotColor(target: Int) {
        val current = statusDot.backgroundTintList?.defaultColor ?: target
        if (current == target) return
        ValueAnimator.ofObject(ArgbEvaluator(), current, target).apply {
            duration = 200
            addUpdateListener {
                statusDot.backgroundTintList =
                    ColorStateList.valueOf(it.animatedValue as Int)
            }
            start()
        }
    }

    /** 指标数字滚动（400ms）：延迟从旧值滚到新值，避免每 5s 硬跳。target 为 null 时直接显示 — */
    private fun animateMetric(tv: TextView, target: Int?, suffix: String = "", fromText: String = "") {
        if (target == null) {
            tv.text = DASH
            return
        }
        val current = tv.text.toString().removeSuffix(suffix).removeSuffix(fromText).toIntOrNull() ?: 0
        if (current == target) {
            tv.text = "$target$suffix"
            return
        }
        ValueAnimator.ofInt(current, target).apply {
            duration = 400
            interpolator = DecelerateInterpolator()
            addUpdateListener { tv.text = "${it.animatedValue}$suffix" }
            start()
        }
    }

    /** 地区卡片选中态缩放（150ms）。 */
    private fun animateCardSelected(v: View, selected: Boolean) {
        val scale = if (selected) 1.03f else 1f
        v.animate().scaleX(scale).scaleY(scale).setDuration(150)
            .setInterpolator(DecelerateInterpolator()).start()
    }

    /** 轮询本机 Web 控制台 /api/status，展示当前节点、地区与延迟。 */
    private fun startStatusPolling() {
        if (statusJob?.isActive == true) return
        statusJob = lifecycleScope.launch {
            while (isActive) {
                val info = withContext(Dispatchers.IO) { runCatching { fetchNodeStatus() }.getOrNull() }
                if (!CcspeedRuntime.runningFlow.value) break
                lastStatus = info
                renderMetrics(info)
                renderRegionCards()
                statusDetail.text = when {
                    info == null -> getString(R.string.main_status_no_info)
                    info.name.isBlank() -> getString(R.string.main_status_picking)
                    else -> getString(R.string.main_status_detail, info.name)
                }
                delay(5000)
            }
        }
    }

    /**
     * 三格指标：延迟 / 丢包 / 出口地区。接口失败、未连接、节点未选定、
     * 线路整体不可用（丢包 100%）时一律显示 —，不展示陈旧值或编造值。
     */
    private fun renderMetrics(info: NodeStatus?) {
        val usable = info?.takeIf { it.name.isNotBlank() && it.lossPct < 100 }
        // 数字滚动：延迟滚动计数，丢包/地区直接替换（它们是字符串/百分比，滚动无意义）
        animateMetric(metricLatency, if (usable != null && usable.latencyMs > 0) usable.latencyMs else null)
        metricLoss.text =
            if (usable != null && usable.lossPct >= 0) "${usable.lossPct}%" else DASH
        metricRegion.text =
            if (usable != null && usable.group.isNotBlank()) usable.group else DASH
    }

    /** 切线路后立即拉一次状态，不等 5s 轮询的下一个 tick。 */
    private fun refreshStatusNow() {
        statusJob?.cancel()
        statusJob = null
        startStatusPolling()
    }

    // ---------------------------------------------------------------- 地区横选

    private fun groupNodes(nodes: List<LineNode>): LinkedHashMap<String, MutableList<LineNode>> {
        val out = LinkedHashMap<String, MutableList<LineNode>>()
        for (n in nodes) {
            val g = n.group.ifBlank { "其他" }
            out.getOrPut(g) { mutableListOf() }.add(n)
        }
        return out
    }

    private fun buildRegionCards(groups: Map<String, List<LineNode>>) {
        regionRow.removeAllViews()
        regionCards.clear()
        val inflater = LayoutInflater.from(this)
        for (group in groups.keys) {
            val v = inflater.inflate(R.layout.item_region, regionRow, false)
            v.findViewById<TextView>(R.id.regionFlag).text = Regions.flagOf(group)
            v.findViewById<TextView>(R.id.regionName).text = group
            val latency = v.findViewById<TextView>(R.id.regionLatency)
            v.setOnClickListener { onRegionClicked(group) }
            regionRow.addView(v)
            regionCards[group] = RegionCard(group, v, latency)
        }
        buildRegionDots(groups.size)
        renderRegionCards()
    }

    private fun buildRegionDots(count: Int) {
        regionDots.removeAllViews()
        dotViews.clear()
        if (count <= 1) {
            regionDots.visibility = View.GONE
            return
        }
        regionDots.visibility = View.VISIBLE
        for (i in 0 until count) {
            val dot = View(this)
            dot.layoutParams = LinearLayout.LayoutParams(dp(18), dp(18))
            dot.setOnClickListener { regionScroll.smoothScrollTo(i * cardStep(), 0) }
            regionDots.addView(dot)
            dotViews.add(dot)
        }
        regionScroll.post { updateScrollHint() }
    }

    private fun cardStep(): Int {
        val first = regionRow.getChildAt(0) ?: return 0
        val lp = first.layoutParams as? LinearLayout.LayoutParams ?: return 0
        return first.width + lp.marginEnd
    }

    private fun dotBackground(active: Boolean): Drawable {
        val color = MaterialColors.getColor(
            regionDots,
            if (active) com.google.android.material.R.attr.colorPrimary
            else com.google.android.material.R.attr.colorOutlineVariant,
        )
        val circle = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(color)
        }
        return InsetDrawable(circle, dp(6))
    }

    /** 分页点跟随横向滚动位置高亮（布局完成前 step=0，跳过）。 */
    private fun updateScrollHint() {
        if (!::regionScroll.isInitialized || dotViews.isEmpty()) return
        val step = cardStep()
        if (step <= 0) return
        val active = ((regionScroll.scrollX + step / 2) / step).coerceIn(0, dotViews.size - 1)
        dotViews.forEachIndexed { i, v -> v.background = dotBackground(i == active) }
    }

    private fun regionCardBackground(v: View, selected: Boolean): Drawable = GradientDrawable().apply {
        shape = GradientDrawable.RECTANGLE
        cornerRadius = dp(16).toFloat()
        setColor(
            MaterialColors.getColor(
                v,
                if (selected) com.google.android.material.R.attr.colorPrimaryContainer
                else com.google.android.material.R.attr.colorSurfaceVariant,
            ),
        )
        if (selected) {
            setStroke(dp(2), MaterialColors.getColor(v, com.google.android.material.R.attr.colorPrimary))
        }
    }

    /** 选中态高亮当前节点所在地区；延迟只显示当前地区（其他地区未测，显示 —）。 */
    private fun renderRegionCards() {
        val selected = lastStatus?.group.orEmpty()
        for ((group, card) in regionCards) {
            val isSel = group == selected
            card.root.background = regionCardBackground(card.root, isSel)
            card.root.alpha = if (isSel) 1f else 0.72f
            animateCardSelected(card.root, isSel)
            val ms = if (isSel) lastStatus?.latencyMs ?: 0 else 0
            if (ms > 0) {
                card.latency.text = getString(R.string.region_latency_unit, ms)
                card.latency.setTextColor(
                    ContextCompat.getColor(
                        this,
                        when {
                            ms <= 80 -> R.color.state_connected
                            ms <= 180 -> R.color.state_connecting
                            else -> R.color.state_error
                        },
                    ),
                )
            } else {
                card.latency.text = getString(R.string.main_metric_unavailable)
                card.latency.setTextColor(
                    MaterialColors.getColor(card.latency, com.google.android.material.R.attr.colorOnSurfaceVariant),
                )
            }
        }
    }

    private fun onRegionClicked(group: String) {
        if (group == lastStatus?.group) return
        if (!CcspeedRuntime.runningFlow.value) {
            Toast.makeText(this, R.string.region_need_connect, Toast.LENGTH_SHORT).show()
            return
        }
        lifecycleScope.launch {
            val ok = withContext(Dispatchers.IO) { runCatching { postSelectGroup(group) }.getOrDefault(false) }
            if (!ok) {
                Toast.makeText(this@MainActivity, R.string.region_switch_failed, Toast.LENGTH_SHORT).show()
                return@launch
            }
            Toast.makeText(
                this@MainActivity,
                getString(R.string.region_switched, group),
                Toast.LENGTH_SHORT,
            ).show()
            refreshStatusNow()
        }
    }

    /** 连接期间拉一次节点列表；成功则更新缓存并重建地区卡片。 */
    private fun refreshRegions() {
        lifecycleScope.launch {
            val nodes = withContext(Dispatchers.IO) { runCatching { fetchNodes() }.getOrNull() }
            if (nodes.isNullOrEmpty()) return@launch
            regionsLoaded = true
            nodesCache = nodes
            saveNodesCache(nodes)
            buildRegionCards(groupNodes(nodes))
        }
    }

    private fun prefs() = getSharedPreferences(Appearance.PREFS, Context.MODE_PRIVATE)

    private fun saveNodesCache(nodes: List<LineNode>) {
        val arr = JSONArray()
        for (n in nodes) {
            arr.put(JSONObject().put("addr", n.addr).put("name", n.name).put("group", n.group))
        }
        prefs().edit().putString(KEY_NODES_CACHE, arr.toString()).apply()
    }

    private fun loadNodesCache(): List<LineNode> {
        val raw = prefs().getString(KEY_NODES_CACHE, null) ?: return emptyList()
        return runCatching {
            val arr = JSONArray(raw)
            (0 until arr.length()).map { i ->
                val o = arr.getJSONObject(i)
                LineNode(o.optString("addr"), o.optString("name"), o.optString("group"))
            }
        }.getOrDefault(emptyList())
    }

    // ---------------------------------------------------------------- 会话时长 / 流量

    private data class SessionStats(val uptimeS: Long, val bytesUp: Long, val bytesDown: Long)

    /** 每秒刷新一次：时长取核心 /api/stats 的 uptime_s，流量取上下行字节；取不到显示 —。 */
    private fun startSessionTicker() {
        if (sessionJob?.isActive == true) return
        sessionJob = lifecycleScope.launch {
            while (isActive) {
                val stats = withContext(Dispatchers.IO) { runCatching { fetchStats() }.getOrNull() }
                if (!CcspeedRuntime.runningFlow.value) break
                sessionText.text = if (stats == null) {
                    getString(R.string.main_metric_unavailable)
                } else {
                    getString(
                        R.string.session_fmt,
                        fmtDuration(stats.uptimeS),
                        fmtBytes(stats.bytesUp),
                        fmtBytes(stats.bytesDown),
                    )
                }
                delay(1000)
            }
        }
    }

    private fun fetchStats(): SessionStats {
        val conn = (URL("http://127.0.0.1:28981/api/stats").openConnection() as HttpURLConnection).apply {
            connectTimeout = 800
            readTimeout = 1500
        }
        return try {
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val json = JSONObject(body)
            SessionStats(
                uptimeS = json.optLong("uptime_s"),
                bytesUp = json.optLong("bytes_up"),
                bytesDown = json.optLong("bytes_down"),
            )
        } finally {
            conn.disconnect()
        }
    }

    private fun fmtDuration(secs: Long): String =
        String.format(Locale.US, "%02d:%02d:%02d", secs / 3600, (secs % 3600) / 60, secs % 60)

    private fun fmtBytes(b: Long): String = when {
        b < 1024 -> "$b B"
        b < 1024 * 1024 -> String.format(Locale.US, "%.1f KB", b / 1024.0)
        b < 1024L * 1024 * 1024 -> String.format(Locale.US, "%.1f MB", b / 1048576.0)
        else -> String.format(Locale.US, "%.2f GB", b / 1073741824.0)
    }

    // ---------------------------------------------------------------- 外观

    private fun renderAppearance() {
        appearanceText.text = getString(
            R.string.appearance_row,
            getString(Appearance.labelRes(Appearance.mode(this))),
        )
    }

    /** 三档切换：setDefaultNightMode 后 AppCompat 自动重建 Activity；选择持久化在 Appearance。 */
    private fun showAppearanceDialog() {
        val modes = listOf(Appearance.MODE_SYSTEM, Appearance.MODE_DAY, Appearance.MODE_NIGHT)
        val labels = modes.map { getString(Appearance.labelRes(it)) }.toTypedArray()
        val checked = modes.indexOf(Appearance.mode(this)).coerceAtLeast(0)
        AlertDialog.Builder(this)
            .setTitle(R.string.appearance_title)
            .setSingleChoiceItems(labels, checked) { dialog, which ->
                dialog.dismiss()
                Appearance.setMode(this, modes[which])
            }
            .setNegativeButton(android.R.string.cancel, null)
            .show()
    }

    /**
     * 线路切换弹层：复用核心 /api/nodes 列表与 /api/select，Material 3 BottomSheet。
     * 无新依赖：列表用系统 ListView + SimpleAdapter。
     */
    private fun showLineSheet() {
        val sheet = BottomSheetDialog(this)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(24), dp(20), dp(24), dp(8))
        }
        val title = TextView(this).apply {
            text = getString(R.string.line_sheet_title)
            textSize = 20f
            setTypeface(typeface, Typeface.BOLD)
        }
        val hint = TextView(this).apply {
            text = getString(R.string.line_sheet_loading)
            textSize = 13f
            setPadding(0, dp(6), 0, dp(12))
            setTextColor(
                MaterialColors.getColor(this, com.google.android.material.R.attr.colorOnSurfaceVariant),
            )
        }
        val list = ListView(this)
        root.addView(title)
        root.addView(hint)
        root.addView(
            list,
            LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                (resources.displayMetrics.heightPixels * 0.5).toInt(),
            ),
        )
        sheet.setContentView(root)
        // 禁用 BottomSheet 自身的拖拽收起：列表用系统 ListView（不是 NestedScrollingChild），
        // BottomSheetBehavior 收不到滚动事件，会把任意下滑解释成「收起弹层」，
        // 用户想往回滚列表时整个弹层被关掉。关闭方式保留：点遮罩 / 返回键 / 选中节点。
        sheet.setOnShowListener {
            (sheet.behavior as? com.google.android.material.bottomsheet.BottomSheetBehavior<*>)
                ?.isDraggable = false
        }
        sheet.show()

        lifecycleScope.launch {
            val nodes = withContext(Dispatchers.IO) { runCatching { fetchNodes() }.getOrNull() }
            if (!sheet.isShowing) return@launch
            if (nodes == null) {
                hint.text = getString(R.string.line_sheet_not_ready)
                return@launch
            }
            if (nodes.isEmpty()) {
                hint.text = getString(R.string.line_sheet_empty)
                return@launch
            }
            hint.text = getString(R.string.line_sheet_hint, nodes.size)
            val current = lastStatus?.addr.orEmpty()
            val rows = nodes.map { n ->
                mapOf(
                    "name" to
                        if (n.addr == current) getString(R.string.line_sheet_current_row, n.name)
                        else n.name,
                    "sub" to "${n.group} · ${n.addr}",
                )
            }
            list.adapter = SimpleAdapter(
                this@MainActivity,
                rows,
                android.R.layout.simple_list_item_2,
                arrayOf("name", "sub"),
                intArrayOf(android.R.id.text1, android.R.id.text2),
            )
            list.setOnItemClickListener { _, _, pos, _ ->
                val node = nodes.getOrNull(pos) ?: return@setOnItemClickListener
                sheet.dismiss()
                selectLine(node)
            }
        }
    }

    private fun selectLine(node: LineNode) {
        lifecycleScope.launch {
            val ok = withContext(Dispatchers.IO) { runCatching { postSelect(node.addr) }.getOrDefault(false) }
            if (!ok) {
                Toast.makeText(this@MainActivity, R.string.line_switch_failed, Toast.LENGTH_SHORT).show()
                return@launch
            }
            Toast.makeText(
                this@MainActivity,
                getString(R.string.line_switched, node.name),
                Toast.LENGTH_SHORT,
            ).show()
            refreshStatusNow()
        }
    }

    private fun fetchNodes(): List<LineNode> {
        val conn = (URL("http://127.0.0.1:28981/api/nodes").openConnection() as HttpURLConnection).apply {
            connectTimeout = 800
            readTimeout = 1500
        }
        return try {
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val arr = JSONArray(body)
            (0 until arr.length()).map { i ->
                val o = arr.getJSONObject(i)
                LineNode(o.optString("addr"), o.optString("name"), o.optString("group"))
            }
        } finally {
            conn.disconnect()
        }
    }

    private fun postSelect(addr: String): Boolean = postSelectBody(JSONObject().put("addr", addr))

    private fun postSelectGroup(group: String): Boolean = postSelectBody(JSONObject().put("group", group))

    private fun postSelectBody(body: JSONObject): Boolean {
        val conn = (URL("http://127.0.0.1:28981/api/select").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            connectTimeout = 1500
            // 地区切换要在该地区内并发测速，指定节点也做一次端到端测速，留足 8s
            readTimeout = 8000
            setRequestProperty("Content-Type", "application/json")
        }
        return try {
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            if (conn.responseCode != 200) return false
            val text = conn.inputStream.bufferedReader().use { it.readText() }
            JSONObject(text).optBoolean("ok")
        } finally {
            conn.disconnect()
        }
    }

    private fun dp(v: Int): Int = (v * resources.displayMetrics.density).toInt()

    private fun fetchNodeStatus(): NodeStatus? {
        val conn = (URL("http://127.0.0.1:28981/api/status").openConnection() as HttpURLConnection).apply {
            connectTimeout = 800
            readTimeout = 1500
        }
        return try {
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val json = JSONObject(body)
            NodeStatus(
                addr = json.optString("node"),
                name = json.optString("node_name"),
                group = json.optString("node_group"),
                latencyMs = json.optInt("latency_ms"),
                // -1 = 未测/过期（核心侧口径），界面上显示 —
                lossPct = json.optInt("loss_pct", -1),
            )
        } finally {
            conn.disconnect()
        }
    }

    private data class NodeStatus(
        val addr: String,
        val name: String,
        val group: String,
        val latencyMs: Int,
        val lossPct: Int,
    )

    private data class LineNode(val addr: String, val name: String, val group: String)

    override fun onDestroy() {
        super.onDestroy()
        statusJob?.cancel()
        sessionJob?.cancel()
        try { unregisterReceiver(vpnStateReceiver) } catch (_: Throwable) {}
    }

    private fun onStartClicked() {
        // 仅端口模式不建 VPN：直接起前台服务，内核监听 0.0.0.0:1081
        if (ProxyMode.mode(this) == ProxyMode.MODE_PORT) {
            PortOnlyService.start(this)
            if (!isIgnoringBatteryOptimizations()) requestIgnoreBatteryOptimizations()
            renderToggle()
            return
        }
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
        if (ProxyMode.mode(this) == ProxyMode.MODE_PORT) {
            PortOnlyService.stop(this)
        } else {
            CcspeedVpnService.stop(this)
        }
        CcspeedRuntime.stop()
        renderToggle()
        Log.i(TAG, "user stopped")
    }

    // ------------------------------------------------------- 仅端口模式（CMP-494）

    /** 用户拨动模式开关：开启前未确认过风险则先弹确认框。 */
    private fun onPortModeToggled(wantPort: Boolean) {
        if (wantPort == (ProxyMode.mode(this) == ProxyMode.MODE_PORT)) return
        if (!wantPort || ProxyMode.riskAcknowledged(this)) {
            applyModeChange(wantPort)
            return
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.main_port_risk_title)
            .setMessage(R.string.main_port_risk_message)
            .setPositiveButton(R.string.main_port_risk_continue) { _, _ ->
                ProxyMode.setRiskAcknowledged(this)
                applyModeChange(true)
            }
            .setNegativeButton(android.R.string.cancel) { _, _ -> renderPortUi() }
            .setOnCancelListener { renderPortUi() }
            .show()
    }

    /**
     * 切模式 = 换连接方式：内核换监听地址不能原地改，一律先停旧服务/内核再起新的。
     * 切到仅端口：停 VPN（若在连）→ 起 PortOnlyService；
     * 切回 VPN：停 PortOnlyService → 若原本在连则走原 startVpn 流程。
     */
    private fun applyModeChange(toPort: Boolean) {
        val wasRunning = CcspeedRuntime.runningFlow.value || wantVpn
        if (toPort) {
            ProxyMode.setMode(this, ProxyMode.MODE_PORT)
            wantVpn = false
            if (CcspeedVpnService.isRunning || wasRunning) CcspeedVpnService.stop(this)
            CcspeedRuntime.stop()
            ensureNotificationPermission()
            PortOnlyService.start(this)
            // 保活引导只弹一次（CMP-495）：电池白名单 + 多任务锁定，替代原来每次直跳系统设置
            showKeepaliveGuideOnce()
        } else {
            ProxyMode.setMode(this, ProxyMode.MODE_VPN)
            if (PortOnlyService.isRunning || wasRunning) PortOnlyService.stop(this)
            CcspeedRuntime.stop()
            if (wasRunning) onStartClicked()
        }
        renderPortUi()
        renderRunning(CcspeedRuntime.runningFlow.value)
    }

    /**
     * 仅端口模式保活引导（CMP-495）：一次性（prefs 标记，看过就不再烦用户）。
     * 电池白名单复用 CMP-434 的 ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS；
     * 多任务锁定是 ColorOS 专属操作，系统没有 intent 可跳，文字提示即可。
     */
    private fun showKeepaliveGuideOnce() {
        if (ProxyMode.keepaliveGuideShown(this)) return
        ProxyMode.setKeepaliveGuideShown(this)
        AlertDialog.Builder(this)
            .setTitle(R.string.port_guide_title)
            .setMessage(R.string.port_guide_message)
            .setPositiveButton(R.string.port_guide_settings) { _, _ ->
                requestIgnoreBatteryOptimizations()
            }
            .setNegativeButton(R.string.port_guide_later, null)
            .show()
    }

    /** 仅端口模式要长期显示常驻通知：Android 13+ 未授权时通知会被系统吞掉。 */
    private fun ensureNotificationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        val granted = ContextCompat.checkSelfPermission(
            this,
            android.Manifest.permission.POST_NOTIFICATIONS,
        ) == android.content.pm.PackageManager.PERMISSION_GRANTED
        if (granted) return
        runCatching {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATION)
        }.onFailure { Log.w(TAG, "request notification permission failed: $it") }
    }

    /** 同步开关选中态、风险提示显隐与提示行文案；全部以 ProxyMode 持久值为准。 */
    private fun renderPortUi() {
        if (!::portModeSwitch.isInitialized) return
        val port = ProxyMode.mode(this) == ProxyMode.MODE_PORT
        syncingPortSwitch = true
        portModeSwitch.isChecked = port
        syncingPortSwitch = false
        portWarnText.visibility = if (port) View.VISIBLE else View.GONE
        updatePortHint()
    }

    /** VPN 模式显示回环 SOCKS5；仅端口模式显示局域网可连地址（不显示 127.0.0.1）。 */
    private fun updatePortHint() {
        if (!::socksHint.isInitialized) return
        if (ProxyMode.mode(this) != ProxyMode.MODE_PORT) {
            socksHint.text = getString(R.string.main_socks_hint)
            return
        }
        val addrs = ProxyMode.lanIPv4()
        Log.i(TAG, "port hint running=${CcspeedRuntime.runningFlow.value} ips=$addrs")
        socksHint.text = when {
            !CcspeedRuntime.runningFlow.value -> getString(R.string.main_port_address_idle)
            addrs.isEmpty() -> getString(R.string.main_port_address_none)
            else -> getString(
                R.string.main_port_address,
                addrs.joinToString("   ") { "$it:${PortOnlyService.PORT}" },
            )
        }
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
        private const val REQ_NOTIFICATION = 1002
        /** 指标不可用时的占位符（验收口径：断网/取不到必须是 —，不能是假数字）。 */
        private const val DASH = "—"
        /** 节点列表缓存键（冷启动未连接时仍能先显示地区卡片）。 */
        private const val KEY_NODES_CACHE = "nodes_cache"
        // 冷启动时核心可能还没起来：重试 10 次 / 2s 间隔，覆盖约 20s 启动窗口
        private const val UPDATE_RETRIES = 10
        private const val UPDATE_RETRY_DELAY_MS = 2000L
        /** 点了连接后给 VPN 启动留的宽限期；超过这个时间还没跑起来就认定意图失效（被顶掉/启动失败）。 */
        private const val START_GRACE_MS = 5000L
    }
}