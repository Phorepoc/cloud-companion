// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

// A board's own pages (System, Updates, Backups, Features): what its host manager says through the server's /phe/host
// routes (internal/webui/host.go), and what the screens say about it, as the web app's pages do.

/** A piece of work the manager does in the background: an update, a backup, a feature going on or off. */
class HostJob(val id: String, val kind: String, val feature: String, val state: String, val error: String, val log: List<String>) {
    val running get() = state == "running"
    val failed get() = state == "failed"

    companion object {
        fun of(j: JSONObject) = HostJob(j.optString("id"), j.optString("kind"), j.optString("feature"), j.optString("state"), j.optString("error"),
            j.optJSONArray("log")?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: emptyList())
    }
}

/** What following a job found: the job as last seen, and whether the server stopped answering on the way. */
class Followed(val job: HostJob, val away: Boolean)

/** Follows a job to its end, as the web pages do: asked once a second, through the server going away and coming back. */
object JobRules {
    /** How many failed questions in a row are waited out (15 minutes) before the screen gives up. */
    const val PATIENCE = 900

    /** The manager that came back has no record of the job (it was replaced by the update): its result is in its state. */
    fun forgotten(e: ApiException): Boolean = e.message.orEmpty().contains("no such job")
}

/** The board itself (GET /phe/host/system). */
class Board(val model: String, val arch: String, val memory: Long, val storage: String) {
    companion object {
        fun of(j: JSONObject) = (j.optJSONObject("board") ?: JSONObject()).let { Board(it.optString("model"), it.optString("arch"), it.optLong("memory"), it.optString("storage")) }
    }
}

/** Remote login (GET and PUT /phe/host/ssh). [warning]: it went off, but not cleanly. */
class Ssh(val available: Boolean, val on: Boolean, val user: String, val hasPassword: Boolean, val warning: String = "") {
    companion object {
        fun of(j: JSONObject) = (j.optJSONObject("ssh") ?: JSONObject()).let { Ssh(j.optBoolean("available"), it.optBoolean("on"), it.optString("user"), it.optBoolean("hasPassword"), j.optString("warning")) }
    }
}

/** The board's settings (GET and PUT /phe/host/settings). */
class BoardSettings(val available: Boolean, val hostname: String, val timezone: String, val wifiCountry: String, val hasWifi: Boolean, val timezones: List<String>) {
    companion object {
        fun of(j: JSONObject) = (j.optJSONObject("settings") ?: JSONObject()).let { s ->
            BoardSettings(j.optBoolean("available"), s.optString("hostname"), s.optString("timezone"), s.optString("wifiCountry"), s.optBoolean("hasWifi"),
                s.optJSONArray("timezones")?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: emptyList())
        }
    }
}

object SystemRules {
    /** ISO 3166 country codes a Wi-Fi country is chosen from, as the web page lists them. */
    val COUNTRIES = ("AD AE AF AG AI AL AM AO AR AS AT AU AW AZ BA BB BD BE BF BG BH BI BJ BM BN BO BR BS BT BW BY BZ CA CD CF CG CH CI CL CM CN CO CR CU CV CY CZ DE DJ DK DM DO DZ " +
        "EC EE EG ER ES ET FI FJ FM FR GA GB GD GE GH GI GL GM GN GQ GR GT GU GW GY HK HN HR HT HU ID IE IL IN IQ IR IS IT JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY " +
        "MA MC MD ME MG MH MK ML MM MN MO MR MT MU MV MW MX MY MZ NA NE NG NI NL NO NP NR NZ OM PA PE PG PH PK PL PR PS PT PW PY QA RO RS RU RW SA SB SC SD SE SG SI SK SL SM SN SO SR SS ST SV SY SZ " +
        "TD TG TH TJ TL TM TN TO TR TT TV TW TZ UA UG US UY UZ VA VC VE VN VU WS YE ZA ZM ZW").split(' ')

    fun countryName(code: String, locale: Locale = Locale.getDefault()): String = if (code.isEmpty()) "Not set" else Locale("", code).getDisplayCountry(locale).ifEmpty { code }

    fun model(b: Board): String = b.model.ifEmpty { "Unknown (${b.arch})" }
    fun memory(b: Board): String = if (b.memory > 0) "${Math.round(b.memory / 1073741824.0)} GB" else "Unknown"
    fun storage(b: Board): String = mapOf("sd" to "Memory card", "nvme" to "NVMe drive", "usb" to "USB drive")[b.storage] ?: b.storage

    /** What is wrong with a server name as typed, or "" when it can be saved. */
    fun nameProblem(name: String): String =
        if (Regex("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$").matches(name)) "" else "The name can only use lowercase letters, numbers and -, and can't start or end with -."

