// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Asking the browser for the server itself. A page that is open cannot show why its server is out of reach: a browser tells a
// page nothing about a certificate it does not accept (the live connection just fails), and only the browser's own page
// lets one look at a certificate and accept it. A navigation with ?direct in its address is left to the browser by the
// service worker (sw.ts), so when the server cannot be reached the browser shows its own page: its certificate warning, or
// its own "can't connect". When the server answers, the app opens and the mark is taken out of the address again.

/** The mark in the address (sw.ts knows it by the same name). */
export const DIRECT = 'direct'

/** This page's address, asked of the server itself. */
export function directUrl(l: { origin: string; pathname: string; hash: string }, now = Date.now()): string {
  return l.origin + l.pathname + '?' + DIRECT + '=' + now + l.hash
}

/** At start: an address that carries the mark loses it, so a later reload is an ordinary one. */
export function dropDirect() {
  const q = new URLSearchParams(location.search)
  if (!q.has(DIRECT)) return
  q.delete(DIRECT)
  const rest = q.toString()
  history.replaceState(history.state, '', location.pathname + (rest ? '?' + rest : '') + location.hash)
}
