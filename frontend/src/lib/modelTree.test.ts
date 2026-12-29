import { describe, expect, it } from 'vitest';
import {
	buildModelTree,
	collectFolderKeys,
	collectPresetModelNodes,
	externalComponentLibraries,
	filterModelsByQueryAndRole,
	treeContainsModel,
	type TreeFilter,
	type TreeFolderNode,
	type TreeModelNode,
	type TreeNode,
} from './modelTree';
import { makeHelper } from './testing/studio';
import type { FolderOtherFiles, Library, ModelInfo } from './types';

function makeModel(overrides: Partial<ModelInfo> & { id: string; name: string }): ModelInfo {
	const [libId, ...rest] = overrides.id.split('/');
	const localId = rest.join('/') || overrides.id;
	const folders = overrides.folders ?? [];
	return {
		local_id: localId,
		library_id: libId || 'lib1',
		library_name: 'Lib One',
		role: 'model',
		folders,
		folder_labels: folders.map((f) => f.charAt(0).toUpperCase() + f.slice(1)),
		path: `/tmp/${localId}.py`,
		rel_path: `${localId}.py`,
		description: '',
		params_class: 'Params',
		entrypoint: 'create',
		dir: '/tmp',
		...overrides,
	};
}

function asFolder(node: TreeNode | undefined): TreeFolderNode {
	if (node?.kind !== 'folder') throw new Error('expected a folder node');
	return node;
}

/** Nested `[label, children]` view of a tree, for whole-shape assertions. */
type Shape = string | [string, Shape[]];

function shape(nodes: TreeNode[]): Shape[] {
	return nodes.map((n) => {
		if (n.kind === 'folder') return [n.label, shape(n.children)];
		return n.kind === 'helper' ? n.helper.name : n.model.name;
	});
}

const CAD: Library = { id: 'cad', name: 'CAD', path: '/cad' };

const conventional: ModelInfo[] = [
	makeModel({
		id: 'cad/models/can_lid',
		name: 'Can Lid',
		folders: ['models'],
		description: 'A lid.',
	}),
	makeModel({
		id: 'cad/components/pull_tab',
		name: 'Pull Tab',
		role: 'component',
		folders: ['components'],
	}),
];

describe('buildModelTree (folder projection)', () => {
	it('renders real directories only, under a library header even for one library', () => {
		expect(shape(buildModelTree([CAD], conventional, {}))).toEqual([
			[
				'CAD',
				[
					['Components', ['Pull Tab']],
					['Models', ['Can Lid']],
				],
			],
		]);
	});

	it('keeps existing rows at the same depth when libraries and components are added', () => {
		const before = [makeModel({ id: 'cad/box', name: 'Box' })];
		const after = [
			...before,
			makeModel({ id: 'cad/zz_tab', name: 'Tab', role: 'component' }),
			makeModel({ id: 'other/cap', name: 'Cap' }),
		];
		const other: Library = { id: 'other', name: 'Other', path: '/other' };

		expect(shape(buildModelTree([CAD], before, {}))).toEqual([['CAD', ['Box']]]);
		expect(shape(buildModelTree([CAD, other], after, {}))).toEqual([
			['CAD', ['Box', 'Tab']],
			['Other', ['Cap']],
		]);
	});

	it('sorts subfolders, then models, then components within each folder', () => {
		const folders = ['gridfinity'];
		const models: ModelInfo[] = [
			makeModel({ id: 'cad/gridfinity/anchor', name: 'Anchor', role: 'component', folders }),
			makeModel({ id: 'cad/gridfinity/zebra', name: 'Zebra', folders }),
			makeModel({ id: 'cad/gridfinity/bin', name: 'Bin', folders }),
			makeModel({ id: 'cad/gridfinity/lip', name: 'Lip', role: 'component', folders }),
			makeModel({
				id: 'cad/gridfinity/parts/clip',
				name: 'Clip',
				role: 'component',
				folders: ['gridfinity', 'parts'],
			}),
		];

		expect(shape(buildModelTree([CAD], models, {}))).toEqual([
			['CAD', [['Gridfinity', [['Parts', ['Clip']], 'Bin', 'Zebra', 'Anchor', 'Lip']]]],
		]);
	});

	it('keeps directory collapse keys independent of role', () => {
		const models: ModelInfo[] = [
			makeModel({ id: 'cad/a/b/part', name: 'Part', role: 'component', folders: ['a', 'b'] }),
		];
		expect(collectFolderKeys(buildModelTree([CAD], models, {}))).toEqual([
			'lib:cad',
			'folder:cad:a',
			'folder:cad:a/b',
		]);
	});

	it('uses the description as the row subtitle', () => {
		const tree = buildModelTree([CAD], [conventional[0]], {});
		const row = asFolder(asFolder(tree[0]).children[0]).children[0];
		expect(row.kind === 'model' && row.subtitle).toBe('A lid.');
	});

	it('hints at the parent directory for duplicate names and carries library errors', () => {
		const libs: Library[] = [
			{ id: 'lib-a', name: 'Models', path: '/users/luke/work/models' },
			{ id: 'lib-b', name: 'Models', path: '/users/luke/personal/models' },
		];
		const tree = buildModelTree(libs, [], { 'lib-b': 'Path unreadable' });

		expect(tree.map((n) => n.subtitle)).toEqual(['work', 'personal']);
		expect(tree[1].error).toBe('Path unreadable');
	});
});

