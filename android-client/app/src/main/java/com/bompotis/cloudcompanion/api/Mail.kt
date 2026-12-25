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
 * A file of a message. [id] names it within its message (the server finds it there; nothing else of the message can be asked
 * for through it), or is what an upload gave back for a message being written. [name] is as the server made it safe.
 * [forwarded]: in a message being written, a file of the message passed on, which the server takes from that message.
 */
data class MailFile(val id: String, val name: String, val size: Long, val forwarded: Boolean = false) {
    companion object {
        fun of(f: Frame) = MailFile(f.str("id"), f.str("name"), f.long("size"))
    }
}

/**
 * A message opened. [text] is its plain text (made from the HTML when it has no other: [fromHtml]); [safe] is its HTML as
 * the server made it safe: no scripts, styles, forms or anything loaded from elsewhere. [files]: what is attached (from a
 * server with `mailfiles`). [pictures]: how many pictures the formatted view asks for (a server with `mailpics`); they are in
 * [safe], carried in the text itself, only when this read asked for them ([picturesIn]), [picturesLeft] of them left out.
 */
class MailBody(item: MailItem, val to: List<String>, val cc: List<String>, val text: String, val fromHtml: Boolean, val safe: String, val messageId: String,
               val files: List<MailFile> = emptyList(), val pictures: Int = 0, val picturesIn: Boolean = false, val picturesLeft: Int = 0)
    : MailItem(item.id, item.subject, item.from, item.fromAddress, item.date, item.preview, item.unread, item.attachments) {
    companion object {
        fun of(f: Frame) = MailBody(MailItem.of(f), f.strings("to"), f.strings("cc"), f.str("text"), f.bool("html"), f.str("safe"), f.str("msgid"),
            f.maps("files").map(MailFile::of), f.int("pics"), f.bool("picsin"), f.int("picsleft"))
    }
}

/** A connected mail account a message can go out through. */
class MailAccount(val id: String, val name: String, val from: String) {
    companion object {
        fun of(f: Frame) = MailAccount(f.str("id"), f.str("name"), f.str("from"))
    }
}

/**
 * A message being written. [replyTo]: the Message-ID it answers; [account]: the connected account it goes out through, "" for
 * the hub's own address; [files]: what goes with it, uploaded or (with [forwardOf], the message passed on) taken from that message.
 */
data class MailDraft(val to: String = "", val subject: String = "", val body: String = "", val replyTo: String = "", val account: String = "",
                     val files: List<MailFile> = emptyList(), val forwardOf: String = "") {
    /** The fields of a `mail.send` request. */
    fun toFrame(): Frame = buildMap {
        put("rcpt", to); put("subject", subject); put("body", body)
        if (replyTo.isNotEmpty()) put("replyto", replyTo)
        if (account.isNotEmpty()) put("acct", account)
        val own = files.filter { !it.forwarded }.map { it.id }
        val passed = files.filter { it.forwarded }.map { it.id }
        if (own.isNotEmpty()) put("files", own)
        if (passed.isNotEmpty() && forwardOf.isNotEmpty()) { put("fwdid", forwardOf); put("fwdparts", passed) }
    }
}

/** What the Mail screens decide, as the web app's Mail page does. */
object MailRules {
    /** A message's date (RFC 3339) as seconds; 0 when it is not one. */
    fun seconds(date: String): Long = try { java.time.OffsetDateTime.parse(date).toEpochSecond() } catch (e: java.time.format.DateTimeParseException) { 0 }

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

    /** [m] passed on to someone else: its text under a line that says whose it was, and its files when the server can send files ([withFiles]). */
    fun forward(m: MailBody, whenRead: String, account: String, withFiles: Boolean = false): MailDraft = MailDraft(
        files = if (withFiles) m.files.map { it.copy(forwarded = true) } else emptyList(),
        forwardOf = if (withFiles && m.files.isNotEmpty()) m.id else "",
        subject = if (Regex("^fwd?:", RegexOption.IGNORE_CASE).containsMatchIn(m.subject)) m.subject else "Fwd: " + m.subject,
        body = "\n\n---------- Forwarded message ----------\nFrom: ${m.from}" + (if (m.fromAddress.isNotEmpty() && m.fromAddress != m.from) " <${m.fromAddress}>" else "") +
            "\nDate: $whenRead\nSubject: ${m.subject}" + (if (m.to.isNotEmpty()) "\nTo: ${m.to.joinToString(", ")}" else "") + "\n\n${m.text}",
        account = account,
    )

    /** A file's size as the reader says it. */
    fun size(bytes: Long): String = when {
        bytes >= 1L shl 20 -> String.format(java.util.Locale.ROOT, "%.1f MB", bytes / 1048576.0)
        bytes >= 1024 -> "${Math.round(bytes / 1024.0)} KB"
        else -> "$bytes B"
    }

    // kinds that run or install something where they are opened: a page, a script, an app, a shortcut
    private val RUNS = setOf("apk", "apks", "apkm", "xapk", "apex", "aab", "htm", "html", "xhtml", "xht", "shtml", "mht", "mhtml", "svg", "svgz", "xml", "xsl",
        "js", "mjs", "jar", "dex", "sh", "bash", "py", "pl", "rb", "php", "exe", "msi", "bat", "cmd", "com", "scr", "ps1", "vbs", "lnk", "url", "desktop", "webloc")

    /** The ending of a file's name, lower case, "" without one. */
    fun ending(name: String): String = name.substringAfterLast('.', "").lowercase().takeIf { it.length in 1..8 && name.indexOf('.') > 0 }.orEmpty()

    /**
     * Whether a mail file is only ever saved, never handed to another app from here: one of a kind that runs or installs
     * something, or one with no ending to tell its kind by. What its sender called it is never asked.
     */
    fun onlySaved(name: String): Boolean = ending(name).let { it.isEmpty() || it in RUNS }

    /** How many pictures a message keeps back, in words; "" for none. */
    fun picturesNote(n: Int): String = when (n) { 0 -> ""; 1 -> "A picture in this message is not shown."; else -> "$n pictures in this message are not shown." }

    /** How many pictures could not be shown, in words; "" for none. */
    fun leftOutNote(n: Int): String = when (n) { 0 -> ""; 1 -> "One picture could not be shown."; else -> "$n pictures could not be shown." }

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
