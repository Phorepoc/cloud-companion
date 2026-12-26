// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.core.app.NotificationCompat
import androidx.core.app.Person
import androidx.core.app.RemoteInput
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.ui.ChatsActivity
import com.bompotis.cloudcompanion.ui.HomeActivity
import com.bompotis.cloudcompanion.ui.MailActivity
import com.bompotis.cloudcompanion.ui.MailReadActivity
import com.bompotis.cloudcompanion.ui.ThreadActivity
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * The phone's notifications for what is new on the server. Each kind has a channel of its own, so the person switches
 * each off, or makes it silent, in the phone's settings. A conversation is one notification that grows; it can be
 * answered and marked read from there, and a tap opens it.
 */
class Notifier(private val ctx: Context) : News.Notices {
    private val manager = ctx.getSystemService(NotificationManager::class.java)
    /** Makes the channels known to the phone; their names follow the phone's language when it changes. */
    fun channels() {
        fun channel(id: String, name: Int, importance: Int, badge: Boolean = true) =
            NotificationChannel(id, ctx.getString(name), importance).apply { setShowBadge(badge) }
        manager.createNotificationChannels(listOf(
            channel(CHANNEL_KEEP, R.string.channel_keep, NotificationManager.IMPORTANCE_LOW, badge = false).apply { description = ctx.getString(R.string.channel_keep_about) },
            channel(News.SMS, R.string.channel_sms, NotificationManager.IMPORTANCE_HIGH),
            channel(News.CHAT, R.string.channel_chat, NotificationManager.IMPORTANCE_HIGH),
            channel(News.MAIL, R.string.channel_mail, NotificationManager.IMPORTANCE_DEFAULT),
        ))
    }

    /** Whether the phone shows this app's notifications at all (the person's leave, asked for when "Stay connected" is switched on). */
    fun allowed(): Boolean = manager.areNotificationsEnabled()

    /** Whether a channel is shown: the person may have switched it off. */
    fun shows(channel: String): Boolean = allowed() && (manager.getNotificationChannel(channel)?.importance ?: NotificationManager.IMPORTANCE_NONE) != NotificationManager.IMPORTANCE_NONE

    override fun wants(kind: String): Boolean = shows(kind)

    override fun messages(tag: String, title: String, via: String, lines: List<News.Line>, open: Map<String, String>) {
        val sender = Person.Builder().setName(title).build()
        // what the notification already holds stays above what is new
        val style = manager.activeNotifications.firstOrNull { it.tag == tag }?.let { NotificationCompat.MessagingStyle.extractMessagingStyleFromNotification(it.notification) }
            ?: NotificationCompat.MessagingStyle(Person.Builder().setName(ctx.getString(R.string.you)).build())
        for (l in lines) style.addMessage(l.text, l.ts * 1000, sender)
        post(tag, style, via, open, alert = true)
    }

    private fun mayChange(kind: String) = CloudApp.get(ctx).session.access.may(kind, Access.CHANGE)

