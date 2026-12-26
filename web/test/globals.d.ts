// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// What the web app exposes to the browser tests on `window` (src/cloud.ts, src/pages/BrowserPage.vue, src/android/stream.ts).
// The protocol shapes come from src/proto.ts (the app's own types).

import type { DeviceInfo, Dialog, Focus, HubRequest, Layer, PageInfo, Region, SessionInfo, TabInfo } from '../src/proto.ts'

// the app's `state` (AppState in src/cloud.ts; repeated here because cloud.ts needs Vue, which the test container does not have)
interface PheState {
  status: 'offline' | 'connecting' | 'online'
  error: string
  dev: string
  page: PageInfo
  layers: Layer[]
  regions: Region[]
  focus: Focus
  loading: boolean
  dialogs: Dialog[]
  downloadNote: string
  deviceList: DeviceInfo[]
  tabs: TabInfo[]
  activeView: number
  sessions: SessionInfo[]
  features: string[]
  settings: { q: number; gray: boolean }
  viewport: { w: number; h: number; phone: boolean }
}

interface PheHook {
  state: PheState
  /** what this device may do: `mine` in src/access.ts */
  mine: { known: boolean; manage: boolean; access: Record<string, string> }
  api: { open(url: string): void; viewport(w: number, h: number): void }
  forget(): Promise<void>
  // hub and API calls signed with this device's key; the answer is the server's JSON
  hubCall(msg: HubRequest): Promise<any>
  apiCall(method: string, path: string, body?: unknown): Promise<any>
  // the Browser page, while it is open
  renderer: { view: { scrollY: number; panX: number; zoom: number } }
  regionClientPos(q: string | null, kind?: string): { x: number; y: number; scrollY: number; zoom: number } | null
}

declare global {
  interface Window {
    __phe: PheHook
    // the Android phone's clipboard, as last sent by the bridge
    __clip?: string
  }

  // the Android bridge's standalone page (deploy/android): its audio state, read by test/android.ts
  interface Window {
    __audioMsg?: string
    __audioFrames?: number
  }

  // the shape audit's helpers, put on the page by test/shapes.ts
  interface Window {
    __ALLOWED: string[]
    __CARD: number
    __one(el: HTMLElement): { name: string; kind: string; why: string; w: number; h: number } | null
  }
}
