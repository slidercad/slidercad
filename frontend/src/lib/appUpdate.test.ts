import { describe, expect, it } from 'vitest';
import { describeAppUpdate } from './appUpdate';
import type { AppUpdateStatus } from './types';

function status(overrides: Partial<AppUpdateStatus>): AppUpdateStatus {
	return {
		current_version: 'v0.3.1',
		latest_version: '',
		update_available: false,
		is_dev: false,
		dismissed: false,
		...overrides,
	};
}

describe('describeAppUpdate', () => {
	it('says nothing is known before any check', () => {
		expect(describeAppUpdate(null)).toEqual({ text: 'Not checked yet', available: false });
		expect(describeAppUpdate(status({}))).toEqual({ text: 'Not checked yet', available: false });
	});

	it('offers a newer release', () => {
		expect(describeAppUpdate(status({ latest_version: '0.4.0', update_available: true }))).toEqual({
			text: 'SliderCAD v0.4.0 is available',
			available: true,
		});
	});

	it('keeps offering a release the user already dismissed', () => {
		expect(
			describeAppUpdate(status({ latest_version: '0.4.0', update_available: true, dismissed: true })).available,
		).toBe(true);
	});

	it('reports up to date', () => {
		expect(describeAppUpdate(status({ latest_version: '0.3.1' })).text).toBe('Up to date');
	});

	it('reports a check that found no release', () => {
		expect(describeAppUpdate(status({ checked_at: '2026-12-11T00:00:00Z' })).text).toBe(
			'No published release found',
		);
	});

	it('never offers an update to a development build', () => {
		expect(describeAppUpdate(status({ current_version: 'dev', is_dev: true, latest_version: '0.4.0' }))).toEqual({
			text: 'Development build · latest release is v0.4.0',
			available: false,
		});
		expect(describeAppUpdate(status({ current_version: 'dev', is_dev: true })).text).toBe('Development build');
	});
});
