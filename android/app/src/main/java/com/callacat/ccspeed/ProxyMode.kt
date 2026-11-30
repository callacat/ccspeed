package com.callacat.ccspeed

import android.content.Context
import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.Collections

/**
 * 代理模式配置（SharedPreferences `proxy_mode`）：
 * - vpn：默认模式，VpnService 接管全部流量（现状不变）；
 * - port：仅端口模式，内核监听 0.0.0.0:1081，不建 TUN。
 */
object ProxyMode {
    const val PREFS = "proxy_mode"
    const val KEY_MODE = "mode"
    const val KEY_PORT_RISK_ACK = "port_risk_ack"
    const val MODE_VPN = "vpn"
    const val MODE_PORT = "port"

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun mode(ctx: Context): String =
        prefs(ctx).getString(KEY_MODE, MODE_VPN) ?: MODE_VPN

    fun setMode(ctx: Context, mode: String) {
        prefs(ctx).edit().putString(KEY_MODE, mode).apply()
    }

    /** 首次切到仅端口模式的风险确认框是否已确认过。 */
    fun riskAcknowledged(ctx: Context): Boolean =
        prefs(ctx).getBoolean(KEY_PORT_RISK_ACK, false)

    fun setRiskAcknowledged(ctx: Context) {
        prefs(ctx).edit().putBoolean(KEY_PORT_RISK_ACK, true).apply()
    }

    /**
     * 本机局域网 IPv4 列表（私有段 10/8、172.16/12、192.168/16）。
     * 回环与链路本地不要：127.0.0.1 对其它设备无意义，169.254 不可用。
     */
    fun lanIPv4(): List<String> = runCatching {
        Collections.list(NetworkInterface.getNetworkInterfaces())
            .filter { it.isUp && !it.isLoopback }
            .flatMap { Collections.list(it.inetAddresses) }
            .filterIsInstance<Inet4Address>()
            .filter { it.isSiteLocalAddress && !it.isLoopbackAddress && !it.isLinkLocalAddress }
            .mapNotNull { it.hostAddress }
            .distinct()
            .sorted()
    }.getOrDefault(emptyList())
}