import { describe, expect, it } from 'vitest';
import { cliStatusHint } from './cliCommand';
import type { CliStatus } from './types';

const base: CliStatus = {
	command: 'slidercad-cli',
	path: '/opt/slidercad/slidercad-cli',
	on_path: false,
	can_install: false,
};

describe('cliStatusHint', () => {
	it('says when the build has no launcher', () => {
		expect(cliStatusHint({ ...base, path: '' }, 'linux')).toMatch(/does not include slidercad-cli/);
	});

	it('says the command works by name once it is on PATH', () => {
		expect(cliStatusHint({ ...base, on_path: true }, 'windows')).toBe('Run slidercad-cli from any terminal.');
	});

	it('offers the macOS install and warns about the password prompt', () => {
		expect(cliStatusHint({ ...base, can_install: true }, 'darwin')).toMatch(/administrator password/);
	});

	it('tells Windows users a new terminal picks up the installer PATH change', () => {
		expect(cliStatusHint(base, 'windows')).toMatch(/new terminal/);
	});

	it('falls back to the full path elsewhere', () => {
		expect(cliStatusHint(base, 'linux')).toMatch(/full path/);
	});
});
