<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The field to write in under a conversation: the N9 Messages composer strip (Quasar/Examples, Messaging app): Back on a phone, the dark
     field, the grey squircle Send, which is Stop while an answer is written. With a `note` there is nothing to write in: it says why. -->
<template>
  <div class="q-footer ph-chats__compose">
    <q-toolbar class="hd-q-free">
      <q-btn flat class="hd-sq hd-q-back ph-split__back" aria-label="Back to the conversations" @click="emit('back')">
        <svg width="33" height="33" viewBox="0 0 24 24" aria-hidden="true"><path :d="BACK_ARROW_PATH" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </q-btn>
      <p v-if="note !== undefined" class="col ph-chats__ro" role="note" :data-test="test + '-read-only'">{{ note }}</p>
      <q-input v-else ref="field" :model-value="modelValue" dense outlined autogrow class="col ph-chats__field" :placeholder="placeholder" aria-label="Message (Ctrl+Enter sends)" :data-test="test + '-text'"
               @update:model-value="(v) => emit('update:modelValue', String(v ?? ''))" @keyup.ctrl.enter="emit('send')" />
      <q-btn v-if="stop && note === undefined" flat class="hd-sq ph-chats__send" icon="sym_o_stop" aria-label="Stop" :data-test="test + '-stop'" @click="emit('stop')" />
      <q-btn v-else-if="note === undefined" flat class="hd-sq ph-chats__send" icon="sym_o_chat_bubble" aria-label="Send" :disable="!modelValue.trim() || disable" :loading="sending" :data-test="test + '-send'" @click="emit('send')" />
    </q-toolbar>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import type { QInput } from 'quasar'
import { BACK_ARROW_PATH } from '@etesian-design/vue/components/backArrow'

withDefaults(defineProps<{ modelValue: string; test: string; placeholder?: string; disable?: boolean; sending?: boolean; stop?: boolean; note?: string }>(), { placeholder: 'Write a message' })
const emit = defineEmits<{ 'update:modelValue': [v: string]; send: []; stop: []; back: [] }>()
const field = ref<QInput | null>(null)
defineExpose({ focus: () => field.value?.focus() })
</script>

<style scoped src="../css/conversation.css"></style>
