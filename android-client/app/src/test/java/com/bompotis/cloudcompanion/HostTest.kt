// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.BackupForm
import com.bompotis.cloudcompanion.api.BackupInfo
import com.bompotis.cloudcompanion.api.BackupRules
import com.bompotis.cloudcompanion.api.Board
import com.bompotis.cloudcompanion.api.BoardSettings
import com.bompotis.cloudcompanion.api.Feature
import com.bompotis.cloudcompanion.api.FeatureHealth
import com.bompotis.cloudcompanion.api.FeatureRules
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

    @Test fun whatBackupsSays() {
        val now = java.time.Instant.parse("2026-12-23T12:00:00Z")
        val off = BackupInfo.of(JSONObject("""{"on":false,"dest":{"kind":""},"at":"03:30","hasPassword":false,"sshKey":"ssh-ed25519 AAAA backup"}"""))
        assertEquals(listOf("off", "Backups are off", null, "ssh-ed25519 AAAA backup"), listOf(BackupRules.health(off), BackupRules.title(off), off.dest, off.sshKey))
        assertTrue(BackupRules.text(off, now, utc).startsWith("Your data is only stored on this server."))
        val fresh = BackupInfo.of(JSONObject("""{"on":true,"dest":{"kind":"usb","uuid":"1111-AAAA"},"at":"03:30"}"""))
        assertEquals(listOf("wait", "Backups are on", "Backups run every night at 03:30. The first backup runs tonight, or you can back up now."),
            listOf(BackupRules.health(fresh), BackupRules.title(fresh), BackupRules.text(fresh, now, utc)))
        val good = BackupInfo.of(JSONObject("""{"on":true,"dest":{"kind":"usb","uuid":"1111-AAAA"},"at":"04:00","last":{"at":"2026-12-23T04:00:10Z","ok":true,"snapshot":"a1","warning":"The weekly check found a damaged file"}}"""))
        assertEquals(listOf("ok", "Your data is backed up", "Backups run every night at 04:00. Last backup today at 04:00. The weekly check found a damaged file."),
            listOf(BackupRules.health(good), BackupRules.title(good), BackupRules.text(good, now, utc)))
        val bad = BackupInfo.of(JSONObject("""{"on":true,"dest":{"kind":"usb","uuid":"1111-AAAA"},"at":"03:30","last":{"at":"2026-12-22T03:30:10Z","ok":false,"error":"the USB drive is full"}}"""))
        assertEquals(listOf("bad", "The last backup failed", "Backup failed yesterday at 03:30: the USB drive is full. Fix the problem, then select Back up now."),
            listOf(BackupRules.health(bad), BackupRules.title(bad), BackupRules.text(bad, now, utc)))
        assertEquals("3 March at 03:30", BackupRules.on("2026-03-03T03:30:00Z", now, utc))

        fun job(kind: String, state: String, vararg log: String, error: String = "") = HostJob.of(JSONObject().put("id", "j").put("kind", kind).put("state", state).put("error", error).put("log", org.json.JSONArray(log.toList())))
        assertEquals("Backing up…", BackupRules.job(job("backup", "running", "saving the databases")))
        assertEquals("Backing up… Cloud Companion is paused for a minute or two.", BackupRules.job(job("backup", "running", "saving", "stopping Cloud Companion")))
        assertEquals("Backing up…", BackupRules.job(job("backup", "running", "stopping Cloud Companion", "starting Cloud Companion again")))
        assertEquals("Restoring… Cloud Companion is paused until it is done.", BackupRules.job(job("restore", "running")))
        assertEquals("Checking the backup location…", BackupRules.job(job("check", "running")))
        assertEquals(listOf("", "no route", "Something went wrong."), listOf(job("backup", "done"), job("check", "failed", error = "no route"), job("check", "failed")).map { BackupRules.job(it) })
    }

    @Test fun whereBackupsGo() {
        val disks = BackupInfo.disks(JSONObject("""{"disks":[{"uuid":"1111-AAAA","label":"BACKUPS","size":"58.2G","fs":"exfat","model":"Ultra Fit"},{"uuid":"2222-BBBB","size":"931.5G","fs":"ext4","model":"Elements"},{"uuid":"3","size":"1G","fs":"ext4"}]}"""))
        assertEquals(listOf("BACKUPS", "Elements", "USB drive"), disks.map { it.name })
        fun dest(json: String) = BackupInfo.of(JSONObject("""{"on":true,"dest":$json}""")).dest!!
        assertEquals("USB drive BACKUPS (58.2G)", BackupRules.where(dest("""{"kind":"usb","uuid":"1111-AAAA"}"""), disks))
        assertEquals("USB drive Elements (931.5G)", BackupRules.where(dest("""{"kind":"usb","uuid":"2222-BBBB"}"""), disks))
        assertEquals("USB drive", BackupRules.where(dest("""{"kind":"usb","uuid":"gone"}"""), disks))
        val nas = dest("""{"kind":"sftp","path":"anna@nas.local:2222:cloud-backups"}""")
        assertEquals("nas.local", BackupRules.where(nas, disks))
        val cloud = dest("""{"kind":"s3","url":"https://s3.example.com/my-bucket","keyId":"K1"}""")
        assertEquals("s3.example.com/my-bucket", BackupRules.where(cloud, disks))
        assertEquals(listOf("restic REST server", ""), listOf(BackupRules.where(dest("""{"kind":"rest","url":"https://u:p@backup.example.com/cloud"}"""), disks), BackupRules.where(null, disks)))
        // the saved place fills the form to change it; its secrets never come back
        assertEquals(BackupForm(kind = "sftp", user = "anna", host = "nas.local:2222", folder = "cloud-backups"), BackupRules.fill(nas))
        assertEquals(BackupForm(kind = "s3", endpoint = "s3.example.com", bucket = "my-bucket", keyId = "K1"), BackupRules.fill(cloud))
        assertEquals("http://minio.lan:9000", BackupRules.fill(dest("""{"kind":"s3","url":"http://minio.lan:9000/b"}""")).endpoint)
        // what is typed, checked and sent
        val f = BackupForm(kind = "usb")
        assertEquals("Plug in a USB drive and select it.", BackupRules.problem(f, false))
        f.usb = "1111-AAAA"
        assertEquals("The password must be at least 10 characters.", BackupRules.problem(f, false))
        assertEquals("", BackupRules.problem(f, true)) // changing the place keeps the password
        f.pass1 = "long-enough-1"
        assertEquals("The passwords don't match.", BackupRules.problem(f, false))
        f.pass2 = "long-enough-1"
        assertEquals("", BackupRules.problem(f, false))
        assertEquals(mapOf("kind" to "usb", "password" to "long-enough-1", "uuid" to "1111-AAAA"), BackupRules.dest(f).let { j -> j.keys().asSequence().associateWith { j.getString(it) } })
        val s = BackupForm(kind = "sftp", host = " nas.local ", user = "anna", folder = " ", pass1 = "long-enough-1", pass2 = "long-enough-1")
        assertEquals("anna@nas.local:cloud-backups", BackupRules.dest(s).getString("path"))
        assertEquals("Enter the hostname and your username.", BackupRules.problem(s.copy(user = " "), false))
        val c = BackupForm(kind = "s3", endpoint = "s3.example.com/", bucket = "b", keyId = "K1", pass1 = "long-enough-1", pass2 = "long-enough-1")
        assertEquals("Fill in all four fields.", BackupRules.problem(c, false))
        assertEquals("", BackupRules.problem(c, true)) // the secret key stays as it is
        assertEquals(listOf("https://s3.example.com/b", "K1"), BackupRules.dest(c.copy(secret = "s")).let { listOf(it.getString("url"), it.getString("keyId")) })
        assertEquals("http://minio.lan:9000/b", BackupRules.dest(c.copy(endpoint = "http://minio.lan:9000")).getString("url"))
        assertEquals("Enter the server URL.", BackupRules.problem(BackupForm(kind = "rest"), false))
        assertEquals(mapOf("kind" to "sftp", "path" to "anna@nas.local:2222:cloud-backups"), BackupRules.dest(nas).let { j -> j.keys().asSequence().associateWith { j.getString(it) } })
        assertEquals(listOf("Choose a USB drive", "Computer details", "Cloud storage details", "Server details"), listOf("usb", "sftp", "s3", "rest").map(BackupRules::stepTwo))
    }

    @Test fun whatFeaturesSays() {
        val all = Feature.list(JSONObject("""{"features":[
            {"id":"signal","title":"Signal","about":"Signal messages in Chats.","on":false,"fits":true,"url":"https://signal.org"},
            {"id":"hub","title":"Mail","about":"A mail server.","on":true,"fits":true,"settings":[{"key":"domain","label":"Mail domain (for example home.example)"},{"key":"admin","label":"Administrator password","secret":true,"min":10},{"key":"token","label":"Token","generate":true}],"values":{"domain":"hub.lan"}},
            {"id":"core","title":"Cloud Companion","about":"The server itself.","core":true,"on":true,"fits":true},
            {"id":"browser","title":"Browser","about":"Firefox on the server.","on":true,"fits":true,"requiredBy":["android","gone"]},
            {"id":"android","title":"Android","about":"An Android phone on the server.","on":true,"fits":true},
            {"id":"ai","title":"Open WebUI","about":"Chat with AI models.","on":false,"fits":false,"why":"Needs 16 GB of memory"},
            {"id":"x","title":"Xtra","about":"Extra.","on":false,"fits":false}]}"""))
        assertEquals(listOf("Cloud Companion", "Android", "Browser", "Mail", "Open WebUI", "Signal", "Xtra"), all.map { it.title }) // the server itself first, then by name
        val by = all.associateBy { it.id }
        val health = FeatureHealth.map(JSONObject("""{"features":[
            {"id":"android","state":"failing","message":"Its container keeps restarting","containers":[{"name":"phe-android","service":"android","state":"restarting","exitCode":1,"restarts":7,"startedAt":"2026-12-23T11:37:00Z"}],"logs":"binder: failed"},
            {"id":"browser","state":"parked","containers":[{"service":"browser","state":"parked"}]},
            {"id":"hub","state":"starting","containers":[{"name":"phe-stalwart","service":"stalwart","state":"starting","restarts":1,"startedAt":"2026-12-23T11:59:40Z"}]},
            {"id":"core","state":"ok","containers":[{"name":"phe-cloud","service":"phecloud","state":"running","startedAt":"2026-12-21T12:00:00Z"}]}]}"""))
        fun row(id: String, job: HostJob? = null) = FeatureRules.row(by[id]!!, job, health[id], all)
        assertEquals(listOf("Always on", "Not working: Its container keeps restarting", "Parked: starts when it is opened", "Starting…", "Signal messages in Chats.", "Needs 16 GB of memory", "Not available on this server"),
            listOf("core", "android", "browser", "hub", "signal", "ai", "x").map { row(it) })
        val running = HostJob("j", "enable", "signal", "running", "", listOf("pulling the images of Signal", "docker compose up -d", " "))
        assertEquals(listOf("Installing…", "Removing…"), listOf(row("signal", running), row("android", running)))
        assertEquals("pulling the images of Signal", FeatureRules.job(running)) // its last line that says something
        assertEquals(listOf("Working…", "", "Couldn't change this feature: no space left. Nothing was changed.", "Couldn't change this feature: unknown error. Nothing was changed."),
            listOf(HostJob("j", "", "", "running", "", emptyList()), HostJob("j", "", "", "done", "", emptyList()), HostJob("j", "", "", "failed", "no space left", emptyList()), HostJob("", "", "", "failed", "", emptyList())).map(FeatureRules::job))
        // what can be switched: not the server itself, not what another part needs, not what does not fit, nothing while something runs
        assertEquals(listOf(false, true, false, true, true, false), listOf("core", "android", "browser", "hub", "signal", "ai").map { FeatureRules.canSwitch(by[it]!!, false) })
        assertTrue(all.none { FeatureRules.canSwitch(it, true) })
        assertEquals(listOf("Required by Android, gone", "Needs 16 GB of memory", ""), listOf("browser", "ai", "signal").map { FeatureRules.note(by[it]!!, all) })
        // what is asked: never what the manager makes itself
        assertEquals(listOf("domain", "admin"), by["hub"]!!.asked.map { it.key })
        assertEquals("Mail domain, Administrator password", FeatureRules.settingsSummary(by["hub"]!!))
        assertEquals(listOf(mapOf("domain" to "hub.lan"), true, 10), listOf(by["hub"]!!.values, by["hub"]!!.asked[1].secret, by["hub"]!!.asked[1].min))

        val now = java.time.Instant.parse("2026-12-23T12:00:00Z")
        assertEquals("phe-android · restarting · exit code 1 · 7 restarts · last started 23 min ago", FeatureRules.container(health["android"]!!.containers[0], now))
        assertEquals("browser · parked", FeatureRules.container(health["browser"]!!.containers[0], now))
        assertEquals("phe-stalwart · starting · 1 restart · started just now", FeatureRules.container(health["hub"]!!.containers[0], now))
        assertEquals("phe-cloud · running · started 2 days ago", FeatureRules.container(health["core"]!!.containers[0], now))
        assertEquals(listOf("3 h ago", ""), listOf(FeatureRules.since("2026-12-23T09:00:00Z", now), FeatureRules.since("", now)))
        assertEquals(listOf("Not working", "Parked", "Starting", "Running"), listOf("android", "browser", "hub", "core").map { FeatureRules.stateTitle(health[it]!!) })
        assertEquals("Test board, 8 GB memory. Installing a feature downloads and starts it. Removing it stops it but keeps its data.", FeatureRules.board("Test board", 8L shl 30))
        assertTrue(FeatureRules.board("", 0).startsWith("This server. "))
        assertEquals(listOf("An update is being installed", "A backup is being restored", "A backup is running"), listOf("update", "restore", "backup").map { FeatureRules.other(it).substringBefore(". ") })
    }
}
