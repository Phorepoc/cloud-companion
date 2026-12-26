<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Files: the owner's own storage on the server, the same on every device (internal/webui/files.go). Folders and files with their
     type on a squircle tile; upload with the button or by dropping files on the page; a file opens in the browser (songs play in
     the music player), downloads, gets a public link to share, or is renamed or deleted (Undo while the toast shows). -->
<template>
  <q-page class="ph-files" :class="{ 'is-drop': dropping }" data-test="files-page" @dragover.prevent="dropping = !readOnly" @dragleave.self="dropping = false" @drop.prevent="onDrop">
    <!-- with a header (the classic bar, a desktop window) the title and the actions are there; the file picker stays in the page -->
    <input ref="picker" type="file" multiple hidden data-test="files-input" @change="onPick">
    <div v-if="!chrome.hosted" class="ph-head">
      <h1>Files</h1>
      <span v-if="!mount" class="ph-head__acts">
        <q-btn v-if="!path" flat no-caps icon="sym_o_lan" label="Use from other apps" data-test="files-dav" @click="davOpen = true" />
        <q-btn v-if="!readOnly" flat no-caps icon="sym_o_create_new_folder" label="New folder" data-test="files-mkdir" @click="askFolder" />
        <q-btn v-if="!readOnly" unelevated no-caps color="primary" icon="sym_o_upload" label="Upload" :loading="uploading" data-test="files-upload" @click="picker?.click()" />
      </span>
    </div>
    <!-- the app's coloured header (as the N9 Files): the folder, and the way back up as links -->
    <header class="ph-fhead">
      <h2 class="ph-fhead__title">{{ crumbs.length ? crumbs[crumbs.length - 1].name : 'Files' }}</h2>
      <nav class="ph-crumbs" aria-label="Folder">
        <!-- at the top the title already says Files: the path starts with the first folder -->
        <button v-if="crumbs.length" type="button" class="hd-sqh" :aria-current="!crumbs.length ? 'page' : undefined" data-test="files-crumb-root" @click="go('')">Files</button>
        <template v-for="(c, i) in crumbs" :key="c.path"><q-icon name="sym_o_chevron_right" size="16px" aria-hidden="true" />
          <button type="button" class="hd-sqh" :aria-current="i === crumbs.length - 1 ? 'page' : undefined" @click="go(c.path)">{{ c.name }}</button></template>
        <span class="ph-crumbs__n">{{ entries.length }} item{{ entries.length === 1 ? '' : 's' }}</span>
      </nav>
    </header>

    <p v-if="mount" class="ph-note q-mb-md" data-test="files-readonly"><q-icon name="sym_o_cloud" size="20px" aria-hidden="true" /> These files are in {{ mountName(path.split('/')[0]) }}. You can open and download them here; change them in that service.</p>
    <q-banner v-if="error" inline-actions class="ph-note is-error q-mb-md" rounded role="alert">
      <template #avatar><q-icon name="sym_o_error" aria-hidden="true" /></template>
      {{ error }}
      <template #action><q-btn flat label="Try again" @click="load" /></template>
    </q-banner>
    <HdStatusState v-if="loading && !entries.length" state="loading" title="Loading files" text="This takes a moment." />
    <HdStatusState v-else-if="!loading && !entries.length && !error" icon="folder" :title="path ? 'This folder is empty' : 'No files yet'"
                :text="readOnly ? '' : 'Upload files, or drop them here. They are kept on your server and reach every device you pair.'" data-test="files-empty" />

    <ul v-if="entries.length" class="ph-list" data-test="files-list">
      <li v-for="e in entries" :key="e.path" class="ph-frow">
        <button type="button" class="ph-row" :data-test="'file-' + e.name" @click="openEntry(e)">
          <span class="ph-ftile hd-squircle" :class="{ 'is-dir': e.dir }" aria-hidden="true"><q-icon :name="e.source ? 'sym_o_cloud' : iconOf(e)" size="22px" /></span>
          <span class="ph-row-main">
            <span class="ph-row-title">{{ e.name }}</span>
            <span class="ph-small ph-muted"><template v-if="e.source">{{ e.source }}</template><template v-else>{{ e.dir ? 'Folder' : size(e.size) }} · {{ when(e.mod) }}</template><template v-if="sharedPaths.has(e.path)"> · Shared</template></span>
          </span>
        </button>
        <q-btn v-if="!e.dir || (change && !e.readonly) || mine.manage" flat round dense icon="sym_o_more_vert" :aria-label="'More for ' + e.name" :data-test="'file-more-' + e.name">
          <q-menu auto-close>
            <q-list dense style="min-width: 180px">
              <q-item v-if="!e.dir" clickable @click="download(e)"><q-item-section avatar><q-icon name="sym_o_download" /></q-item-section><q-item-section>Download</q-item-section></q-item>
              <q-item v-if="!e.dir && !e.readonly && change" clickable :data-test="'file-share-' + e.name" @click="askShare(e)"><q-item-section avatar><q-icon name="sym_o_share" /></q-item-section><q-item-section>Share a link</q-item-section></q-item>
              <q-item v-if="shell && offered && !missing && !e.dir" clickable :data-test="'file-ai-' + e.name" @click="toWorkspace(e)"><q-item-section avatar><q-icon name="sym_o_add" /></q-item-section><q-item-section>Add to AI workspace</q-item-section></q-item>
              <q-item v-if="e.dir && mine.manage" clickable :data-test="'file-photos-' + e.name" @click="togglePhotos(e)"><q-item-section avatar><q-icon name="sym_o_photo_library" /></q-item-section>
                <q-item-section>{{ photoDirs.includes(e.path) ? 'Stop showing in Photos' : 'Show in Photos' }}</q-item-section></q-item>
              <q-item v-if="!e.readonly && change" clickable :data-test="'file-rename-' + e.name" @click="askRename(e)"><q-item-section avatar><q-icon name="sym_o_edit" /></q-item-section><q-item-section>Rename</q-item-section></q-item>
              <q-item v-if="!e.readonly && change" clickable class="text-negative" :data-test="'file-delete-' + e.name" @click="remove(e)"><q-item-section avatar><q-icon name="sym_o_delete" /></q-item-section><q-item-section>Delete</q-item-section></q-item>
            </q-list>
          </q-menu>
        </q-btn>
      </li>
    </ul>

    <template v-if="shares.length && !path">
      <HdSectionHeader title="Shared links" />
      <ul class="ph-list" data-test="files-shares">
        <li v-for="s in shares" :key="s.token" class="ph-frow">
          <span class="ph-row">
            <span class="ph-ftile hd-squircle" aria-hidden="true"><q-icon name="sym_o_link" size="22px" /></span>
            <span class="ph-row-main"><span class="ph-row-title">{{ s.path }}</span>
              <span class="ph-small ph-muted">{{ s.expires ? 'Until ' + new Date(s.expires).toLocaleDateString() : 'No end date' }}</span></span>
          </span>
          <q-btn flat dense no-caps label="Copy link" @click="copy(shareLink(s))" />
          <q-btn v-if="change" flat dense no-caps color="negative" label="Stop sharing" :data-test="'unshare-' + s.path" @click="stopSharing(s)" />
        </li>
      </ul>
    </template>

    <!-- name a new folder / rename -->
    <q-dialog v-model="davOpen">
      <q-card class="ph-dialog" data-test="files-dav-dialog">
        <q-card-section><h2 class="text-h6 q-my-none">Use from other apps</h2>
          <p>File managers and phones that speak WebDAV (Dolphin, Nautilus, Windows, iOS Files, Symbian and N9 apps) can open these
            files at this address:</p>
          <q-input :model-value="davURL" readonly outlined data-test="files-dav-url" @focus="($event.target as HTMLInputElement).select()" />
          <p class="ph-small q-mt-sm">Sign in with a phone login (Connections → Messaging → Phone logins). Your own files can be changed
            from there; the folders of your other services are read-only.</p></q-card-section>
        <q-card-actions align="right"><q-btn flat label="Close" v-close-popup /><q-btn unelevated color="primary" label="Copy address" @click="copy(davURL)" /></q-card-actions>
      </q-card>
    </q-dialog>
    <q-dialog v-model="naming.open">
      <q-card class="ph-dialog" data-test="files-name">
        <form @submit.prevent="saveName">
          <q-card-section><h2>{{ naming.from ? 'Rename' : 'New folder' }}</h2>
            <q-input v-model="naming.name" outlined autofocus label="Name" data-test="files-name-input" :error="!!naming.error" :error-message="naming.error" /></q-card-section>
          <q-card-actions align="right"><q-btn flat label="Cancel" v-close-popup /><q-btn unelevated color="primary" type="submit" :label="naming.from ? 'Rename' : 'Create'" data-test="files-name-save" /></q-card-actions>
        </form>
      </q-card>
    </q-dialog>
    <!-- share -->
    <q-dialog v-model="sharing.open">
      <q-card class="ph-dialog" data-test="files-share">
        <q-card-section><h2>Share "{{ sharing.entry?.name }}"</h2>
          <p class="ph-muted">Anyone with the link can download this file.</p>
          <q-btn-toggle v-model="sharing.days" no-caps unelevated spread toggle-color="primary" :options="[{ label: '1 day', value: 1 }, { label: '1 week', value: 7 }, { label: '30 days', value: 30 }, { label: 'No end', value: 0 }]" />
          <q-input v-if="sharing.url" :model-value="sharing.url" readonly outlined class="q-mt-md" data-test="files-share-url" @focus="($event.target as HTMLInputElement).select()" />
          <p v-if="sharing.error" class="text-negative q-mt-sm" role="alert">{{ sharing.error }}</p></q-card-section>
        <q-card-actions align="right"><q-btn flat label="Close" v-close-popup />
          <q-btn v-if="!sharing.url" unelevated color="primary" label="Make the link" :loading="sharing.busy" data-test="files-share-make" @click="makeShare" />
          <q-btn v-else unelevated color="primary" label="Copy link" @click="copy(sharing.url)" /></q-card-actions>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, inject, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { HdSectionHeader, HdStatusState } from '@etesian-design/vue'
