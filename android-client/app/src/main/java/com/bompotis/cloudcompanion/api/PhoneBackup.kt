// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject

/** A phone's backup on the server (GET /phe/phone-backups). [paired]: the device it belongs to is still signed in. */
class PhoneBackup(val id: String, val name: String, val mine: Boolean, val paired: Boolean, val used: Long, val size: Long) {
    companion object {
        fun list(j: JSONObject): List<PhoneBackup> = j.optJSONArray("backups")?.let { a -> (0 until a.length()).map { of(a.getJSONObject(it)) } } ?: emptyList()

        private fun of(j: JSONObject) = PhoneBackup(j.optString("id"), j.optString("name"), j.optBoolean("mine"), j.optBoolean("paired"), j.optLong("used"), j.optLong("size"))
    }
}

/** Where a backup app writes and how it signs in: shown or handed over once, never kept (POST /phe/phone-backups). */
class BackupPlace(val url: String, val user: String, val password: String) {
    companion object {
        fun of(j: JSONObject, address: ServerAddress) = BackupPlace(address.url(j.optString("path")).toString(), j.optString("user"), j.optString("password"))
    }
}

object PhoneBackupRules {
    /** Backup apps refuse a server without https: the password would cross the network in the clear. */
    fun secure(address: ServerAddress?): Boolean = address?.base?.scheme == "https"

    /** The backup this phone writes: the newest of its own. */
    fun mine(all: List<PhoneBackup>): PhoneBackup? = all.lastOrNull { it.mine }

    fun others(all: List<PhoneBackup>): List<PhoneBackup> = mine(all).let { m -> all.filter { it !== m } }
}
