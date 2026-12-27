import type { FirmwareStatus } from './types';

// Firmware status text, with the "should-be" version when behind the latest stable.
export function firmwareStatusText(status?: FirmwareStatus, latestStable?: string): string {
	switch (status) {
		case 'up-to-date':
			return 'Firmware is up-to-date';
		case 'update-available':
			return `Update available - latest stable: ${latestStable ?? '?'}`;
		case 'outdated':
			return `Outdated - latest stable: ${latestStable ?? '?'}`;
		case 'very-old':
			return `Very Outdated - latest stable: ${latestStable ?? '?'}`;
		default:
			return '';
	}
}
