<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- What a device or a service may do: one row per kind with its level, and what that level allows (access.ts). Used for a paired
     device, a new pairing code, a phone login and an app password; `kinds` is the part of the list that applies to it. -->
<template>
  <div class="ph-access" role="group" :aria-label="label">
    <HdListItem v-if="manage !== undefined" :title="MANAGE.label" :subtitle="MANAGE.text" class="ph-access__row" data-test="access-manage">
      <template #trailing><HdSwitch :model-value="manage" :aria-label="MANAGE.label" :disabled="disabled" data-test="access-manage-switch" @update:model-value="(v: boolean) => emit('manage', v)" /></template>
    </HdListItem>
    <HdListItem v-for="k in rows" :key="k.id" :title="k.label" :subtitle="access[k.id] ? k.levels[access[k.id]!] : OFF" class="ph-access__row" :data-test="'access-' + k.id">
      <template #trailing>
        <HdSwitch v-if="k.levels.on" :model-value="!!access[k.id]" :aria-label="k.label" :disabled="disabled" :data-test="'access-' + k.id + '-switch'" @update:model-value="(v: boolean) => set(k.id, v ? 'on' : 'off')" />
        <q-select v-else :model-value="access[k.id] ?? 'off'" :options="LEVELS" emit-value map-options outlined dense options-dense class="ph-access__level" :aria-label="k.label" :disable="disabled"
                  :data-test="'access-' + k.id + '-level'" @update:model-value="(v: Level | 'off') => set(k.id, v)" />
      </template>
    </HdListItem>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { HdListItem, HdSwitch } from '@etesian-design/vue'
import { KINDS, LEVEL_NAMES, MANAGE, OFF, type Access, type Kind, type Level } from '../access'

// manage left out: no such switch (Vue makes a missing boolean false otherwise); logins and app passwords can't manage anything
const props = withDefaults(defineProps<{ access: Access; label: string; kinds?: Kind[]; manage?: boolean; disabled?: boolean }>(), { kinds: undefined, manage: undefined })
const emit = defineEmits<{ change: [access: Access]; manage: [on: boolean] }>()
const rows = computed(() => KINDS.filter((k) => !props.kinds || props.kinds.includes(k.id)))
const LEVELS = (['off', 'read', 'change'] as const).map((value) => ({ value, label: LEVEL_NAMES[value] }))
function set(k: Kind, l: Level | 'off') {
  const next = { ...props.access }
  if (l === 'off') delete next[k]; else next[k] = l
  emit('change', next)
}
</script>

<style scoped>
.ph-access { display: flex; flex-direction: column; }
.ph-access__row { border-bottom: 1px solid var(--hd-c-divider); }
.ph-access__row:last-child { border-bottom: 0; }
.ph-access__level { width: 200px; }
/* what a level allows is read in full, on a phone in two lines */
.ph-access__row :deep(.hd-list-item__subtitle) { white-space: normal; overflow: visible; }
</style>
