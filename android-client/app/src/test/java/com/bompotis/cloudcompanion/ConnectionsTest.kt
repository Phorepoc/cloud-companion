// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ConnAccount
import com.bompotis.cloudcompanion.api.ConnField
import com.bompotis.cloudcompanion.api.ConnRules
import com.bompotis.cloudcompanion.api.Duplicate
import com.bompotis.cloudcompanion.api.MadeLogin
import com.bompotis.cloudcompanion.api.OAuthProvider
import com.bompotis.cloudcompanion.api.Routing
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Connections: the server's answers (internal/webui/connections.go, chat.go) and what the screen says and sends, as the web app's page. */
class ConnectionsTest {
    private fun form(vararg v: Pair<String, String>) = ConnRules.blank().apply { putAll(v) }
    private fun sent(vararg v: Pair<String, String>) = ConnRules.payload(form(*v))
    private fun config(j: JSONObject) = JSONObject(j.getString("config"))

    /** The same JSON, whatever order its keys are written in. */
    private fun same(expected: String, actual: Any) = assertEquals(plain(JSONObject(expected)), plain(JSONObject(actual.toString())))
    private fun plain(v: Any?): Any? = when (v) {
        is JSONObject -> v.keys().asSequence().associateWith { plain(v.get(it)) }
        is JSONArray -> (0 until v.length()).map { plain(v.get(it)) }
        else -> v
    }

    @Test fun theAccountsAsTheServerSendsThem() {
        val l = ConnAccount.list(JSONObject("""{"accounts":[
            {"id":"a1","kind":"imap","provider":"generic","name":"Work mail","access":"read","writes":true,"status":"ok","last_sync":1000,"last_error":""},
            {"id":"a2","kind":"webdav","provider":"nextcloud","name":"Cloud","status":"error","last_sync":0,"last_error":"401 Unauthorized"},
            {"id":"a3","kind":"signal","provider":"generic","name":"Signal","status":"new"},
            {"id":"a4","kind":"later","provider":"","name":"Later","status":"resting"}]}"""))
        assertEquals(listOf("Mail · last sync 2 min ago", "Files (Nextcloud) · not synced yet", "Signal · not synced yet", "later · not synced yet"), l.map { ConnRules.line(it, 1120) })
        assertEquals(listOf("Connected", "Problem", "Not synced yet", "resting"), l.map(ConnRules::status)) // a state this app does not know is shown as sent
        assertEquals("401 Unauthorized", l[1].lastError)
        assertEquals(listOf("read" to true, "change" to false), l.take(2).map { it.access to it.writes })
        assertEquals("Work mail will no longer be synced. Anything already copied stays on your server.", ConnRules.removeText(l[0]))
        assertEquals("Signal will stop forwarding messages. Rules that use it will stop working until you change them.", ConnRules.removeText(l[2]))
        assertEquals(emptyList<ConnAccount>(), ConnAccount.list(JSONObject("{}")))
    }

    @Test fun howLongAgo() {
        fun ago(s: Long) = ConnRules.ago(10_000_000 - s, 10_000_000)
        assertEquals(listOf("just now", "just now", "2 min ago", "89 min ago", "2 h ago", "36 h ago", "2 days ago", "30 days ago"),
            listOf(0L, 89, 90, 5340, 5400, 129599, 129600, 30 * 86400L).map(::ago))
        assertEquals("just now", ConnRules.ago(200, 100)) // a server clock ahead of the phone's
    }

    @Test fun whatAMailAccountIsSentAs() {
        val j = sent("name" to "Work", "imapHost" to " imap.example.org ", "user" to "me@example.org", "secret" to " pass word ", "smtpHost" to "smtp.example.org", "from" to "Me <me@example.org>",
            "folders" to "INBOX, Sent ,,Lists/dev", "months" to "12", "pin" to "AB:CD")
        assertEquals(listOf("imap", "generic", "Work", " pass word "), listOf("kind", "provider", "name", "secret").map(j::getString)) // a password is sent as typed
        val c = config(j)
        same("""{"host":"imap.example.org","port":993,"tls":"tls","user":"me@example.org","pin":"AB:CD"}""", c.getJSONObject("imap"))
        same("""{"host":"smtp.example.org","port":465,"tls":"tls","user":"me@example.org","pin":"AB:CD"}""", c.getJSONObject("smtp"))
        assertEquals(listOf("INBOX", "Sent", "Lists/dev"), plain(c.getJSONArray("folders")))
        assertEquals(listOf(12L, "Me <me@example.org>"), listOf(c.getLong("months"), c.getString("from")))
        // no outgoing server: the account only receives; no months: the page's three
        val r = config(sent("imapHost" to "imap.example.org", "months" to ""))
        same("""{"host":"","port":0,"tls":"tls","user":""}""", r.getJSONObject("smtp"))
        assertEquals(3L, r.getLong("months"))
    }

