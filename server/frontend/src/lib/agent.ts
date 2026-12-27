import type { AgentStatus } from './types';

// Agent-version status text. `latestVersion` is the newest patch confirmed in
// the apk repo; unknown until first discovery, so `expectedVersion` (the
// compatibility line, e.g. "1.2") is shown as "<line>.*" meanwhile.
export function agentStatusText(status?: AgentStatus, expectedVersion?: string, latestVersion?: string): string {
	const latest = latestVersion || (expectedVersion ? `${expectedVersion}.*` : '?');
	switch (status) {
		case 'up-to-date':
			return 'Agent is up-to-date';
		case 'update-available':
			return `Update available - latest: ${latest}`;
		case 'outdated':
			return `Outdated - latest: ${latest}`;
		case 'very-old':
			return `Very Outdated - latest: ${latest}`;
		case 'unsupported':
			return 'Unsupported by controller';
		default:
			return '';
	}
}
