// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONArray
import org.json.JSONObject

// Connections: the accounts the server copies from and sends through, who gets which message, and contacts that look
// like the same person (internal/webui/connections.go, chat.go), as the web app's page shows them.

private fun JSONObject.objects(k: String): List<JSONObject> = optJSONArray(k)?.let { a -> (0 until a.length()).map { a.getJSONObject(it) } } ?: emptyList()
private fun JSONObject.strings(k: String): List<String> = optJSONArray(k)?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: emptyList()

/** A connected account (GET /phe/connections). [lastSync] in seconds, 0 when it never has. [writes]: something is written to it or sent through it, so
 * that its [access] can be "read" or "change". */
class ConnAccount(val id: String, val kind: String, val provider: String, val name: String, val status: String, val lastSync: Long, val lastError: String,
                  val access: String = Access.CHANGE, val writes: Boolean = false) {
    companion object {
        fun list(j: JSONObject): List<ConnAccount> = j.objects("accounts").map {
            ConnAccount(it.optString("id"), it.optString("kind"), it.optString("provider"), it.optString("name"), it.optString("status"), it.optLong("last_sync"), it.optString("last_error"),
                it.optString("access", Access.CHANGE), it.optBoolean("writes"))
        }
    }
}

/** A service an account is made with by signing in at the service itself (GET /phe/oauth/providers). */
class OAuthProvider(val id: String, val label: String, val kinds: List<String>) {
    companion object {
        fun list(j: JSONObject): List<OAuthProvider> = j.objects("providers").map { OAuthProvider(it.optString("id"), it.optString("label"), it.strings("kinds")) }
    }
}

/** Two contacts that look like the same person (GET /phe/duplicates). [sameSource]: the account both are on, if one. */
class Duplicate(val a: String, val b: String, val nameA: String, val nameB: String, val reason: String, val sameSource: String, val sourceName: String) {
    companion object {
        fun list(j: JSONObject): List<Duplicate> = j.objects("suggestions").map {
            Duplicate(it.optString("a"), it.optString("b"), it.optString("name_a"), it.optString("name_b"), it.optString("reason"), it.optString("same_source"), it.optString("source_name"))
        }
    }
}

/** One part of the form an account is added with. */
class ConnField(val key: String, val label: String, val help: String = "", val type: Type = Type.TEXT, val options: List<Pair<String, String>> = emptyList()) {
    enum class Type { TEXT, SECRET, NUMBER, CHECK, CHOICE }
}

/** What the Connections screen says and sends, word for word as the web app's page. */
object ConnRules {
    /** The kinds of account that can be added, as the form names them. "ncfiles" is WebDAV on a Nextcloud. */
    val KINDS = listOf("imap" to "Mail (IMAP + SMTP)", "carddav" to "Contacts (CardDAV)", "caldav" to "Calendar (CalDAV)", "ics" to "Calendar link (ICS subscription)",
        "sip" to "SIP service (Asterisk, a provider)", "matrix" to "Matrix", "xmpp" to "XMPP (Jabber)", "irc" to "IRC", "nctalk" to "Nextcloud Talk", "signal" to "Signal",
        "telegram" to "Telegram", "ncfiles" to "Files: Nextcloud", "webdav" to "Files: WebDAV (a NAS, ownCloud, …)", "seafile" to "Files: Seafile", "immich" to "Photos: Immich")

    private val NAMES = mapOf("imap" to "Mail", "carddav" to "Contacts", "caldav" to "Calendar", "ics" to "Calendar link", "sip" to "SIP service", "matrix" to "Matrix", "xmpp" to "XMPP",
        "irc" to "IRC", "nctalk" to "Nextcloud Talk", "signal" to "Signal", "telegram" to "Telegram", "webdav" to "Files (WebDAV)", "seafile" to "Files (Seafile)", "immich" to "Photos (Immich)")
    private val STATUS = mapOf("new" to "Not synced yet", "ok" to "Connected", "error" to "Problem", "syncing" to "Syncing")
    private val CHATS = setOf("sip", "matrix", "xmpp", "irc", "nctalk", "signal", "telegram")
    private val SECURITIES = listOf("tls" to "TLS (usually port 993 / 465)", "starttls" to "STARTTLS (usually 143 / 587)", "plain" to "None (this network only)")
    private const val SELF_SIGNED = "Accept certificates that can't be verified (for your own server)"

    fun kind(kind: String, provider: String = ""): String = if (kind == "webdav" && provider == "nextcloud") "Files (Nextcloud)" else NAMES[kind] ?: kind
    fun status(a: ConnAccount): String = STATUS[a.status] ?: a.status

