// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Board
import com.bompotis.cloudcompanion.api.BoardSettings
import com.bompotis.cloudcompanion.api.Ssh
import com.bompotis.cloudcompanion.api.SystemRules
import org.json.JSONObject

/**
 * System, as the web app's page: what the board is, its name, time zone and Wi-Fi country, and remote login (SSH), off by
 * default. The first time SSH goes on its username and password are chosen; after that the switch alone.
 */
class SystemActivity : ServerScreen("system") {
    private var board = Board("", "", 0, "")
    private var settings = BoardSettings(false, "", "", "", false, emptyList())
    private var ssh = Ssh(false, false, "", false)
    private var moved = ""

    override suspend fun load() {
        board = Board.of(call("GET", "/phe/host/system"))
        ssh = Ssh.of(call("GET", "/phe/host/ssh"))
        settings = BoardSettings.of(call("GET", "/phe/host/settings"))
    }

    override fun show() {
        body.removeAllViews()
        card {
            item(getString(R.string.sys_model), SystemRules.model(board))
            item(getString(R.string.sys_memory), SystemRules.memory(board))
            if (board.storage.isNotEmpty()) item(getString(R.string.sys_storage), SystemRules.storage(board))
        }
        if (settings.available) card {
            item(getString(R.string.sys_name), settings.hostname + ".local") { rename() }
            item(getString(R.string.sys_timezone), settings.timezone) {
                choose(getString(R.string.sys_timezone), settings.timezones, settings.timezones.indexOf(settings.timezone)) { save(JSONObject().put("timezone", settings.timezones[it])) }
            }
            if (settings.hasWifi) item(getString(R.string.sys_country), SystemRules.countryName(settings.wifiCountry)) {
                val codes = SystemRules.COUNTRIES
                choose(getString(R.string.sys_country), codes.map { SystemRules.countryName(it) }, codes.indexOf(settings.wifiCountry)) { save(JSONObject().put("wifiCountry", codes[it])) }
            }
            if (moved.isNotEmpty()) note(getString(R.string.sys_moved, moved))
        }
        if (ssh.available) card {
            toggle(getString(R.string.sys_ssh), getString(if (ssh.on) R.string.on else R.string.off), ssh.on) { on ->
                when {
                    !on -> put(false)
                    ssh.hasPassword -> put(true)
                    else -> { show(); password() } // the switch waits for the password to be chosen
                }
            }
            if (ssh.on) {
                note(getString(R.string.sys_ssh_how), Ui.TEXT)
                note("ssh ${ssh.user}@${settings.hostname.ifEmpty { "cloud-companion" }}.local", Ui.TEXT, 15f).apply { typeface = android.graphics.Typeface.MONOSPACE; setTextIsSelectable(true) }
                note(getString(R.string.sys_ssh_warning))
                buttons(getString(R.string.sys_ssh_change) to { password() })
            }
        }
    }

    private fun rename() = ask(getString(R.string.sys_name), "", listOf(Ask(getString(R.string.sys_name_label), settings.hostname, getString(R.string.sys_name_help))), getString(R.string.save)) { typed ->
        val name = typed[0].trim().lowercase()
        SystemRules.nameProblem(name).also { if (it.isEmpty()) save(JSONObject().put("hostname", name)) }
    }

    private fun save(change: JSONObject) = change {
        val before = settings.hostname
        settings = BoardSettings.of(call("PUT", "/phe/host/settings", change))
        // reached by its old name: the server is at the new one from now on
        if (settings.hostname != before && session.address?.base?.host == "$before.local") moved = settings.hostname + ".local"
    }

    private fun password() {
        val first = !ssh.hasPassword
        val fields = listOfNotNull(if (first) Ask(getString(R.string.sys_ssh_user), "", getString(R.string.sys_ssh_user_help)) else null,
            Ask(getString(R.string.password), "", getString(R.string.sys_ssh_password_help), secret = true), Ask(getString(R.string.sys_ssh_password2), "", secret = true))
        ask(getString(R.string.sys_ssh), getString(if (first) R.string.sys_ssh_choose else R.string.sys_ssh_new, ssh.user), fields, getString(if (first) R.string.turn_on else R.string.save)) { typed ->
            val user = if (first) typed[0].trim() else ""
            val (one, two) = typed.takeLast(2)
            SystemRules.sshProblem(first, user, one, two).also { if (it.isEmpty()) put(true, one, user) }
        }
    }

    private fun put(on: Boolean, password: String = "", user: String = "") = change {
        try {
            ssh = Ssh.of(call("PUT", "/phe/host/ssh", JSONObject().put("on", on).put("user", user).put("password", password)))
            if (ssh.warning.isNotEmpty()) say(ssh.warning)
        } catch (e: com.bompotis.cloudcompanion.api.ApiException) {
            // what the board says now, not what the switch shows
            try { ssh = Ssh.of(call("GET", "/phe/host/ssh")) } catch (x: com.bompotis.cloudcompanion.api.ApiException) { /* said below */ }
            throw e
        }
    }
}
