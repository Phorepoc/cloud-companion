// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.BackupPlace
import com.bompotis.cloudcompanion.api.PhoneBackup
import com.bompotis.cloudcompanion.api.PhoneBackupRules
import com.bompotis.cloudcompanion.api.ServerAddress
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The phone's own backup: what the server lists (internal/webui/phonebackup.go) and where the backup app is sent. */
class PhoneBackupTest {
    private val all = PhoneBackup.list(JSONObject("""{"backups":[
        {"id":"phone-1","name":"Old phone","mine":false,"paired":false,"created":1,"used":5,"size":10},
        {"id":"phone-2","name":"This one","mine":true,"paired":true,"created":2,"used":0,"size":0},
        {"id":"phone-3","name":"This one, later","mine":true,"paired":true,"created":3,"used":7,"size":2048}]}"""))

    @Test fun theNewestOfItsOwnIsThisPhonesAndTheRestAreOthers() {
        assertEquals("phone-3", PhoneBackupRules.mine(all)?.id)
        assertEquals(listOf("phone-1", "phone-2"), PhoneBackupRules.others(all).map { it.id })
        assertEquals(listOf(false, 5L, 10L), PhoneBackupRules.others(all)[0].let { listOf(it.paired, it.used, it.size) })
        val none = PhoneBackup.list(JSONObject("{}"))
        assertNull(PhoneBackupRules.mine(none))
        assertTrue(PhoneBackupRules.others(none).isEmpty())
        assertEquals(1, PhoneBackupRules.others(all.take(1)).size)
    }

    @Test fun theBackupAppGetsTheWholeAddressAndOnlyOverHttps() {
        val at = ServerAddress.parse("cloud.example.org:8443")
        val p = BackupPlace.of(JSONObject("""{"id":"phone-3","name":"x","path":"/backup/","user":"phone-3","password":"secret"}"""), at)
        assertEquals(listOf("https://cloud.example.org:8443/backup/", "phone-3", "secret"), listOf(p.url, p.user, p.password))
        assertTrue(PhoneBackupRules.secure(at))
        assertFalse(PhoneBackupRules.secure(ServerAddress.parse("192.168.1.20:8080")))
        assertFalse(PhoneBackupRules.secure(null))
    }
}
