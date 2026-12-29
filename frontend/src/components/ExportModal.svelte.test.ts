import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi } from '../lib/testing/studio';
import ExportModal from './ExportModal.svelte';

const LAYOUTS = [
	{ key: 'print_flat', label: '3D print', description: 'On the bed.', arrange: true },
	{ key: 'mill_back', label: 'Mill, side 2', description: '', arrange: false },
	{ key: 'broken', label: 'Broken', description: '', arrange: true },
];
const PARTS: Record<string, string[]> = { '': ['Jaw', 'Lug'], print_flat: ['Jaw', 'Lug', 'Pin'], mill_back: ['Jaw'] };
const STEMS: Record<string, string> = { '': 'clamp_assembled', print_flat: 'clamp', mill_back: 'clamp_mill_back' };

describe('ExportModal', () => {
	let modal: Record<string, unknown> | undefined;

	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const button = (name: string, root: ParentNode = document) =>
		[...root.querySelectorAll('button')].find((each) => each.textContent?.trim() === name);
	const submit = () => document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
	const footer = () => submit().parentElement!;
	const form = () => document.querySelector<HTMLFormElement>('form')!;
	const filename = () => document.querySelector<HTMLInputElement>('#export-filename-input')!;
	const layoutSelect = () => document.querySelector<HTMLSelectElement>('#export-layout-select');
	const formatSelect = () => document.querySelector<HTMLSelectElement>('#export-format-select')!;
	const fileOutputSelect = () => document.querySelector<HTMLSelectElement>('#export-file-output-select');
	const qualitySelect = () => document.querySelector<HTMLSelectElement>('#export-quality-select');
	const partsGroup = () =>
		[...document.querySelectorAll<HTMLElement>('[role="group"]')].find((each) => {
			const id = each.getAttribute('aria-labelledby');
			return id && document.getElementById(id)?.textContent?.trim() === 'Parts';
		});
	const partCheckbox = (label: string) =>
		[...(partsGroup()?.querySelectorAll('label') ?? [])]
			.find((each) => each.textContent!.trim() === label)!
			.querySelector('input')!;
	const partNames = () => [...(partsGroup()?.querySelectorAll('label') ?? [])].map((e) => e.textContent!.trim());

	function click(el: HTMLElement) {
		el.click();
		flushSync();
	}

	function choose(select: HTMLSelectElement, value: string) {
		select.value = value;
		select.dispatchEvent(new Event('change', { bubbles: true }));
		flushSync();
	}

	function reopen() {
		studio.exportModalOpen = false;
		flushSync();
		studio.exportModalOpen = true;
		flushSync();
	}

	function typeFilename(value: string) {
		filename().value = value;
		filename().dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
	}

	/** Opens a model with those layouts, then the dialog over it. */
	async function open({ layouts = LAYOUTS, layout = '' } = {}) {
		mockApi.getModel.mockResolvedValue({ ...makeDetail(makeModel('lib/clamp'), 20), layouts });
		await studio.selectModel('lib/clamp');
		if (layout) {
			studio.selectLayout(layout);
			await vi.waitFor(() => expect(studio.rendering).toBe(false));
		}
		modal = mount(ExportModal, { target: document.body });
		studio.exportModalOpen = true;
		flushSync();
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
	}

	/** Exports, and returns the format and options the server was sent. */
	async function exportNow(result: Record<string, unknown> = { ok: true, cancelled: true }) {
		mockApi.exportModel.mockClear().mockResolvedValue(result);
		click(submit());
		await vi.waitFor(() => expect(studio.exporting).toBe(false));
		flushSync();
		const [, , format, , options] = mockApi.exportModel.mock.lastCall!;
		return { format, options };
	}

	beforeEach(() => {
		HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
			this.open = true;
		};
		HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
			this.open = false;
		};
		localStorage.clear();
		studio.hasDesktop = false;
		studio.config = { ...studio.config, export_quality: undefined };
		mockApi.renderModel.mockImplementation(async (_id, _params, _signal, _preview, layout: string) => {
			if (layout === 'broken') throw new ApiRequestError('no such side', 422, '', 'tb', 'Plain words.', 'layout');
			return { ok: true, shapes: {}, parts: PARTS[layout], export_filename: STEMS[layout] };
		});
	});

	afterEach(async () => {
		studio.exportModalOpen = false;
		if (modal) await unmount(modal);
		modal = undefined;
		studio.clearActiveModel();
		document.body.innerHTML = '';
		vi.clearAllMocks();
	});

	it('starts on the first layout when the parts on screen are assembled, and says so', async () => {
		await open();
		expect(layoutSelect()!.value).toBe('print_flat');
		expect(text()).toContain('Using "3D print" (switched from Assembled)');
		expect(text()).not.toContain('On the bed.');
		expect(filename().value).toBe('clamp');
		expect(partNames()).toEqual(['Jaw', 'Lug', 'Pin']);
		expect((await exportNow()).options).toEqual({
			quality: 'standard',
			layout: 'print_flat',
			filename: 'clamp',
		});
		// The 3D view stays as it was.
		expect(studio.activeLayout).toBe('');
	});

	it('starts on the layout on screen, with nothing to say about it', async () => {
		await open({ layout: 'mill_back' });
		expect(layoutSelect()!.value).toBe('mill_back');
		expect(text()).not.toContain('switched from');
		expect(filename().value).toBe('clamp_mill_back');
		expect(partsGroup()).toBeUndefined();
		expect(fileOutputSelect()).toBeNull();
	});

	it('takes the file name and parts of another layout, but not over a typed name', async () => {
		await open();
		choose(layoutSelect()!, '');
		await vi.waitFor(() => expect(filename().value).toBe('clamp_assembled'));
		flushSync();
		expect(text()).not.toContain('switched from');
		expect(partNames()).toEqual(['Jaw', 'Lug']);
		expect((await exportNow()).options).not.toHaveProperty('layout');

		typeFilename('mine');
		choose(layoutSelect()!, 'mill_back');
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(filename().value).toBe('mine');
		click(button('Reset')!);
		expect(filename().value).toBe('clamp_mill_back');

		// The next time it opens it has a name of its own again.
		typeFilename('mine');
		reopen();
		await vi.waitFor(() => expect(filename().value).toBe('clamp'));
	});

	it('shows the error of a layout that fails, until another is chosen', async () => {
		await open();
		choose(layoutSelect()!, 'broken');
		await vi.waitFor(() => expect(text()).toContain('no such side'));
		expect(text()).toContain('Export layout failed');
		expect(text()).toContain('Plain words.');
		expect(submit().disabled).toBe(true);
		expect(studio.modelFailure).toBeNull();
		choose(layoutSelect()!, 'print_flat');
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(text()).not.toContain('no such side');
	});

	it('ignores the answer for a layout that is no longer chosen', async () => {
		await open();
		let finish!: (build: unknown) => void;
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		choose(layoutSelect()!, 'mill_back');
		expect(submit().disabled).toBe(true);
		const signal = mockApi.renderModel.mock.lastCall![2] as AbortSignal;
		choose(layoutSelect()!, 'print_flat');
		expect(signal.aborted).toBe(true);
		finish({ ok: true, parts: ['Late'], export_filename: 'late' });
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(filename().value).toBe('clamp');
		expect(partNames()).toEqual(['Jaw', 'Lug', 'Pin']);
	});

	it('moves on when the file loses the chosen layout while the dialog is open', async () => {
		await open({ layout: 'mill_back' });
		mockApi.listModels.mockResolvedValue({ ok: true, models: [makeModel('lib/clamp')] });
		mockApi.getModel.mockResolvedValue({
			...makeDetail(makeModel('lib/clamp'), 20),
			layouts: LAYOUTS.slice(0, 1),
		});
		studio.config = { ...studio.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		await studio.handleFileChanged('');
		await vi.waitFor(() => expect(filename().value).toBe('clamp'));
		flushSync();
		expect(layoutSelect()!.value).toBe('print_flat');
	});

	it('exports only the parts that are ticked, and needs one', async () => {
		// Also for a model without layouts.
		await open({ layouts: [] });
		expect(layoutSelect()).toBeNull();
		expect(text()).toContain('2 of 2 selected');
		expect((await exportNow()).options).not.toHaveProperty('parts');

		click(partCheckbox('Jaw'));
		expect(text()).toContain('1 of 2 selected');
		expect((await exportNow()).options).toMatchObject({ parts: ['Lug'] });

		click(button('Select all')!);
		click(button('Select none')!);
		expect(text()).toContain('Select at least one part to export.');
		expect(submit().disabled).toBe(true);
		click(button('Select all')!);
		expect(submit().disabled).toBe(false);
	});

	it('exports one file per part to a folder on the desktop', async () => {
		studio.hasDesktop = true;
		await open();
		expect(submit().textContent?.trim()).toBe('Save as .3MF…');
		expect(document.querySelector('#export-filename-input')).toBeNull();
		choose(fileOutputSelect()!, 'per-part');
		expect(filename().value).toBe('clamp');
		expect(text()).toContain('_{part}.3mf');
		expect(submit().textContent?.trim()).toBe('Save to Folder…');
		const files = ['jaw', 'lug'].map((part) => ({ part, path: `/out/clamp_${part}.3mf`, size: 10 }));
		const { options } = await exportNow({ ok: true, cancelled: false, output_dir: '/out', files });
		expect(options).toMatchObject({ separate_files: true, filename: 'clamp' });
		expect(text()).toContain('Exported 2 files to /out');
		expect(text()).toContain('clamp_jaw.3mf');
		expect(text()).toContain('clamp_lug.3mf');
		expect(button('Reveal in File Manager', form())).toBeDefined();
		expect(button('Open in Slicer', form())).toBeUndefined();

		choose(fileOutputSelect()!, 'one');
		expect(document.querySelector('#export-filename-input')).toBeNull();
		await exportNow({ ok: true, cancelled: false, path: '/out/clamp.3mf', size: 2048 });
		expect(text()).toContain('clamp.3mf (2 KB)');
		expect(button('Open in Slicer', form())).toBeDefined();
	});

	it('exports one file per part as a zip from a server', async () => {
		await open();
		expect(submit().textContent?.trim()).toBe('Download .3MF');
		choose(fileOutputSelect()!, 'per-part');
		expect(text()).toContain('.zip');
		expect(submit().textContent?.trim()).toBe('Download .ZIP');
		const { options } = await exportNow({ ok: true, cancelled: false, path: 'clamp.zip', size: 4096 });
		expect(options).toMatchObject({ separate_files: true });
		expect(text()).toContain('clamp.zip (4 KB)');
		expect(button('Reveal in File Manager')).toBeUndefined();
	});

	it('leaves out what a model with one part does not need', async () => {
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {}, parts: ['Clamp'], export_filename: 'clamp' });
		await open({ layouts: [] });
		expect(layoutSelect()).toBeNull();
		expect(partsGroup()).toBeUndefined();
		expect(fileOutputSelect()).toBeNull();
		expect(formatSelect().value).toBe('3mf');
		expect(qualitySelect()!.value).toBe('standard');
	});

	it('starts on .3mf, and keeps the format and quality of each model', async () => {
		studio.config = { ...studio.config, export_quality: 'draft' };
		await open();
		expect(formatSelect().value).toBe('3mf');
		expect(qualitySelect()!.value).toBe('draft');
		expect(await exportNow()).toMatchObject({ format: '3mf', options: { quality: 'draft' } });

		choose(formatSelect(), 'stl');
		choose(qualitySelect()!, 'fine');
		expect(await exportNow()).toMatchObject({ format: 'stl', options: { quality: 'fine' } });
		// The settings keep the quality for other models.
		expect(studio.config.export_quality).toBe('draft');

		reopen();
		expect(formatSelect().value).toBe('stl');
		expect(qualitySelect()!.value).toBe('fine');

		studio.exportModalOpen = false;
		mockApi.getModel.mockResolvedValue(makeDetail(makeModel('lib/other'), 20));
		await studio.selectModel('lib/other');
		studio.exportModalOpen = true;
		flushSync();
		expect(formatSelect().value).toBe('3mf');
		expect(qualitySelect()!.value).toBe('draft');
	});

	it('starts on the format saved before each model had its own', async () => {
		localStorage.setItem('slidercad-export-format', 'step');
		await open();
		expect(formatSelect().value).toBe('step');
		// An exact solid has no mesh.
		expect(qualitySelect()).toBeNull();
		expect((await exportNow()).options).toMatchObject({ quality: 'standard' });
	});

	it('shows custom deflection inputs only when Custom quality is chosen', async () => {
		await open();
		expect(document.querySelector('#export-linear-deflection')).toBeNull();
		choose(qualitySelect()!, 'custom');
		const linear = () => document.querySelector<HTMLInputElement>('#export-linear-deflection')!;
		const type = (value: string) => {
			linear().value = value;
			linear().dispatchEvent(new Event('input', { bubbles: true }));
			linear().dispatchEvent(new Event('change', { bubbles: true }));
			flushSync();
		};
		type('0.02');
		expect((await exportNow()).options).toMatchObject({ linear_deflection: 0.02, angular_deflection: 0.1 });

		type('99');
		click(submit());
		expect(text()).toContain('Linear deflection must be between');

		reopen();
		expect(linear().value).toBe('0.02');
	});

	it('opens straight in the slicer on the desktop', async () => {
		studio.hasDesktop = true;
		mockApi.exportModel.mockResolvedValue({ ok: true, cancelled: false, path: '/out/clamp.3mf', size: 2048 });
		mockApi.openInSlicer.mockResolvedValue({ ok: true });
		await open();
		choose(layoutSelect()!, '');
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		click(partCheckbox('Jaw'));
		click(button('Open in Slicer', footer())!);
		await vi.waitFor(() => expect(text()).toContain('Opened clamp.3mf in slicer'));
		const [, , format, , options] = mockApi.exportModel.mock.lastCall!;
		expect(format).toBe('3mf');
		expect(options).toEqual({
			quality: 'standard',
			parts: ['Lug'],
			filename: 'clamp_assembled',
			layout: undefined,
			direct: true,
		});
		// Already opened in slicer, so no duplicate retry button inside the alert.
		expect(button('Open in Slicer', form())).toBeUndefined();

		choose(fileOutputSelect()!, 'per-part');
		expect(button('Open in Slicer', footer())!.disabled).toBe(true);
		expect(button('Open in Slicer', footer())!.title).toContain('needs One file');
		expect(text()).toContain('needs One file');
		choose(fileOutputSelect()!, 'one');
		expect(button('Open in Slicer', footer())!.disabled).toBe(false);
	});

	it('says when the slicer did not open, until it does', async () => {
		studio.hasDesktop = true;
		mockApi.exportModel.mockResolvedValue({ ok: true, cancelled: false, path: '/out/clamp.3mf', size: 2048 });
		mockApi.openInSlicer.mockRejectedValueOnce(new Error('no such program'));
		await open();
		click(button('Open in Slicer', footer())!);
		await vi.waitFor(() => expect(text()).toContain("Exported, but couldn't open slicer"));
		expect(text()).toContain('no such program');
		expect(text()).toContain('Set Slicer Command in Settings → General');
		expect(button('Reveal in File Manager', form())).toBeDefined();

		mockApi.openInSlicer.mockResolvedValue({ ok: true });
		click(button('Open in Slicer', form())!);
		await vi.waitFor(() => expect(text()).toContain('Opened clamp.3mf in slicer'));
		expect(text()).not.toContain('no such program');
	});

	it('has no slicer button from a server', async () => {
		await open();
		expect(button('Open in Slicer', footer())).toBeUndefined();
	});

	it('never calls an export layout just a layout, which is an arrangement of panes', async () => {
		await open();
		const labels = [...document.querySelectorAll('legend, label, button, h2, [aria-label]')].map(
			(el) => el.getAttribute('aria-label') ?? el.textContent!.trim(),
		);
		expect(labels).toContain('Export Layout');
		expect(labels).not.toContain('Layout');
	});
});
