import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { askSpy } = vi.hoisted(() => {
	// Desktop mode enables the AI Agent pane and Ask button.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return { askSpy: vi.fn() };
});

vi.mock('../lib/agentSession.svelte', () => ({
	agentSession: {
		current: { id: 'claude', label: 'Claude Code', can_continue: true, reloads_skills: true },
		ask: askSpy,
	},
}));

import { studio } from '../lib/studioState.svelte';
import { makeModel, supportDialogs } from '../lib/testing/studio';
import AgentPromptModal from './AgentPromptModal.svelte';

describe('AgentPromptModal', () => {
	let modal: Record<string, unknown>;
	const bracket = makeModel('mine/bracket', {
		name: 'Bracket',
		library_name: 'Mine',
		path: '/mine/bracket/bracket.py',
		rel_path: 'bracket/bracket.py',
	});

	beforeEach(() => {
		supportDialogs();
		askSpy.mockReset();
		studio.config = {
			...studio.config,
			libraries: [{ id: 'mine', name: 'Mine', path: '/mine' }],
		};
		studio.models = [bracket];
		studio.activeModelId = bracket.id;
		studio.activeModel = bracket;
		studio.renderParts = ['Bracket'];
		studio.selectedElement = null;
		studio.agentPrompt = null;
		modal = mount(AgentPromptModal, { target: document.body });
	});

	afterEach(async () => {
		studio.agentPrompt = null;
		studio.selectedElement = null;
		studio.activeModelId = null;
		studio.activeModel = null;
		await unmount(modal);
		document.body.innerHTML = '';
	});

	it('opens for a new model and submits to agentSession.ask', async () => {
		studio.askForNewModel('mine');
		flushSync();

		expect(document.body.textContent).toContain('A new model in Mine');
		const textarea = document.querySelector<HTMLTextAreaElement>('#agent-request-wish')!;
		textarea.value = 'A wall hook';
		textarea.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();

		expect(document.querySelector('.agent-request')!.textContent).toContain('Make a new SliderCAD model in /mine.');

		const submit = document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
		submit.click();
		await tick();
		await new Promise((resolve) => requestAnimationFrame(resolve));

		expect(askSpy).toHaveBeenCalledTimes(1);
		expect(askSpy.mock.calls[0][0]).toContain('The part: A wall hook');
		expect(askSpy.mock.calls[0][1]).toBe('mine');
	});

	it('opens for the open model, displays and clears selection, and submits to agentSession.ask', async () => {
		studio.selectedElement = {
			part: 'Bracket',
			part_id: '/Bracket/Bracket',
			kind: 'face',
			index: 4,
			geometry: 'plane',
			area: 480,
			center: [0, 12, 20],
			normal: [0, 0, 1],
		};
		studio.askAboutOpenModel();
		flushSync();

		expect(document.body.textContent).toContain('Bracket · bracket/bracket.py');
		expect(document.querySelector('.agent-selection-bar')!.textContent).toContain('Planar face · 480 mm²');
		expect(document.querySelector('.agent-request')!.textContent).toContain(
			'Selected in viewport: face #4 on "Bracket"',
		);

		const clearBtn = document.querySelector<HTMLButtonElement>('[aria-label="Clear selection"]')!;
		clearBtn.click();
		flushSync();
		expect(studio.selectedElement).toBeNull();
		expect(document.querySelector('.agent-selection-bar')).toBeNull();
		expect(document.querySelector('.agent-request')!.textContent).not.toContain('Selected in viewport:');

		const textarea = document.querySelector<HTMLTextAreaElement>('#agent-request-wish')!;
		textarea.value = 'Add M4 mounting holes';
		textarea.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();

		const submit = document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
		submit.click();
		await tick();
		await new Promise((resolve) => requestAnimationFrame(resolve));

		expect(askSpy).toHaveBeenCalledTimes(1);
		expect(askSpy.mock.calls[0][0]).toContain(
			'Edit the open SliderCAD model "Bracket" (/mine/bracket/bracket.py).',
		);
		expect(askSpy.mock.calls[0][0]).toContain('Request: Add M4 mounting holes');
		expect(askSpy.mock.calls[0][1]).toBe('mine');
	});
});
