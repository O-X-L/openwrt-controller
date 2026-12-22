import type { AgentStatus } from './types';

// The short description for a device's agent-version status. `expectedVersion`
// is the controller-agent *compatibility line* (major.minor, e.g. "1.2"), so it
// is shown as "<line>.*" - the controller expects any patch release on that
// line, not one exact version.
export function agentStatusText(status?: AgentStatus, expectedVersion?: string): string {
	const expected = expectedVersion ? `${expectedVersion}.*` : '?';
	switch (status) {
		case 'up-to-date':
			return 'Agent is up-to-date';
		case 'update-available':
			return `Update available - latest: ${expected}`;
		case 'outdated':
			return `Outdated - latest: ${expected}`;
		case 'very-old':
			return `Very Outdated - latest: ${expected}`;
		default:
			return '';
	}
}
