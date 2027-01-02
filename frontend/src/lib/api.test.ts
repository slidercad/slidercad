import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	ApiRequestError,
	changeVariable,
	dismissSkillUpdate,
	getSkillsStatus,
	getVariables,
	initLibraryContext,
	installSkillCustom,
	installSkills,
	removeSkillCustom,
	skillDownloadUrl,
	cancelRender,
	cancelSetupTask,
	exportModel,
	getModel,
	openInEditor,
	openInSlicer,
	renderModel,
	revealFile,
	scaffoldModel,
	subscribeEvents,
	updateModelDefaults,
	windowClose,
	windowMinimize,
	windowToggleMaximize,
} from './api';

describe('api client', () => {
	const originalFetch = globalThis.fetch;
	const originalEventSource = globalThis.EventSource;

	beforeEach(() => {
		vi.useFakeTimers();
	});

	afterEach(() => {
		vi.useRealTimers();
		vi.restoreAllMocks();
		globalThis.fetch = originalFetch;
		globalThis.EventSource = originalEventSource;
	});

	it('sends Content-Type: application/json and body "{}" on empty POST requests', async () => {
		const fetchMock = vi.fn(async () => new Response('', { status: 204 }));
		globalThis.fetch = fetchMock as unknown as typeof fetch;

		await cancelSetupTask();
		await windowMinimize();
		await windowToggleMaximize();
		await windowClose();
		await cancelRender();

		expect(fetchMock).toHaveBeenCalledTimes(5);
		for (const call of fetchMock.mock.calls as unknown as Array<[string, RequestInit]>) {
			const [_url, init] = call;
			expect(init.method).toBe('POST');
			expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
			expect(init.body).toBe('{}');
		}
	});

	it('routes windowMinimize and windowClose via fetchJSON and propagates ApiRequestError code, traceback & output', async () => {
		globalThis.fetch = vi.fn(
			async () =>
				new Response(
					JSON.stringify({
						ok: false,
						error: 'Build exploded',
						code: 'BUILD_ERR',
						traceback: 'Traceback (most recent call last)...',
						output: 'debug line\n',
					}),
					{ status: 500 },
				),
		) as unknown as typeof fetch;

		let caught: unknown;
		try {
			await windowMinimize();
		} catch (err) {
			caught = err;
		}
		expect(caught).toBeInstanceOf(ApiRequestError);
		expect((caught as ApiRequestError).status).toBe(500);
		expect((caught as ApiRequestError).code).toBe('BUILD_ERR');
		expect((caught as ApiRequestError).traceback).toBe('Traceback (most recent call last)...');
		expect((caught as ApiRequestError).output).toBe('debug line\n');
	});

	it('URL-encodes canonical modelIDs cleanly and supports desktop/scaffold endpoints', async () => {
		const fetchMock = vi.fn(async () => new Response(JSON.stringify({ ok: true }), { status: 200 }));
		globalThis.fetch = fetchMock as unknown as typeof fetch;

		await getModel('code-cad/enclosures/lid');
		expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe('/api/models/code-cad%2Fenclosures%2Flid');

		await scaffoldModel({ mode: 'demo' });
		await openInEditor('/tmp/a.py');
		await revealFile('/tmp/a.stl');
		await openInSlicer('/tmp/a.stl');
		await updateModelDefaults('code-cad/enclosures/lid', {
			params: { w: 10 },
			component_presets: { pull_tab: 'heavy_duty' },
			dry_run: true,
		});
		expect((fetchMock.mock.calls[1] as unknown as [string])[0]).toBe('/api/models/scaffold');
		expect((fetchMock.mock.calls[2] as unknown as [string])[0]).toBe('/api/desktop/open-editor');
		expect((fetchMock.mock.calls[3] as unknown as [string])[0]).toBe('/api/desktop/reveal-file');
		expect((fetchMock.mock.calls[4] as unknown as [string])[0]).toBe('/api/desktop/open-slicer');
		expect((fetchMock.mock.calls[5] as unknown as [string])[0]).toBe(
			'/api/models/code-cad%2Fenclosures%2Flid/update-defaults',
		);
	});

	it('browser exportModel delays URL.revokeObjectURL and parses JSON error envelopes', async () => {
		const createObjectURL = vi.fn(() => 'blob:mock-url');
		const revokeObjectURL = vi.fn();
		vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL });

		const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

		globalThis.fetch = vi.fn(
			async () =>
				new Response(new Blob(['solid mesh']), {
					status: 200,
					headers: { 'Content-Disposition': 'attachment; filename="box_10mm.stl"' },
				}),
		) as unknown as typeof fetch;

		const okRes = await exportModel('lib/box', { w: 10 }, 'stl', false, {
			quality: 'fine',
			filename: 'box_10mm',
		});
		expect(okRes).toEqual({ ok: true, cancelled: false, path: 'box_10mm.stl', size: 10 });
		expect(clickSpy).toHaveBeenCalledTimes(1);
		expect(revokeObjectURL).not.toHaveBeenCalled();

		vi.advanceTimersByTime(60_000);
		expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock-url');

		globalThis.fetch = vi.fn(
			async () =>
				new Response(
					JSON.stringify({ ok: false, error: 'Invalid deflection', code: 'BAD_INPUT', traceback: 'tb' }),
					{ status: 400 },
				),
		) as unknown as typeof fetch;

		const errRes = await exportModel('lib/box', { w: 10 }, 'stl', false);
		expect(errRes).toEqual({
			ok: false,
			error: 'Invalid deflection',
			code: 'BAD_INPUT',
			traceback: 'tb',
		});

		// One file per part is a zip, also when the answer does not name it.
		globalThis.fetch = vi.fn(async () => new Response(new Blob(['PK']))) as unknown as typeof fetch;
		const zipped = await exportModel('lib/box', {}, 'stl', false, { filename: 'box', separate_files: true });
		expect(zipped).toMatchObject({ ok: true, path: 'box.zip' });

		globalThis.fetch = vi.fn(
			async () => new Response(new Blob(['solid']), { headers: { 'X-SliderCAD-View-Outdated': '1' } }),
		) as unknown as typeof fetch;
		expect(await exportModel('lib/box', {}, 'stl', false)).toMatchObject({ ok: true, view_outdated: true });
	});

	it('subscribeEvents reports a reconnection once, after a disconnect and retry', () => {
		const instances: FakeEventSource[] = [];
		class FakeEventSource {
			listeners = new Map<string, Array<(evt: Event) => void>>();
			onopen: (() => void) | null = null;
			onerror: (() => void) | null = null;
			closed = false;
			constructor(public url: string) {
				instances.push(this);
			}
			addEventListener(name: string, fn: (evt: Event) => void) {
				const list = this.listeners.get(name) ?? [];
				list.push(fn);
				this.listeners.set(name, list);
			}
			emit(name: string, data: unknown) {
				const evt = { data: JSON.stringify(data) } as MessageEvent;
				for (const fn of this.listeners.get(name) ?? []) {
					fn(evt);
				}
			}
			close() {
				this.closed = true;
			}
		}

		globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;

		const onReconnect = vi.fn();
		const onFileChanged = vi.fn();
		const onVariablesChanged = vi.fn();

		const unsub = subscribeEvents({
			onFileChanged,
			onPresetsChanged: vi.fn(),
			onVariablesChanged,
			onWorkerError: vi.fn(),
			onReadOnlyLibraryChanged: vi.fn(),
			onReadmeChanged: vi.fn(),
			onFoldersChanged: vi.fn(),
			onSetupProgress: vi.fn(),
			onSetupLog: vi.fn(),
			onReconnect,
		});

		expect(instances).toHaveLength(1);
		instances[0].onopen?.();
		instances[0].emit('connected', {});
		expect(onReconnect).not.toHaveBeenCalled();

		instances[0].emit('file-changed', { path: '/lib/box.py' });
		expect(onFileChanged).toHaveBeenCalledWith('/lib/box.py');

		instances[0].emit('variables-changed', { path: '/cfg/variables.json' });
		expect(onVariablesChanged).toHaveBeenCalledWith('/cfg/variables.json');

		// Simulate drop & reconnect
		instances[0].onerror?.();
		expect(instances[0].closed).toBe(true);
		vi.advanceTimersByTime(3000);
		expect(instances).toHaveLength(2);
		instances[1].onopen?.();
		instances[1].emit('connected', {});
		expect(onReconnect).toHaveBeenCalledTimes(1);

		unsub();
		expect(instances[1].closed).toBe(true);
	});
});