describe('filtering', () => {
	const other: Library = { id: 'other', name: 'Other', path: '/other' };

	it('counts what a search shows and keeps emptied library headers out', () => {
		const models = [...conventional, makeModel({ id: 'other/cap', name: 'Cap' })];

		const found = buildModelTree([CAD, other], models, {}, { query: 'is:component' });
		expect(shape(found)).toEqual([['CAD', [['Components', ['Pull Tab']]]]]);
		expect(found.map((n) => n.modelCount)).toEqual([1]);
	});

	it('matches the is:component token on role alone, combined with other tokens', () => {
		const models: ModelInfo[] = [
			makeModel({ id: 'cad/components/jig', name: 'Jig' }),
			makeModel({ id: 'cad/clip', name: 'Clip', role: 'component' }),
			makeModel({ id: 'cad/knob', name: 'Knob', role: 'component' }),
		];

		expect(shape(buildModelTree([CAD], models, {}, { query: 'is:component' }))).toEqual([
			['CAD', ['Clip', 'Knob']],
		]);
		expect(shape(buildModelTree([CAD], models, {}, { query: 'IS:Component knob' }))).toEqual([['CAD', ['Knob']]]);
	});

	it('searches rel_path and parse_error, dropping libraries without a match', () => {
		const models: ModelInfo[] = [
			makeModel({
				id: 'cad/broken_part',
				name: 'Broken Part',
				rel_path: 'models/broken_part/broken_part.py',
				parse_error: 'SyntaxError: expected ":" on line 12',
			}),
			makeModel({ id: 'cad/good_part', name: 'Good Part', parametric: true }),
		];
		const search = (query: string) => shape(buildModelTree([CAD, other], models, {}, { query }));

		expect(search('syntaxerror line 12')).toEqual([['CAD', ['Broken Part']]]);
		expect(search('good_part.py')).toEqual([['CAD', ['Good Part']]]);
		expect(search('nothing-matches-this')).toEqual([]);
	});
});

