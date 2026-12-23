// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.MailAccount
import com.bompotis.cloudcompanion.api.MailBody
import com.bompotis.cloudcompanion.api.MailDraft
import com.bompotis.cloudcompanion.api.MailFile
import com.bompotis.cloudcompanion.api.MailFolder
import com.bompotis.cloudcompanion.api.MailItem
import com.bompotis.cloudcompanion.api.MailRules
import com.bompotis.cloudcompanion.api.maps
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The Mail screens' rules, and the mail frames as the server's own definitions encode them (frames.txt). */
class MailTest {
    private val folders = Fixtures.frame("hubres-folders").maps("folders").map(MailFolder::of)
    private val accounts = listOf(MailAccount("a1", "Work", "me@work.example"))

    @Test fun theFoldersAsTheServerSendsThem() {
        assertEquals(listOf("Zebra", "Sent", "Inbox", "Trash", "Archive", "Work / Inbox"), folders.map { it.name })
        // offered with the Inbox first, the other folders with a role after it, then the owner's own by name
        assertEquals(listOf("Inbox", "Sent", "Archive", "Trash", "Work / Inbox", "Zebra"), MailRules.ordered(folders).map { it.name })
        assertEquals("Inbox", MailRules.first(folders)?.name)
        assertEquals("Zebra", MailRules.first(folders.filter { it.role.isEmpty() && it.name == "Zebra" })?.name)
        val inbox = folders.first { it.role == "inbox" }
        assertEquals(listOf(37, 2), listOf(inbox.total, inbox.unread))
        assertEquals("Inbox (2 unread)", MailRules.label(inbox))
        assertEquals("Sent", MailRules.label(folders.first { it.role == "sent" }))
        assertEquals("2 unread · 37 messages", MailRules.summary(inbox, 37))
        assertEquals("1 message", MailRules.summary(folders.first { it.role == "sent" }, 1))
        assertEquals("0 messages", MailRules.summary(folders.first { it.role == "trash" }, 0))
    }

    @Test fun aListAndAMessageAsTheServerSendsThem() {
        val r = Fixtures.frame("hubres-mails")
        val list = r.maps("mails").map(MailItem::of)
        assertEquals(37, (r["total"] as Number).toInt())
        assertEquals(listOf("Lunch on Friday?", "The report, as promised"), list.map { it.subject })
        assertEquals(listOf("Ada Lovelace", "ada@hub.lan", "2026-12-23T09:40:00Z", "Hi, are you free", true, false), list[0].let { listOf(it.from, it.fromAddress, it.date, it.preview, it.unread, it.attachments) })
        assertEquals(listOf(false, true), list[1].let { listOf(it.unread, it.attachments) })
        @Suppress("UNCHECKED_CAST")
        val m = MailBody.of(Fixtures.frame("hubres-mail")["mail"] as Map<String, Any?>)
        assertEquals(listOf("m2", "Your books are due next week", "City Library", "news@library.example", true), listOf(m.id, m.subject, m.from, m.fromAddress, m.unread))
        assertEquals(listOf("Owner"), m.to)
        assertEquals("Your books are due next week.\n\nRenew them on the library's site.", m.text)
        assertTrue(m.safe.contains("<b>next week</b>"))
        assertEquals("m2@hub.lan", m.messageId)
    }

    @Test fun whereAMessageCanGoAndWhatDeletingSays() {
        assertEquals(listOf("archive" to "Archive", "trash" to "Trash"), MailRules.moveTargets("inbox", folders))
        assertEquals(listOf("inbox" to "Inbox", "archive" to "Archive"), MailRules.moveTargets("trash", folders)) // this server has no Junk
        assertEquals(listOf("inbox" to "Inbox", "archive" to "Archive", "trash" to "Trash"), MailRules.moveTargets("", folders))
        assertEquals("Moved to Trash", MailRules.deletedLabel("inbox"))
        assertEquals("Message deleted for good", MailRules.deletedLabel("trash"))
    }

    private val message = MailBody(MailItem("m1", "Lunch on Friday?", "Ada Lovelace", "ada@hub.lan", "2026-12-23T09:40:00Z", "", true, false),
        listOf("Owner", "grace@hub.lan"), emptyList(), "Hi,\n\nare you free?", false, "", "m1@hub.lan")

    @Test fun anAnswerQuotesTheMessageAndGoesToItsSender() {
        val d = MailRules.reply(message, "23 Dec 2026, 09:40", MailRules.accountOf("Work / Inbox", accounts))
        assertEquals(MailDraft("ada@hub.lan", "Re: Lunch on Friday?", "\n\nOn 23 Dec 2026, 09:40, Ada Lovelace wrote:\n> Hi,\n> \n> are you free?", "m1@hub.lan", "a1"), d)
        assertEquals(mapOf("rcpt" to "ada@hub.lan", "subject" to "Re: Lunch on Friday?", "body" to d.body, "replyto" to "m1@hub.lan", "acct" to "a1"), d.toFrame())
        // an answer to an answer keeps its subject; a hub folder's message goes out from the hub's own address
        val again = MailBody(MailItem("m9", "RE: Lunch", "Ada", "ada@hub.lan", "", "", false, false), emptyList(), emptyList(), "ok", false, "", "")
        assertEquals("RE: Lunch", MailRules.reply(again, "", "").subject)
        assertEquals("", MailRules.accountOf("Inbox", accounts))
        assertEquals(setOf("rcpt", "subject", "body"), MailRules.reply(again, "", "").toFrame().keys)
    }

