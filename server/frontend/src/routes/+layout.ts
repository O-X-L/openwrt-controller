// Pure client-rendered SPA - matches adapter-static's `fallback:
// 'index.html'` in svelte.config.js (dynamic routes like /devices/[id]
// can't be prerendered without knowing every id up front, so this relies
// on the fallback-to-index.html + client-side routing path, not
// prerendering). No SvelteKit `load` functions fetch API data anywhere in
// this app; every page fetches its own data in an onMount, via
// src/lib/api.ts.
export const ssr = false;
