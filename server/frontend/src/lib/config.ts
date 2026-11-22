// Embedded (production): the controller serves this build same-origin
// (cmd/controller's go:embed), so an empty base just means "this origin."
// Local `vite dev`: point at the dev-stack's `api` container via
// VITE_API_BASE (see dev/docker-compose.yml's `frontend` service).
export const API_BASE: string = import.meta.env.VITE_API_BASE ?? '';
