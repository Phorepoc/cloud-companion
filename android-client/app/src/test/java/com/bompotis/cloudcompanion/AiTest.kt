// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.AiConfig
import com.bompotis.cloudcompanion.api.AiForm
import com.bompotis.cloudcompanion.api.AiKey
import com.bompotis.cloudcompanion.api.AiRules
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test

/** AI: the server's answers (internal/webui/ai.go) and what the screen says and sends. */
class AiTest {
    private val cfg = AiConfig.of(JSONObject("""{"canKeepKeys":true,"openWebUI":true,
        "presets":[{"kind":"openai","name":"OpenAI","url":"https://api.openai.com/v1","keyRequired":true,"keyAllowed":true,"needsUrl":false,"hint":"An API key from platform.openai.com"},
            {"kind":"ollama","name":"Ollama","keyRequired":false,"keyAllowed":false,"needsUrl":true,"hint":"An Ollama server's address; no key"},
            {"kind":"compatible","name":"OpenAI-compatible server","keyRequired":false,"keyAllowed":true,"needsUrl":true,"hint":""}],
        "connections":[{"id":"local","kind":"ollama","name":"This board","url":"http://ollama:11434","enabled":true,"hasKey":false,"fixed":true,"models":1},
            {"id":"openai","kind":"openai","name":"OpenAI","url":"","enabled":true,"hasKey":true,"fixed":false,"models":42},
            {"id":"nas","kind":"compatible","name":"NAS","url":"http://nas.local:8000/v1","enabled":true,"hasKey":false,"fixed":false,"error":"connection refused"},
            {"id":"old","kind":"gone","name":"Old","url":"","enabled":false,"hasKey":false,"fixed":false,"error":"x"}]}"""))

    @Test fun theServicesAsTheServerSendsThem() {
        assertEquals(listOf("1 model" to false, "42 models" to false, "Not answering" to true, "Off" to false), cfg.connections.map(AiRules::badge))
        assertEquals(listOf("Ollama · local/… · http://ollama:11434", "OpenAI · openai/…", "OpenAI-compatible server · nas/… · http://nas.local:8000/v1", "gone · old/…"), cfg.connections.map { AiRules.line(it, cfg) })
        assertEquals(listOf(true, true, true), listOf(cfg.canKeepKeys, cfg.openWebUI, cfg.connections[0].fixed))
        assertEquals("http://10.0.2.2:18080/phe/ai/v1", AiRules.address("http://10.0.2.2:18080/"))
        val keys = AiKey.list(JSONObject("""{"keys":[{"id":"k1","name":"Laptop","last4":"3447","created":1798000000}]}"""))
        assertEquals(listOf("k1", "Laptop", "3447", 1798000000L), keys[0].let { listOf(it.id, it.name, it.last4, it.created) })
        assertEquals(emptyList<AiKey>(), AiKey.list(JSONObject("{}")))
    }

    @Test fun aServiceIsCheckedBeforeItIsSent() {
        val openai = cfg.preset("openai")!!
        val ollama = cfg.preset("ollama")!!
        assertEquals("Enter an API key.", AiRules.problem(AiForm(kind = "openai"), openai))
        assertEquals("", AiRules.problem(AiForm(kind = "openai", key = "sk-x"), openai))
        assertEquals("", AiRules.problem(AiRules.edit(cfg.connections[1]), openai)) // changed with its key left as it is
        assertEquals("Enter the address with http:// or https://.", AiRules.problem(AiForm(kind = "ollama", url = "192.168.1.20:11434"), ollama))
        assertEquals("", AiRules.problem(AiForm(kind = "ollama", url = " http://192.168.1.20:11434 "), ollama))
        assertEquals("", AiRules.problem(AiForm(kind = "gone"), null))
        val body = AiRules.body(AiForm("", "ollama", " Local ", " http://192.168.1.20:11434 ", " ", enabled = false))
        assertEquals(listOf("", "ollama", "Local", "http://192.168.1.20:11434", "", false), listOf(body.getString("id"), body.getString("kind"), body.getString("name"), body.getString("url"), body.getString("key"), body.getBoolean("enabled")))
        assertEquals(AiForm("openai", "openai", "OpenAI", "", "", true, true), AiRules.edit(cfg.connections[1]))
        assertEquals(listOf("Leave empty to keep the current key.", "", "Only if the server asks for one."),
            listOf(AiRules.keyHelp(AiForm(hasKey = true), openai), AiRules.keyHelp(AiForm(), openai), AiRules.keyHelp(AiForm(), cfg.preset("compatible")!!)))
    }
}