describe('reveal & cross-library helpers', () => {
	const other: Library = { id: 'other', name: 'Other Models', path: '/other' };

	it('checks whether a model exists anywhere in a tree (including filtered trees)', () => {
		const models = [...conventional, makeModel({ id: 'other/cap', name: 'Cap' })];
		const fullTree = buildModelTree([CAD, other], models, {});
		expect(treeContainsModel(fullTree, 'cad/components/pull_tab')).toBe(true);
		expect(treeContainsModel(fullTree, 'other/cap')).toBe(true);
		expect(treeContainsModel(fullTree, 'other/missing')).toBe(false);

		const filtered = buildModelTree([CAD, other], models, {}, { query: 'is:component' });
		expect(treeContainsModel(filtered, 'cad/components/pull_tab')).toBe(true);
		expect(treeContainsModel(filtered, 'other/cap')).toBe(false);
	});

	it('maps models outside the active library to their configured library name', () => {
		const models = [
			makeModel({ id: 'cad/lid', name: 'Lid', library_id: 'cad', library_name: 'Old Name' }),
			makeModel({
				id: 'other/base',
				name: 'Base',
				role: 'component',
				library_id: 'other',
				library_name: 'Fallback Name',
			}),
			makeModel({
				id: 'unlisted/tab',
				name: 'Tab',
				role: 'component',
				library_id: 'unlisted',
				library_name: 'Unlisted Lib',
			}),
		];

		expect(externalComponentLibraries(null, [CAD, other], models)).toEqual({});
		expect(externalComponentLibraries('', [CAD, other], models)).toEqual({});
		expect(externalComponentLibraries('cad', [CAD, other], models)).toEqual({
			'other/base': 'Other Models',
			'unlisted/tab': 'Unlisted Lib',
		});
	});

	it('sorts specs after components and supports is:spec search token', () => {
		const models: ModelInfo[] = [
			makeModel({ id: 'cad/a_spec', name: 'A Spec', role: 'spec' }),
			makeModel({ id: 'cad/b_comp', name: 'B Comp', role: 'component' }),
			makeModel({ id: 'cad/c_model', name: 'C Model', role: 'model' }),
		];

		expect(shape(buildModelTree([CAD], models, {}))).toEqual([['CAD', ['C Model', 'B Comp', 'A Spec']]]);

		const filtered = buildModelTree([CAD], models, {}, { query: 'is:spec' });
		expect(shape(filtered)).toEqual([['CAD', ['A Spec']]]);
	});

	it('expands matching presets in folder search and supports is:model, is:preset, and tag:', () => {
		const models: ModelInfo[] = [
			makeModel({
				id: 'cad/bin',
				name: 'Bin',
				tags: ['Gridfinity'],
				presets: [
					{ key: '2x2', label: '2x2x6U', source: 'library', tags: ['Compact'] },
					{ key: '4x4', label: '4x4x6U', source: 'user', tags: ['Large'] },
				],
			}),
			makeModel({
				id: 'cad/clip',
				name: 'Clip',
				role: 'component',
				tags: ['Hardware'],
			}),
		];

		expect(shape(buildModelTree([CAD], models, {}, { query: 'is:model' }))).toEqual([['CAD', ['Bin']]]);

		const byPresetText = buildModelTree([CAD], models, {}, { query: '2x2' });
		const binNode = asFolder(byPresetText[0]).children[0] as TreeModelNode;
		expect(binNode.model.id).toBe('cad/bin');
		expect(binNode.presetsExpandedByDefault).toBe(true);
		expect(binNode.presets?.map((p) => p.preset.key)).toEqual(['2x2']);

		const byPresetToken = buildModelTree([CAD], models, {}, { query: 'is:preset' });
		const binPresetNode = asFolder(byPresetToken[0]).children[0] as TreeModelNode;
		expect(binPresetNode.presets?.map((p) => p.preset.key)).toEqual(['2x2', '4x4']);
		expect(binPresetNode.presetsExpandedByDefault).toBe(true);

		const byTag = buildModelTree([CAD], models, {}, { query: 'tag:compact' });
		const binTagNode = asFolder(byTag[0]).children[0] as TreeModelNode;
		expect(binTagNode.presets?.map((p) => p.preset.key)).toEqual(['2x2']);
	});
});

