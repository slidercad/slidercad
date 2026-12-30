import { describe, expect, it } from 'vitest';
import { agentDetails } from './agentMeta';

describe('agentDetails', () => {
	it('joins what is known of an agent', () => {
		const program = { version: 'codex-cli 0.180.0', path: '~/.local/bin/codex' };
		expect(agentDetails(program)).toBe('codex-cli 0.180.0 · ~/.local/bin/codex');
		expect(agentDetails(program, 'Codex')).toBe('Codex · codex-cli 0.180.0 · ~/.local/bin/codex');
		expect(agentDetails({ path: '/usr/bin/codex' })).toBe('/usr/bin/codex');
		expect(agentDetails({})).toBe('');
	});
});
