import { describe, expect, it } from 'vitest';
import { describeAppUpdate, describeCheckTime, LATEST_RELEASE_URL, releasePageUrl } from './appUpdate';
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
	const checked_at = '2026-12-11T00:00:00Z';

	it('says nothing before a check has answered', () => {
		expect(describeAppUpdate(null)).toBeNull();
		expect(describeAppUpdate(status({ latest_version: '0.4.0', update_available: true }))).toBeNull();
	});

	it('offers a newer release', () => {
		expect(describeAppUpdate(status({ checked_at, latest_version: '0.4.0', update_available: true }))).toEqual({
			text: 'SliderCAD v0.4.0 is available',
			tone: 'warning',
		});
	});

	it('keeps offering a release the user already dismissed', () => {
		expect(
			describeAppUpdate(status({ checked_at, latest_version: '0.4.0', update_available: true, dismissed: true }))
				?.tone,
		).toBe('warning');
	});

	it('reports up to date', () => {
		expect(describeAppUpdate(status({ checked_at, latest_version: '0.3.1' }))).toEqual({
			text: 'Up to date',
			tone: 'success',
		});
	});

	it('reports a check that found no release', () => {
		expect(describeAppUpdate(status({ checked_at }))?.text).toBe('No published release found');
	});

	it('never offers an update to a development build', () => {
		expect(
			describeAppUpdate(status({ checked_at, current_version: 'dev', is_dev: true, latest_version: '0.4.0' })),
		).toEqual({ text: 'Development build · latest release is v0.4.0', tone: 'neutral' });
		expect(describeAppUpdate(status({ checked_at, current_version: 'dev', is_dev: true }))?.text).toBe(
			'Development build',
		);
	});
});

describe('describeCheckTime', () => {
	const now = new Date(2026, 11, 16, 19, 30);

	it('gives the time for a check made today', () => {
		expect(describeCheckTime(new Date(2026, 11, 16, 19, 1).toISOString(), now, 'en-US')).toBe('checked 7:01 PM');
	});

	it('adds the date for an older check', () => {
		expect(describeCheckTime(new Date(2026, 11, 12, 9, 5).toISOString(), now, 'en-US')).toBe(
			'checked Dec 12, 9:05 AM',
		);
	});
});

describe('releasePageUrl', () => {
	it('links the release a check found, else the latest', () => {
		const found = 'https://github.com/slidercad/slidercad/releases/tag/v0.6.0';
		expect(releasePageUrl(status({ update_available: true, release_url: found }))).toBe(found);
		expect(releasePageUrl(status({ update_available: false, release_url: found }))).toBe(LATEST_RELEASE_URL);
		expect(releasePageUrl(null)).toBe(LATEST_RELEASE_URL);
	});
});