    @Test fun aMessagePassedOnSaysWhoseItWas() {
        val d = MailRules.forward(message, "23 Dec 2026, 09:40", "")
        assertEquals("", d.to)
        assertEquals("Fwd: Lunch on Friday?", d.subject)
        assertEquals("\n\n---------- Forwarded message ----------\nFrom: Ada Lovelace <ada@hub.lan>\nDate: 23 Dec 2026, 09:40\nSubject: Lunch on Friday?\nTo: Owner, grace@hub.lan\n\nHi,\n\nare you free?", d.body)
        assertEquals("", d.replyTo)
    }

    @Test fun aMessagesFilesAndPicturesAsTheServerSendsThem() {
        @Suppress("UNCHECKED_CAST")
        val m = MailBody.of(Fixtures.frame("hubres-mail-files")["mail"] as Map<String, Any?>)
        assertEquals(listOf(MailFile("2", "report.pdf", 23456), MailFile("3", "holidaygpj.html", 50)), m.files)
        assertEquals(listOf(3, true, 2), listOf(m.pictures, m.picturesIn, m.picturesLeft))
        assertTrue(m.safe.contains("data:image/png;base64,"))
        // a server from before files and pictures says nothing of them
        @Suppress("UNCHECKED_CAST")
        val old = MailBody.of(Fixtures.frame("hubres-mail")["mail"] as Map<String, Any?>)
        assertEquals(listOf(emptyList<MailFile>(), 0, false, 0), listOf(old.files, old.pictures, old.picturesIn, old.picturesLeft))
        assertEquals(listOf("23 KB", "50 B", "1.5 MB", "0 B"), listOf(23456L, 50L, 1572864L, 0L).map(MailRules::size))
        assertEquals(listOf("", "A picture in this message is not shown.", "4 pictures in this message are not shown."), listOf(0, 1, 4).map(MailRules::picturesNote))
        assertEquals(listOf("", "One picture could not be shown.", "3 pictures could not be shown."), listOf(0, 1, 3).map(MailRules::leftOutNote))
    }

    @Test fun whatRunsWhereItIsOpenedIsOnlySaved() {
        // told by the name's ending alone: what its sender called it is never asked
        for (name in listOf("report.pdf", "notes.txt", "photo.JPG", "song.mp3", "table.xlsx", "archive.tar.gz", "invite.ics")) assertFalse(name, MailRules.onlySaved(name))
        for (name in listOf("holidaygpj.html", "page.HTM", "app.apk", "bundle.xapk", "drawing.svg", "run.sh", "setup.exe", "macro.js", "link.url", "feed.xml",
            "README", ".profile", "attachment", "odd.", "x.averylongending")) assertTrue(name, MailRules.onlySaved(name))
        assertEquals(listOf("pdf", "jpg", "gz", "", ""), listOf("report.pdf", "photo.JPG", "archive.tar.gz", "README", ".profile").map(MailRules::ending))
    }

    @Test fun aMessageGoesOutWithFiles() {
        val held = MailFile("held-1", "notes.txt", 9)
        val with = MailBody(MailItem("m3", "The report", "Grace Hopper", "grace@hub.lan", "", "", false, true), listOf("Owner"), emptyList(), "The report is attached.", false, "", "",
            files = listOf(MailFile("2", "report.pdf", 22), MailFile("3", "holidaygpj.html", 50)))
        // passed on through a server that sends files: the message's files go with it, taken from the message by the server
        val d = MailRules.forward(with, "22 Dec 2026", "", withFiles = true)
        assertEquals(listOf("m3", listOf(MailFile("2", "report.pdf", 22, true), MailFile("3", "holidaygpj.html", 50, true))), listOf(d.forwardOf, d.files))
        val sent = d.copy(to = "ada@hub.lan", files = d.files.filter { it.id != "3" } + held).toFrame()
        assertEquals(listOf(listOf("held-1"), "m3", listOf("2")), listOf(sent["files"], sent["fwdid"], sent["fwdparts"]))
        // every passed-on file taken off: nothing of the message is named
        assertEquals(setOf("rcpt", "subject", "body", "files"), d.copy(to = "ada@hub.lan", files = listOf(held)).toFrame().keys)
        // through a server from before files, a forward names none: that server would not know the fields
        val plain = MailRules.forward(with, "22 Dec 2026", "")
        assertEquals(listOf("", emptyList<MailFile>()), listOf(plain.forwardOf, plain.files))
        assertEquals(setOf("rcpt", "subject", "body"), plain.copy(to = "ada@hub.lan").toFrame().keys)
    }

    @Test fun whoAMessageIsTo() {
        assertEquals("", MailRules.recipientsProblem("ada@hub.lan"))
        assertEquals("", MailRules.recipientsProblem(" ada@hub.lan , grace@hub.lan,"))
        assertEquals("Enter who the message is to.", MailRules.recipientsProblem(" , "))
        assertEquals("\"grace\" isn't an email address.", MailRules.recipientsProblem("ada@hub.lan, grace"))
        assertFalse(MailRules.recipientsProblem("a b@c.d").isEmpty())
    }
}
