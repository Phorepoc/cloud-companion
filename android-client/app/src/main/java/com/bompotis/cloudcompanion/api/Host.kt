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

/** Backups (GET /phe/host/backup). [dest]: where they go, without its secrets; [sshKey]: the key a computer or NAS must allow. */
class BackupInfo(val on: Boolean, val at: String, val last: Run?, val dest: Dest?, val sshKey: String) {
    class Run(val at: String, val ok: Boolean, val error: String, val warning: String)
    class Dest(val kind: String, val uuid: String, val path: String, val url: String, val keyId: String)
    class Disk(val uuid: String, val label: String, val size: String, val model: String) {
        val name get() = label.ifEmpty { model.ifEmpty { "USB drive" } }
    }

    companion object {
        fun of(j: JSONObject): BackupInfo {
            val l = j.optJSONObject("last")
            val d = j.optJSONObject("dest")?.takeIf { it.optString("kind").isNotEmpty() }
            return BackupInfo(j.optBoolean("on"), j.optString("at").ifEmpty { "03:30" }, l?.let { Run(it.optString("at"), it.optBoolean("ok"), it.optString("error"), it.optString("warning")) },
                d?.let { Dest(it.optString("kind"), it.optString("uuid"), it.optString("path"), it.optString("url"), it.optString("keyId")) }, j.optString("sshKey"))
        }

        fun disks(j: JSONObject): List<Disk> = j.optJSONArray("disks")?.let { a -> (0 until a.length()).map { a.getJSONObject(it) }.map { Disk(it.optString("uuid"), it.optString("label"), it.optString("size"), it.optString("model")) } } ?: emptyList()
    }
}

/** What is being typed to turn backups on or to change where they go. */
data class BackupForm(var kind: String = "usb", var usb: String = "", var host: String = "", var user: String = "", var folder: String = "cloud-backups",
                      var endpoint: String = "", var bucket: String = "", var keyId: String = "", var secret: String = "", var rest: String = "",
                      var pass1: String = "", var pass2: String = "")

/** What the Backups screen says and sends, word for word as the web app's page. */
object BackupRules {
    /** Where backups can go: its id, its name and what it is. The last is offered only when asked for. */
    val KINDS = listOf(
        Triple("usb", "USB drive", "Plugged into this server. The simplest option."),
        Triple("sftp", "Computer or NAS", "Another computer on your home network."),
        Triple("s3", "Cloud storage", "Backblaze B2, Wasabi or any S3-compatible service. Your data stays safe even if something happens at home."),
        Triple("rest", "restic REST server", "If you already run one."),
    )

    fun stepTwo(kind: String): String = mapOf("usb" to "Choose a USB drive", "sftp" to "Computer details", "s3" to "Cloud storage details")[kind] ?: "Server details"

    /** off, bad (the last one failed), ok, wait (on, none made yet). */
    fun health(b: BackupInfo): String = when {
        !b.on -> "off"
        b.last != null && !b.last.ok -> "bad"
        b.last != null -> "ok"
        else -> "wait"
    }

    fun title(b: BackupInfo): String = mapOf("off" to "Backups are off", "bad" to "The last backup failed", "ok" to "Your data is backed up")[health(b)] ?: "Backups are on"

    /** "today at 03:30", "yesterday at 03:30", "3 March at 03:30". */
    fun on(iso: String, now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): String {
        val t = try { Instant.parse(iso).atZone(zone) } catch (e: Exception) { return "" }
        val hm = DateTimeFormatter.ofPattern("HH:mm", Locale.ENGLISH).format(t)
        return when (java.time.temporal.ChronoUnit.DAYS.between(t.toLocalDate(), now.atZone(zone).toLocalDate())) {
            0L -> "today at $hm"
            1L -> "yesterday at $hm"
            else -> DateTimeFormatter.ofPattern("d MMMM", Locale.ENGLISH).format(t) + " at $hm"
        }
    }

    fun text(b: BackupInfo, now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): String {
        if (!b.on) return "Your data is only stored on this server. If its memory card or disk fails, everything is lost. Turn on backups to save a copy somewhere else every night."
        val l = b.last
        if (l != null && !l.ok) return "Backup failed ${on(l.at, now, zone)}: ${l.error.ifEmpty { "no reason given" }}. Fix the problem, then select Back up now."
        return "Backups run every night at ${b.at}." + (if (l != null) " Last backup ${on(l.at, now, zone)}." else " The first backup runs tonight, or you can back up now.") +
            (if (l != null && l.warning.isNotEmpty()) " ${l.warning}." else "")
    }

    /** What a backup, restore or check job is doing; "" when it ended well. */
    fun job(j: HostJob?): String {
        if (j == null || j.state == "done") return ""
        if (j.failed) return j.error.ifEmpty { "Something went wrong." }
        val paused = j.log.any { it.contains("stopping Cloud Companion") } && j.log.none { it.contains("starting Cloud Companion again") }
        return when (j.kind) {
            "backup" -> if (paused) "Backing up… Cloud Companion is paused for a minute or two." else "Backing up…"
            "restore" -> "Restoring… Cloud Companion is paused until it is done."
            else -> "Checking the backup location…"
        }
    }

