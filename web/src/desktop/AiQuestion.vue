<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The question after an app with something for agents was dropped on the AI workspace: open it there, or add what it has (Chats: which
     agents, and which conversations of connected networks they may read). Without an app it says why something could not be put in. -->
<template>
  <XAiQuestion v-model:picked="picked" :title="app ? `Add ${title}` : 'Not added'" :text="error || line" :choices="choices" :x="at.x" :y="at.y" focus data-test="ai-question" @close="emit('close')">
    <template v-if="app">
      <HdButton v-if="app !== 'chats'" variant="accent" block :disabled="busy" data-test="ai-add" @click="add">Add its feature</HdButton>
      <HdButton v-else-if="choices.length" variant="accent" block :disabled="busy || !picked.length" data-test="ai-add" @click="add">{{ addLabel }}</HdButton>
      <HdButton variant="dark" block data-test="ai-open-here" @click="emit('openHere'); emit('close')">Open {{ title }} here</HdButton>
    </template>
    <HdButton v-else variant="dark" block data-test="ai-question-close" @click="emit('close')">Close</HdButton>
  </XAiQuestion>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { HdButton } from '@etesian-design/vue'
import { XAiQuestion, type AiChoice } from '@etesian-design/shell'
import { agents } from '../agents'
import { sections } from '../nav'
import type { NetworkChat } from '../proto'
import { putIn, within } from '../workspace'

const props = defineProps<{ /** the app's id */ app?: string; /** why it could not be put in */ why?: string; at: { x: number; y: number }; chats?: NetworkChat[] }>()
const emit = defineEmits<{ close: []; openHere: [] }>()
const title = computed(() => sections.find((s) => s.id === props.app)?.label ?? '')
const feature = computed(() => agents.workspace.offered.find((a) => a.app === props.app))
const left = computed(() => agents.list.filter((a) => !within.value.includes(a)))
const picked = ref<string[]>([])
const busy = ref(false), error = ref(props.why ?? '')
const look = sections.find((s) => s.id === 'chats')!
const choices = computed<AiChoice[]>(() => (props.app !== 'chats' ? [] : [
  ...left.value.map((a) => ({ id: 'agent ' + a.id, title: a.name, note: a.where || 'Its service is not connected', person: true, src: a.picture })),
  ...(props.chats ?? []).map((c, i) => ({ id: 'chat ' + c.ref, title: c.name, note: c.source, icon: look.glyph, color: look.color, ...(i ? {} : { over: 'Conversations they can read' }) })),
]))
const line = computed(() => (props.app === 'chats' ? (left.value.length ? 'Which agents should work here?' : 'All your agents work here already.')
  : feature.value ? `Agents can read: ${feature.value.reads} They can prepare: ${feature.value.prepares}` : ''))
const of = (kind: string) => picked.value.filter((p) => p.startsWith(kind + ' ')).map((p) => p.slice(kind.length + 1))
const addLabel = computed(() => {
  const a = of('agent').length, c = of('chat').length
  const parts = [a || !c ? `${a} ${a === 1 ? 'agent' : 'agents'}` : '', c ? `${c} ${c === 1 ? 'conversation' : 'conversations'}` : '']
  return 'Add ' + parts.filter(Boolean).join(' and ')
})
async function add() {
  busy.value = true
  try {
    await putIn(props.app === 'chats' ? { agents: of('agent'), items: of('chat').map((ref) => ({ kind: 'chat' as const, ref })) } : { apps: [props.app!] })
    emit('close')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>