    @Test fun whatTheOtherKindsAreSentAs() {
        fun cfg(vararg v: Pair<String, String>) = config(sent(*v))
        same("""{"homeserver":"https://matrix.example.org","user":"@me:example.org"}""", cfg("kind" to "matrix", "url" to "https://matrix.example.org ", "user" to "@me:example.org"))
        same("""{"jid":"me@example.org","server":"","insecure":true,"rooms":["team@conference.example.org"],"nick":"me"}""",
            cfg("kind" to "xmpp", "user" to "me@example.org", "insecure" to "true", "rooms" to "team@conference.example.org", "nick" to "me"))
        same("""{"server":"irc.libera.chat","nick":"me","channels":["#team","#ops"],"all":false,"insecure":false,"server_pass":true}""",
            cfg("kind" to "irc", "ircServer" to "irc.libera.chat", "user" to "me", "channels" to "#team, #ops", "ircServerPass" to "true"))
        same("""{"server":"asterisk","domain":"","user":"100","transport":"udp","listen":":5070"}""", cfg("kind" to "sip", "sipServer" to "asterisk", "user" to "100"))
        same("""{"url":"https://cloud.example.org","user":"me"}""", cfg("kind" to "nctalk", "url" to "https://cloud.example.org", "user" to "me"))
        same("""{"url":"https://photos.example.org","insecure":false}""", cfg("kind" to "immich", "url" to "https://photos.example.org"))
        same("""{"url":"https://nas.example.org/dav/","user":"me","insecure":true}""", cfg("kind" to "webdav", "url" to "https://nas.example.org/dav/", "user" to "me", "insecure" to "true"))
        same("""{"url":"https://dav.example.org/cal/","user":"me"}""", cfg("kind" to "caldav", "url" to "https://dav.example.org/cal/", "user" to "me"))
        // Files on a Nextcloud is WebDAV with its provider named
        val nc = sent("kind" to "ncfiles", "url" to "https://cloud.example.org", "user" to "me", "secret" to "app-pass")
        assertEquals(listOf("webdav", "nextcloud", "app-pass"), listOf("kind", "provider", "secret").map(nc::getString))
        same("""{"url":"https://cloud.example.org","user":"me","nextcloud":true,"insecure":false}""", config(nc))
        // kinds without a password send none, whatever was typed before the kind was changed
        val sig = sent("kind" to "signal", "url" to "http://signal-cli:8080", "user" to "+306912345678", "secret" to "left over")
        assertEquals(listOf("signal", ""), listOf(sig.getString("kind"), sig.getString("secret")))
        same("""{"api":"http://signal-cli:8080","number":"+306912345678"}""", config(sig))
        assertEquals("", sent("kind" to "ics", "url" to "webcal://example.org/a.ics", "secret" to "left over").getString("secret"))
        // Telegram: the API hash is the secret, and who signed in with the code comes from the sign-in
        val tg = ConnRules.payload(form("kind" to "telegram", "apiId" to "12345", "secret" to "hash"), 777)
        same("""{"api_id":12345,"user_id":777}""", config(tg))
        same("""{"api_id":0,"user_id":0}""", config(sent("kind" to "telegram", "apiId" to "abc")))
    }

    @Test fun theFormOfEachKind() {
        fun keys(vararg v: Pair<String, String>) = ConnRules.fields(form(*v)).map { it.key }
        assertEquals(listOf("imapHost", "imapPort", "imapTLS", "user", "secret", "pin", "smtpHost", "smtpPort", "smtpTLS", "from", "folders", "months"), keys())
        assertEquals(listOf("url", "user", "secret"), keys("kind" to "carddav"))
        assertEquals(listOf("Address book URL", "Calendar URL"), listOf("carddav", "caldav").map { ConnRules.fields(form("kind" to it))[0].label })
        assertEquals(listOf("url"), keys("kind" to "ics"))
        assertEquals(listOf("url", "user"), keys("kind" to "signal")) // no password
        assertEquals(listOf("apiId", "secret"), keys("kind" to "telegram"))
        // the nickname is asked only once a group chat is named, and says what it will be otherwise
        assertEquals(listOf("user", "secret", "xmppServer", "insecure", "rooms"), keys("kind" to "xmpp"))
        val nick = ConnRules.fields(form("kind" to "xmpp", "user" to "me@example.org", "rooms" to "team@conference.example.org")).last()
        assertEquals(listOf("nick", "Default: me"), listOf(nick.key, nick.help))
        // every kind in the list has a form, and each password is typed hidden
        for ((kind, _) in ConnRules.KINDS) {
            val f = ConnRules.fields(form("kind" to kind))
            assertTrue(kind, f.isNotEmpty())
            assertTrue(kind, f.filter { it.key == "secret" }.all { it.type == ConnField.Type.SECRET })
            assertTrue(kind, f.filter { it.type == ConnField.Type.CHOICE }.all { c -> c.options.any { it.first == form("kind" to kind)[c.key] } }) // a choice starts on one of its options
        }
        assertEquals(15, ConnRules.KINDS.size)
        assertTrue(ConnRules.intro("telegram").contains("my.telegram.org"))
        assertEquals("", ConnRules.intro("imap"))
    }