describe('buildModelTree tag filtering', () => {
	const models: ModelInfo[] = [
		makeModel({
			id: 'cad/caddy',
			name: 'Bottle Caddy',
			tags: ['Bottle', 'Storage'],
			presets: [
				{ key: 'base', label: '6-Pack Flat', source: 'base', tags: ['RC'] },
				{ key: '13pack', label: '13-Pack Magnetic', source: 'library', tags: ['RC', 'TLR'] },
				{ key: 'grid', label: '3x2 Gridfinity', source: 'library', tags: ['RC', 'Gridfinity'] },
				{ key: 'collar', label: 'Test Collar', source: 'library' },
			],
		}),
		makeModel({
			id: 'cad/clip',
			name: 'C-Clip',
			tags: ['Hardware'],
			presets: [{ key: 'base', label: 'Spool Clip', source: 'base', tags: ['Prusa'] }],
		}),
		makeModel({
			id: 'cad/knob',
			name: 'Knob',
		}),
	];

	it('filters by a single model-level tag without duplicating models and keeps presets collapsed', () => {
		const tree = buildModelTree([CAD], models, {}, { tags: ['bottle'] });
		expect(shape(tree)).toEqual([['CAD', ['Bottle Caddy']]]);
		const node = asFolder(tree[0]).children[0] as TreeModelNode;
		expect(node.presets?.length).toBe(4);
		expect(node.presetsExpandedByDefault).toBe(false);
	});

	it('filters by preset-level tags (including Base) and expands matching presets', () => {
		const tree = buildModelTree([CAD], models, {}, { tags: ['rc'] });
		expect(shape(tree)).toEqual([['CAD', ['Bottle Caddy']]]);
		const node = asFolder(tree[0]).children[0] as TreeModelNode;
		expect(node.presets?.map((p) => p.preset.key)).toEqual(['base', '13pack', 'grid']);
		expect(node.presetsExpandedByDefault).toBe(true);
	});

	it('applies multi-tag AND across model and preset tags', () => {
		const bottleAndGrid = buildModelTree([CAD], models, {}, { tags: ['bottle', 'gridfinity'] });
		expect(shape(bottleAndGrid)).toEqual([['CAD', ['Bottle Caddy']]]);
		const node1 = asFolder(bottleAndGrid[0]).children[0] as TreeModelNode;
		expect(node1.presets?.map((p) => p.preset.key)).toEqual(['grid']);
		expect(node1.presetsExpandedByDefault).toBe(true);

		const rcAndGrid = buildModelTree([CAD], models, {}, { tags: ['rc', 'gridfinity'] });
		const node2 = asFolder(rcAndGrid[0]).children[0] as TreeModelNode;
		expect(node2.presets?.map((p) => p.preset.key)).toEqual(['grid']);

		expect(buildModelTree([CAD], models, {}, { tags: ['rc', 'prusa'] })).toEqual([]);
	});

	it('combines tag filters with text search queries', () => {
		const byModelName = buildModelTree([CAD], models, {}, { tags: ['rc'], query: 'caddy' });
		const m1 = asFolder(byModelName[0]).children[0] as TreeModelNode;
		expect(m1.presets?.map((p) => p.preset.key)).toEqual(['base', '13pack', 'grid']);

		const byPresetName = buildModelTree([CAD], models, {}, { tags: ['rc'], query: 'magnetic' });
		const m2 = asFolder(byPresetName[0]).children[0] as TreeModelNode;
		expect(m2.presets?.map((p) => p.preset.key)).toEqual(['13pack']);

		expect(buildModelTree([CAD], models, {}, { tags: ['rc'], query: 'collar' })).toEqual([]);
	});

	it('filters untagged models and hides empty libraries', () => {
		const tree = buildModelTree([CAD], models, {}, { untagged: true });
		expect(shape(tree)).toEqual([['CAD', ['Knob']]]);

		const none = buildModelTree([CAD], [models[0]], {}, { untagged: true });
		expect(none).toEqual([]);
	});

	it('filters by Explorer role (OR) and scopes models for tag faceting', () => {
		const typed: ModelInfo[] = [
			makeModel({
				id: 'cad/box',
				name: 'Box',
				tags: ['Storage'],
				presets: [
					{ key: 'grid', label: 'Gridfinity Box', source: 'library', tags: ['Gridfinity'] },
					{ key: 'plain', label: 'Plain Box', source: 'library', tags: ['Simple'] },
				],
			}),
			makeModel({ id: 'cad/lug', name: 'Lug', role: 'component', tags: ['Hardware'] }),
			makeModel({ id: 'cad/screw', name: 'Screw', role: 'spec', tags: ['Hardware'] }),
		];

		expect(shape(buildModelTree([CAD], typed, {}, { roles: ['component'] }))).toEqual([['CAD', ['Lug']]]);
		expect(shape(buildModelTree([CAD], typed, {}, { roles: ['component', 'spec'] }))).toEqual([
			['CAD', ['Lug', 'Screw']],
		]);
		expect(shape(buildModelTree([CAD], typed, {}, { roles: ['model'], tags: ['hardware'] }))).toEqual([]);

		// Role + search scoping narrows models and preset-only matches for tag faceting
		expect(filterModelsByQueryAndRole(typed, '', ['spec']).map((m) => m.id)).toEqual(['cad/screw']);
		const presetMatched = filterModelsByQueryAndRole(typed, 'gridfinity', ['model']);
		expect(presetMatched).toHaveLength(1);
		expect(presetMatched[0].presets?.map((p) => p.key)).toEqual(['grid']);
	});

	it('attaches presets collapsed by default in unfiltered trees and keeps direct model searches collapsed', () => {
		const bin = makeModel({
			id: 'cad/bin',
			name: 'Gridfinity Bin',
			presets: [
				{ key: 'base', label: 'Base', source: 'base' },
				{ key: '2x2', label: '2x2x6U', source: 'library' },
			],
		});
		const plain = makeModel({ id: 'cad/plain', name: 'Plain Part' });

		const unfiltered = buildModelTree([CAD], [bin, plain], {});
		const presetModels = collectPresetModelNodes(unfiltered);
		expect(presetModels.map((m) => m.model.id)).toEqual(['cad/bin']);
		expect(presetModels[0].presets?.map((p) => p.preset.key)).toEqual(['base', '2x2']);
		expect(presetModels[0].presetsExpandedByDefault).toBe(false);

		const plainNode = asFolder(unfiltered[0]).children.find(
			(n): n is TreeModelNode => n.kind === 'model' && n.model.id === 'cad/plain',
		);
		expect(plainNode?.presets).toBeUndefined();

		const directSearch = buildModelTree([CAD], [bin, plain], {}, { query: 'Gridfinity' });
		const searchedBin = asFolder(directSearch[0]).children[0] as TreeModelNode;
		expect(searchedBin.presets?.map((p) => p.preset.key)).toEqual(['base', '2x2']);
		expect(searchedBin.presetsExpandedByDefault).toBe(false);
	});

	it('does not match uncustomized Base preset text in generic searches, while matching custom Base metadata', () => {
		const plain = makeModel({
			id: 'cad/widget',
			name: 'Widget',
			presets: [
				{ key: 'base', label: 'Base', source: 'base' },
				{ key: 'wide', label: 'Wide', source: 'library' },
			],
		});
		const renamedBase = makeModel({
			id: 'cad/clip',
			name: 'Clip',
			presets: [
				{
					key: 'base',
					label: 'Standard Clip',
					description: '44mm spool mount',
					source: 'base',
					tags: ['Prusa'],
				},
			],
		});

		for (const q of ['base', 'model', 'script', 'parameters']) {
			expect(buildModelTree([CAD], [plain], {}, { query: q })).toEqual([]);
		}
		expect(buildModelTree([CAD], [renamedBase], {}, { query: 'base' })).toEqual([]);
		expect(shape(buildModelTree([CAD], [renamedBase], {}, { query: 'standard' }))).toEqual([['CAD', ['Clip']]]);
		expect(shape(buildModelTree([CAD], [renamedBase], {}, { query: 'spool' }))).toEqual([['CAD', ['Clip']]]);
		expect(shape(buildModelTree([CAD], [renamedBase], {}, { query: 'tag:prusa' }))).toEqual([['CAD', ['Clip']]]);
	});
});

