// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject

/**
 * What a device or a service may do: whether it can manage Cloud Companion, and a level for each kind of data. The words are
 * the web app's (web/src/access.ts); the server enforces it (internal/access). A kind without a level is off. [known]: the
 * server has said it; until then nothing is taken away from the menus and nothing that changes something is offered.
 */
class Access(val manage: Boolean, val kinds: Map<String, String>, val known: Boolean = true) {
    /** Whether [kind] is on, at "change" when that is what [level] asks for. */
    fun may(kind: String, level: String = ""): Boolean = known && kinds[kind].let { if (level == CHANGE) it == CHANGE else it != null }

    /** Whether something of [kind] ([MANAGE] for the server's own pages) is shown at all. */
    fun opens(kind: String): Boolean = !known || if (kind == MANAGE) manage else may(kind)

    fun with(kind: String, level: String): Access = Access(manage, if (level == OFF) kinds - kind else kinds + (kind to level))
    fun managing(on: Boolean): Access = Access(on, kinds)

    fun json(): JSONObject = JSONObject().put("manage", manage).put("access", kindsJson())
    fun kindsJson(): JSONObject = JSONObject().apply { kinds.forEach { (k, v) -> put(k, v) } }

    /** [levels]: what each level it has allows, in the order they are offered. */
    class Kind(val id: String, val label: String, val levels: Map<String, String>)

    companion object {
        const val OFF = "off"
        const val READ = "read"
        const val CHANGE = "change"
        const val ON = "on"
        /** Not a kind: what a page of the server itself needs. */
        const val MANAGE = "manage"
        const val MANAGE_LABEL = "Can manage Cloud Companion"
        const val MANAGE_TEXT = "Pairs and signs out devices, and changes access and settings."
        const val NONE = "No access."
        val LEVELS = mapOf(OFF to "Off", READ to "Read only", CHANGE to "Read and change", ON to "On")

        private fun levels(read: String, change: String) = mapOf(READ to read, CHANGE to change)
        val KINDS = listOf(
            Kind("sms", "Text messages", levels("Shows all your text messages.", "Shows them, sends through your phones and marks as read.")),
            Kind("chat", "Chats", levels("Shows your chats on the connected networks.", "Shows them, sends and marks as read.")),
            Kind("mail", "Mail", levels("Shows your mail.", "Shows it, sends, marks, moves and deletes.")),
            Kind("contacts", "Contacts", levels("Shows your contacts.", "Shows, adds, changes and deletes them.")),
            Kind("calendar", "Calendar", levels("Shows your calendar.", "Shows, adds, changes and deletes events.")),
            Kind("files", "Files", levels("Opens and downloads your files.", "Opens, uploads, renames, deletes and shares them.")),
            Kind("feeds", "Feeds", levels("Shows your feeds.", "Shows, adds, removes and marks them as read.")),
            Kind("photos", "Photos", mapOf(ON to "Shows your photos.")),
            Kind("music", "Music", mapOf(ON to "Plays your music.")),
            Kind("browser", "Browser", mapOf(ON to "Opens web pages through the server.")),
            Kind("android", "Android", mapOf(ON to "Uses Android on the server.")),
            Kind("ai", "AI models", mapOf(ON to "Uses your connected AI models.")),
            Kind("devices", "Other devices", mapOf(ON to "Shows your other devices, sends them pages and music, and runs what they allow.")),
        )
        /** The kinds a phone login (SIP, XMPP and WebDAV) can reach. */
        val LOGIN_KINDS = listOf("sms", "chat", "files")

        /** The feature of a server that keeps lists (Welcome.features). */
        const val FEATURE = "access"
        val UNKNOWN = Access(false, emptyMap(), known = false)
        /** What a new device gets unless something else is chosen (access.Ordinary on the server). */
        val ORDINARY = Access(false, KINDS.filter { it.id != "devices" && it.id != "android" }.associate { it.id to it.levels.keys.last() } + ("sms" to READ))

        /** What a server from before the lists lets a device do: it only says whether the device is an admin (internal/store/legacy.go). */
        fun before(admin: Boolean) = if (admin) Access(true, KINDS.associate { it.id to it.levels.keys.last() }) else ORDINARY

        /** From a frame: `manage` and `access` of the welcome, of the `access` frame and of a device in the list. */
        fun of(f: Frame) = Access(f.bool("manage"), (f["access"] as? Map<*, *>).orEmpty().mapNotNull { (k, v) -> (k as? String)?.let { a -> (v as? String)?.let { a to it } } }.toMap())
        /** [of] a frame of a server that keeps [lists], or of one from before them. */
        fun of(f: Frame, lists: Boolean) = if (lists) of(f) else before(f.bool("admin"))
        fun of(j: JSONObject) = if (j.has("manage")) Access(j.optBoolean("manage"), kinds(j.optJSONObject("access"))) else before(j.optBoolean("admin"))
        fun kinds(j: JSONObject?): Map<String, String> = j?.keys()?.asSequence()?.associateWith { j.optString(it) }.orEmpty()

        /** What [kinds] says of the kinds [of] a service: each with its level. */
        fun detail(kinds: Map<String, String>, of: List<String>): String = KINDS.filter { it.id in of }.joinToString(", ") { it.label + ": " + LEVELS[kinds[it.id] ?: OFF] }
    }
}
