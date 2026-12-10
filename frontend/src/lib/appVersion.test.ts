import { describe, expect, it } from 'vitest';
import { formatAppVersion } from './appVersion';

describe('formatAppVersion', () => {
	it('leaves release and unstamped versions alone', () => {
		expect(formatAppVersion('v0.3.1')).toBe('v0.3.1');
		expect(formatAppVersion('dev')).toBe('dev');
	});

	it('spells out a dev build from git describe', () => {
		expect(formatAppVersion('dev-v0.3.1-22-ge29c537')).toBe('dev · v0.3.1 +22 · e29c537');
		expect(formatAppVersion('dev-v0.3.1-22-ge29c537-dirty')).toBe('dev · v0.3.1 +22 · e29c537 (modified)');
		expect(formatAppVersion('dev-v0.3.1')).toBe('dev · v0.3.1');
	});

	it('handles a checkout with no tags and the release dry-run form', () => {
		expect(formatAppVersion('dev-e29c537-dirty')).toBe('dev · e29c537 (modified)');
		expect(formatAppVersion('dev-1a2b3c4')).toBe('dev · 1a2b3c4');
	});
});
