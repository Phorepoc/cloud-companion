// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject

// AI: the AI services the server reaches for its phones and apps (internal/webui/ai.go), as the web app's page shows them.

/** The AI services and the kinds that can be added (GET /phe/ai/connections). */
class AiConfig(val connections: List<Conn>, val presets: List<Preset>, val canKeepKeys: Boolean, val openWebUI: Boolean) {
    /** A kind of service: what it needs to be connected. */
    class Preset(val kind: String, val name: String, val url: String, val keyRequired: Boolean, val keyAllowed: Boolean, val needsUrl: Boolean, val hint: String)

    /** A connected service. [fixed]: the board's own, not changed here. [models]: how many it offers; [error]: why it is not answering. */
    class Conn(val id: String, val kind: String, val name: String, val url: String, val enabled: Boolean, val hasKey: Boolean, val fixed: Boolean, val models: Int, val error: String)

    fun preset(kind: String): Preset? = presets.firstOrNull { it.kind == kind }

    companion object {
        private fun objects(j: JSONObject, k: String): List<JSONObject> = j.optJSONArray(k)?.let { a -> (0 until a.length()).map { a.getJSONObject(it) } } ?: emptyList()

        fun of(j: JSONObject) = AiConfig(
            objects(j, "connections").map { Conn(it.optString("id"), it.optString("kind"), it.optString("name"), it.optString("url"), it.optBoolean("enabled"), it.optBoolean("hasKey"), it.optBoolean("fixed"), it.optInt("models"), it.optString("error")) },
            objects(j, "presets").map { Preset(it.optString("kind"), it.optString("name"), it.optString("url"), it.optBoolean("keyRequired"), it.optBoolean("keyAllowed"), it.optBoolean("needsUrl"), it.optString("hint")) },
            j.optBoolean("canKeepKeys"), j.optBoolean("openWebUI"))
    }
}

/** A key another app uses these services with (GET /phe/ai/keys): only its last characters are ever shown again. */
class AiKey(val id: String, val name: String, val last4: String, val created: Long) {
    companion object {
        fun list(j: JSONObject): List<AiKey> = j.optJSONArray("keys")?.let { a -> (0 until a.length()).map { a.getJSONObject(it) }.map { AiKey(it.optString("id"), it.optString("name"), it.optString("last4"), it.optLong("created")) } } ?: emptyList()
    }
}

/** A service being added or changed. [id] is "" for a new one. */
data class AiForm(var id: String = "", var kind: String = "openai", var name: String = "", var url: String = "", var key: String = "", var enabled: Boolean = true, var hasKey: Boolean = false)

/** What the AI screen says and sends, word for word as the web app's page. */
object AiRules {
    /** How a service is doing, and whether that is bad: Off, Not answering, or how many models it offers. */
    fun badge(c: AiConfig.Conn): Pair<String, Boolean> = when {
        !c.enabled -> "Off" to false
        c.error.isNotEmpty() -> "Not answering" to true
        else -> (if (c.models == 1) "1 model" else "${c.models} models") to false
    }

    fun line(c: AiConfig.Conn, cfg: AiConfig): String = "${cfg.preset(c.kind)?.name ?: c.kind} · ${c.id}/…" + (if (c.url.isNotEmpty()) " · ${c.url}" else "")

    /** The address another app is given, from the server's own. */
    fun address(server: String): String = server.trimEnd('/') + "/phe/ai/v1"

    fun edit(c: AiConfig.Conn) = AiForm(c.id, c.kind, c.name, c.url, "", c.enabled, c.hasKey)

    /** What is wrong with the form, or "". */
    fun problem(f: AiForm, p: AiConfig.Preset?): String = when {
        p?.needsUrl == true && !Regex("^https?://\\S+$", RegexOption.IGNORE_CASE).matches(f.url.trim()) -> "Enter the address with http:// or https://."
        p?.keyRequired == true && f.key.isBlank() && !f.hasKey -> "Enter an API key."
        else -> ""
    }

    /** The form as POST /phe/ai/connections takes it. */
    fun body(f: AiForm): JSONObject = JSONObject().put("id", f.id).put("kind", f.kind).put("name", f.name.trim()).put("url", f.url.trim()).put("key", f.key.trim()).put("enabled", f.enabled)

    fun keyHelp(f: AiForm, p: AiConfig.Preset): String = if (f.hasKey) "Leave empty to keep the current key." else if (p.keyRequired) "" else "Only if the server asks for one."
}