    /** How long ago, as the page says it. [then] and [now] in seconds. */
    fun ago(then: Long, now: Long): String {
        val s = maxOf(0, now - then)
        return when {
            s < 90 -> "just now"
            s < 5400 -> "${Math.round(s / 60.0)} min ago"
            s < 129600 -> "${Math.round(s / 3600.0)} h ago"
            else -> "${Math.round(s / 86400.0)} days ago"
        }
    }

    fun line(a: ConnAccount, now: Long): String = kind(a.kind, a.provider) + " · " + (if (a.lastSync > 0) "last sync " + ago(a.lastSync, now) else "not synced yet")

    /** What is asked before an account is removed. */
    fun removeText(a: ConnAccount): String =
        if (a.kind in CHATS) "${a.name} will stop forwarding messages. Rules that use it will stop working until you change them."
        else "${a.name} will no longer be synced. Anything already copied stays on your server."

    /** A form as it starts: every part at the page's own starting value. */
    fun blank(): MutableMap<String, String> = mutableMapOf("kind" to "imap", "name" to "", "imapHost" to "", "imapPort" to "993", "imapTLS" to "tls", "user" to "", "secret" to "",
        "smtpHost" to "", "smtpPort" to "465", "smtpTLS" to "tls", "from" to "", "folders" to "INBOX", "months" to "3", "url" to "", "pin" to "", "sipServer" to "", "sipDomain" to "",
        "sipTransport" to "udp", "sipListen" to ":5070", "xmppServer" to "", "rooms" to "", "nick" to "", "insecure" to "false", "apiId" to "", "ircServer" to "", "channels" to "",
        "ircAll" to "false", "ircServerPass" to "false")

    /** What is said above a kind's form, or "". */
    fun intro(kind: String): String = when (kind) {
        "telegram" -> "Telegram needs your own API ID and hash. Get them at my.telegram.org → API development tools. Cloud Companion then signs in as another device on your account."
        "signal" -> "Signal needs signal-cli-rest-api running alongside Cloud Companion (docker compose --profile signal up -d). Link it once as a device on your Signal account, then enter your number."
        else -> ""
    }

    /** What is said below a kind's form, or "". */
    fun note(kind: String): String = when (kind) {
        "matrix" -> "Cloud Companion signs in as its own device, with encryption. Your other Matrix apps may ask you to verify it."
        "xmpp" -> "Cloud Companion signs in as another device on your account and stays online to receive messages. Group chats appear on your devices as #team."
        "telegram" -> "To message usernames, u123 (people) or g123 and c123 (groups), add a rule such as tg. → this account."
        "signal" -> "Numbers are sent as SMS unless a rule sends them here. Add a rule such as sig. → this account, then write to sig.+30…."
        "ncfiles" -> "Your Nextcloud files appear in Files as a read-only folder named after this account."
        "immich" -> "Your timeline and albums appear in Photos, and your albums also appear as folders in Files. Read-only for now."
        "webdav" -> "These files appear in Files as a read-only folder named after this account."
        "seafile" -> "Your libraries appear in Files as a read-only folder named after this account."
        "nctalk" -> "Cloud Companion checks your Talk conversations every few seconds and forwards new messages."
        "irc" -> "Cloud Companion stays connected with your nick, so people can reach you while your phone is offline."
        else -> ""
    }