    /** What is wrong with what was typed to switch SSH on, or "". A username is asked only the first time ([askUser]). */
    fun sshProblem(askUser: Boolean, user: String, password: String, again: String): String = when {
        askUser && !Regex("^[a-z][a-z0-9_-]{0,31}$").matches(user) -> "Usernames can only use lowercase letters, numbers, - and _, and must start with a letter."
        password.length < 10 -> "The password must be at least 10 characters."
        password != again -> "The passwords don't match."
        else -> ""
    }
}

/** Updates (GET /phe/host/update). */
class UpdateInfo(val version: String, val auto: Boolean, val checked: String, val newVersion: String, val notes: String,
                 val last: Run?, val error: String, val at: String, val backups: Boolean) {
    class Run(val at: String, val from: String, val to: String, val ok: Boolean)

    companion object {
        fun of(j: JSONObject): UpdateInfo {
            val a = j.optJSONObject("available")
            val l = j.optJSONObject("last")
            return UpdateInfo(j.optString("version"), j.optBoolean("auto"), j.optString("checked"), a?.optString("version").orEmpty(), a?.optString("notes").orEmpty(),
                l?.let { Run(it.optString("at"), it.optString("from"), it.optString("to"), it.optBoolean("ok")) }, j.optString("error"), j.optString("at"), j.optBoolean("backups"))
        }
    }
}

/** What the Updates screen says, word for word as the web app's page. */
object UpdateRules {
    private val DAY = DateTimeFormatter.ofPattern("d MMMM", Locale.ENGLISH)
    private val TIME = DateTimeFormatter.ofPattern("HH:mm", Locale.ENGLISH)

    /** "on 3 March at 03:30", "" for no time. */
    fun on(iso: String, zone: ZoneId = ZoneId.systemDefault()): String {
        if (iso.isEmpty() || iso.startsWith("0001")) return ""
        val t = try { Instant.parse(iso).atZone(zone) } catch (e: Exception) { return "" }
        return "on ${DAY.format(t)} at ${TIME.format(t)}"
    }

    /** new: a version waits; bad: the last update or check failed; ok. */
    fun health(i: UpdateInfo): String = when {
        i.newVersion.isNotEmpty() -> "new"
        i.last != null && !i.last.ok -> "bad"
        i.error.isNotEmpty() -> "bad"
        else -> "ok"
    }

    fun title(i: UpdateInfo): String = when {
        i.newVersion.isNotEmpty() -> "Version ${i.newVersion} is available"
        i.error.isNotEmpty() -> "Couldn't check for updates"
        else -> "Cloud Companion is up to date"
    }

    private fun night(i: UpdateInfo) = i.at.ifEmpty { "03:30" }
    private fun afterBackup(i: UpdateInfo) = if (i.backups) ", after the backup" else ""

    fun text(i: UpdateInfo, zone: ZoneId = ZoneId.systemDefault()): String {
        if (i.newVersion.isNotEmpty()) {
            val how = if (i.auto) "It will be installed tonight at ${night(i)}${afterBackup(i)}." else "Install it whenever suits you."
            return "$how Cloud Companion will be unavailable for a few minutes while it restarts. If something goes wrong, the previous version is restored automatically."
        }
        if (i.error.isNotEmpty()) return "The last check didn't get an answer (${i.error.replace(Regex("^Couldn't reach GitHub \\((.*)\\)$"), "$1")}). Cloud Companion checks again tomorrow, or you can check now."
        val c = on(i.checked, zone)
        return if (c.isNotEmpty()) "Last checked $c." else "Updates are checked once a day."
    }

    fun auto(i: UpdateInfo): String = if (i.auto) "New versions install at ${night(i)}${afterBackup(i)}" else "Off. Install updates from this page."

    fun last(i: UpdateInfo, zone: ZoneId = ZoneId.systemDefault()): String {
        val l = i.last ?: return ""
        if (l.ok) return "Updated from ${l.from.ifEmpty { "an earlier version" }} to ${l.to} ${on(l.at, zone)}"
        return "Version ${l.to} didn't start ${on(l.at, zone)}, so ${l.from} was restored. No data was lost." +
            (if (i.newVersion.isEmpty()) "" else if (i.auto) " It will try again tonight." else " You can try again now.")
    }

    /** What an update job is doing, from its output; "" when it ended well. [away]: the server is not answering right now. */
    fun job(j: HostJob?, away: Boolean = false): String {
        if (j == null || j.state == "done") return ""
        if (j.failed) return j.error.ifEmpty { "Something went wrong." }
        val log = j.log.joinToString("\n")
        return when {
            away || log.contains("starting Cloud Companion v") -> "Starting the new version. This screen will reconnect automatically…"
            log.contains("board files") -> "Downloading…"
            log.contains("backing up") -> "Backing up first… Cloud Companion is paused for a minute or two."
            else -> "Updating…"
        }
    }
}