import { SHELL, useChrome } from '@etesian-design/shell'
import { onResume, toast } from '../toast'
import { latest } from '../latest'
import { deleteFile, fileURL, iconOf, listFiles, listShares, loadTracks, makeFolder, moveFile, shareFile, shareLink, size, unshare, uploadFiles, type FileEntry, type Share } from '../files'
import { play } from '../music'
import { may, mine } from '../access'
import { photoFolders, setPhotoFolders } from '../photos'
import { missing, offered, putIn } from '../workspace'

// a link can open a folder (the Browser's "Show in Files": /files?dir=Downloads)
const route = useRoute()
const path = ref(typeof route.query.dir === 'string' ? route.query.dir : '')
const entries = ref<FileEntry[]>([])
const shares = ref<Share[]>([])
const loading = ref(false), uploading = ref(false), dropping = ref(false)
const error = ref('')
const picker = ref<HTMLInputElement | null>(null)
const crumbs = computed(() => { const out: { name: string; path: string }[] = []; let p = ''; for (const n of path.value.split('/').filter(Boolean)) { p = p ? p + '/' + n : n; out.push({ name: p === n ? mountName(n) : n, path: p }) } return out })
// another service's folders (paths "~<account>/..."): read-only here for now
const davOpen = ref(false)
const davURL = location.origin + '/dav/'
const mount = computed(() => path.value.startsWith('~'))
// nothing can be changed here: another service's folder, or this device may only read files
const readOnly = computed(() => mount.value || !change.value)
const change = computed(() => may('files', 'change'))
const mounts = ref<Record<string, string>>({}) // "~<account>" -> its name, from the top listing
const mountName = (top: string) => (top.startsWith('~') ? mounts.value[top] || 'another service' : top)
const sharedPaths = computed(() => new Set(shares.value.map((s) => s.path)))
const when = (iso: string) => { const d = new Date(iso); return d.toDateString() === new Date().toDateString() ? d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString() }

