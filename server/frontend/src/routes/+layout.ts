// Pure client-rendered SPA (ssr = false) - matches adapter-static's
// `fallback: 'index.html'` in svelte.config.js, since dynamic routes like
// /devices/[id] can't be prerendered. No `load` functions fetch data; each
// page fetches in onMount via src/lib/api.ts.
export const ssr = false;
