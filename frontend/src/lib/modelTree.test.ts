import { describe, expect, it } from 'vitest';
import {
  buildCategoryTree,
  buildModelTree,
  collectFolderKeys,
  listCategoryLabels,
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
    category: 'models',
    category_label: 'Models',
    description: 'A lid.',
  }),
  makeModel({
    id: 'cad/components/pull_tab',
    name: 'Pull Tab',
    role: 'component',
    folders: ['components'],
    category: 'components',
    category_label: 'Components',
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

  it('filters by role, counting what is shown and keeping emptied library headers', () => {
    const models = [...conventional, makeModel({ id: 'other/cap', name: 'Cap' })];

    const components = buildModelTree([CAD, other], models, {}, { role: 'component' });
    expect(shape(components)).toEqual([
      ['CAD', [['Components', ['Pull Tab']]]],
      ['Other', []],
    ]);
    expect(components.map((n) => n.modelCount)).toEqual([1, 0]);

    expect(shape(buildModelTree([CAD], conventional, {}, { role: 'model' }))).toEqual([
      ['CAD', [['Models', ['Can Lid']]]],
    ]);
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

describe('buildCategoryTree (category projection)', () => {
  const models: ModelInfo[] = [
    makeModel({
      id: 'cad/models/bin',
      name: 'Bin',
      folders: ['models'],
      category: 'gridfinity',
      category_label: 'Gridfinity',
      description: 'A bin.',
    }),
    makeModel({
      id: 'cad/components/hardware/base',
      name: 'Base',
      role: 'component',
      folders: ['components', 'hardware'],
      category: 'gridfinity',
      category_label: 'GridFinity',
    }),
    makeModel({ id: 'cad/loose', name: 'Loose' }),
  ];

  it('groups by category across folders, with uncategorised rows under the library', () => {
    const tree = buildCategoryTree([CAD], models, {});

    expect(shape(tree)).toEqual([['CAD', [['Gridfinity', ['Bin', 'Base']], 'Loose']]]);
    expect(collectFolderKeys(tree)).toEqual(['lib:cad', 'category:cad:gridfinity']);
    expect(asFolder(asFolder(tree[0]).children[0]).modelCount).toBe(2);
  });

  it('shows the folder path as the row subtitle', () => {
    const [group, loose] = asFolder(buildCategoryTree([CAD], models, {})[0]).children;
    const subtitles = [...asFolder(group).children, loose].map(
      (n) => n.kind === 'model' && n.subtitle
    );
    expect(subtitles).toEqual(['Models', 'Components / Hardware', '']);
  });

  it('applies the role filter and search like the folder projection', () => {
    expect(shape(buildCategoryTree([CAD], models, {}, { role: 'component' }))).toEqual([
      ['CAD', [['Gridfinity', ['Base']]]],
    ]);
    expect(
      asFolder(buildCategoryTree([CAD], models, {}, { query: 'loose' })[0]).children.map(label)
    ).toEqual(['Loose']);
  });

  it('keeps categories apart when their labels do not slugify', () => {
    const odd: ModelInfo[] = [
      makeModel({ id: 'cad/a', name: 'A', category: '', category_label: '电机' }),
      makeModel({ id: 'cad/b', name: 'B', category: '', category_label: '齿轮' }),
    ];
    const groups = asFolder(buildCategoryTree([CAD], odd, {})[0]).children;
    expect(groups.map(label).sort()).toEqual(['电机', '齿轮'].sort());
  });
});

describe('listCategoryLabels', () => {
  it('offers one spelling per category, preferring the chosen library', () => {
    const models: ModelInfo[] = [
      makeModel({ id: 'a/x', name: 'X', category: 'rc-cars', category_label: 'rc cars' }),
      makeModel({ id: 'b/y', name: 'Y', category: 'rc-cars', category_label: 'RC Cars' }),
      makeModel({ id: 'a/z', name: 'Z', category: 'gridfinity', category_label: 'Gridfinity' }),
      makeModel({ id: 'a/root', name: 'Root' }),
    ];
    expect(listCategoryLabels(models, 'b')).toEqual(['Gridfinity', 'RC Cars']);
    expect(listCategoryLabels(models, 'a')).toEqual(['Gridfinity', 'rc cars']);
  });
});
