'use strict';

// The local server owns live data, so pages and API calls always go to the
// network. Only the manifest and the icons are cached for the install prompt
// and for a fast standalone window start.
// Bump the suffix whenever the cached icons or the manifest change; the
// activate handler deletes every older cache, so an installed PWA updates.
const CACHE = 'maillens-pwa-v2';
const PRECACHE = [
  '/manifest.webmanifest',
  '/assets/icon-192.png',
  '/assets/icon-512.png',
  '/assets/icon-maskable-512.png'
];

self.addEventListener('install', function (event) {
  event.waitUntil((async function () {
    const cache = await caches.open(CACHE);
    await cache.addAll(PRECACHE);
    await self.skipWaiting();
  })());
});

self.addEventListener('activate', function (event) {
  event.waitUntil((async function () {
    const keys = await caches.keys();
    await Promise.all(keys.filter(function (key) {
      return key !== CACHE;
    }).map(function (key) {
      return caches.delete(key);
    }));
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', function (event) {
  const request = event.request;
  if (request.method !== 'GET') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (request.mode === 'navigate' || url.pathname.startsWith('/api/')) return;
  if (!url.pathname.startsWith('/assets/') && url.pathname !== '/manifest.webmanifest') return;

  event.respondWith((async function () {
    const cached = await caches.match(request);
    if (cached) return cached;
    const response = await fetch(request);
    if (response.ok) {
      const cache = await caches.open(CACHE);
      cache.put(request, response.clone());
    }
    return response;
  })());
});