describe('empty folders', () => {
	const empty = (path: string, library = 'cad') => ({
		library_id: library,
		path,
		labels: path.split('/').map((segment) => segment.toUpperCase()),
	});
	const lid = makeModel({ id: 'cad/models/can_lid', name: 'Can Lid', folders: ['models'] });
	lid.rel_path = 'models/can_lid.py';

	it('lists them beside the models, and in a library without any', () => {
		const tree = buildModelTree([CAD], [lid], {}, {}, [empty('models/spare'), empty('new/deeper')]);
		expect(shape(tree)).toEqual([
			[
				'CAD',
				[
					['Models', [['SPARE', []], 'Can Lid']],
					['NEW', [['DEEPER', []]]],
				],
			],
		]);
		expect(tree[0].modelCount).toBe(1);
		expect(asFolder(asFolder(tree[0]).children[1]).relPath).toBe('new');

		expect(shape(buildModelTree([CAD], [], {}, {}, [empty('new'), empty('other', 'lib2')]))).toEqual([
			['CAD', [['NEW', []]]],
		]);
	});

	it('leaves them out while searching or filtering', () => {
		const folders = [empty('models/spare'), empty('new')];
		for (const filter of [{ query: 'lid' }, { roles: ['model' as const] }, { untagged: true }]) {
			expect(shape(buildModelTree([CAD], [lid], {}, filter, folders))).toEqual([
				['CAD', [['Models', ['Can Lid']]]],
			]);
		}
		expect(buildModelTree([CAD], [lid], {}, { tags: ['none'] }, folders)).toEqual([]);
	});

	it("leaves out those in a model's own folder, unless it is listed for other models", () => {
		const bin = makeModel({ id: 'cad/bin', name: 'Bin' });
		bin.rel_path = 'bin/bin.py';
		const folders = [empty('bin/images')];

		expect(shape(buildModelTree([CAD], [bin], {}, {}, folders))).toEqual([['CAD', ['Bin']]]);

		const lip = makeModel({ id: 'cad/bin/lip', name: 'Lip', folders: ['bin'] });
		lip.rel_path = 'bin/lip.py';
		expect(shape(buildModelTree([CAD], [bin, lip], {}, {}, folders))).toEqual([
			['CAD', [['Bin', [['IMAGES', []], 'Lip']], 'Bin']],
		]);
	});
});

