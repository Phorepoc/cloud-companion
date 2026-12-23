// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONArray
import org.json.JSONObject

// Catalogue: the app lists the server hosts for the Catalogue app on a phone, the install files in its library and the other
// lists merged in (internal/webui/catalogue.go, library.go), as the web app's page shows them.

private fun JSONObject.objects(k: String): List<JSONObject> = optJSONArray(k)?.let { a -> (0 until a.length()).map { a.getJSONObject(it) } } ?: emptyList()
private fun JSONObject.strings(k: String): List<String> = optJSONArray(k)?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: emptyList()

/** A catalogue (GET /phe/catalogues). [syncInterval] in seconds, 0: only when asked. */
class CatInfo(val id: String, val name: String, val public: Boolean, val priority: Int, val syncInterval: Long, val indexUrl: String, val hostedApps: Int, val sources: Int) {
    companion object {
        fun of(j: JSONObject) = CatInfo(j.optString("id"), j.optString("name"), j.optBoolean("public"), j.optInt("priority"), j.optLong("sync_interval"), j.optString("index_url"),
            j.optInt("hosted_apps"), j.optInt("sources"))
        fun list(j: JSONObject): List<CatInfo> = j.objects("catalogues").map(::of)
    }
}

/** An install file of the library with what was read from it (GET /phe/catalogue/library). [icon] is a `data:` address of a PNG, or "". */
class CatEntry(val id: String, val path: String, val kind: String, val size: Long, val status: String, val error: String, val name: String, val appId: String, val version: String,
    val platform: String, val pkg: String, val arch: List<String>, val problem: String, val published: Boolean, val icon: String, val iconNote: String, val vendor: String,
    val targets: List<String>, val read: Boolean, val edits: Map<String, String>) {
    companion object {
        fun list(j: JSONObject): List<CatEntry> = j.objects("entries").map {
            val meta = it.optJSONObject("meta") ?: JSONObject()
            val edits = it.optJSONObject("edits") ?: JSONObject()
            CatEntry(it.optString("id"), it.optString("path"), it.optString("kind"), it.optLong("size"), it.optString("status"), it.optString("error"), it.optString("name"), it.optString("app_id"),
                it.optString("version"), it.optString("platform"), it.optString("package"), it.strings("arch"), it.optString("problem"), it.optBoolean("published"), it.optString("icon_data"),
                it.optString("icon_note"), meta.optString("vendor"), meta.strings("targets"), meta.optBoolean("read"), CatRules.EDITS.associateWith { k -> edits.optString(k) })
        }
    }
}

/** The library folder (GET /phe/catalogue/library `library`). Times in seconds. */
class CatLibrary(val path: String, val scanInterval: Long, val lastScan: Long) {
    companion object {
        fun of(j: JSONObject): CatLibrary? = j.optJSONObject("library")?.let { CatLibrary(it.optString("path"), it.optLong("scan_interval"), it.optLong("last_scan")) }
    }
}

/** Another list merged into a catalogue (GET /phe/catalogue/sources). */
class CatSource(val id: String, val name: String, val url: String, val priority: Int, val enabled: Boolean, val mirror: Boolean, val lastSync: Long, val lastError: String, val items: Int,
    val mirroredFiles: Int, val mirrorProblems: List<String>) {
    companion object {
        fun list(j: JSONObject): List<CatSource> = j.objects("sources").map {
            CatSource(it.optString("id"), it.optString("name"), it.optString("url"), it.optInt("priority"), it.optBoolean("enabled"), it.optBoolean("mirror"), it.optLong("last_sync"),
                it.optString("last_error"), it.optInt("items"), it.optInt("mirrored_files"),
                it.objects("mirror_problems").map { m -> ("File " + m.optString("sha256").take(12) + ": " + m.optString("state") + " " + m.optString("error")).trim() })
        }
    }
}

/** An app as the catalogue resolves it (GET /phe/catalogue/apps): where it comes from, and where else it is. */
class CatApp(val id: String, val name: String, val from: String, val others: List<String>) {
    companion object {
        fun list(j: JSONObject): List<CatApp> = j.objects("apps").map {
            val w = it.optJSONObject("winner") ?: JSONObject()
            CatApp(it.optString("id"), it.optString("name"), "From " + w.optString("source") + ", version " + w.optString("version") + (if (w.optBoolean("mirrored")) " (copy kept here)" else ""),
                it.objects("others").map { o -> "Also in " + o.optString("source") + ": " + o.optString("version") + " (" + o.optString("reason") + ")" })
        }
    }
}

/** What the Catalogue screen says and sends, word for word as the web app's page. */
object CatRules {
    /** What can be changed about an entry; an empty one means the value from the file. */
    val EDITS = listOf("name", "app_id", "version", "summary", "description", "homepage", "category", "license")

    fun chip(c: CatInfo): String = if (c.public) "Public" else "Private (token)"
    fun line(c: CatInfo): String = "${c.hostedApps} uploaded app(s), ${c.sources} source(s)"
    fun removeText(c: CatInfo): String = "Remove the catalogue \"${c.name}\" with its uploads and sources? Phones using it will no longer see it."

    /** The hours shown for a catalogue's interval, and what is sent for the hours typed. */
    fun hours(c: CatInfo): Long = Math.round(c.syncInterval / 3600.0)
    fun settings(id: String, priority: String, hours: String): JSONObject = JSONObject().put("id", id).put("priority", priority.trim().toIntOrNull() ?: 0)
        .put("sync_interval", maxOf(0, Math.round((hours.trim().toDoubleOrNull() ?: 0.0) * 3600)))