    private fun post(tag: String, style: NotificationCompat.MessagingStyle, via: String, open: Map<String, String>, alert: Boolean) {
        val sms = tag.startsWith(News.SMS + ":")
        val extras = Bundle().apply { open.forEach { (k, v) -> putString(k, v) } }
        fun action(name: String, mutable: Boolean) = PendingIntent.getBroadcast(ctx, 0,
            Intent(ctx, Receiver::class.java).setAction(name).setData(Uri.fromParts("notice", tag, null)).putExtras(extras),
            PendingIntent.FLAG_UPDATE_CURRENT or if (mutable) PendingIntent.FLAG_MUTABLE else PendingIntent.FLAG_IMMUTABLE)
        val thread = if (sms) ThreadActivity.intent(ctx, open["key"].orEmpty(), open["number"].orEmpty(), open["name"].orEmpty())
            else ThreadActivity.chat(ctx, open["conn"].orEmpty(), open["peer"].orEmpty(), open["name"].orEmpty(), open["via"].orEmpty())
        val kind = if (sms) News.SMS else News.CHAT
        val b = NotificationCompat.Builder(ctx, kind)
            .setSmallIcon(R.drawable.ic_stat_message)
            .setColor(ChatsActivity.COLOR)
            .setStyle(style)
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setWhen(style.messages.lastOrNull()?.timestamp ?: System.currentTimeMillis())
            .setShowWhen(true)
            .setOnlyAlertOnce(!alert)
            .setAutoCancel(true)
            .setGroup(kind)
            .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
            .setContentIntent(screen(tag, thread))
            .addExtras(extras)
        // answering and marking as read change something: only where this device may
        if (mayChange(kind)) b.addAction(NotificationCompat.Action.Builder(null, ctx.getString(R.string.reply), action(REPLY, true))
                .addRemoteInput(RemoteInput.Builder(TEXT).setLabel(ctx.getString(R.string.write_message)).build())
                .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY).setShowsUserInterface(false).setAllowGeneratedReplies(false).build())
            .addAction(NotificationCompat.Action.Builder(null, ctx.getString(R.string.mark_read), action(READ, false))
                .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ).setShowsUserInterface(false).build())
        if (via.isNotEmpty()) b.setSubText(via)
        manager.notify(tag, NOTICE, b.build())
        summary(kind)
    }

    // The notices of one kind are a group of this app's own making. Left alone, Android bundles an app's notifications
    // itself, and a tap on its bundle opens the app and throws every notice in it away unread.
    private fun summary(kind: String) {
        val list = when (kind) {
            News.SMS, News.CHAT -> Intent(ctx, ChatsActivity::class.java)
            News.MAIL -> Intent(ctx, MailActivity::class.java)
            else -> null
        }
        val home = Intent(ctx, HomeActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK).setData(Uri.fromParts("notice", "all:$kind", null))
        manager.notify(kind, SUMMARY, NotificationCompat.Builder(ctx, kind)
            .setSmallIcon(if (kind == News.MAIL) R.drawable.ic_stat_mail else R.drawable.ic_stat_message)
            .setColor(if (kind == News.MAIL) MAIL_COLOR else ChatsActivity.COLOR)
            .setGroup(kind)
            .setGroupSummary(true)
            .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivities(ctx, 0, listOfNotNull(home, list).toTypedArray(), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build())
    }

    // a group whose last notice is gone goes too
    private fun sweep(gone: String) {
        val active = manager.activeNotifications
        val left = active.filter { it.id == NOTICE && it.tag != gone }.map { it.notification.group }.toSet()
        for (n in active) if (n.id == SUMMARY && n.tag !in left) manager.cancel(n.tag, SUMMARY)
    }

    override fun mail(tag: String, from: String, subject: String, ts: Long) = mail(tag, from, subject, ts, "")

    // [problem]: why the message could not be marked read from here; the notice then says so, without sounding again
    private fun mail(tag: String, from: String, subject: String, ts: Long, problem: String) {
        val read = Intent(ctx, MailReadActivity::class.java).putExtra("id", tag.removePrefix(News.MAIL + ":"))
        val extras = Bundle().apply { putString("from", from); putString("subject", subject); putString("ts", ts.toString()) }
        val mark = PendingIntent.getBroadcast(ctx, 0,
            Intent(ctx, Receiver::class.java).setAction(READ).setData(Uri.fromParts("notice", tag, null)).putExtras(extras),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val text = subject.ifEmpty { ctx.getString(R.string.no_subject) }
        val b = NotificationCompat.Builder(ctx, News.MAIL)
            .setSmallIcon(R.drawable.ic_stat_mail)
            .setColor(MAIL_COLOR)
            .setContentTitle(from.ifEmpty { ctx.getString(R.string.no_sender) })
            .setContentText(text)
            .setCategory(NotificationCompat.CATEGORY_EMAIL)
            .setWhen(if (ts > 0) ts * 1000 else System.currentTimeMillis())
            .setShowWhen(true)
            .setAutoCancel(true)
            .setOnlyAlertOnce(problem.isNotEmpty())
            .setGroup(News.MAIL)
            .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
            .setContentIntent(screen(tag, read))
        if (mayChange(News.MAIL)) b.addAction(NotificationCompat.Action.Builder(null, ctx.getString(R.string.mark_read), mark)
                .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ).setShowsUserInterface(false).build())
        if (problem.isNotEmpty()) b.setStyle(NotificationCompat.BigTextStyle().bigText(text + "\n" + ctx.getString(R.string.not_marked_read, problem)))
        manager.notify(tag, NOTICE, b.build())
        summary(News.MAIL)
    }

    /** A mail that could not be marked read from its notice stays, and says why. */
    fun notRead(tag: String, open: Map<String, String>, why: String) {
        mail(tag, open["from"].orEmpty(), open["subject"].orEmpty(), open["ts"]?.toLongOrNull() ?: 0, why)
    }

    /** A notice whose answer could not be sent says so, and can be answered again. */
    fun notSent(tag: String, title: String, open: Map<String, String>, why: String) {
        messages(tag, title, open["via"].orEmpty(), listOf(News.Line(ctx.getString(R.string.reply_not_sent, why), System.currentTimeMillis() / 1000)), open)
    }

    // Android (15 and later) keeps a notification that was answered from in view, with the answer under it, until the
    // person dismisses it or a new message comes: taking it away has no effect then, by Android's own choice.
    override fun clear(tag: String) {
        manager.cancel(tag, NOTICE)
        sweep(tag)
    }

    override fun shown(): Set<String> = manager.activeNotifications.filter { it.id == NOTICE }.mapNotNull { it.tag }.toSet()

    // a tap opens the conversation or the message over Home, so Back leads into the app
    private fun screen(tag: String, intent: Intent) = PendingIntent.getActivities(ctx, 0,
        arrayOf(Intent(ctx, HomeActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), intent.setData(Uri.fromParts("notice", tag, null))),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    /** What the person does on a notification without opening the app: an answer, or marking the conversation or the mail read. */
    class Receiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val app = CloudApp.get(context)
            val tag = intent.data?.schemeSpecificPart ?: return
            val open = intent.extras?.let { e -> e.keySet().filter { e.getString(it) != null }.associateWith { e.getString(it).orEmpty() } }.orEmpty()
            val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(TEXT)?.toString().orEmpty()
            val pending = goAsync() // Android gives a receiver some ten seconds
            MainScope().launch {
                val failed = try {
                    withTimeoutOrNull(8000) {
                        if (intent.action == REPLY) app.push.news.reply(tag, open, text) else app.push.news.read(tag, open)
                        ""
                    } ?: context.getString(R.string.server_no_answer)
                } catch (e: ApiException) {
                    e.message.orEmpty()
                }
                when {
                    failed.isEmpty() -> {}
                    tag.startsWith(News.MAIL + ":") -> app.push.notifier.notRead(tag, open, failed)
                    else -> app.push.notifier.notSent(tag, open["name"].orEmpty().ifEmpty { open["number"] ?: open["peer"].orEmpty() }, open, failed)
                }
                pending.finish()
            }
        }
    }

    companion object {
        const val CHANNEL_KEEP = "connection"
        /** The permanent notification of [KeepService]. */
        const val KEEP = 2
        /** Every notice: they are told apart by their tags. */
        const val NOTICE = 3
        /** The group of one kind of notices; its tag is the kind. */
        const val SUMMARY = 4
        const val REPLY = "com.bompotis.cloudcompanion.REPLY"
        const val READ = "com.bompotis.cloudcompanion.READ"
        const val TEXT = "text"
        const val MAIL_COLOR = 0xFF0067BC.toInt()
    }
}
