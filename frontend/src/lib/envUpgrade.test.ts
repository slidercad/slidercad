import { describe, expect, it } from 'vitest';
import { formatUpgradeSummary } from './envUpgrade';

describe('formatUpgradeSummary', () => {
	it('pairs the old and new version of a package', () => {
		expect(formatUpgradeSummary(['- build123d==0.13.0', '+ build123d==0.14.0'])).toEqual([
			'build123d 0.13.0 → 0.14.0',
		]);
	});

	it('marks packages that are only added or only removed', () => {
		expect(formatUpgradeSummary(['+ cadquery-ocp==7.9.0', '- legacy==1.0'])).toEqual([
			'cadquery-ocp 7.9.0 (new)',
			'legacy 1.0 (removed)',
		]);
	});

	it('keeps lines in another shape and drops blanks', () => {
		expect(formatUpgradeSummary(['+ zzpkg @ file:///x/pkg', '', '+ six==1.17.0'])).toEqual([
			'six 1.17.0 (new)',
			'+ zzpkg @ file:///x/pkg',
		]);
	});

	it('is empty when nothing changes', () => {
		expect(formatUpgradeSummary([])).toEqual([]);
	});
});