    /** The parts of a kind's form, in the page's order, after Type and Name. [v] is what is typed so far. */
    fun fields(v: Map<String, String>): List<ConnField> {
        fun t(key: String, label: String, help: String = "") = ConnField(key, label, help)
        fun s(label: String, help: String = "") = ConnField("secret", label, help, ConnField.Type.SECRET)
        fun n(key: String, label: String) = ConnField(key, label, "", ConnField.Type.NUMBER)
        fun c(key: String, label: String) = ConnField(key, label, "", ConnField.Type.CHECK)
        return when (v["kind"]) {
            "imap" -> listOf(t("imapHost", "IMAP server"), n("imapPort", "Port"), ConnField("imapTLS", "Security", "", ConnField.Type.CHOICE, SECURITIES), t("user", "User name"),
                s("Password or app password"),
                t("pin", "Server certificate fingerprint (optional)", "SHA-256, only for self-signed certificates such as Proton Mail Bridge. Select Test to see the fingerprint to paste."),
                t("smtpHost", "Outgoing (SMTP) server"), n("smtpPort", "Outgoing port"), ConnField("smtpTLS", "Outgoing security", "", ConnField.Type.CHOICE, SECURITIES), t("from", "Send as"),
                t("folders", "Folders to copy", "Separate with commas. Default: INBOX"), n("months", "Months to copy"))
            "matrix" -> listOf(t("url", "Homeserver", "For example https://matrix.example.org"), t("user", "User", "@you:example.org, or just your username"), s("Password"))
            "xmpp" -> listOf(t("user", "Address", "you@example.org"), s("Password"), t("xmppServer", "Server (optional)", "host or host:port. Only needed if it can't be found from the address."),
                c("insecure", SELF_SIGNED), t("rooms", "Group chats (optional)", "Separate with commas, for example team@conference.example.org")) +
                (if (v["rooms"].orEmpty().isNotBlank()) listOf(t("nick", "Nickname in group chats (optional)", "Default: " + (v["user"].orEmpty().substringBefore('@').ifEmpty { "the part of your address before @" }))) else emptyList())
            "telegram" -> listOf(n("apiId", "API ID"), s("API hash"))
            "signal" -> listOf(t("url", "signal-cli-rest-api", "With the compose profile: http://signal-cli:8080"), t("user", "Your number", "Include the country code, for example +306912345678"))
            "ncfiles" -> listOf(t("url", "Nextcloud address", "For example https://cloud.example.org"), c("insecure", SELF_SIGNED), t("user", "User"),
                s("App password", "Nextcloud → Settings → Security → Create new app password"))
            "immich" -> listOf(t("url", "Immich address", "For example https://photos.example.org"), s("API key", "Immich → Account settings → API keys → New API key"), c("insecure", SELF_SIGNED))
            "webdav" -> listOf(t("url", "WebDAV address", "The folder to show, for example https://nas.example.org/dav/"), t("user", "User"), s("Password"), c("insecure", SELF_SIGNED))
            "seafile" -> listOf(t("url", "Seafile address", "For example https://seafile.example.org"), t("user", "Email address"),
                s("Password or API token", "With two-step login: Seafile → Settings → Web API Auth Token"), c("insecure", SELF_SIGNED))
            "nctalk" -> listOf(t("url", "Nextcloud address", "For example https://cloud.example.org"), t("user", "User"), s("App password", "Nextcloud → Settings → Security → Create new app password"))
            "irc" -> listOf(t("ircServer", "Server", "For example irc.libera.chat (TLS on port 6697), or host:port"), t("user", "Nick"),
                s("Password (optional)", "Your account password (SASL). Leave empty if you don't have one."), t("channels", "Channels", "Separate with commas, for example #team, #ops"),
                c("ircAll", "Forward every channel message, not just ones that mention you"), c("insecure", SELF_SIGNED), c("ircServerPass", "The password is for the server (a bouncer such as ZNC)"))
            "sip" -> listOf(t("sipServer", "Server", "host or host:port. With the asterisk profile: asterisk"), t("user", "User name"), s("Password"),
                t("sipDomain", "SIP domain (optional)", "Only needed if addresses don't end in @ the server's name"),
                ConnField("sipTransport", "Transport", "", ConnField.Type.CHOICE, listOf("udp" to "UDP", "tcp" to "TCP")), t("sipListen", "Listen address", "Where Cloud Companion receives messages for this account"))
            "ics" -> listOf(t("url", "Calendar link (https:// or webcal://)", "A read-only calendar feed, such as a Proton Calendar share link"))
            else -> listOf(t("url", if (v["kind"] == "carddav") "Address book URL" else "Calendar URL"), t("user", "User name"), s("Password or app password"))
        }
    }

    private fun list(s: String?): JSONArray = JSONArray(s.orEmpty().split(',').map { it.trim() }.filter { it.isNotEmpty() })

    /** The form as POST /phe/connections and /phe/connections/test take it. [telegramUser]: who signed in with the QR code. */
    fun payload(v: Map<String, String>, telegramUser: Long = 0): JSONObject {
        fun s(k: String) = v[k].orEmpty().trim()
        fun b(k: String) = v[k] == "true"
        fun n(k: String) = v[k].orEmpty().trim().toLongOrNull() ?: 0
        var kind = v["kind"].orEmpty()
        var provider = "generic"
        var secret = v["secret"].orEmpty()
        val cfg = JSONObject()
        when (kind) {
            "imap" -> {
                cfg.put("imap", JSONObject().put("host", s("imapHost")).put("port", n("imapPort")).put("tls", s("imapTLS")).put("user", s("user")).put("pin", s("pin")))
                cfg.put("smtp", if (s("smtpHost").isNotEmpty()) JSONObject().put("host", s("smtpHost")).put("port", n("smtpPort")).put("tls", s("smtpTLS")).put("user", s("user")).put("pin", s("pin"))
                else JSONObject().put("host", "").put("port", 0).put("tls", "tls").put("user", ""))
                cfg.put("folders", list(v["folders"])).put("months", n("months").takeIf { it != 0L } ?: 3).put("from", s("from"))
            }
            "matrix" -> cfg.put("homeserver", s("url")).put("user", s("user"))
            "xmpp" -> cfg.put("jid", s("user")).put("server", s("xmppServer")).put("insecure", b("insecure")).put("rooms", list(v["rooms"])).put("nick", s("nick"))
            "telegram" -> cfg.put("api_id", n("apiId")).put("user_id", telegramUser)
            "signal" -> { cfg.put("api", s("url")).put("number", s("user")); secret = "" }
            "ncfiles" -> { kind = "webdav"; provider = "nextcloud"; cfg.put("url", s("url")).put("user", s("user")).put("nextcloud", true).put("insecure", b("insecure")) }
            "immich" -> cfg.put("url", s("url")).put("insecure", b("insecure"))
            "webdav", "seafile" -> cfg.put("url", s("url")).put("user", s("user")).put("insecure", b("insecure"))
            "nctalk" -> cfg.put("url", s("url")).put("user", s("user"))
            "irc" -> cfg.put("server", s("ircServer")).put("nick", s("user")).put("channels", list(v["channels"])).put("all", b("ircAll")).put("insecure", b("insecure")).put("server_pass", b("ircServerPass"))
            "sip" -> cfg.put("server", s("sipServer")).put("domain", s("sipDomain")).put("user", s("user")).put("transport", s("sipTransport")).put("listen", s("sipListen"))
            "ics" -> { cfg.put("url", s("url")); secret = "" }
            else -> cfg.put("url", s("url")).put("user", s("user"))
        }
        return JSONObject().put("kind", kind).put("provider", provider).put("name", v["name"].orEmpty()).put("config", cfg.toString()).put("secret", secret)
    }

