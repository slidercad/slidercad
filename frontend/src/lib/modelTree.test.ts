import { describe, expect, it } from 'vitest';
import {
  ancestorFolderKeysForModel,
  buildModelTree,
  collectFolderKeys,
  externalComponentLibraries,
  treeContainsModel,
  type TreeFolderNode,
  type TreeNode,
} from './modelTree';
import type { Library, ModelInfo } from './types';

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
    entrypoint: 'create_model',
    dir: '/tmp',
    ...overrides,
  };
}

function label(node: TreeNode): string {
  return node.kind === 'folder' ? node.label : node.model.name;
}

function asFolder(node: TreeNode | undefined): TreeFolderNode {
  if (node?.kind !== 'folder') throw new Error('expected a folder node');
  return node;
}

/** Nested `[label, children]` view of a tree, for whole-shape assertions. */
type Shape = string | [string, Shape[]];

function shape(nodes: TreeNode[]): Shape[] {
  return nodes.map((n) => (n.kind === 'folder' ? [n.label, shape(n.children)] : n.model.name));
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
    expect(shape(buildModelTree([CAD], models, {}, { query: 'IS:Component knob' }))).toEqual([
      ['CAD', ['Knob']],
    ]);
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
    const search = (query: string) =>
      shape(buildModelTree([CAD, other], models, {}, { query }));

    expect(search('syntaxerror line 12')).toEqual([['CAD', ['Broken Part']]]);
    expect(search('good_part.py')).toEqual([['CAD', ['Good Part']]]);
    expect(search('nothing-matches-this')).toEqual([]);
  });
});

describe('reveal & cross-library helpers', () => {
  const other: Library = { id: 'other', name: 'Other Models', path: '/other' };

  it('returns library and ancestor directory keys for root and nested models', () => {
    expect(ancestorFolderKeysForModel({ library_id: 'cad', folders: [] })).toEqual(['lib:cad']);
    expect(
      ancestorFolderKeysForModel({ library_id: 'cad', folders: ['components', 'gridfinity'] })
    ).toEqual(['lib:cad', 'folder:cad:components', 'folder:cad:components/gridfinity']);
  });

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
      makeModel({ id: 'cad/a_spec', name: 'A Spec', role: 'spec', entrypoint: '' }),
      makeModel({ id: 'cad/b_comp', name: 'B Comp', role: 'component' }),
      makeModel({ id: 'cad/c_model', name: 'C Model', role: 'model' }),
    ];

    expect(shape(buildModelTree([CAD], models, {}))).toEqual([
      ['CAD', ['C Model', 'B Comp', 'A Spec']],
    ]);

    const filtered = buildModelTree([CAD], models, {}, { query: 'is:spec' });
    expect(shape(filtered)).toEqual([['CAD', ['A Spec']]]);
  });
});