describe('helpers', () => {
	const models = [
		makeModel({ id: 'cad/parts/box', name: 'Box', folders: ['parts'] }),
		makeModel({ id: 'cad/parts/m3', name: 'M3', role: 'spec', folders: ['parts'] }),
	];
	const helpers = [
		makeHelper('cad', 'helpers/screws.py', { description: 'Cutters for fastener holes.' }),
		makeHelper('cad', 'parts/a_math.py'),
	];
	const tree = (filter: TreeFilter) => buildModelTree([CAD], models, {}, filter, [], helpers);

	it('are hidden, with the folders that hold nothing else, until they are asked for', () => {
		expect(shape(tree({}))).toEqual([['CAD', [['Parts', ['Box', 'M3']]]]]);
		expect(shape(tree({ query: 'screws' }))).toEqual([]);
	});

	it('come after the specs when shown, and are not counted as models', () => {
		const shown = tree({ showHelpers: true });
		expect(shape(shown)).toEqual([
			[
				'CAD',
				[
					['helpers', ['screws']],
					['Parts', ['Box', 'M3', 'a_math']],
				],
			],
		]);
		expect(shown[0].modelCount).toBe(2);
		expect(asFolder(shown[0].children[0]).modelCount).toBe(0);
	});

	it('are found by is:helper, also while they are not shown', () => {
		expect(shape(tree({ query: 'is:helper' }))).toEqual([
			[
				'CAD',
				[
					['helpers', ['screws']],
					['parts', ['a_math']],
				],
			],
		]);
		expect(shape(tree({ query: 'is:helper fastener' }))).toEqual([['CAD', [['helpers', ['screws']]]]]);
		expect(shape(tree({ query: 'is:helper is:spec' }))).toEqual([]);
	});

	it('are searched like models when shown, but have no role or tags to filter by', () => {
		expect(shape(tree({ showHelpers: true, query: 'cutters' }))).toEqual([['CAD', [['helpers', ['screws']]]]]);
		expect(shape(tree({ showHelpers: true, query: 'tag:screws' }))).toEqual([]);
		expect(shape(tree({ showHelpers: true, roles: ['spec'] }))).toEqual([['CAD', [['Parts', ['M3']]]]]);
		expect(shape(tree({ showHelpers: true, untagged: true }))).toEqual([['CAD', [['Parts', ['Box', 'M3']]]]]);
		expect(shape(tree({ showHelpers: true, tags: ['screws'] }))).toEqual([]);
	});
});

describe('other files', () => {
	it('are counted on the library and folders listed, and do not list a folder themselves', () => {
		const counts: FolderOtherFiles[] = [
			{ library_id: 'cad', path: '', count: 3 },
			{ library_id: 'cad', path: 'models', count: 1 },
			{ library_id: 'cad', path: 'assets', count: 9 },
			{ library_id: 'other', path: 'components', count: 5 },
		];
		const [library] = buildModelTree([CAD], conventional, {}, {}, [], [], counts);
		expect(library.otherFileCount).toBe(3);
		expect(library.children.map((n) => [asFolder(n).relPath, asFolder(n).otherFileCount])).toEqual([
			['components', 0],
			['models', 1],
		]);
	});
});