    /** The first word of a name, for "Keep …". */
    fun short(name: String): String = name.split(' ').firstOrNull { it.isNotEmpty() } ?: "this one"

    fun oauthKind(k: String): String = mapOf("mail" to "Mail", "contacts" to "Contacts", "calendar" to "Calendar")[k] ?: k
}

/** Who gets which message (GET and PUT /phe/routing): the phone logins, the rules in order, and who hears each connection. */
class Routing(val connections: List<Conn>, val routes: MutableList<Route>, val deliver: MutableMap<String, List<String>>, val logins: List<String>,
              /** What each login may do, by its name. */
              val access: Map<String, Map<String, String>> = emptyMap()) {
    class Conn(val id: String, val label: String, val options: List<Pair<String, String>>)

    /** A rule: addresses that are phone numbers, or that start with [value], go to [conn], through [opt] when it has ways. */
    data class Route(var kind: String, var value: String, var conn: String, var opt: String)

    fun conn(id: String): Conn? = connections.firstOrNull { it.id == id }

    /** A rule in words. */
    fun text(r: Route): String {
        val c = conn(r.conn)
        val through = c?.options?.firstOrNull { it.first == r.opt }?.second
        return (if (r.kind == "number") "Phone numbers" else "Starting with " + r.value.ifEmpty { "…" }) + " → " + (c?.label ?: r.conn) + (if (through != null) " (through $through)" else "")
    }

    fun heard(id: String): String = deliver[id].orEmpty().ifEmpty { null }?.joinToString(", ") ?: "Every login"

    /** A new rule as the page starts one. */
    fun newRoute() = Route("prefix", "", connections.firstOrNull()?.id ?: "sms", "")

    /** What PUT /phe/routing takes: a rule for phone numbers carries no value. */
    fun body(): JSONObject = JSONObject()
        .put("routes", JSONArray(routes.map { JSONObject().put("kind", it.kind).put("value", if (it.kind == "prefix") it.value.trim() else "").put("conn", it.conn).put("opt", it.opt) }))
        .put("deliver", JSONObject().apply { for (c in connections) put(c.id, JSONArray(deliver[c.id].orEmpty())) })

    companion object {
        val KINDS = listOf("prefix" to "Starting with…", "number" to "Phone numbers")

        fun of(j: JSONObject): Routing {
            val conns = j.objects("connections").map { c -> Conn(c.optString("id"), c.optString("label"), c.objects("options").map { it.optString("value") to it.optString("label") }) }
            val d = j.optJSONObject("deliver")
            return Routing(conns, j.objects("routes").map { Route(it.optString("kind"), it.optString("value"), it.optString("conn"), it.optString("opt")) }.toMutableList(),
                conns.associate { it.id to (d?.strings(it.id) ?: emptyList()) }.toMutableMap(), j.objects("logins").map { it.optString("name") },
                j.objects("logins").associate { it.optString("name") to Access.kinds(it.optJSONObject("access")) })
        }
    }
}

/** A phone login as it is shown once, when it is made (POST /phe/sip/logins). */
class MadeLogin(val name: String, val password: String, val realm: String) {
    val text: String get() = "Login $name, password $password, realm $realm. In an XMPP (Jabber) app, the address is $name@$realm and the server is this machine. " +
        "The same login also opens Files in a file manager (WebDAV, see Files → Use from other apps). Write the password down now. It won't be shown again."

    companion object {
        fun of(j: JSONObject) = MadeLogin(j.optString("name"), j.optString("password"), j.optString("realm"))
    }
}
