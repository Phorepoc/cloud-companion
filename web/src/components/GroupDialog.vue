<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- A group of agents (docs/agents.md): its name and who is in it. -->
<template>
  <q-dialog :model-value="modelValue" @update:model-value="(v: boolean) => { if (v || !busy) emit('update:modelValue', v) }">
    <q-card class="ph-groupd" data-test="group-form">
      <form @submit.prevent="save">
        <q-card-section class="ph-groupd__form">
          <h2>{{ chat ? 'Name and agents' : 'New group' }}</h2>
          <HdTextField v-model="title" label="Name" helper="Left empty, the group has its agents' names." autocomplete="off" data-test="group-name" />
          <fieldset>
            <legend>In this group</legend>
            <HdCheckBox v-for="a in agents.list" :key="a.id" :model-value="members.includes(a.id)" :label="a.name + ' · ' + (a.where || 'not connected')" :data-test="'group-agent-' + a.name"
                        @update:model-value="(v: boolean) => { members = v ? [...members, a.id] : members.filter((x) => x !== a.id) }" />
          </fieldset>
          <p class="ph-small ph-muted">The agent you name with @ answers. When you name nobody, each one is asked in turn. They may answer each other, and after six messages of theirs they wait for you. Each is given what all of you write here.</p>
          <p v-if="error" class="ph-groupd__err" role="alert" data-test="group-error">{{ error }}</p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" @click="emit('update:modelValue', false)" />
          <q-btn unelevated color="primary" type="submit" :label="chat ? 'Save' : 'Make group'" :loading="busy" data-test="group-save" />
        </q-card-actions>
      </form>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { HdCheckBox, HdTextField } from '@etesian-design/vue'
import { agents, newGroup, setGroup } from '../agents'
import type { AgentChat } from '../proto'

const props = defineProps<{ modelValue: boolean; chat?: AgentChat }>() // no chat: a new group
const emit = defineEmits<{ 'update:modelValue': [v: boolean]; made: [id: number] }>()
const title = ref('')
const members = ref<string[]>([])
const busy = ref(false)
const error = ref('')

watch(() => props.modelValue, (open) => {
  if (!open) return
  title.value = props.chat?.title || ''
  members.value = (props.chat?.members || []).filter((m) => !m.gone).map((m) => m.id)
  error.value = ''
}, { immediate: true })

async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (props.chat) await setGroup(props.chat.id, title.value, members.value)
    else emit('made', await newGroup(title.value, members.value))
    emit('update:modelValue', false)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<style scoped>
.ph-groupd { width: min(94vw, 480px); }
.ph-groupd__form { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-groupd__form p { margin: 0; }
.ph-groupd__form fieldset { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ph-s2); }
.ph-groupd__form legend { padding: 0 0 var(--ph-s1); font-weight: 700; }
.ph-groupd__err { color: var(--ph-negative); }
</style>
