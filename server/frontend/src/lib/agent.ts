import type { AgentStatus } from './types';

// The short description for a device's agent-version status, including the
// "should-be" version when the device is behind what this controller expects.
export function agentStatusText(status?: AgentStatus, expectedVersion?: string): string {
	switch (status) {
		case 'up-to-date':
			return 'Agent is up-to-date';
		case 'update-available':
			return `Update available - latest: ${expectedVersion ?? '?'}`;
		case 'outdated':
			return `Outdated - latest: ${expectedVersion ?? '?'}`;
		case 'very-old':
			return `Very Outdated - latest: ${expectedVersion ?? '?'}`;
		default:
			return '';
	}
}