describe('agent skill & library context api', () => {
	const originalFetch = globalThis.fetch;

	afterEach(() => {
		vi.restoreAllMocks();
		globalThis.fetch = originalFetch;
	});

	function jsonMock(payload: unknown, status = 200) {
		const mock = vi.fn(async () => new Response(JSON.stringify(payload), { status }));
		globalThis.fetch = mock as unknown as typeof fetch;
		return mock;
	}

	it('GETs skills status without a body', async () => {
		const mock = jsonMock({ targets: [], has_updates: true });
		const res = await getSkillsStatus();
		expect(res.has_updates).toBe(true);
		const [url, init] = mock.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/skills/status');
		expect((init?.method ?? 'GET').toUpperCase()).toBe('GET');
	});

	it('sends target_ids with the replace and backup choices when installing', async () => {
		const mock = jsonMock({ ok: true, results: [], status: {} });
		await installSkills(['claude', 'cursor'], { replaceIds: ['cursor'] });
		const [url, init] = mock.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/skills/install');
		expect(JSON.parse(init.body as string)).toEqual({
			target_ids: ['claude', 'cursor'],
			replace_ids: ['cursor'],
			backup_ids: [],
		});
	});

	it('never sends a path for custom installs', async () => {
		const mock = jsonMock({ ok: true, cancelled: true });
		await installSkillCustom();
		const [url, init] = mock.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/skills/install-custom');
		expect(JSON.parse(init.body as string)).toEqual({});
	});

	it('POSTs target_id only when removing a tracked custom skill folder', async () => {
		const mock = jsonMock({ ok: true, status: { targets: [] } });
		await removeSkillCustom('custom:abc123');
		const [url, init] = mock.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/skills/custom/remove');
		expect(init.method).toBe('POST');
		expect(JSON.parse(init.body as string)).toEqual({ target_id: 'custom:abc123' });
	});

	it('propagates an all-or-nothing install failure as ApiRequestError', async () => {
		jsonMock({ ok: false, error: 'refusing to write through symlink', code: 'symlink_not_allowed' }, 409);
		let caught: unknown;
		try {
			await installSkills(['claude']);
		} catch (err) {
			caught = err;
		}
		expect(caught).toBeInstanceOf(ApiRequestError);
		expect((caught as ApiRequestError).status).toBe(409);
		expect((caught as ApiRequestError).code).toBe('symlink_not_allowed');
	});

	it('POSTs dismiss-update', async () => {
		const dismissMock = jsonMock({ ok: true, status: { has_updates: false } });
		await dismissSkillUpdate();
		expect((dismissMock.mock.calls[0] as unknown as [string, RequestInit])[0]).toBe('/api/skills/dismiss-update');
	});

	it('exposes the server-mode download URL', () => {
		expect(skillDownloadUrl()).toBe('/api/skills/download');
	});

	it('sends library_ids when adding context to libraries', async () => {
		const mock = jsonMock({ ok: true, results: [] });
		await initLibraryContext(['lib-a', 'lib-b']);
		expect(JSON.parse((mock.mock.calls[0] as unknown as [string, RequestInit])[1].body as string)).toEqual({
			library_ids: ['lib-a', 'lib-b'],
		});
	});

	it('sends include_preview: false only when explicitly disabled in renderModel', async () => {
		const mockDefault = jsonMock({ ok: true });
		await renderModel('lib/lug', { width: 10 });
		expect(JSON.parse((mockDefault.mock.calls[0] as unknown as [string, RequestInit])[1].body as string)).toEqual({
			params: { width: 10 },
		});

		const mockOff = jsonMock({ ok: true });
		await renderModel('lib/lug', { width: 10 }, { preview: false });
		expect(JSON.parse((mockOff.mock.calls[0] as unknown as [string, RequestInit])[1].body as string)).toEqual({
			params: { width: 10 },
			include_preview: false,
		});
	});

	it('names an export layout in renderModel, and says when it is what failed with its printed output', async () => {
		const mock = jsonMock({ ok: false, error: 'no such side', stage: 'layout', output: 'trying side 2\n' }, 422);
		const failed = renderModel('lib/clamp', {}, { preview: false, layout: 'mill_back' });
		await expect(failed).rejects.toMatchObject({
			message: 'no such side',
			status: 422,
			stage: 'layout',
			output: 'trying side 2\n',
		});
		const [, init] = mock.mock.calls[0] as unknown as [string, RequestInit];
		expect(JSON.parse(init.body as string)).toEqual({ params: {}, include_preview: false, layout: 'mill_back' });
	});

	it('calls the variables CRUD endpoints with expected methods and bodies', async () => {
		const mock = jsonMock({ ok: true, variables: [] });
		await getVariables();
		const target = { name: 'magnet_gap', scope: 'user_library', library_id: 'lib' };
		await changeVariable({ ...target, action: 'create', value: 0.15, unit: 'mm', description: 'Press fit' });
		await changeVariable({ ...target, action: 'update', value: 0.2, unit: 'mm' });
		await changeVariable({ ...target, action: 'rename', new_name: 'magnet_clearance' });
		await changeVariable({ ...target, action: 'delete', scope: 'library' }, { expected_plan: 'p' });
		await changeVariable({ ...target, action: 'promote' }, { dry_run: true });
		const calls = mock.mock.calls as unknown as [string, RequestInit][];
		expect(calls.map(([url, init]) => [url, init.method])).toEqual([
			['/api/variables', 'GET'],
			['/api/variables', 'POST'],
			['/api/variables/magnet_gap', 'PUT'],
			['/api/variables/magnet_gap', 'PATCH'],
			['/api/variables/magnet_gap?scope=library&library_id=lib&expected_plan=p', 'DELETE'],
			['/api/variables/magnet_gap/promote', 'POST'],
		]);
		expect(calls[4][1].body).toBeUndefined();
		const payload = (i: number) => JSON.parse(calls[i][1].body as string);
		expect(payload(1)).toEqual({ ...target, value: 0.15, unit: 'mm', description: 'Press fit' });
		expect(payload(3)).toEqual({ scope: 'user_library', library_id: 'lib', new_name: 'magnet_clearance' });
		expect(payload(5)).toEqual({ scope: 'user_library', library_id: 'lib', dry_run: true });
	});
	it('returns replacement plans but still throws ordinary conflicts', async () => {
		const edit = { action: 'delete' as const, name: 'gap', scope: 'library', library_id: 'shop' };
		jsonMock({ plan: 'new', problems: [] }, 409);
		await expect(changeVariable(edit, { expected_plan: 'old' })).resolves.toMatchObject({ plan: 'new' });
		jsonMock({ error: 'Duplicate' }, 409);
		await expect(changeVariable(edit)).rejects.toThrow('Duplicate');
	});
});