    fun create(id: String, name: String, public: Boolean): JSONObject = JSONObject().put("id", id.trim()).put("name", name.trim()).put("public", public)

    /** What is said about the library folder. [time] writes a moment (seconds) as the phone does. */
    fun library(l: CatLibrary?, time: (Long) -> String): String = "Files in ${l?.path.orEmpty()} are read automatically. The name, version, vendor and icon come from the file itself. " +
        (if (l != null && l.scanInterval > 0) "Rescanned every ${Math.round(l.scanInterval / 60.0)} minutes" else "Only rescanned when you select Rescan") +
        (if (l != null && l.lastScan > 0) "; last scan ${time(l.lastScan)}" else "") + "."

    /** What a scan did (POST /phe/catalogue/library/scan `result`). */
    fun scanned(r: JSONObject): String {
        val bits = listOf("added" to "added", "changed" to "changed", "removed" to "removed and unpublished", "restored" to "back again", "renamed" to "moved", "unreadable" to "unreadable")
            .mapNotNull { (k, word) -> (r.optJSONArray(k)?.length() ?: 0).takeIf { it > 0 }?.let { "$it $word" } }
        return "Scanned ${r.optInt("total")} file(s): " + (if (bits.isEmpty()) "nothing new" else bits.joinToString(", ")) + "."
    }

    fun status(e: CatEntry): String = when {
        e.status == "missing" -> "File missing"
        e.status == "unreadable" -> if (e.published) "Published, unreadable" else "Unreadable"
        else -> if (e.published) "Published" else "Unpublished"
    }

    fun size(n: Long): String = if (n >= 1 shl 20) String.format(java.util.Locale.ROOT, "%.1f MB", n / 1048576.0) else "${maxOf(1, Math.round(n / 1024.0))} KB"

    /** The lines under an entry's name; true for one that is a problem. */
    fun lines(e: CatEntry): List<Pair<String, Boolean>> = buildList {
        add((e.platform + " / " + e.pkg + (if (e.arch.isNotEmpty()) " / " + e.arch.joinToString(", ") else "") + " · " + size(e.size) + " · " + e.path) to false)
        if (e.vendor.isNotEmpty()) add((e.vendor + (if (e.targets.isNotEmpty()) " · for " + e.targets.joinToString(", ") else "")) to false)
        if (e.status != "ok") add(e.error to true) else if (e.problem.isNotEmpty()) add("Can't be published yet: ${e.problem}" to false)
        if (e.iconNote.isNotEmpty() && e.icon.isEmpty()) add(e.iconNote to false)
    }

    fun missing(e: CatEntry): String = "${e.name}: ${e.path} is missing, so it was unpublished. Put the file back and rescan, or delete the entry."

    /** The entries a search shows. */
    fun shown(all: List<CatEntry>, filter: String): List<CatEntry> {
        val f = filter.trim().lowercase()
        return all.filter { f.isEmpty() || (it.name + " " + it.path + " " + it.appId + " " + it.platform).lowercase().contains(f) }
    }

    /** An entry whose file is missing can only be chosen to unpublish it. */
    fun selectable(e: CatEntry): Boolean = e.status != "missing" || e.published

    /** What "Select all" chooses of the entries shown. */
    fun all(shown: List<CatEntry>): Set<String> = shown.filter { it.status != "missing" }.map { it.id }.toSet()

    fun publish(catalogue: String, ids: Collection<String>, on: Boolean): JSONObject = JSONObject().put("catalogue", catalogue).put("ids", JSONArray(ids.toList())).put("publish", on)

    /** What could not be published or unpublished, by name; "" when all went. */
    fun problems(answer: JSONObject, all: List<CatEntry>): String {
        val p = answer.optJSONObject("problems") ?: return ""
        return p.keys().asSequence().toList().sorted().joinToString("; ") { id -> (all.firstOrNull { it.id == id }?.name ?: id) + ": " + p.optString(id) }
    }

    /** The edits as they are sent: only what is filled in. */
    fun edits(id: String, typed: Map<String, String>): JSONObject =
        JSONObject().put("id", id).put("edits", JSONObject().apply { for (k in EDITS) typed[k]?.trim()?.takeIf { it.isNotEmpty() }?.let { put(k, it) } })

    fun deleteText(e: CatEntry): String = "Delete the entry \"${e.name}\"?"
    /** Whether deleting the entry can also delete its file. */
    fun hasFile(e: CatEntry): Boolean = e.status != "missing" && e.kind == "library"

    fun source(catalogue: String, url: String, name: String, token: String, priority: String, mirror: Boolean): JSONObject =
        JSONObject().put("catalogue", catalogue).put("url", url.trim()).put("name", name.trim()).put("token", token).put("priority", priority.trim().toIntOrNull() ?: 0).put("mirror", mirror)

    fun sourceLine(s: CatSource, time: (Long) -> String): String =
        "${s.items} app(s), ${s.mirroredFiles} file(s) kept here · " + (if (s.lastSync > 0) "synced " + time(s.lastSync) else "not synced yet")

    /** The sources a sync could not read; "" when all went (POST /phe/catalogue/sources/sync `results`). */
    fun syncProblems(answer: JSONObject): String = answer.objects("results").filter { !it.optBoolean("ok") }.joinToString("; ") { it.optString("name") + ": " + it.optString("detail") }
}