// folders the owner marked as photo folders (Photos shows what is in them)
const photoDirs = ref<string[]>([])
async function togglePhotos(e: FileEntry) {
  try {
    const on = !photoDirs.value.includes(e.path)
    photoDirs.value = await setPhotoFolders(on ? [...photoDirs.value, e.path] : photoDirs.value.filter((p) => p !== e.path))
    toast(on ? `${e.name} shows in Photos` : `${e.name} no longer shows in Photos`)
  } catch (err) { error.value = (err as Error).message }
}

const folderLoad = latest()
async function load() {
  if (mine.manage) photoFolders().then((l) => { photoDirs.value = l }).catch(() => {})
  const t = folderLoad.take()
  loading.value = true
  error.value = ''
  try {
    const [l, s] = await Promise.all([listFiles(path.value), listShares()])
    if (!folderLoad.is(t)) return // another folder was opened meanwhile: its own list, not this one
    entries.value = l.entries
    shares.value = s
    for (const e of l.entries) if (e.source) mounts.value[e.path] = e.name
    if (path.value.startsWith('~') && !mounts.value[path.value.split('/')[0]]) for (const e of (await listFiles('')).entries) if (e.source) mounts.value[e.path] = e.name
  } catch (e) { if (folderLoad.is(t)) error.value = (e as Error).message } finally { if (folderLoad.is(t)) loading.value = false }
}
function go(p: string) { path.value = p; entries.value = []; load() }
const join = (n: string) => (path.value ? path.value + '/' + n : n)

