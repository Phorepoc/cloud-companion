// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Section
import com.bompotis.cloudcompanion.api.Sections
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.etesian.toolbar.EtesianToolbar
import kotlinx.coroutines.launch

/** Home: the parts of Cloud Companion this server has, in the web app's order. */
class HomeActivity : Screen() {
    private sealed class Row {
        class Part(val section: Section) : Row()
        class Title(val text: String) : Row()
        object Disconnect : Row()
    }

    private lateinit var header: Ui.Header
    private val adapter = Adapter()
    private var rows: List<Row> = emptyList()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        header = Ui.Header(this, getString(R.string.app_name), Ui.BRAND)
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@HomeActivity)
            adapter = this@HomeActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        page(header, list)
        // Home is the top level: no Back in the system toolbar of an Etesian phone
        if (EtesianToolbar.isAvailable(this)) EtesianToolbar.of(this).setBack(false)
    }

    override fun onSession() {
        super.onSession()
        if (session.status == Session.Status.SIGNED_OUT) return
        header.subtitle(when (session.status) {
            Session.Status.ONLINE -> getString(R.string.connected_to, session.address?.base?.host.orEmpty())
            Session.Status.CONNECTING -> getString(R.string.connecting)
            else -> session.address?.base?.host.orEmpty()
        })
        val parts = Sections.available(session.access, session.has)
        val first = parts.filter { it.subtitle.isEmpty() }
        val server = parts.filter { it.subtitle.isNotEmpty() }
        rows = first.map { Row.Part(it) } + (if (server.isEmpty()) emptyList() else listOf(Row.Title(getString(R.string.your_server))) + server.map { Row.Part(it) }) +
            listOf(Row.Title(getString(R.string.this_app)), Row.Part(notifications())) +
            (if (session.features.contains("phonebackup")) listOf(Row.Part(Sections.phoneBackup)) else emptyList()) + Row.Disconnect
        adapter.notifyDataSetChanged()
    }

    // "Stay connected" and its notifications: this app's own setting, said with how it is set
    private fun notifications() = Sections.notifications.let {
        Section(it.id, getString(R.string.notifications), it.glyph, it.color, getString(if (CloudApp.get(this).push.on) R.string.stays_connected else R.string.connected_while_open))
    }

    override fun onResume() {
        super.onResume()
        onSession() // back from Notifications: its row says how it is set now
    }

    private fun open(s: Section) {
        when (s.id) {
            "notifications" -> startActivity(Intent(this, NotificationsActivity::class.java))
            "phonebackup" -> startActivity(Intent(this, PhoneBackupActivity::class.java))
            "contacts" -> startActivity(Intent(this, ContactsActivity::class.java))
            "chats" -> startActivity(Intent(this, ChatsActivity::class.java))
            "browse" -> startActivity(Intent(this, BrowserActivity::class.java))
            "files" -> startActivity(Intent(this, FilesActivity::class.java))
            "photos" -> startActivity(Intent(this, PhotosActivity::class.java))
            "calendar" -> startActivity(Intent(this, CalendarActivity::class.java))
            "feeds" -> startActivity(Intent(this, FeedsActivity::class.java))
            "mail" -> startActivity(Intent(this, MailActivity::class.java))
            "music" -> startActivity(Intent(this, MusicActivity::class.java))
            "activity" -> startActivity(Intent(this, ActivityActivity::class.java))
            "system" -> startActivity(Intent(this, SystemActivity::class.java))
            "updates" -> startActivity(Intent(this, UpdatesActivity::class.java))
            "backups" -> startActivity(Intent(this, BackupsActivity::class.java))
            "features" -> startActivity(Intent(this, FeaturesActivity::class.java))
            "services" -> startActivity(Intent(this, ServicesActivity::class.java))
            "connections" -> startActivity(Intent(this, ConnectionsActivity::class.java))
            "catalogue" -> startActivity(Intent(this, CatalogueActivity::class.java))
            "ai" -> startActivity(Intent(this, AiActivity::class.java))
            "devices" -> startActivity(Intent(this, DevicesActivity::class.java))
            else -> PlaceholderActivity.start(this, s)
        }
    }

    private fun disconnect() {
        AlertDialog.Builder(this).setTitle(R.string.disconnect_title).setMessage(R.string.disconnect_text)
            .setPositiveButton(R.string.disconnect) { _, _ -> leave() }.setNegativeButton(android.R.string.cancel, null).show()
    }

    // the addresses of other apps are taken away at the server first, while the app can still tell it
    private fun leave() {
        scope.launch {
            CloudApp.get(this@HomeActivity).push.distributor.leave()
            session.signOut()
        }
    }

    private class Holder(view: View, val icon: ImageView?, val title: TextView, val sub: TextView?) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = rows.size
        override fun getItemViewType(position: Int) = when (rows[position]) { is Row.Part -> 0; is Row.Title -> 1; Row.Disconnect -> 2 }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            if (viewType == 1) {
                val t = Ui.text(ctx, 14f, Ui.BLUE).apply { setPadding(d(16), d(18), d(16), d(6)) }
                t.layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                return Holder(t, null, t, null)
            }
            val col = LinearLayout(ctx).apply {
                orientation = LinearLayout.VERTICAL
                layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            }
            val row = LinearLayout(ctx).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                minimumHeight = d(68)
                setPadding(d(16), d(10), d(12), d(10))
                setBackgroundResource(R.drawable.row_bg)
                isDuplicateParentStateEnabled = true
            }
            val icon = if (viewType == 0) ImageView(ctx).also { row.addView(it, LinearLayout.LayoutParams(d(48), d(48))) } else null
            val texts = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL; setPadding(if (viewType == 0) d(14) else 0, 0, d(10), 0) }
            val title = Ui.oneLine(Ui.text(ctx, 18f))
            val sub = Ui.oneLine(Ui.text(ctx, 14f, Ui.SECONDARY))
            texts.addView(title)
            texts.addView(sub)
            row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            col.addView(row)
            col.addView(Ui.separator(ctx))
            return Holder(col, icon, title, sub)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            when (val r = rows[position]) {
                is Row.Title -> holder.title.text = r.text
                is Row.Part -> {
                    holder.icon?.setImageDrawable(Ui.Tile.section(r.section.color, r.section.glyph))
                    holder.title.text = r.section.label
                    holder.sub?.text = r.section.subtitle
                    holder.sub?.visibility = if (r.section.subtitle.isEmpty()) View.GONE else View.VISIBLE
                    holder.itemView.setOnClickListener { open(r.section) }
                }
                Row.Disconnect -> {
                    holder.title.setText(R.string.disconnect)
                    holder.sub?.text = session.address?.text.orEmpty()
                    holder.itemView.setOnClickListener { disconnect() }
                }
            }
        }
    }
}
