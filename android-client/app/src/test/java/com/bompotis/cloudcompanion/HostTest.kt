// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Board
import com.bompotis.cloudcompanion.api.BoardSettings
import com.bompotis.cloudcompanion.api.HostJob
import com.bompotis.cloudcompanion.api.JobRules
import com.bompotis.cloudcompanion.api.Ssh
import com.bompotis.cloudcompanion.api.SystemRules
import com.bompotis.cloudcompanion.api.UpdateInfo
import com.bompotis.cloudcompanion.api.UpdateRules
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.ZoneId
import java.util.Locale

/** A board's pages: the host manager's answers as it writes them (internal/host), and what the screens say about them. */
class HostTest {
    private val utc = ZoneId.of("UTC")

    @Test fun theBoardItsSettingsAndRemoteLogin() {
        val b = Board.of(JSONObject("""{"board":{"model":"Raspberry Pi 5 Model B Rev 1.0","arch":"arm64","memory":8589934592,"storage":"nvme"}}"""))
        assertEquals(listOf("Raspberry Pi 5 Model B Rev 1.0", "8 GB", "NVMe drive"), listOf(SystemRules.model(b), SystemRules.memory(b), SystemRules.storage(b)))
        val bare = Board.of(JSONObject("""{"board":{"model":"","arch":"amd64","memory":0}}"""))
        assertEquals(listOf("Unknown (amd64)", "Unknown", ""), listOf(SystemRules.model(bare), SystemRules.memory(bare), SystemRules.storage(bare)))
        assertEquals(listOf("Memory card", "USB drive", "tape"), listOf("sd", "usb", "tape").map { SystemRules.storage(Board("", "", 0, it)) })

        val s = BoardSettings.of(JSONObject("""{"available":true,"settings":{"hostname":"cloud-companion","timezone":"Europe/Athens","wifiCountry":"GR","hasWifi":true,"timezones":["Europe/Athens","UTC"]}}"""))
        assertEquals(listOf(true, "cloud-companion", "Europe/Athens", "GR", true, listOf("Europe/Athens", "UTC")), listOf(s.available, s.hostname, s.timezone, s.wifiCountry, s.hasWifi, s.timezones))
        assertFalse(BoardSettings.of(JSONObject("""{"available":false}""")).available)
        assertEquals(listOf("Greece", "Not set"), listOf("GR", "").map { SystemRules.countryName(it, Locale.ENGLISH) })
        assertTrue(SystemRules.COUNTRIES.size > 150 && "GR" in SystemRules.COUNTRIES)

        val off = Ssh.of(JSONObject("""{"available":true,"ssh":{"on":false,"hasPassword":false}}"""))
        assertEquals(listOf(true, false, "", false, ""), listOf(off.available, off.on, off.user, off.hasPassword, off.warning))
        val on = Ssh.of(JSONObject("""{"available":true,"ssh":{"on":true,"user":"anna","hasPassword":true},"warning":"Remote login is off, but something didn't stop cleanly: x"}"""))
        assertEquals(listOf(true, "anna", true), listOf(on.on, on.user, on.hasPassword))
        assertTrue(on.warning.startsWith("Remote login is off"))
    }

    @Test fun whatIsTypedIsCheckedBeforeItIsSent() {
        for (ok in listOf("cloud", "my-server-2", "a", "0a")) assertEquals(ok, "", SystemRules.nameProblem(ok))
        for (bad in listOf("", "-bad", "bad-", "My Server", "a.b", "é", "a".repeat(64))) assertTrue(bad, SystemRules.nameProblem(bad).isNotEmpty())
        assertEquals("", SystemRules.sshProblem(true, "anna", "long-enough-1", "long-enough-1"))
        assertEquals("Usernames can only use lowercase letters, numbers, - and _, and must start with a letter.", SystemRules.sshProblem(true, "1anna", "long-enough-1", "long-enough-1"))
        assertEquals("The password must be at least 10 characters.", SystemRules.sshProblem(true, "anna", "short", "short"))
        assertEquals("The passwords don't match.", SystemRules.sshProblem(false, "", "long-enough-1", "long-enough-2"))
        // a password chosen before: no username is asked, whatever is in its place
        assertEquals("", SystemRules.sshProblem(false, "", "long-enough-1", "long-enough-1"))
    }

    private fun info(json: String) = UpdateInfo.of(JSONObject(json))

