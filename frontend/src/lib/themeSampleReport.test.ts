import { describe, expect, it } from 'vitest';
import { ThemeSampleReport } from './themeSampleReport.svelte';

describe('ThemeSampleReport', () => {
	it('separates failures, accepted samples and unmeasured ones', () => {
		const report = new ThemeSampleReport({ 'warning hint': 'chosen' });
		report.record('a', { label: 'body', ratio: 7, minimum: 4.5 });
		report.record('b', { label: 'link', ratio: 3, minimum: 4.5 });
		report.record('c', { label: 'warning hint', ratio: 4, minimum: 4.5 });
		report.record('d', { label: 'odd colour', ratio: null, minimum: 4.5 });

		expect(report.measured).toBe(4);
		expect(report.failures.map((s) => s.label)).toEqual(['link']);
		expect(report.acceptedBelowTarget.map((s) => s.label)).toEqual(['warning hint']);
		expect(report.unmeasured.map((s) => s.label)).toEqual(['odd colour']);
	});

	it('forgets a sample so a later measurement replaces it', () => {
		const report = new ThemeSampleReport();
		report.record('a', { label: 'link', ratio: 3, minimum: 4.5 });
		report.forget('a');
		report.record('a', { label: 'link', ratio: 6, minimum: 4.5 });
		expect(report.failures).toEqual([]);
		expect(report.measured).toBe(1);
	});

	it('keeps the latest list of missing theme variables', () => {
		const report = new ThemeSampleReport();
		expect(report.missingVars).toEqual([]);
		report.setMissingVars(['--color-primary']);
		expect(report.missingVars).toEqual(['--color-primary']);
		report.setMissingVars([]);
		expect(report.missingVars).toEqual([]);
	});
});
