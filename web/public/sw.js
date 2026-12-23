"use strict";
// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
// The service worker (TypeScript; public/sw.js is compiled from it by `npm run emit`). Minimal: cache the app shell so the installed PWA starts offline; the cloud itself needs the network.
const sw = self; // a script, not a module: tsconfig.sw.json gives it the worker's types only
const CACHE = 'phecloud-shell-v1';
sw.addEventListener('install', () => { sw.skipWaiting(); });
sw.addEventListener('activate', (e) => { e.waitUntil(sw.clients.claim()); });
sw.addEventListener('fetch', (e) => {
    const u = new URL(e.request.url);
    if (e.request.method !== 'GET' || u.pathname.endsWith('/ws'))
        return;
    // The app asks the browser for the server itself (direct.ts, "Try again" when the server is out of reach): left to the browser,
    // which then shows its own page when the server does not answer, such as its certificate warning. Answered from here, a
    // navigation that fails ends in this worker's own failure instead: seen in Chromium, where a reload after the server's
    // certificate had changed gave net::ERR_FAILED and not the certificate error.
    if (e.request.mode === 'navigate' && u.searchParams.has('direct'))
        return;
    e.respondWith(fetch(e.request).then((r) => {
        const copy = r.clone();
        caches.open(CACHE).then((c) => c.put(e.request, copy)).catch(() => { });
        return r;
    }).catch(async () => (await caches.match(e.request)) || Response.error()) // offline and not kept: a network error, as without us
    );
});
