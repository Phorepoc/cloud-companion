<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- System (owner only, on a board set up by the host manager): what the board is, its name, time zone and Wi-Fi country
     (internal/host/settings.go), and remote login (SSH) for looking into it,
     off by default (internal/host/ssh.go). The first time it goes on, the owner chooses its password; after that the switch
     alone. A server set up by hand has its own login: the page says so. -->
<template>
  <q-page class="ph-page ph-sys" data-test="system">
    <h1>System</h1>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="available === null" state="loading" title="Connecting to the server" text="One moment…" />
    <p v-else-if="!available && unreachable" class="ph-muted" data-test="system-unreachable">This server's system manager
      isn't answering yet. It can take a few minutes after the server starts; this page keeps trying.</p>
    <p v-else-if="!available" class="ph-muted" data-test="system-by-hand">This server wasn't installed from a Cloud Companion image.
      Manage it with your own login and tools.</p>
    <template v-else>
      <section class="ph-card ph-sys__list" data-test="system-board">
        <HdListItem title="Model" :subtitle="board.model || 'Unknown (' + board.arch + ')'" />
        <HdListItem title="Memory" :subtitle="memory" />
        <HdListItem v-if="board.storage" title="Storage" :subtitle="storageText" />
      </section>

      <section v-if="settings.available" class="ph-card ph-sys__list" data-test="system-settings">
        <HdListItem title="Server name" :subtitle="settings.hostname + '.local'" drilldown clickable :disabled="busy" data-test="system-name" @click="naming = !naming; newName = settings.hostname" />
        <form v-if="naming" class="ph-sys__ask" data-test="system-name-form" @submit.prevent="saveName">
          <HdTextField v-model="newName" label="Name" helper="Lowercase letters, numbers and -. Devices find the server at this name followed by .local." autocomplete="off" data-test="system-name-field" />
          <div class="ph-sys__actions">
            <HdButton type="submit" variant="accent" :disabled="busy" data-test="system-name-save">Save</HdButton>
            <HdButton variant="plain" :disabled="busy" @click="naming = false; error = ''">Cancel</HdButton>
          </div>
        </form>
        <HdListItem title="Time zone" :subtitle="settings.timezone" drilldown clickable :disabled="busy" data-test="system-timezone" @click="zoneOpen = true" />
        <HdListItem v-if="settings.hasWifi" title="Wi-Fi country" :subtitle="countryName(settings.wifiCountry)" drilldown clickable :disabled="busy" data-test="system-country" @click="countryOpen = true" />
        <p v-if="moved" class="ph-sys__how" data-test="system-moved">The server is now at <a :href="moved">{{ moved }}</a>.</p>
      </section>
      <HdSelectionDialog v-model:open="zoneOpen" title="Time zone" :options="settings.timezones" :model-value="settings.timezones.indexOf(settings.timezone)" @update:model-value="(i: number) => { zoneOpen = false; save({ timezone: settings.timezones[i] }) }" />
      <HdSelectionDialog v-model:open="countryOpen" title="Wi-Fi country" :options="countries.map(countryName)" :model-value="countries.indexOf(settings.wifiCountry)" @update:model-value="(i: number) => { countryOpen = false; save({ wifiCountry: countries[i] }) }" />

      <section v-if="ssh.available" class="ph-card ph-sys__list" data-test="system-ssh">
        <HdListItem title="SSH access" :subtitle="ssh.on ? 'On' : 'Off'" data-test="system-ssh-item">
          <template #trailing>
            <HdSwitch :model-value="ssh.on || asking" :disabled="busy" aria-label="SSH access" data-test="system-ssh-switch" @update:model-value="flip" />
          </template>
        </HdListItem>
        <form v-if="asking" class="ph-sys__ask" data-test="system-ssh-form" @submit.prevent="turnOn">
          <p class="ph-muted">{{ ssh.hasPassword ? 'Enter a new password for ' + ssh.user + '.' : 'Choose a username and password for SSH.' }}</p>
          <HdTextField v-if="!ssh.hasPassword" v-model="user" label="Username" helper="Lowercase letters and numbers, for example anna." autocomplete="off" data-test="system-ssh-user" />
          <HdTextField v-model="pass1" type="password" autocomplete="new-password" label="Password" helper="At least 10 characters." data-test="system-ssh-password" />
          <HdTextField v-model="pass2" type="password" autocomplete="new-password" label="Confirm password" data-test="system-ssh-password2" />
          <div class="ph-sys__actions">
            <HdButton type="submit" variant="accent" :disabled="busy" data-test="system-ssh-on">{{ ssh.hasPassword ? 'Save' : 'Turn on' }}</HdButton>
            <HdButton variant="plain" :disabled="busy" @click="asking = false; error = ''">Cancel</HdButton>
          </div>
        </form>
        <div v-if="ssh.on" class="ph-sys__how" data-test="system-ssh-how">
          <p>Connect from a computer on the same network:</p>
          <code>ssh {{ ssh.user }}@{{ hostName }}</code>
          <p class="ph-muted">Turn SSH off when you're done. Anyone with the password has full control of this server.</p>
          <button v-if="!asking" type="button" class="ph-sys__link" data-test="system-ssh-change" @click="asking = true">Change password</button>
        </div>
      </section>
      <p v-if="error" class="ph-err" role="alert" data-test="system-error">{{ error }}</p>
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch, onBeforeUnmount } from 'vue'
import { HdButton, HdListItem, HdSelectionDialog, HdStatusState, HdSwitch, HdTextField } from '@etesian-design/vue'
import { HOW, mine } from '../access'
import { apiCall } from '../cloud'

