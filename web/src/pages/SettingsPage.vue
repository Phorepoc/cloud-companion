<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Settings: one place for this device and, for the owner, the server (Connections, Devices, Features, Tailscale, AI, Services, Catalogue, Weather, Security). The Etesian
     Settings split (@etesian-design/shell XSettingsSplit): on a wide window or screen a side panel of grouped pages with search
     and the page beside it, as iPad and macOS settings; narrower, the list drills down and the page has Back. Each page has its address
     (/settings/connections); the old /connections, /devices and /catalogue open their page here. -->
<template>
  <q-page class="ph-settings" :style-fn="fillPage">
    <div class="ph-settings__box">
      <XSettingsSplit :groups="groups" :owner="true" :page="page" :narrow-page="!!route.params.page" @update:page="pick">
        <template #page="{ page: id }">
          <ConnectionsPage v-if="id === 'connections'" />
          <DevicesPage v-else-if="id === 'devices'" />
          <CataloguePage v-else-if="id === 'catalogue'" />
          <FeaturesPage v-else-if="id === 'features'" />
          <TailscalePage v-else-if="id === 'tailscale'" />
          <BackupsPage v-else-if="id === 'backups'" />
          <UpdatesPage v-else-if="id === 'updates'" />
          <SystemPage v-else-if="id === 'system'" />
          <ActivityPage v-else-if="id === 'activity'" />
          <BrowserSettingsPage v-else-if="id === 'webbrowser'" />
          <ServicesPage v-else-if="id === 'services'" />
          <AIPage v-else-if="id === 'ai'" />
          <DeviceSettings v-else :part="id" />
        </template>
      </XSettingsSplit>
    </div>
  </q-page>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { XSettingsSplit, useChrome } from '@etesian-design/shell'
import { mine } from '../access'
import { SETTINGS_GROUPS, settingsPage, settingsPageIds } from '../settingsNav'
import DeviceSettings from '../components/settings/DeviceSettings.vue'
import { fillPage } from '../fillPage'

const ConnectionsPage = defineAsyncComponent(() => import('./ConnectionsPage.vue'))
const DevicesPage = defineAsyncComponent(() => import('./DevicesPage.vue'))
const CataloguePage = defineAsyncComponent(() => import('./CataloguePage.vue'))
const FeaturesPage = defineAsyncComponent(() => import('./FeaturesPage.vue'))
const TailscalePage = defineAsyncComponent(() => import('./TailscalePage.vue'))
const BackupsPage = defineAsyncComponent(() => import('./BackupsPage.vue'))
const UpdatesPage = defineAsyncComponent(() => import('./UpdatesPage.vue'))
const SystemPage = defineAsyncComponent(() => import('./SystemPage.vue'))
const ActivityPage = defineAsyncComponent(() => import('./ActivityPage.vue'))
const BrowserSettingsPage = defineAsyncComponent(() => import('./BrowserSettingsPage.vue'))
const ServicesPage = defineAsyncComponent(() => import('./ServicesPage.vue'))
const AIPage = defineAsyncComponent(() => import('./AIPage.vue'))

const route = useRoute()
const router = useRouter()
const groups = computed(() => SETTINGS_GROUPS.filter((g) => !g.manage || mine.manage))
// the classic layout follows the address; in a desktop window the route is /desktop and the page comes from settingsPage alone
watch(() => route.params.page, (p) => { if (typeof p === 'string' && settingsPageIds.includes(p)) settingsPage.value = p }, { immediate: true })
// a page this device may not open (any more) falls back to the first
const page = computed(() => (groups.value.some((g) => g.pages.some((p) => p.id === settingsPage.value)) ? settingsPage.value : 'appearance'))
function pick(id: string) {
  settingsPage.value = id
  if (route.path.startsWith('/settings')) router.replace('/settings/' + id)
}
useChrome(() => ({ title: 'Settings' }))
</script>

<style scoped>
.ph-settings { display: flex; }
/* the split follows the room it has (a window, or the page), not the screen */
.ph-settings__box { flex: 1; min-width: 0; display: flex; container-type: inline-size; }
/* the side list and the page scroll on their own (each its own pane, the page itself never scrolls) */
.ph-settings__box :deep(.x-sset) { height: 100%; }
/* the pages inside are pages of their own elsewhere: no second page height or margins */
.ph-settings__box :deep(.q-page) { min-height: 0 !important; padding: 0; }
.ph-settings__box :deep(.x-sset__page) { padding-top: 14px; }
</style>