async function upload(list: FileList | File[]) {
  if (!list.length) return
  uploading.value = true
  try { const j = await uploadFiles(path.value, list); toast(j.saved.length === 1 ? 'File uploaded' : `${j.saved.length} files uploaded`); await load() }
  catch (e) { error.value = (e as Error).message } finally { uploading.value = false }
}
function onPick(ev: Event) { const i = ev.target as HTMLInputElement; if (i.files) upload(i.files).then(() => { i.value = '' }) }
function onDrop(ev: DragEvent) { dropping.value = false; if (!readOnly.value && ev.dataTransfer?.files) upload(ev.dataTransfer.files) }

async function openEntry(e: FileEntry) {
  if (e.dir) return go(e.path)
  error.value = ''
  if (e.type?.startsWith('audio/') && !e.readonly && may('music')) {
    // play the song with the rest of its folder after it
    try {
      const all = await loadTracks()
      const here = all.filter((t) => t.path.slice(0, t.path.lastIndexOf('/')) === path.value)
      const i = here.findIndex((t) => t.path === e.path)
      if (i >= 0) return play(here, i)
    } catch (err) { error.value = (err as Error).message; return }
  }
  // the tab opens on the tap itself (a pop-up blocker lets that through, not one opened after the server's answer), then goes to the file
  const w = window.open('about:blank', '_blank')
  try {
    const url = await fileURL(e.path)
    if (w) { w.opener = null; w.location.href = url } else location.href = url
  } catch (err) { w?.close(); error.value = (err as Error).message }
}
async function download(e: FileEntry) {
  try {
    const a = document.createElement('a')
    a.href = await fileURL(e.path, true)
    a.download = e.name
    a.click()
  } catch (err) { error.value = (err as Error).message }
}

const naming = reactive({ open: false, name: '', from: '', error: '' })
function askFolder() { Object.assign(naming, { open: true, name: '', from: '', error: '' }) }

// a read-only folder (another server's) offers nothing to change
// the AI workspace belongs to the desktop (desktop/DesktopView.vue): agents there can read a file that is put in
const shell = inject(SHELL, undefined)
async function toWorkspace(e: FileEntry) {
  error.value = ''
  try { await putIn({ items: [{ kind: 'file', ref: e.path }] }); toast(`${e.name} is in the AI workspace`) } catch (x) { error.value = (x as Error).message }
}

const chrome = useChrome(() => ({
  title: 'Files',
  tools: [
    ...(readOnly.value ? [] : [{ icon: 'save', label: 'Upload' }, { icon: 'folder', label: 'New folder' }]),
    ...(path.value ? [] : [{ icon: 'globe', label: 'Use from other apps' }]),
  ],
}))
chrome.on('tool', (l) => { if (l === 'Upload') picker.value?.click(); else if (l === 'New folder') askFolder(); else if (l === 'Use from other apps') davOpen.value = true })
function askRename(e: FileEntry) { Object.assign(naming, { open: true, name: e.name, from: e.path, error: '' }) }
async function saveName() {
  const n = naming.name.trim()
  if (!n || /[/\\]/.test(n)) { naming.error = 'Enter a name without slashes.'; return }
  try {
    if (naming.from) await moveFile(naming.from, join(n)); else await makeFolder(join(n))
    naming.open = false
    toast(naming.from ? 'Renamed' : 'Folder created')
    await load()
  } catch (e) { naming.error = (e as Error).message }
}

