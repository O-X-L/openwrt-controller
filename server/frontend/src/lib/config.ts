// Production: served same-origin (go:embed), so an empty base = this origin.
// `vite dev`: set VITE_API_BASE to the dev-stack's `api` container.
export const API_BASE: string = import.meta.env.VITE_API_BASE ?? '';