    @Test fun whatUpdatesSays() {
        val waiting = info("""{"version":"v0.16.0","auto":true,"checked":"2026-12-23T03:30:00Z","available":{"version":"v0.17.0","notes":"Mail attachments."},
            "last":{"at":"2026-12-20T03:31:00Z","from":"v0.15.0","to":"v0.16.0","ok":true},"at":"03:30","backups":true}""")
        assertEquals(listOf("new", "Version v0.17.0 is available", "Mail attachments."), listOf(UpdateRules.health(waiting), UpdateRules.title(waiting), waiting.notes))
        assertEquals("It will be installed tonight at 03:30, after the backup. Cloud Companion will be unavailable for a few minutes while it restarts. " +
            "If something goes wrong, the previous version is restored automatically.", UpdateRules.text(waiting, utc))
        assertEquals("New versions install at 03:30, after the backup", UpdateRules.auto(waiting))
        assertEquals("Updated from v0.15.0 to v0.16.0 on 20 December at 03:31", UpdateRules.last(waiting, utc))

        val byHand = info("""{"version":"v0.16.0","auto":false,"available":{"version":"v0.17.0"},"last":{"at":"2026-12-22T03:31:00Z","from":"v0.16.0","to":"v0.17.0","ok":false,"error":"it did not start"}}""")
        assertTrue(UpdateRules.text(byHand, utc).startsWith("Install it whenever suits you. "))
        assertEquals("Off. Install updates from this page.", UpdateRules.auto(byHand))
        assertEquals("Version v0.17.0 didn't start on 22 December at 03:31, so v0.16.0 was restored. No data was lost. You can try again now.", UpdateRules.last(byHand, utc))

        val current = info("""{"version":"v0.17.0","auto":true,"checked":"2026-12-23T03:30:00Z","available":null,"last":null}""")
        assertEquals(listOf("ok", "Cloud Companion is up to date", "Last checked on 23 December at 03:30.", "New versions install at 03:30", ""),
            listOf(UpdateRules.health(current), UpdateRules.title(current), UpdateRules.text(current, utc), UpdateRules.auto(current), UpdateRules.last(current, utc)))
        assertEquals("Updates are checked once a day.", UpdateRules.text(info("""{"version":"","auto":true,"checked":"0001-01-01T00:00:00Z"}"""), utc))

        val unreached = info("""{"version":"v0.16.0","auto":true,"error":"Couldn't reach GitHub (timeout)"}""")
        assertEquals(listOf("bad", "Couldn't check for updates"), listOf(UpdateRules.health(unreached), UpdateRules.title(unreached)))
        assertEquals("The last check didn't get an answer (timeout). Cloud Companion checks again tomorrow, or you can check now.", UpdateRules.text(unreached, utc))
        val failed = info("""{"version":"v0.16.0","auto":true,"last":{"at":"2026-12-22T03:31:00Z","from":"v0.16.0","to":"v0.17.0","ok":false}}""")
        assertEquals("bad", UpdateRules.health(failed))
        assertEquals("Version v0.17.0 didn't start on 22 December at 03:31, so v0.16.0 was restored. No data was lost.", UpdateRules.last(failed, utc))
    }

    @Test fun anUpdateSaysWhatItIsDoing() {
        fun job(state: String, vararg log: String, error: String = "") = HostJob.of(JSONObject().put("id", "j1").put("kind", "update").put("state", state).put("error", error).put("log", org.json.JSONArray(log.toList())))
        assertEquals("", UpdateRules.job(null))
        assertEquals("Updating…", UpdateRules.job(job("running")))
        assertEquals("Backing up first… Cloud Companion is paused for a minute or two.", UpdateRules.job(job("running", "backing up before the update")))
        assertEquals("Downloading…", UpdateRules.job(job("running", "backing up before the update", "downloading the board files of v0.17.0")))
        val starting = "Starting the new version. This screen will reconnect automatically…"
        assertEquals(starting, UpdateRules.job(job("running", "backing up", "board files", "starting Cloud Companion v0.17.0")))
        // the server stopped answering in the middle: it is restarting
        assertEquals(starting, UpdateRules.job(job("running", "backing up"), away = true))
        assertEquals("", UpdateRules.job(job("done", "starting Cloud Companion v0.17.0")))
        assertEquals("it did not start", UpdateRules.job(job("failed", error = "it did not start")))
        assertEquals("Something went wrong.", UpdateRules.job(job("failed")))
        // a job whose log the manager sent as null
        val bare = HostJob.of(JSONObject("""{"id":"j2","kind":"backup","state":"running","log":null}"""))
        assertEquals(listOf("j2", "backup", true, false, emptyList<String>()), listOf(bare.id, bare.kind, bare.running, bare.failed, bare.log))
        // the manager that came back after an update has no record of the job; anything else is the server being away
        assertTrue(JobRules.forgotten(ApiException("no such job", 404)))
        assertFalse(JobRules.forgotten(ApiException("Could not reach the server. Check the address and your connection.")))
    }
}
