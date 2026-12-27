// Failed task's stored events (agent MQTT responses) -> human-readable "what
// failed" plus the command output.

export const FAILED_STATUSES = ['failed', 'failed_rolled_back', 'timed_out'];

export function isFailedStatus(status: string): boolean {
	return FAILED_STATUSES.includes(status);
}

export interface FailureSection {
	title: string;
	lines: string[];
}

export interface FailureInfo {
	headline: string;
	sections: FailureSection[];
}

type AgentEvent = Record<string, unknown>;

function parseEvents(raw: string): AgentEvent[] {
	try {
		const parsed: unknown = JSON.parse(raw);
		return Array.isArray(parsed) ? parsed.filter((e): e is AgentEvent => typeof e === 'object' && e !== null) : [];
	} catch {
		return [];
	}
}

// The agent omits empty lists (an empty Lua table would encode as an object).
function strings(v: unknown): string[] {
	return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
}

function section(title: string, lines: string[]): FailureSection[] {
	const shown = lines.map((l) => l.trimEnd()).filter((l) => l !== '');
	return shown.length > 0 ? [{ title, lines: shown }] : [];
}

// Config-update result: the "start" warning (non-blocking pre-check failure)
// plus the "end" event's changed files and apply/verify/rollback output.
// Shared by describeFailure and describeConfigDetails.
function configSections(start: AgentEvent | undefined, end: AgentEvent | undefined): FailureSection[] {
	const out: FailureSection[] = [];
	if (start && typeof start.error === 'string' && start.error !== '') {
		out.push({ title: 'Warning', lines: [start.error] });
	}
	if (end) {
		out.push(
			...section('Files changed', strings(end.changed)),
			...section('Apply commands & output', strings(end.result_apply)),
			...section('Verify commands & output', strings(end.result_verify)),
			...section('Rollback commands & output', strings(end.result_rollback))
		);
	}
	return out;
}

/**
 * What went wrong with a failed task, or null for one that did not fail.
 * The failed step follows from which outputs exist: verify only runs after a
 * successful apply, so verify output means verify failed.
 */
export function describeFailure(task: { status: string; kind: string; events: string }): FailureInfo | null {
	if (!isFailedStatus(task.status)) return null;

	const events = parseEvents(task.events);
	const end = [...events].reverse().find((e) => e.event === 'end' || e.trigger === 'end');

	if (task.status === 'timed_out') {
		const last = events.length > 0 ? events[events.length - 1] : undefined;
		const step = last && (last.event ?? last.trigger);
		return {
			headline: step
				? `The device stopped reporting after "${step}" and never finished.`
				: 'The device never reported back.',
			sections: []
		};
	}

	if (task.kind === 'config') {
		if (!end) {
			return { headline: 'The update failed before the device reported anything (it may not have been delivered).', sections: [] };
		}
		if (typeof end.error === 'string' && end.error !== '') {
			return { headline: `The device rejected the update: ${end.error}`, sections: [] };
		}

		const applyOut = strings(end.result_apply);
		const verifyOut = strings(end.result_verify);
		const step = verifyOut.length > 0 ? 'Verification' : 'Applying the config';
		const outcome =
			end.rollback_success === true
				? 'the previous config was restored.'
				: 'the rollback failed too - the device may be in an inconsistent state.';
		return {
			headline: `${step} failed - ${outcome}`,
			sections: configSections(events.find((e) => e.event === 'start'), end)
		};
	}

	if (task.kind === 'system_upgrade') {
		const last = [...events].reverse().find((e) => e.event === 'apply' || e.event === 'end');
		if (last && typeof last.error === 'string' && last.error !== '') {
			return { headline: `The device refused the upgrade: ${last.error}`, sections: upgradeSections(events) };
		}
		return { headline: 'The upgrade failed.', sections: upgradeSections(events) };
	}

	// A generic task: a non-zero exit code, the command's output attached.
	if (end && typeof end.rc === 'number') {
		return {
			headline: `The command exited with code ${end.rc}.`,
			sections: section('Output', typeof end.result === 'string' ? [end.result] : [])
		};
	}
	return { headline: 'The task failed.', sections: [] };
}

// system_upgrade progress: pre-flight, checksum verify, sysupgrade -T compat
// verdict, plus any refusal on the final "apply". Shared by describeFailure
// and describeUpgradeDetails.
function upgradeSections(events: AgentEvent[]): FailureSection[] {
	const out: FailureSection[] = [];
	const find = (name: string) => events.find((e) => e.event === name);

	const preflight = find('preflight');
	if (preflight && typeof preflight.result === 'string' && preflight.result !== '') {
		out.push(...section('Pre-flight', [preflight.result]));
	}
	const verify = find('verify');
	if (verify && typeof verify.result === 'string' && verify.result !== '') {
		out.push(...section('Verify', [verify.result]));
	}
	const compat = find('compat');
	if (compat && typeof compat.result === 'string' && compat.result !== '') {
		out.push(...section('Compatibility check (sysupgrade -T)', [compat.result]));
	}
	const last = [...events].reverse().find((e) => e.event === 'apply' || e.event === 'end');
	if (last && typeof last.error === 'string' && last.error !== '') {
		out.push(...section('Error', [last.error]));
	}
	return out;
}

/** system_upgrade task details (pre-flight/verify/compat + refusal), any status; empty otherwise. */
export function describeUpgradeDetails(task: { kind: string; events: string }): FailureSection[] {
	if (task.kind !== 'system_upgrade') return [];
	return upgradeSections(parseEvents(task.events));
}

/**
 * A successful config task's details - changed files and apply/verify output
 * (same sections as describeFailure, minus the headline). Empty otherwise, e.g.
 * an update where nothing changed.
 */
export function describeConfigDetails(task: { kind: string; events: string }): FailureSection[] {
	if (task.kind !== 'config') return [];
	const events = parseEvents(task.events);
	const start = events.find((e) => e.event === 'start');
	const end = [...events].reverse().find((e) => e.event === 'end');
	return configSections(start, end);
}
