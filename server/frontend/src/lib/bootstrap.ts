import type { BootstrapStatus } from './types';

// Core (controller-agent-bootstrap) version status text. `latestVersion` is the
// newest version the discovery job confirmed in the apk repo; unknown until
// first discovery, so a placeholder is shown meanwhile.
export function bootstrapStatusText(status?: BootstrapStatus, latestVersion?: string): string {
	const latest = latestVersion || '?';
	switch (status) {
		case 'up-to-date':
			return 'Core is up-to-date';
		case 'update-available':
			return `Update available - latest: ${latest}`;
		default:
			return '';
	}
}
