import { describe, expect, it } from 'vitest';
import { MeshStore } from './meshStore';
import type { EncodedBuffer, RenderedPart } from './types';

function encoded(values: number[], dtype: 'float32' | 'uint32'): EncodedBuffer {
	const array = dtype === 'float32' ? new Float32Array(values) : new Uint32Array(values);
	return { dtype, codec: 'b64', buffer: btoa(String.fromCharCode(...new Uint8Array(array.buffer))) };
}

const part = (name: string, mesh: string, shape?: RenderedPart['shape']): RenderedPart => ({
	id: `/box/${name}`,
	name,
	mesh,
	shape,
});

describe('MeshStore', () => {
	it('reads the arrays of a mesh once, for every part that has it', () => {
		const shape = { vertices: encoded([0, 1.5], 'float32'), triangles: encoded([0, 7], 'uint32'), edges: [] };
		const { parts } = new MeshStore().complete({ id: '/box', parts: [part('A', 'm', shape), part('B', 'm')] });
		expect(parts![0].shape).toEqual({
			vertices: new Float32Array([0, 1.5]),
			triangles: new Uint32Array([0, 7]),
			edges: [],
		});
		expect(parts![1].shape).toBe(parts![0].shape);
	});

	it('fills in the meshes on screen, and holds no others', () => {
		const store = new MeshStore();
		store.show(store.complete({ id: '/box', parts: [part('A', 'a', { v: 1 }), part('B', 'b', { v: 2 })] }));
		expect(store.keys).toEqual(['a', 'b']);

		const next = store.complete({ id: '/box', parts: [part('A', 'a'), part('B', 'c', { v: 3 })] });
		expect(next.parts!.map(({ shape }) => shape)).toEqual([{ v: 1 }, { v: 3 }]);
		expect(store.keys).toEqual(['a', 'b']); // until they are shown
		store.show(next);
		expect(store.keys).toEqual(['a', 'c']);

		store.clear();
		expect([store.keys, store.shown]).toEqual([[], null]);
	});

	it('says which part came without its mesh', () => {
		expect(() => new MeshStore().complete({ id: '/box', parts: [part('Lid', 'x')] })).toThrow(/mesh of Lid/);
	});
});