    /** Where backups go, in a line. */
    fun where(d: BackupInfo.Dest?, disks: List<BackupInfo.Disk>): String = when (d?.kind) {
        null -> ""
        "usb" -> disks.firstOrNull { it.uuid == d.uuid }?.let { "USB drive ${it.label.ifEmpty { it.model }} (${it.size})".replace("  ", " ") } ?: "USB drive"
        "sftp" -> d.path.replace(Regex("^[^@]*@"), "").replace(Regex(":.*"), "")
        "s3" -> d.url.replace(Regex("^https?://"), "")
        else -> "restic REST server"
    }

    /** The form as it stands for the saved place, to change it: its secrets are never sent back, so they start empty. */
    fun fill(d: BackupInfo.Dest): BackupForm = BackupForm(kind = d.kind).apply {
        when (d.kind) {
            "usb" -> usb = d.uuid
            "sftp" -> Regex("^([^@]+)@([^:]+(?::[0-9]+)?):(.*)$").find(d.path)?.let { m -> user = m.groupValues[1]; host = m.groupValues[2]; folder = m.groupValues[3] } // the host keeps its port
            "s3" -> Regex("^(https?://[^/]+)/(.+)$").find(d.url)?.let { m -> endpoint = m.groupValues[1].removePrefix("https://"); bucket = m.groupValues[2]; keyId = d.keyId } // http:// stays visible
            "rest" -> rest = d.url
        }
    }

    /** What is wrong with the form, or "". Changing ([editing]) may leave the password and the secret key as they are. */
    fun problem(f: BackupForm, editing: Boolean): String = when {
        f.kind == "usb" && f.usb.isEmpty() -> "Plug in a USB drive and select it."
        f.kind == "sftp" && (f.host.isBlank() || f.user.isBlank()) -> "Enter the hostname and your username."
        f.kind == "s3" && (f.endpoint.isBlank() || f.bucket.isBlank() || f.keyId.isBlank() || (f.secret.isEmpty() && !editing)) -> "Fill in all four fields."
        f.kind == "rest" && f.rest.isBlank() -> "Enter the server URL."
        !(editing && f.pass1.isEmpty()) && f.pass1.length < 10 -> "The password must be at least 10 characters."
        f.pass1 != f.pass2 -> "The passwords don't match."
        else -> ""
    }

    /** The place as PUT /phe/host/backup takes it. */
    fun dest(f: BackupForm): JSONObject = JSONObject().put("kind", f.kind).put("password", f.pass1).apply {
        when (f.kind) {
            "usb" -> put("uuid", f.usb)
            "sftp" -> put("path", "${f.user.trim()}@${f.host.trim()}:${f.folder.trim().ifEmpty { "cloud-backups" }}")
            "s3" -> {
                val e = f.endpoint.trim().trimEnd('/')
                put("url", (if (Regex("^https?://").containsMatchIn(e)) e else "https://$e") + "/" + f.bucket.trim()).put("keyId", f.keyId.trim()).put("secret", f.secret)
            }
            "rest" -> put("url", f.rest.trim())
        }
    }

    /** The saved place again, to change only the time. */
    fun dest(d: BackupInfo.Dest): JSONObject = JSONObject().put("kind", d.kind).apply {
        if (d.uuid.isNotEmpty()) put("uuid", d.uuid)
        if (d.path.isNotEmpty()) put("path", d.path)
        if (d.url.isNotEmpty()) put("url", d.url)
        if (d.keyId.isNotEmpty()) put("keyId", d.keyId)
    }
}

/** An optional part of a board (GET /phe/host/features): what it is, whether it is installed and whether it fits this board. */
class Feature(val id: String, val title: String, val about: String, val core: Boolean, val on: Boolean, val fits: Boolean, val why: String,
              val requiredBy: List<String>, val settings: List<Setting>, val url: String, val values: Map<String, String>) {
    /** Something asked when the feature is installed. [generate]: made by the manager, never asked. */
    class Setting(val key: String, val label: String, val generate: Boolean, val secret: Boolean, val min: Int)

    /** What is asked of the owner. */
    val asked get() = settings.filter { !it.generate }

    companion object {
        private fun strings(a: org.json.JSONArray?) = a?.let { x -> (0 until x.length()).map { x.optString(it) } } ?: emptyList()

        fun list(j: JSONObject): List<Feature> {
            val a = j.optJSONArray("features") ?: return emptyList()
            return (0 until a.length()).map { a.getJSONObject(it) }.map { f ->
                val s = f.optJSONArray("settings")
                val v = f.optJSONObject("values")
                Feature(f.optString("id"), f.optString("title"), f.optString("about"), f.optBoolean("core"), f.optBoolean("on"), f.optBoolean("fits"), f.optString("why"),
                    strings(f.optJSONArray("requiredBy")),
                    (0 until (s?.length() ?: 0)).map { s!!.getJSONObject(it) }.map { Setting(it.optString("key"), it.optString("label"), it.optBoolean("generate"), it.optBoolean("secret"), it.optInt("min")) },
                    f.optString("url"), v?.keys()?.asSequence()?.associateWith { v.optString(it) } ?: emptyMap())
            }.sortedWith(compareBy<Feature> { !it.core }.thenBy { it.title.lowercase() }) // Cloud Companion first
        }
    }
}

