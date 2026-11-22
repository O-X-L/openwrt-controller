import type { FirmwareStatus } from './types';

// The short description for a device's firmware status, including the
// "should-be" version when the device is behind the latest stable release.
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