interface SSH { available: boolean; on: boolean; user: string; hasPassword: boolean }
const available = ref<boolean | null>(null)
const unreachable = ref(false)
const board = reactive({ model: '', arch: '', memory: 0, storage: '' })
const ssh = reactive<SSH>({ available: false, on: false, user: 'cloud', hasPassword: false })
const asking = ref(false)
const busy = ref(false)
const error = ref('')
const user = ref('')
const pass1 = ref('')
const pass2 = ref('')
const hostName = computed(() => (settings.available ? settings.hostname + '.local' : location.hostname.endsWith('.local') ? location.hostname : 'cloud-companion.local'))

// the board's settings (internal/host/settings.go): its name on the network, time zone, Wi-Fi country (the Raspberry Pi)
interface Settings { available: boolean; hostname: string; timezone: string; wifiCountry: string; hasWifi: boolean; timezones: string[] }
const settings = reactive<Settings>({ available: false, hostname: '', timezone: '', wifiCountry: '', hasWifi: false, timezones: [] })
const naming = ref(false)
const newName = ref('')
const zoneOpen = ref(false)
const countryOpen = ref(false)
const moved = ref('')
// ISO 3166 country codes, named in the browser's language
const countries = ('AD AE AF AG AI AL AM AO AR AS AT AU AW AZ BA BB BD BE BF BG BH BI BJ BM BN BO BR BS BT BW BY BZ CA CD CF CG CH CI CL CM CN CO CR CU CV CY CZ DE DJ DK DM DO DZ EC EE EG ER ES ET FI FJ FM FR GA GB GD GE GH GI GL GM GN GQ GR GT GU GW GY HK HN HR HT HU ID IE IL IN IQ IR IS IT JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MG MH MK ML MM MN MO MR MT MU MV MW MX MY MZ NA NE NG NI NL NO NP NR NZ OM PA PE PG PH PK PL PR PS PT PW PY QA RO RS RU RW SA SB SC SD SE SG SI SK SL SM SN SO SR SS ST SV SY SZ TD TG TH TJ TL TM TN TO TR TT TV TW TZ UA UG US UY UZ VA VC VE VN VU WS YE ZA ZM ZW').split(' ')
const regionNames = new Intl.DisplayNames(undefined, { type: 'region' })
const countryName = (c: string) => (c ? regionNames.of(c) || c : 'Not set')

const memory = computed(() => (board.memory ? Math.round(board.memory / 2 ** 30) + ' GB' : 'Unknown'))
const storageText = computed(() => ({ sd: 'Memory card', nvme: 'NVMe drive', usb: 'USB drive' } as Record<string, string>)[board.storage] || board.storage)

