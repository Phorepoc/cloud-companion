// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject
import kotlin.math.roundToLong

/** A process on the board. [container]: the part of Cloud Companion it belongs to, or "". */
data class Proc(val pid: Int, val name: String, val command: String, val user: String, val cpu: Double, val memory: Long, val container: String)

/** What the board is doing now (the host manager's /v1/usage): [cpu] and [cores] in percent, memory in bytes, [temperature] in °C or null. */
data class Usage(val cpu: Double, val cores: List<Double>, val memTotal: Long, val memUsed: Long, val memCache: Long, val swapTotal: Long, val swapUsed: Long,
                 val load: List<Double>, val temperature: Double?, val uptime: Long, val processes: List<Proc>) {
    val memPercent: Double get() = if (memTotal > 0) memUsed * 100.0 / memTotal else 0.0
    val cachePercent: Double get() = if (memTotal > 0) minOf(100 - memPercent, memCache * 100.0 / memTotal) else 0.0

    companion object {
        fun of(j: JSONObject): Usage {
            val m = j.optJSONObject("memory") ?: JSONObject()
            fun doubles(name: String) = j.optJSONArray(name).let { a -> if (a == null) emptyList() else (0 until a.length()).map { a.optDouble(it, 0.0) } }
            val procs = j.optJSONArray("processes").let { a -> if (a == null) emptyList() else (0 until a.length()).mapNotNull { a.optJSONObject(it) } }
            return Usage(j.optDouble("cpu", 0.0), doubles("cores"), m.optLong("total"), m.optLong("used"), m.optLong("cache"), m.optLong("swapTotal"), m.optLong("swapUsed"),
                doubles("load"), if (j.has("temperature") && j.optDouble("temperature", 0.0) != 0.0) j.optDouble("temperature") else null, j.optLong("uptime"),
                procs.map { Proc(it.optInt("pid"), it.optString("name"), it.optString("command"), it.optString("user"), it.optDouble("cpu", 0.0), it.optLong("memory"), it.optString("container")) })
        }
    }
}

/** How the Activity screen words and orders what the board reports, as the web app's page does. */
object ActivityRules {
    const val LIMIT = 100
    /** The points a graph keeps: two minutes at one every two seconds. */
    const val HISTORY = 60

    fun percent(x: Double): String = (if (x < 10) "%.1f".format(java.util.Locale.ROOT, x) else x.roundToLong().toString()) + "%"

    fun size(bytes: Long): String = when {
        bytes >= 1L shl 30 -> "%.1f GB".format(java.util.Locale.ROOT, bytes / (1L shl 30).toDouble())
        bytes >= 1L shl 20 -> "${(bytes / (1L shl 20).toDouble()).roundToLong()} MB"
        else -> "${(bytes / 1024.0).roundToLong()} KB"
    }

    fun uptime(seconds: Long): String {
        val d = seconds / 86400; val h = seconds % 86400 / 3600; val m = seconds % 3600 / 60
        return if (d > 0) "$d d $h h" else if (h > 0) "$h h $m min" else "$m min"
    }

    /** The processes that have [filter] in their name, command, user, part or number, ordered by [sort]: name, cpu or memory. */
    fun matching(all: List<Proc>, filter: String, sort: String): List<Proc> {
        val q = filter.trim().lowercase()
        val found = all.filter { p -> q.isEmpty() || listOf(p.name, p.command, p.user, p.container, p.pid.toString()).any { it.lowercase().contains(q) } }
        return when (sort) {
            "name" -> found.sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })
            "memory" -> found.sortedByDescending { it.memory }
            else -> found.sortedWith(compareByDescending<Proc> { it.cpu }.thenByDescending { it.memory })
        }
    }

    /** A history with [next] added, the oldest dropped past [HISTORY]. */
    fun kept(history: List<Double>, next: Double): List<Double> = (history + next).takeLast(HISTORY)
}
