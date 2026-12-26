<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- An agent's page (docs/agents.md): its name and picture, what it is for in the owner's words, the model it is and where that runs. For a device that can manage Cloud Companion. -->
<template>
  <q-dialog :model-value="modelValue" @update:model-value="(v: boolean) => { if (v || !busy) emit('update:modelValue', v) }">
    <q-card class="ph-agentd" data-test="agent-form">
      <form @submit.prevent="save">
        <q-card-section class="ph-agentd__form">
          <h2>{{ agent ? 'Edit ' + agent.name : 'New agent' }}</h2>
          <div class="ph-agentd__pic">
            <HdAvatar :name="form.name.trim() || 'A'" :src="form.picture || undefined" :size="64" />
            <HdButton data-test="agent-pic-choose" @click="file?.click()">Choose a picture</HdButton>
            <HdButton v-if="form.picture" data-test="agent-pic-remove" @click="form.picture = ''">Remove</HdButton>
            <input ref="file" type="file" accept="image/*" hidden data-test="agent-pic" @change="pick" />
          </div>
          <HdTextField v-model="form.name" label="Name" autocomplete="off" data-test="agent-name" />
          <HdTextField v-model="form.purpose" label="What it is for" multiline :rows="4" placeholder="Helps me plan trips. Short answers, in metric units." data-test="agent-purpose" />
          <q-select v-model="form.model" :options="options" emit-value map-options outlined label="Model" :loading="loading" data-test="agent-model" />
          <p v-if="!loading && !models.length" class="ph-agentd__err" role="alert" data-test="agent-no-models">There is no model yet. Add a service in Settings, AI first.</p>
          <p v-for="p in problems" :key="p.service" class="ph-small ph-muted" data-test="agent-problem">{{ p.service }} did not say which models it has.</p>
          <p v-if="where" class="ph-small ph-muted" data-test="agent-runs"><q-icon :name="where === 'On this server' ? 'sym_o_dns' : 'sym_o_cloud'" size="18px" aria-hidden="true" /> Where it runs: <b>{{ where }}</b>.
            <template v-if="where !== 'On this server'"> What you write to it goes there<template v-if="agent && agent.where && agent.where !== where">, with what it remembers of your conversation so far</template>.</template></p>
          <p class="ph-small ph-muted">It has the conversation with you and nothing else: it can't read your mail or files, look things up or do anything. In the AI workspace it also reads what you put there.</p>
          <div>
            <HdCheckBox v-model="form.compact" label="Compact automatically" data-test="agent-compact-auto" />
            <p class="ph-small ph-muted ph-agentd__sub">When a conversation gets long, its older messages are summed up for the agent. You keep all messages.</p>
          </div>
          <fieldset v-if="agent" class="ph-agentd__logins" data-test="agent-logins">
            <legend>Reachable from your phones' own messaging</legend>
            <p class="ph-small ph-muted">The phones that sign in with a login you choose write to <b data-test="agent-address">{{ agent.address }}</b>. Whoever uses that login writes in this same conversation, and can ask the agent what you wrote in it.</p>
            <HdCheckBox v-for="l in agents.logins" :key="l" :model-value="form.logins.includes(l)" :label="l" :data-test="'agent-login-' + l"
                        @update:model-value="(v: boolean) => { form.logins = v ? [...form.logins, l] : form.logins.filter((x) => x !== l) }" />
            <p v-if="!agents.logins.length" class="ph-small ph-muted" data-test="agent-no-logins">There are no phone logins. You make them in Settings, Connections.</p>
          </fieldset>
          <p v-if="error" class="ph-agentd__err" role="alert" data-test="agent-form-error">{{ error }}</p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" data-test="agent-cancel" @click="emit('update:modelValue', false)" />
          <q-btn unelevated color="primary" type="submit" label="Save" :loading="busy" data-test="agent-save" />
        </q-card-actions>
      </form>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { HdAvatar, HdButton, HdCheckBox, HdTextField } from '@etesian-design/vue'
import { agents, loadModels, reloadAgents, saveAgent, shrink } from '../agents'
import { toast } from '../toast'
import type { Agent, AgentModel } from '../proto'

const props = defineProps<{ modelValue: boolean; agent?: Agent }>() // no agent: a new one
const emit = defineEmits<{ 'update:modelValue': [v: boolean]; saved: [a: Agent] }>()

const form = reactive({ name: '', purpose: '', model: '', picture: '', compact: true, logins: [] as string[] })
const models = ref<AgentModel[]>([])
const problems = ref<{ service: string; error: string }[]>([])
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const file = ref<HTMLInputElement | null>(null)

const options = computed(() => {
  const l = models.value.map((m) => ({ label: `${m.name} · ${m.service}`, value: m.id }))
  // the model it has stays to be chosen while its service does not answer
  if (form.model && !l.some((o) => o.value === form.model)) l.unshift({ label: form.model, value: form.model })
  return l
})
const where = computed(() => models.value.find((m) => m.id === form.model)?.where || (form.model === props.agent?.model ? props.agent?.where : ''))

watch(() => props.modelValue, async (open) => {
  if (!open) return
  const a = props.agent
  Object.assign(form, { name: a?.name || '', purpose: a?.purpose || '', model: a?.model || '', picture: a?.picture || '', compact: a?.compact ?? true, logins: [...(a?.logins || [])] })
  error.value = ''
  loading.value = true
  void reloadAgents() // a phone login may have been made since
  try {
    const r = await loadModels()
    models.value = r.models; problems.value = r.problems
    if (!form.model && r.models.length === 1) form.model = r.models[0].id
  } catch (e) { error.value = (e as Error).message } finally { loading.value = false }
}, { immediate: true })

async function pick(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  try { form.picture = await shrink(f); error.value = '' } catch { error.value = 'That picture can\'t be used. Choose another one.' }
}
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const a = props.agent
    const body: Partial<Agent> = { id: a?.id || '', name: form.name, purpose: form.purpose, model: form.model, compact: form.compact }
    if (a) body.logins = form.logins
    if (form.picture !== (a?.picture || '')) body.picture = form.picture
    const saved = await saveAgent(body)
    emit('update:modelValue', false)
    toast(a ? 'Saved' : `${saved.name} is in your chats`)
    emit('saved', saved)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<style scoped>
.ph-agentd { width: min(94vw, 560px); }
.ph-agentd__form { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-agentd__form p { margin: 0; }
.ph-agentd__pic { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ph-s3); }
.ph-agentd__sub { padding-left: 38px; }
.ph-agentd__logins { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ph-s2); }
.ph-agentd__logins legend { padding: 0; font-weight: 700; }
.ph-agentd__err { color: var(--ph-negative); }
</style>
