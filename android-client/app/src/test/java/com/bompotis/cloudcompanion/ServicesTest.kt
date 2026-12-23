// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.PortainerConfig
import com.bompotis.cloudcompanion.api.ServiceList
import com.bompotis.cloudcompanion.api.ServiceRules
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Services: Portainer's answers as the server passes them on (internal/webui/services.go), and what the screen says. */
class ServicesTest {
    private val list = ServiceList.of(JSONObject("""{"configured":true,"open":"http://192.168.1.20:9000","endpoints":[{"id":1,"name":"local","up":true},{"id":2,"name":"shed","up":false}],"endpoint":1,
        "containers":[{"id":"c1","name":"phe-cloud","image":"ghcr.io/phorepoc/phecloud:v0.2.0","state":"running","status":"Up 3 hours","created":1796100000,"ports":[{"private":8080,"public":8080,"type":"tcp"}],"stack":"phecloud","official":true},
            {"id":"c2","name":"backup-job","image":"alpine:3.20","state":"exited","status":"Exited (0) 2 days ago","created":1796000000,"ports":[],"official":false},
            {"id":"c3","name":"dns","image":"pihole","state":"restarting","status":"Restarting","created":1,"ports":[{"private":53,"type":"udp"},{"ip":"0.0.0.0","private":80,"public":8081,"type":"tcp"}],"stack":"tools","official":false}],
        "stacks":[{"id":1,"name":"tools","endpoint":1,"active":true},{"id":2,"name":"old","endpoint":1,"active":false}]}"""))

    @Test fun theContainersAsTheServerSendsThem() {
        assertEquals(listOf(true, "http://192.168.1.20:9000", 1), listOf(list.configured, list.open, list.endpoint))
        assertEquals(listOf("local", "shed (offline)"), list.endpoints.map(ServiceRules::endpoint))
        val groups = ServiceRules.groups(list)
        assertEquals(listOf("Cloud Companion" to listOf("phe-cloud"), "Other services" to listOf("backup-job", "dns")), groups.map { it.first to it.second.map { c -> c.name } })
        assertEquals(listOf("Running", "Stopped", "Restarting", "odd"), listOf("running", "exited", "restarting", "odd").map(ServiceRules::state))
        assertEquals(listOf("ghcr.io/phorepoc/phecloud:v0.2.0 · Up 3 hours · phecloud", "alpine:3.20 · Exited (0) 2 days ago"), list.containers.take(2).map(ServiceRules::line))
        assertEquals(listOf("8080 → 8080"), list.containers[0].ports.map(ServiceRules::port))
        assertEquals(listOf("53/udp", "8081 → 80"), list.containers[2].ports.map(ServiceRules::port))
        assertEquals("tools, old (stopped)", ServiceRules.stacks(list))
        // an environment with nothing in a group says so
        val empty = ServiceRules.groups(ServiceList.of(JSONObject("""{"configured":true,"endpoints":[],"containers":[],"stacks":[]}""")))
        assertEquals(listOf("Cloud Companion runs on another Docker engine than this environment.", "There are no other containers in this environment."), empty.map { it.third })
        assertEquals(null, ServiceList.of(JSONObject("""{"configured":false}""")).endpoint)
    }

    @Test fun whatIsAskedAndSaid() {
        assertTrue(ServiceRules.stopText(list.containers[0]).startsWith("This is part of Cloud Companion."))
        assertEquals("It stays stopped until you start it again.", ServiceRules.stopText(list.containers[1]))
        assertEquals(listOf("Started dns", "Stopped dns", "Restarted dns"), listOf("start", "stop", "restart").map { ServiceRules.done(it, "dns") })
        assertEquals("", ServiceRules.formProblem(" https://192.168.1.20:9443 ", "ptr_x", false))
        assertEquals("", ServiceRules.formProblem("http://portainer:9000", "", true)) // the token there is stays
        assertEquals("Enter an access token.", ServiceRules.formProblem("http://portainer:9000", " ", false))
        for (bad in listOf("", "portainer:9000", "ftp://x", "https://a b")) assertTrue(bad, ServiceRules.formProblem(bad, "t", false).startsWith("Enter the address with http:// or https://"))
        val c = PortainerConfig.of(JSONObject("""{"configured":true,"fromEnv":false,"url":"http://portainer:9000","insecure":true,"hasToken":true,"canKeepKeys":true}"""))
        assertEquals(listOf(true, false, "http://portainer:9000", true, true, true), listOf(c.configured, c.fromEnv, c.url, c.insecure, c.hasToken, c.canKeepKeys))
    }
}