function takeSSH(r: { available: boolean; ssh: Omit<SSH, 'available'> }) { Object.assign(ssh, { available: r.available }, r.ssh) }
async function load() {
  try {
    const h = await apiCall('GET', '/phe/host')
    available.value = !!h.available
    unreachable.value = !h.available && !!h.board
    if (!h.available) return
    Object.assign(board, (await apiCall('GET', '/phe/host/system')).board)
    takeSSH(await apiCall('GET', '/phe/host/ssh'))
    takeSettings(await apiCall('GET', '/phe/host/settings'))
  } catch (e) {
    // an error (a refused request, a clock off by minutes) is shown as one, not as a server set up by hand
    error.value = (e as Error).message
    if (available.value === null) { available.value = false; unreachable.value = true }
  }
}
async function put(on: boolean, password = '', name = '') {
  busy.value = true
  error.value = ''
  try {
    const r = await apiCall('PUT', '/phe/host/ssh', { on, user: name, password })
    takeSSH(r)
    if (r.warning) error.value = r.warning
    asking.value = false
    pass1.value = pass2.value = ''
  } catch (e) { error.value = (e as Error).message; load() /* what the board says now, not what the switch shows */ } finally { busy.value = false }
}
function takeSettings(r: { available: boolean; settings?: Omit<Settings, 'available'> }) {
  Object.assign(settings, { available: !!r.available }, r.settings || {}, { timezones: r.settings?.timezones || [] })
}
async function save(change: Partial<Settings>) {
  busy.value = true
  error.value = ''
  const before = settings.hostname
  try {
    takeSettings(await apiCall('PUT', '/phe/host/settings', change))
    naming.value = false
    // opened by its old name: the page's address changes with it
    if (settings.hostname !== before && location.hostname === before + '.local') moved.value = location.protocol + '//' + settings.hostname + '.local/'
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
function saveName() {
  const n = newName.value.trim().toLowerCase()
  if (!/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(n)) { error.value = "The name can only use lowercase letters, numbers and -, and can't start or end with -."; return }
  save({ hostname: n })
}
function flip(on: boolean) {
  if (!on) { asking.value ? (asking.value = false) : put(false); return }
  if (ssh.hasPassword) put(true)
  else asking.value = true
}
function turnOn() {
  if (!ssh.hasPassword && !/^[a-z][a-z0-9_-]{0,31}$/.test(user.value.trim())) { error.value = 'Usernames can only use lowercase letters, numbers, - and _, and must start with a letter.'; return }
  if (pass1.value.length < 10) { error.value = 'The password must be at least 10 characters.'; return }
  if (pass1.value !== pass2.value) { error.value = "The passwords don't match."; return }
  put(true, pass1.value, user.value.trim())
}

// the page can open before the connection says this device is the owner (a reload, a link): load once it does
watch(() => mine.manage, (a) => { if (a && available.value === null) load() }, { immediate: true })
// a board whose manager isn't up yet (first boot waits for the network): try again until it answers
const retry = setInterval(() => { if (unreachable.value && mine.manage) load() }, 5000)
onBeforeUnmount(() => clearInterval(retry))
</script>

<style scoped>
.ph-sys__list { padding: var(--ph-s2) 0; margin-bottom: var(--ph-s3); }
.ph-sys__ask, .ph-sys__how { display: flex; flex-direction: column; gap: var(--ph-s3); padding: var(--ph-s2) var(--ph-s4) var(--ph-s3); }
.ph-sys__ask p, .ph-sys__how p { margin: 0; }
.ph-sys__how code { padding: var(--ph-s3); border-radius: 12px; background: var(--ph-surface-2, rgba(127, 127, 127, 0.12)); overflow-wrap: anywhere; }
.ph-sys__actions { display: flex; gap: var(--ph-s2); flex-wrap: wrap; }
.ph-sys__link { align-self: flex-start; border: 0; background: none; padding: 0; color: var(--ph-accent, #1C51AF); font: inherit; cursor: pointer; }
.ph-err { color: var(--ph-error, #D6222A); padding: 0 var(--ph-s4); }
</style>
