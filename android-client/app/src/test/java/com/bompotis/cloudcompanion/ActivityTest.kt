// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.ActivityRules
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Rest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** What a board reports of its processor, memory and processes, and how the Activity screen words and orders it. */
class ActivityTest {
    private val cloud = FakeCloud()
    private val http = OkHttpClient()

    @After fun stop() {
        http.dispatcher.cancelAll()
        http.connectionPool.evictAll()
        cloud.stop()
        http.dispatcher.executorService.shutdown()
    }

    @Test fun theBoardsUsageIsRead() {
        val u = Rest(http, cloud.address).usage(Creds(cloud.dev, cloud.key))
        assertEquals(12.5, u.cpu, 0.001)
        assertEquals(listOf(20.0, 5.0, 0.0, 25.0), u.cores)
        assertEquals(listOf(8L shl 30, 2L shl 30, 3L shl 30, 0L, 0L), listOf(u.memTotal, u.memUsed, u.memCache, u.swapTotal, u.swapUsed))
        assertEquals(25.0, u.memPercent, 0.001)
        assertEquals(37.5, u.cachePercent, 0.001)
        assertEquals(51.0, u.temperature!!, 0.001)
        assertEquals(listOf("phecloud", "firefox", "sshd"), u.processes.map { it.name })
        assertEquals("phe-browser", u.processes[1].container)
        assertNull(u.copy(temperature = null).temperature)
    }

    @Test fun processesAreSearchedAndOrdered() {
        val all = Rest(http, cloud.address).usage(Creds(cloud.dev, cloud.key)).processes
        assertEquals(listOf("firefox", "phecloud", "sshd"), ActivityRules.matching(all, "", "cpu").map { it.name })
        assertEquals(listOf("firefox", "phecloud", "sshd"), ActivityRules.matching(all, "", "name").map { it.name })
        assertEquals(listOf("firefox", "phecloud", "sshd"), ActivityRules.matching(all, "", "memory").map { it.name })
        assertEquals(listOf("firefox"), ActivityRules.matching(all, " Browser ", "cpu").map { it.name }) // by the part it belongs to
        assertEquals(listOf("sshd"), ActivityRules.matching(all, "root", "cpu").map { it.name })          // by its user
        assertEquals(listOf("phecloud"), ActivityRules.matching(all, "101", "cpu").map { it.name })       // by its number
        assertEquals(emptyList<String>(), ActivityRules.matching(all, "nothing", "cpu").map { it.name })
    }

    @Test fun theWordsOfThePage() {
        assertEquals(listOf("0.0%", "9.9%", "10%", "100%"), listOf(0.0, 9.94, 10.2, 99.6).map(ActivityRules::percent))
        assertEquals(listOf("1 KB", "512 KB", "2 MB", "1.5 GB"), listOf(1024L, 512L shl 10, 2L shl 20, 3L shl 29).map(ActivityRules::size))
        assertEquals(listOf("5 min", "2 h 3 min", "3 d 4 h"), listOf(300L, 7380L, 3 * 86400L + 4 * 3600 + 59).map(ActivityRules::uptime))
        var h = emptyList<Double>()
        repeat(70) { h = ActivityRules.kept(h, it.toDouble()) }
        assertEquals(60, h.size)
        assertEquals(listOf(10.0, 69.0), listOf(h.first(), h.last()))
    }
}
