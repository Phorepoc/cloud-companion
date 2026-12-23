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
    // which then shows its own page when the server does not answer. That page is the only place where a certificate the browser
    // does not accept can be looked at and accepted; the saved copy would open instead and hide it.
    if (e.request.mode === 'navigate' && u.searchParams.has('direct'))
        return;
    e.respondWith(fetch(e.request).then((r) => {
        const copy = r.clone();
        caches.open(CACHE).then((c) => c.put(e.request, copy)).catch(() => { });
        return r;
    }).catch(async () => (await caches.match(e.request)) || Response.error()) // offline and not kept: a network error, as without us
    );
});