    @Test fun whoGetsWhichMessage() {
        val r = Routing.of(JSONObject("""{"connections":[{"id":"sms","label":"SMS (a phone)","options":[{"value":"","label":"Any phone"},{"value":"d1","label":"Pixel"}]},
                {"id":"a3","label":"Signal"}],
            "routes":[{"kind":"number","value":"","conn":"sms","opt":"d1"},{"kind":"prefix","value":"sig.","conn":"a3","opt":""},{"kind":"prefix","value":"x.","conn":"gone","opt":""}],
            "deliver":{"a3":["kitchen","n9"]},"logins":[{"name":"kitchen","access":{"sms":"read","files":"change"}},{"name":"n9"}]}"""))
        assertEquals(listOf("Phone numbers → SMS (a phone) (through Pixel)", "Starting with sig. → Signal", "Starting with x. → gone"), r.routes.map(r::text))
        assertEquals(listOf("Every login", "kitchen, n9"), listOf("sms", "a3").map(r::heard))
        assertEquals(listOf("kitchen", "n9"), r.logins)
        assertEquals("Text messages: Read only, Chats: Off, Files: Read and change", Access.detail(r.access["kitchen"].orEmpty(), Access.LOGIN_KINDS))
        assertEquals(Routing.Route("prefix", "", "sms", ""), r.newRoute())
        assertEquals("Starting with … → SMS (a phone) (through Any phone)", r.text(r.newRoute()))
        // sent back: a rule for phone numbers carries no value, a prefix is trimmed, every connection names who hears it
        r.routes[0].value = "left over"
        r.routes[1].value = " sig. "
        r.deliver["sms"] = listOf("n9")
        same("""{"routes":[{"kind":"number","value":"","conn":"sms","opt":"d1"},{"kind":"prefix","value":"sig.","conn":"a3","opt":""},{"kind":"prefix","value":"x.","conn":"gone","opt":""}],""" +
            """"deliver":{"sms":["n9"],"a3":["kitchen","n9"]}}""", r.body())
        val empty = Routing.of(JSONObject("{}"))
        assertEquals(listOf(0, 0, 0), listOf(empty.connections.size, empty.routes.size, empty.logins.size))
        assertEquals("sms", empty.newRoute().conn)
    }

    @Test fun loginsSignInsAndDuplicates() {
        val m = MadeLogin.of(JSONObject("""{"name":"n9","password":"s3cret","realm":"cloud.lan"}"""))
        assertTrue(m.text.startsWith("Login n9, password s3cret, realm cloud.lan. In an XMPP (Jabber) app, the address is n9@cloud.lan"))
        val p = OAuthProvider.list(JSONObject("""{"providers":[{"id":"google","label":"Google","kinds":["mail","contacts","calendar","later"]}]}"""))
        assertEquals(listOf("Mail", "Contacts", "Calendar", "later"), p[0].kinds.map(ConnRules::oauthKind))
        assertEquals(emptyList<OAuthProvider>(), OAuthProvider.list(JSONObject("{}")))
        val d = Duplicate.list(JSONObject("""{"suggestions":[{"a":"c1","b":"c2","name_a":"Ada Lovelace","name_b":"  A. Lovelace","reason":"Same phone number","same_source":"a1","source_name":"Work"},
            {"a":"c3","b":"c4","name_a":"","name_b":"Bo","reason":"Same email address"}]}"""))
        assertEquals(listOf("Ada", "A.", "this one", "Bo"), d.flatMap { listOf(ConnRules.short(it.nameA), ConnRules.short(it.nameB)) })
        assertEquals(listOf("a1" to "Work", "" to ""), d.map { it.sameSource to it.sourceName })
    }
}
