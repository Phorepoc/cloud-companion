// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.os.Build
import android.os.PersistableBundle
import android.provider.Settings
import android.text.format.DateUtils
import android.text.format.Formatter
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.BackupPlace
import com.bompotis.cloudcompanion.api.PhoneBackup
import com.bompotis.cloudcompanion.api.PhoneBackupRules
import com.bompotis.cloudcompanion.api.Sections
import org.json.JSONObject

/**
 * Back up this phone: Android's own backup app (Seedvault) keeps the phone's apps and their data on this server. The
 * server makes a login that reaches nothing but this phone's backup; on an Etesian phone the backup app gets it handed
 * over and asks to confirm, elsewhere it is shown once to type in.
 */
class PhoneBackupActivity : ServerScreen(Sections.phoneBackup) {
    private var all: List<PhoneBackup> = emptyList()
    private var place: BackupPlace? = null

    override suspend fun load() { all = PhoneBackup.list(call("GET", "/phe/phone-backups")) }

    override fun onRestart() {
        super.onRestart()
        reload() // back from the backup app
    }

    override fun show() {
        body.removeAllViews()
        if (!PhoneBackupRules.secure(session.address)) {
            card { heading(getString(R.string.pb_https)); note(getString(R.string.pb_https_about), Ui.TEXT) }
            return
        }
        val mine = PhoneBackupRules.mine(all)
        place?.let { shown(it) }
        card {
            heading(getString(if (mine == null) R.string.pb_off else if (mine.size == 0L) R.string.pb_empty else R.string.pb_on))
            if (mine == null) {
                note(getString(R.string.pb_about), Ui.TEXT)
                buttons(getString(R.string.pb_set_up) to { start("/phe/phone-backups", JSONObject().put("name", phoneName()), false) })
            } else {
                note(state(mine), Ui.TEXT)
                note(getString(R.string.pb_where))
                buttons(getString(R.string.pb_open) to { openBackup() }, getString(R.string.pb_restore) to { restore(mine) })
            }
            note(getString(R.string.pb_code))
        }
        if (mine != null) card {
            item(getString(R.string.pb_again), getString(R.string.pb_again_about)) {
                confirm(getString(R.string.pb_again_title), getString(R.string.pb_again_text), getString(R.string.pb_again_ok)) { start("/phe/phone-backups/${mine.id}/take", JSONObject(), false) }
            }
            item(getString(R.string.pb_delete), getString(R.string.pb_delete_about)) { delete(mine) }
        }
        val others = PhoneBackupRules.others(all)
        if (others.isNotEmpty()) card {
            heading(getString(R.string.pb_others))
            for (b in others) row(b.name, b.name, state(b), getString(R.string.pb_restore) to { restore(b) }, getString(R.string.delete) to { delete(b) })
        } else if (!session.access.manage) card { note(getString(R.string.pb_others_manage)) }
    }

    private fun phoneName() = (Settings.Global.getString(contentResolver, Settings.Global.DEVICE_NAME) ?: Build.MODEL).trim().take(60).ifEmpty { "Phone" }

    private fun state(b: PhoneBackup): String {
        val size = Formatter.formatShortFileSize(this, b.size)
        val used = if (b.used == 0L) getString(R.string.pb_never) else getString(R.string.pb_used, DateUtils.getRelativeTimeSpanString(b.used * 1000, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS))
        return "$size. $used" + if (b.paired) "" else " " + getString(R.string.pb_signed_out)
    }

    private fun restore(b: PhoneBackup) {
        val text = getString(if (b.mine || !b.paired) R.string.pb_restore_text else R.string.pb_restore_other)
        confirm(getString(R.string.pb_restore_title, b.name), text, getString(R.string.pb_restore)) { start("/phe/phone-backups/${b.id}/take", JSONObject(), true) }
    }

    private fun delete(b: PhoneBackup) = confirm(getString(R.string.pb_delete_title, b.name), getString(R.string.pb_delete_text), getString(R.string.delete)) {
        change { call("POST", "/phe/phone-backups/${b.id}/delete", JSONObject()); place = null; load() }
    }

    // a new login each time: the server does not keep the password, and neither does this app
    private fun start(path: String, about: JSONObject, restore: Boolean) = change {
        val address = session.address ?: return@change
        val made = BackupPlace.of(call("POST", path, about), address)
        place = if (handOver(made, restore)) null else made
        load()
    }

    private fun handOver(p: BackupPlace, restore: Boolean): Boolean = opens(Intent(OFFER).setPackage(SEEDVAULT)
        .putExtra("url", p.url).putExtra("user", p.user).putExtra("password", p.password).putExtra("isRestore", restore))

    private fun openBackup() {
        if (!opens(Intent("android.settings.BACKUP_AND_RESET_SETTINGS")) && !opens(Intent(Settings.ACTION_PRIVACY_SETTINGS))) opens(Intent(Settings.ACTION_SETTINGS))
    }

    private fun opens(i: Intent): Boolean = try { startActivity(i); true } catch (e: ActivityNotFoundException) { false } catch (e: SecurityException) { false }

    // the backup app of another phone can't be handed the login: it is typed in there
    private fun shown(p: BackupPlace) = card {
        heading(getString(R.string.pb_type_in))
        note(getString(R.string.pb_type_in_about), Ui.TEXT)
        for ((label, value) in listOf(R.string.pb_url to p.url, R.string.pb_user to p.user, R.string.password to p.password))
            row(getString(label), getString(label), value, getString(R.string.pb_copy) to { copy(value, label == R.string.password) })
        buttons(getString(R.string.pb_open) to { openBackup() })
    }

    private fun copy(value: String, secret: Boolean) {
        val clip = ClipData.newPlainText("", value)
        if (secret && Build.VERSION.SDK_INT >= 33) clip.description.extras = PersistableBundle().apply { putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true) }
        getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
        Toast.makeText(this, R.string.bk_copied, Toast.LENGTH_SHORT).show()
    }

    companion object {
        const val SEEDVAULT = "com.stevesoltys.seedvault"
        const val OFFER = "com.stevesoltys.seedvault.WEBDAV_OFFER"
    }
}
