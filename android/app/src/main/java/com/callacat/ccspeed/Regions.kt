package com.callacat.ccspeed

/**
 * 地区展示辅助：核心 `/api/nodes` 的 group 字段（regionOf 关键词映射）→ 国旗 emoji。
 * ccspeed 的“地区”是节点名归组，没有服务端 region 代码，所以这里只做展示映射。
 */
object Regions {
    private val flags = mapOf(
        "中国香港" to "🇭🇰",
        "中国台湾" to "🇹🇼",
        "中国澳门" to "🇲🇴",
        "日本" to "🇯🇵",
        "韩国" to "🇰🇷",
        "新加坡" to "🇸🇬",
        "马来西亚" to "🇲🇾",
        "泰国" to "🇹🇭",
        "越南" to "🇻🇳",
        "菲律宾" to "🇵🇭",
        "印度尼西亚" to "🇮🇩",
        "印度" to "🇮🇳",
        "美国" to "🇺🇸",
        "加拿大" to "🇨🇦",
        "英国" to "🇬🇧",
        "德国" to "🇩🇪",
        "法国" to "🇫🇷",
        "荷兰" to "🇳🇱",
        "俄罗斯" to "🇷🇺",
        "澳大利亚" to "🇦🇺",
        "土耳其" to "🇹🇷",
        "巴西" to "🇧🇷",
        "阿根廷" to "🇦🇷",
    )

    fun flagOf(group: String): String = flags[group] ?: "🌐"
}
