<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Which agent sums up the feeds, and at what hour of the day (docs/feeds.md). Nothing is sent to a model before one is chosen. -->
<template>
  <q-dialog :model-value="modelValue" @update:model-value="(v: boolean) => { if (v || !busy) emit('update:modelValue', v) }">
    <q-card class="ph-fsumd" data-test="feed-summary-form">
      <form @submit.prevent="save">
        <q-card-section class="ph-fsumd__form">
          <h2>Daily summary</h2>
          <p>An agent reads the newest stories of your feeds and writes what matters most in them. You see it above All posts, and in your conversation with the agent.</p>
          <p v-if="agents.loaded && !agents.list.length" data-test="feed-summary-no-agents">There are no agents yet. A device that can manage {{ brand.name }} adds one in Settings, AI.</p>
          <template v-else>
            <q-select v-model="agent" :options="options" emit-value map-options outlined label="Agent" data-test="feed-summary-agent" />
            <template v-if="agent">
              <p class="ph-small ph-muted" data-test="feed-summary-runs"><q-icon :name="where === HERE ? 'sym_o_dns' : 'sym_o_cloud'" size="18px" aria-hidden="true" />
                <template v-if="!where"> Its service is not connected.</template>
                <template v-else> Where it runs: <b>{{ where }}</b>.<template v-if="where !== HERE"> The titles, sources and beginnings of the stories go there.</template></template></p>
              <q-select v-model="hour" :options="HOURS" emit-value map-options outlined label="When" data-test="feed-summary-hour" />
              <p v-if="hour !== null" class="ph-small ph-muted" data-test="feed-summary-zone">Time zone: {{ zone }}</p>
            </template>
          </template>
          <p v-if="error" class="ph-fsumd__err" role="alert" data-test="feed-summary-form-error">{{ error }}</p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" @click="emit('update:modelValue', false)" />
          <q-btn unelevated color="primary" type="submit" label="Save" :disable="!agents.list.length" :loading="busy" data-test="feed-summary-save" />
        </q-card-actions>
      </form>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { agents, followAgents } from '../agents'
import { brand } from '../brand'
import { browserZone, pad } from '../dates'
import { setSummary, summary } from '../desktop/summary'
import { toast } from '../toast'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [v: boolean] }>()
const HERE = 'On this server'
const HOURS = [{ label: 'Only when I ask', value: null as number | null }, ...Array.from({ length: 24 }, (_, h) => ({ label: `Every day at ${pad(h)}:00`, value: h }))]

const agent = ref(''), hour = ref<number | null>(null), busy = ref(false), error = ref('')
const options = computed(() => [{ label: 'None', value: '' }, ...agents.list.map((a) => ({ label: a.name, value: a.id }))])
const where = computed(() => agents.list.find((a) => a.id === agent.value)?.where)
/** An hour keeps the zone it was chosen in; a new one is by this browser's clock. */
const zone = computed(() => { const s = summary.value; return s?.zone && s.hour === hour.value ? s.zone : browserZone() || 'UTC' })

watch(() => props.modelValue, (open) => {
  if (!open) return
  followAgents()
  agent.value = summary.value?.agent || ''; hour.value = summary.value?.hour ?? null; error.value = ''
})
async function save() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    await setSummary({ agent: agent.value, hour: agent.value ? hour.value : null, zone: agent.value && hour.value !== null ? zone.value : '' })
    emit('update:modelValue', false)
    toast('Saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<style scoped>
.ph-fsumd { width: min(94vw, 460px); }
.ph-fsumd__form { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-fsumd__form p { margin: 0; }
.ph-fsumd__err { color: var(--ph-negative); }
</style>