// deleting waits for the toast, so Undo is a real undo
function remove(e: FileEntry) {
  entries.value = entries.value.filter((x) => x.path !== e.path)
  toast(e.dir ? 'Folder deleted' : 'File deleted', {
    resume: ['files.delete', e.path],
    undo: () => load(),
    onExpire: async () => { try { await deleteFile(e.path) } catch (err) { error.value = (err as Error).message; load() } },
  })
}

const sharing = reactive({ open: false, entry: null as FileEntry | null, days: 7, url: '', error: '', busy: false })
function askShare(e: FileEntry) { Object.assign(sharing, { open: true, entry: e, days: 7, url: '', error: '', busy: false }) }
async function makeShare() {
  if (sharing.busy) return // a double tap makes one link
  sharing.busy = true
  try { sharing.url = await shareFile(sharing.entry!.path, sharing.days); shares.value = await listShares() } catch (e) { sharing.error = (e as Error).message } finally { sharing.busy = false }
}
async function stopSharing(s: Share) {
  try {
    await unshare(s.token)
    shares.value = await listShares()
    toast('Link removed')
  } catch (e) { error.value = (e as Error).message }
}
function copy(t: string) { navigator.clipboard?.writeText(t).then(() => toast('Link copied'), () => {}) }

onResume<string>('files.delete', (p) => deleteFile(p).then(load))
onMounted(load)
</script>

<style scoped>
.ph-head { display: flex; align-items: center; justify-content: space-between; gap: var(--ph-s3); padding: 8px 12px; }
.ph-head__acts { display: flex; gap: var(--ph-s2); }
.ph-fhead { padding: 10px 16px 8px; background: #EA650A; color: #fff; }
.ph-fhead__title { margin: 0; font: var(--hd-font-weight-light) var(--hd-font-size-xlarge)/1.2 var(--hd-font-family-light); overflow-wrap: anywhere; }
.ph-crumbs { display: flex; align-items: center; flex-wrap: wrap; gap: 0 2px; margin: 2px 0 0 -6px; font-size: var(--hd-font-size-small); color: rgba(255,255,255,.85); }
.ph-crumbs button { padding: 2px 6px; border: 0; background: none; color: #fff; font: inherit; text-decoration: underline; text-underline-offset: 2px; cursor: pointer; }
.ph-crumbs button[aria-current] { text-decoration: none; cursor: default; }
.ph-crumbs__n { margin-left: auto; }
.ph-files.is-drop { outline: 3px dashed var(--ph-accent); outline-offset: -8px; }
.ph-files > .ph-note, .ph-files > .q-banner { margin: 10px 12px; }
.ph-list { list-style: none; padding: 0; margin: 0; }
.ph-list li { border-bottom: 1px solid var(--hd-c-divider); }
.ph-frow { display: flex; align-items: center; padding-right: var(--ph-s2); }
.ph-frow:hover { background: var(--hd-c-pressed); }
.ph-row { flex: 1; min-width: 0; min-height: 60px; display: flex; align-items: center; gap: 12px; padding: 8px 12px; background: none; border: 0; text-align: left; font: inherit; color: var(--hd-c-fg); cursor: pointer; }
.ph-row-main { display: flex; flex-direction: column; min-width: 0; }
.ph-row-title { font: 700 1rem/1.25 var(--hd-font-family-base); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ph-row-main .ph-small { font-size: var(--hd-font-size-small); color: var(--hd-c-fg-secondary); }
/* the type on a lit squircle (folders in the Files colour, files in neutral) */
.ph-ftile { flex: none; width: 43px; height: 43px; display: grid; place-items: center; background: linear-gradient(#8a8f98, #5a5f68); color: #fff; }
.ph-ftile.is-dir { background: linear-gradient(#F7923F, #D9540A); }
.ph-dialog { width: min(94vw, 480px); }
</style>
