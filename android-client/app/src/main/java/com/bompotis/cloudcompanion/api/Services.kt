// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject

// Services: the containers of the server, through Portainer (internal/webui/services.go), as the web app's page shows them.

/** How Portainer is connected (GET /phe/services/config). [fromEnv]: set in the server's own configuration, not here. */
class PortainerConfig(val configured: Boolean, val fromEnv: Boolean, val url: String, val insecure: Boolean, val hasToken: Boolean, val canKeepKeys: Boolean) {
    companion object {
        fun of(j: JSONObject) = PortainerConfig(j.optBoolean("configured"), j.optBoolean("fromEnv"), j.optString("url"), j.optBoolean("insecure"), j.optBoolean("hasToken"), j.optBoolean("canKeepKeys"))
    }
}

/** What Portainer has (GET /phe/services). [open]: Portainer's own address, to open in a browser. */
class ServiceList(val configured: Boolean, val open: String, val endpoints: List<Endpoint>, val endpoint: Int?, val containers: List<Container>, val stacks: List<Stack>) {
    class Endpoint(val id: Int, val name: String, val up: Boolean)
    class Stack(val name: String, val active: Boolean)
    class Port(val private: Int, val public: Int, val type: String)
    class Container(val id: String, val name: String, val image: String, val state: String, val status: String, val created: Long, val ports: List<Port>, val stack: String, val official: Boolean)

    companion object {
        private fun objects(j: JSONObject, k: String): List<JSONObject> = j.optJSONArray(k)?.let { a -> (0 until a.length()).map { a.getJSONObject(it) } } ?: emptyList()

        fun of(j: JSONObject) = ServiceList(j.optBoolean("configured"), j.optString("open"),
            objects(j, "endpoints").map { Endpoint(it.optInt("id"), it.optString("name"), it.optBoolean("up")) },
            if (j.has("endpoint") && !j.isNull("endpoint")) j.optInt("endpoint") else null,
            objects(j, "containers").map { c ->
                Container(c.optString("id"), c.optString("name"), c.optString("image"), c.optString("state"), c.optString("status"), c.optLong("created"),
                    objects(c, "ports").map { Port(it.optInt("private"), it.optInt("public"), it.optString("type")) }, c.optString("stack"), c.optBoolean("official"))
            },
            objects(j, "stacks").map { Stack(it.optString("name"), it.optBoolean("active")) })
    }
}

/** What the Services screen says, word for word as the web app's page. */
object ServiceRules {
    private val WORDS = mapOf("running" to "Running", "exited" to "Stopped", "created" to "Not started", "paused" to "Paused", "restarting" to "Restarting", "dead" to "Failed", "removing" to "Being removed")

    fun state(s: String): String = WORDS[s] ?: s
    fun port(p: ServiceList.Port): String = (if (p.public > 0) "${p.public} → ${p.private}" else p.private.toString()) + (if (p.type == "tcp") "" else "/" + p.type)
    fun line(c: ServiceList.Container): String = "${c.image} · ${c.status}" + (if (c.stack.isNotEmpty()) " · ${c.stack}" else "")
    fun endpoint(e: ServiceList.Endpoint): String = e.name + (if (e.up) "" else " (offline)")
    fun stacks(l: ServiceList): String = l.stacks.joinToString(", ") { it.name + (if (it.active) "" else " (stopped)") }

    /** The containers in the page's two groups: title, containers, and what it says when it has none. */
    fun groups(l: ServiceList): List<Triple<String, List<ServiceList.Container>, String>> = listOf(
        Triple("Cloud Companion", l.containers.filter { it.official }, "Cloud Companion runs on another Docker engine than this environment."),
        Triple("Other services", l.containers.filter { !it.official }, "There are no other containers in this environment."))

    /** What is asked before a container is stopped. */
    fun stopText(c: ServiceList.Container): String =
        if (c.official) "This is part of Cloud Companion. Features that use it stop working until you start it again." else "It stays stopped until you start it again."

    fun done(action: String, name: String): String = (mapOf("start" to "Started", "stop" to "Stopped", "restart" to "Restarted")[action] ?: action) + " " + name

    /** What is wrong with the connection as typed, or "". An empty token keeps the one there is ([hasToken]). */
    fun formProblem(url: String, token: String, hasToken: Boolean): String = when {
        !Regex("^https?://\\S+$", RegexOption.IGNORE_CASE).matches(url.trim()) -> "Enter the address with http:// or https://, such as https://192.168.1.20:9443."
        token.isBlank() && !hasToken -> "Enter an access token."
        else -> ""
    }
}
