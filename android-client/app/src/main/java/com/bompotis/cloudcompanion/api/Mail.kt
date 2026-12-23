// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

/** A folder of the owner's mail. [role]: inbox, drafts, sent, archive, junk, trash, or none for a folder of the owner's own. */
class MailFolder(val id: String, val name: String, val role: String, val total: Int, val unread: Int) {
    companion object {
        fun of(f: Frame) = MailFolder(f.str("id"), f.str("name"), f.str("role"), f.int("total"), f.int("unread"))
    }
}

/** A message in a list. [date] is RFC 3339. */
open class MailItem(val id: String, val subject: String, val from: String, val fromAddress: String, val date: String, val preview: String,
                    var unread: Boolean, val attachments: Boolean) {
    companion object {
        fun of(f: Frame) = MailItem(f.str("id"), f.str("subject"), f.str("from"), f.str("fromaddr"), f.str("date"), f.str("preview"), f.bool("unread"), f.bool("attach"))
    }
}

/**
 * A message opened. [text] is its plain text (made from the HTML when it has no other: [fromHtml]); [safe] is its HTML as
 * the server made it safe: no pictures, scripts, styles, forms or anything loaded from elsewhere.
 */
class MailBody(item: MailItem, val to: List<String>, val cc: List<String>, val text: String, val fromHtml: Boolean, val safe: String, val messageId: String)
    : MailItem(item.id, item.subject, item.from, item.fromAddress, item.date, item.preview, item.unread, item.attachments) {
    companion object {
        fun of(f: Frame) = MailBody(MailItem.of(f), f.strings("to"), f.strings("cc"), f.str("text"), f.bool("html"), f.str("safe"), f.str("msgid"))
    }
}

/** A connected mail account a message can go out through. */
class MailAccount(val id: String, val name: String, val from: String) {
    companion object {
        fun of(f: Frame) = MailAccount(f.str("id"), f.str("name"), f.str("from"))
    }
}

/** A message being written. [replyTo]: the Message-ID it answers; [account]: the connected account it goes out through, "" for the hub's own address. */
data class MailDraft(val to: String = "", val subject: String = "", val body: String = "", val replyTo: String = "", val account: String = "") {
    /** The fields of a `mail.send` request. */
    fun toFrame(): Frame = buildMap {
        put("rcpt", to); put("subject", subject); put("body", body)
        if (replyTo.isNotEmpty()) put("replyto", replyTo)
        if (account.isNotEmpty()) put("acct", account)
    }
}

/** What the Mail screens decide, as the web app's Mail page does. */
object MailRules {
    private val ORDER = listOf("inbox", "drafts", "sent", "archive", "junk", "trash")

    /** The folders in the order they are offered: the ones with a role first, then the owner's own by name. */
    fun ordered(folders: List<MailFolder>): List<MailFolder> =
        folders.sortedWith(compareBy<MailFolder> { ORDER.indexOf(it.role).let { i -> if (i < 0) 9 else i } }.thenBy { it.name.lowercase() })

    /** The folder shown first: the Inbox, or the first there is. */
    fun first(folders: List<MailFolder>): MailFolder? = folders.firstOrNull { it.role == "inbox" } ?: ordered(folders).firstOrNull()

    fun label(f: MailFolder): String = if (f.unread > 0) "${f.name} (${f.unread} unread)" else f.name

    fun summary(f: MailFolder?, total: Int): String = when {
        f == null -> ""
        f.unread > 0 -> "${f.unread} unread · $total messages"
        else -> "$total message${if (total == 1) "" else "s"}"
    }

    /** Where a message of the folder with [role] can be moved: role to label, only folders this server has. */
    fun moveTargets(role: String, folders: List<MailFolder>): List<Pair<String, String>> =
        listOf("inbox" to "Inbox", "archive" to "Archive", "junk" to "Junk", "trash" to "Trash").filter { (r, _) -> r != role && folders.any { it.role == r } }

    /** What deleting a message of the folder with [role] says: from Trash it is gone for good. */
    fun deletedLabel(role: String): String = if (role == "trash") "Message deleted for good" else "Moved to Trash"

    private fun quoted(text: String) = text.split('\n').joinToString("\n") { "> $it" }

    /** The connected account a folder belongs to: its folders are named "<account> / <folder>". */
    fun accountOf(folderName: String, accounts: List<MailAccount>): String = accounts.firstOrNull { folderName.startsWith(it.name + " / ") }?.id.orEmpty()

    /** An answer to [m], read at [whenRead] (its date as the reader shows it): to its sender, through the account it came to. */
    fun reply(m: MailBody, whenRead: String, account: String): MailDraft = MailDraft(
        to = m.fromAddress,
        subject = if (Regex("^re:", RegexOption.IGNORE_CASE).containsMatchIn(m.subject)) m.subject else "Re: " + m.subject,
        body = "\n\nOn $whenRead, ${m.from} wrote:\n${quoted(m.text)}",
        replyTo = m.messageId,
        account = account,
    )

    /** [m] passed on to someone else: its text under a line that says whose it was. */
    fun forward(m: MailBody, whenRead: String, account: String): MailDraft = MailDraft(
        subject = if (Regex("^fwd?:", RegexOption.IGNORE_CASE).containsMatchIn(m.subject)) m.subject else "Fwd: " + m.subject,
        body = "\n\n---------- Forwarded message ----------\nFrom: ${m.from}" + (if (m.fromAddress.isNotEmpty() && m.fromAddress != m.from) " <${m.fromAddress}>" else "") +
            "\nDate: $whenRead\nSubject: ${m.subject}" + (if (m.to.isNotEmpty()) "\nTo: ${m.to.joinToString(", ")}" else "") + "\n\n${m.text}",
        account = account,
    )

    private val ADDRESS = Regex("^[^\\s@]+@[^\\s@]+\\.[^\\s@]+$")

    /** What is wrong with the recipients as typed (addresses separated by commas), or "" when the message can go. */
    fun recipientsProblem(to: String): String {
        val list = to.split(',').map { it.trim() }.filter { it.isNotEmpty() }
        val bad = list.firstOrNull { !ADDRESS.matches(it) }
        return when {
            list.isEmpty() -> "Enter who the message is to."
            bad != null -> "\"$bad\" isn't an email address."
            else -> ""
        }
    }
}
