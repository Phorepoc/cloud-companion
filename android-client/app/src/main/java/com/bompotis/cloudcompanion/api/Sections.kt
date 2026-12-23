// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

/**
 * The parts of Cloud Companion, in the web app's order: its sections (web/src/nav.ts), then the pages of its Settings that
 * are about the server (web/src/settingsNav.ts). [color] is the section's N9 application colour, [glyph] its Etesian design icon.
 */
class Section(val id: String, val label: String, val glyph: String, val color: Int, val subtitle: String = "", val admin: Boolean = false, val board: Boolean = false)

object Sections {
    val all = listOf(
        Section("browse", "Browser", "globe", 0xFF4591FF.toInt()),
        Section("chats", "Chats", "message", 0xFF09A7CC.toInt()),
        Section("mail", "Mail", "mail", 0xFF0067BC.toInt()),
        Section("calendar", "Calendar", "calendar", 0xFFEF5500.toInt()),
        Section("contacts", "Contacts", "person", 0xFF007DC9.toInt()),
        Section("files", "Files", "folder", 0xFFEA650A.toInt()),
        Section("photos", "Photos", "photo", 0xFF7A3FD0.toInt()),
        Section("feeds", "Feeds", "rss", 0xFFFF8500.toInt()),
        Section("music", "Music", "music", 0xFFE6007E.toInt()),
        Section("android", "Android", "phone", 0xFF62B700.toInt(), admin = true),
        Section("connections", "Connections", "split", 0xFF347708.toInt(), "Accounts and messaging", admin = true),
        Section("devices", "Devices", "window", 0xFFF77219.toInt(), "Paired phones and browsers", admin = true),
        Section("features", "Features", "grid", 0xFF7A3FB8.toInt(), "Turn optional parts on or off", admin = true, board = true),
        Section("ai", "AI", "message", 0xFF5B3FB8.toInt(), "AI services for your phones and apps", admin = true),
        Section("services", "Services", "list", 0xFF0D6E9E.toInt(), "Containers, through Portainer", admin = true),
        Section("activity", "Activity", "data", 0xFFB3261E.toInt(), "Processor, memory and processes", admin = true, board = true),
        Section("system", "System", "settings", 0xFF4A5568.toInt(), "Hardware and SSH access", admin = true, board = true),
        Section("updates", "Updates", "refresh", 0xFF1C7C3C.toInt(), "Automatic updates", admin = true, board = true),
        Section("backups", "Backups", "save", 0xFF0B7A75.toInt(), "Nightly backups of your data", admin = true, board = true),
        Section("catalogue", "Catalogue", "bag", 0xFF1C51AF.toInt(), "Apps and services", admin = true),
    )

    /** The sections whose own screen this app has; the others say "Not in the app yet". */
    val built = setOf("browse", "chats", "contacts", "files", "photos", "calendar", "feeds", "devices", "mail", "music", "activity", "system", "updates", "backups", "features", "services", "ai", "connections", "catalogue")

    /**
     * What Home lists for this device on this server: admin pages only for an admin device, and nothing the server says
     * it does not have ([ServerHas]).
     */
    fun available(admin: Boolean, has: ServerHas): List<Section> = all.filter {
        (!it.admin || admin) && (!it.board || has.board) && when (it.id) {
            "browse" -> has.browser
            "android" -> has.android
            "mail", "calendar", "contacts" -> has.hub
            else -> true
        }
    }
}

/**
 * The optional parts this server has, as its own routes answer: the host manager of a board (GET /phe/host), the browser
 * (GET /phe/browser/settings or /ticket), Android (GET /phe/android/ticket) and the personal hub (a `hub` frame). A part
 * whose question could not be asked counts as there.
 */
data class ServerHas(val board: Boolean = true, val browser: Boolean = true, val android: Boolean = true, val hub: Boolean = true)
