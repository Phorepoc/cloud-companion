<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The owner's agents (Settings, AI; docs/agents.md): add, change, delete. They are written to in Chats. -->
<template>
  <section class="ph-card" aria-labelledby="ai-h-agents" data-test="ai-agents">
    <h2 id="ai-h-agents">Agents</h2>
    <p class="ph-muted">An agent is a contact in Chats that one of your models answers for. You say what it is for.</p>
    <p v-if="agents.error" class="ph-agents__err" role="alert">{{ agents.error }}</p>
    <ul v-if="agents.list.length" class="ph-agents">
      <li v-for="a in agents.list" :key="a.id" class="ph-agents__row" :data-test="'agent-row-' + a.name">
        <HdAvatar :name="a.name" :src="a.picture" :size="43" />
        <div class="ph-agents__main">
          <div class="ph-agents__title">{{ a.name }}</div>
          <div class="ph-small ph-muted">{{ a.where ? a.where + ' · ' + a.model : 'Its service is not connected' }}</div>
          <div v-if="a.logins?.length" class="ph-small ph-muted">Reachable from {{ a.logins!.join(', ') }}</div>
        </div>
        <q-btn flat label="Edit" :aria-label="'Edit ' + a.name" :data-test="'agent-edit-' + a.name" @click="edited = a; editing = true" />
        <q-btn flat color="negative" label="Delete" :aria-label="'Delete ' + a.name" :data-test="'agent-delete-' + a.name" @click="error = ''; asking = a" />
      </li>
    </ul>
    <p v-else-if="agents.loaded && !agents.error" class="ph-muted" data-test="agents-empty">No agents yet.</p>
    <div class="ph-agents__acts"><HdButton data-test="agent-add" @click="edited = undefined; editing = true">Add an agent</HdButton></div>

    <div v-if="agents.list.length" class="ph-agents__space" data-test="ai-workspace">
      <div class="ph-agents__main"><div class="ph-agents__title">AI workspace</div>
        <p class="ph-small ph-muted">One more workspace in the desktop's Overview. Drag agents, windows, events and mail onto it, and ask about them. The agents read what is in it and nothing else, and what they prepare is saved by you, or not. A device sees it only if it may read everything in it. Turning it off takes everything out.</p></div>
      <HdSwitch :model-value="agents.workspace.on" :disabled="turning" aria-label="AI workspace" data-test="ai-workspace-on" @update:model-value="turn" />
    </div>
    <p v-if="spaceError" class="ph-agents__err" role="alert">{{ spaceError }}</p>

    <AgentDialog v-model="editing" :agent="edited" />
    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v && !busy) asking = null }">
      <q-card class="ph-agents__dialog" data-test="agent-confirm">
        <q-card-section><h2>Delete {{ asking?.name }}?</h2><p>The conversation with it is deleted too. What it wrote in groups stays there.</p>
          <p v-if="error" class="ph-agents__err" role="alert">{{ error }}</p></q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" @click="asking = null" />
          <q-btn unelevated color="negative" label="Delete" :loading="busy" data-test="agent-confirm-ok" @click="remove" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { HdAvatar, HdButton, HdSwitch } from '@etesian-design/vue'
import AgentDialog from './AgentDialog.vue'
import { agents, deleteAgent, followAgents } from '../agents'
import { toast } from '../toast'
import { turnOn } from '../workspace'
import type { Agent } from '../proto'

const editing = ref(false)
const edited = ref<Agent>()
const asking = ref<Agent | null>(null)
const busy = ref(false)
const error = ref('')
onMounted(followAgents)

const turning = ref(false)
const spaceError = ref('')
async function turn(on: boolean) {
  turning.value = true; spaceError.value = ''
  try { await turnOn(on) } catch (e) { spaceError.value = (e as Error).message } finally { turning.value = false }
}

async function remove() {
  if (!asking.value || busy.value) return
  busy.value = true
  try { await deleteAgent(asking.value.id); toast('Deleted'); asking.value = null } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<style scoped>
.ph-agents { list-style: none; padding: 0; margin: 0; }
.ph-agents__row { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; min-height: var(--ph-tap); padding: 8px 12px; border-bottom: 1px solid var(--hd-c-divider); }
.ph-agents__main { flex: 1 1 100px; min-width: 0; }
.ph-agents__title { font: 400 var(--hd-font-size-large)/1.25 var(--hd-font-family-light); overflow-wrap: anywhere; }
.ph-agents__main .ph-small { overflow-wrap: anywhere; }
.ph-agents__acts { display: flex; margin-top: var(--ph-s3); }
.ph-agents__space { display: flex; align-items: center; gap: 16px; margin-top: var(--ph-s3); padding: 12px 12px 0; border-top: 1px solid var(--hd-c-divider); }
.ph-agents__space p { margin: 4px 0 0; }
.ph-agents__dialog { width: min(94vw, 560px); }
.ph-agents__err { color: var(--ph-negative); margin: 0; }
</style>