/** How an installed feature is doing (GET /phe/host/features/status). */
class FeatureHealth(val id: String, val state: String, val message: String, val containers: List<Container>, val logs: String) {
    class Container(val name: String, val service: String, val state: String, val exitCode: Int, val restarts: Int, val startedAt: String)

    companion object {
        fun map(j: JSONObject): Map<String, FeatureHealth> {
            val a = j.optJSONArray("features") ?: return emptyMap()
            return (0 until a.length()).map { a.getJSONObject(it) }.associate { h ->
                val c = h.optJSONArray("containers")
                h.optString("id") to FeatureHealth(h.optString("id"), h.optString("state"), h.optString("message"),
                    (0 until (c?.length() ?: 0)).map { c!!.getJSONObject(it) }.map { Container(it.optString("name"), it.optString("service"), it.optString("state"), it.optInt("exitCode"), it.optInt("restarts"), it.optString("startedAt")) },
                    h.optString("logs"))
            }
        }
    }
}

/** What the Features screen says, word for word as the web app's page. */
object FeatureRules {
    fun board(model: String, memory: Long): String =
        "${model.ifEmpty { "This server" }}${if (memory > 0) ", ${Math.round(memory / 1073741824.0)} GB memory" else ""}. Installing a feature downloads and starts it. Removing it stops it but keeps its data."

    /** Why a feature cannot be switched, or "". */
    fun note(f: Feature, all: List<Feature>): String = when {
        !f.fits -> f.why.ifEmpty { "Not available on this server" }
        f.on && f.requiredBy.isNotEmpty() -> "Required by " + f.requiredBy.joinToString(", ") { id -> all.firstOrNull { it.id == id }?.title ?: id }
        else -> ""
    }

    /** Whether it can be installed or removed now. [busy]: something is being changed, updated or backed up. */
    fun canSwitch(f: Feature, busy: Boolean): Boolean = !busy && !f.core && (if (f.on) f.requiredBy.isEmpty() else f.fits)

    fun row(f: Feature, job: HostJob?, health: FeatureHealth?, all: List<Feature>): String {
        if (job?.running == true) return if (f.on) "Removing…" else "Installing…"
        val h = if (f.on) health else null
        return when {
            h?.state == "failing" -> "Not working: " + h.message
            h?.state == "parked" -> "Parked: starts when it is opened"
            h?.state == "starting" -> "Starting…"
            f.core -> "Always on"
            !f.on && note(f, all).isNotEmpty() -> note(f, all)
            else -> f.about
        }
    }

    /** What a feature's job is doing: its last line that says something; what went wrong; "" when it ended well. */
    fun job(j: HostJob): String = when {
        j.failed -> "Couldn't change this feature: ${j.error.ifEmpty { "unknown error" }}. Nothing was changed."
        j.state == "done" -> ""
        else -> j.log.lastOrNull { it.isNotBlank() && !it.startsWith("docker ") }?.trim() ?: "Working…"
    }

    fun stateTitle(h: FeatureHealth): String = mapOf("ok" to "Running", "starting" to "Starting", "parked" to "Parked", "failing" to "Not working")[h.state] ?: h.state

    fun since(iso: String, now: Instant = Instant.now()): String {
        val t = try { Instant.parse(iso) } catch (e: Exception) { return "" }
        val m = Math.round((now.toEpochMilli() - t.toEpochMilli()) / 60000.0)
        return when {
            m < 1 -> "just now"
            m < 60 -> "$m min ago"
            m < 1440 -> "${Math.round(m / 60.0)} h ago"
            else -> "${Math.round(m / 1440.0)} days ago"
        }
    }

    fun container(c: FeatureHealth.Container, now: Instant = Instant.now()): String {
        val words = mapOf("running" to "running", "starting" to "starting", "parked" to "parked", "unhealthy" to "unhealthy", "restarting" to "restarting",
            "stopped" to "stopped", "failed" to "stopped with an error", "missing" to "not there")
        val bits = mutableListOf(words[c.state] ?: c.state)
        if (c.exitCode != 0 && c.state != "running") bits += "exit code ${c.exitCode}"
        if (c.restarts > 0) bits += "${c.restarts} restart${if (c.restarts == 1) "" else "s"}"
        if (c.startedAt.isNotEmpty()) bits += (if (c.state == "running" || c.state == "starting") "started " else "last started ") + since(c.startedAt, now)
        return "${c.name.ifEmpty { c.service }} · " + bits.joinToString(" · ")
    }

    /** Another job that keeps features from being switched, in words. */
    fun other(kind: String): String =
        (when (kind) { "update" -> "An update is being installed"; "restore" -> "A backup is being restored"; else -> "A backup is running" }) + ". Features can be installed or removed when it's done."

    fun settingsSummary(f: Feature): String = f.asked.joinToString(", ") { it.label.replace(Regex(" \\(.*\\)$"), "") }
}
