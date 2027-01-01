import type { EncodedBuffer, MeshBuffers, RenderedShapes } from './types';

const ARRAY_TYPES = { float32: Float32Array, int32: Uint32Array, uint32: Uint32Array } as const;

function isEncoded(value: unknown): value is EncodedBuffer {
	return typeof value === 'object' && value !== null && 'codec' in value && value.codec === 'b64';
}

function decode({ buffer, dtype }: EncodedBuffer): Float32Array | Uint32Array {
	const binary = atob(buffer);
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i++) {
		bytes[i] = binary.charCodeAt(i);
	}
	return new ARRAY_TYPES[dtype](bytes.buffer);
}

/** A mesh with its arrays read from base64, which the 3D view takes as they are. */
function decoded(mesh: MeshBuffers): MeshBuffers {
	return Object.fromEntries(
		Object.entries(mesh).map(([name, data]) => [name, isEncoded(data) ? decode(data) : data]),
	);
}

/**
 * The build on screen, with its meshes by the worker's key for their geometry. A render names the keys in its
 * request, and the worker leaves those meshes out of its answer.
 */
export class MeshStore {
	/** The build on screen, null when there is none. */
	shown: RenderedShapes | null = null;
	private meshes = new Map<string, MeshBuffers>();

	get keys(): string[] {
		return [...this.meshes.keys()];
	}

	/** `shapes` with the meshes that the worker left out, as the request that they answer named their keys. */
	complete(shapes: RenderedShapes): RenderedShapes {
		const known = new Map(this.meshes);
		const parts = [];
		for (const part of shapes.parts ?? []) {
			if (!part.mesh) {
				parts.push(part);
				continue;
			}
			if (!known.has(part.mesh) && part.shape) known.set(part.mesh, decoded(part.shape));
			const shape = known.get(part.mesh);
			if (!shape) throw new Error(`The build came without the mesh of ${part.name}`);
			parts.push({ ...part, shape });
		}
		return { ...shapes, parts };
	}

	/** Holds the meshes of what is now on screen, and no others. */
	show(shapes: RenderedShapes): void {
		this.shown = shapes;
		this.meshes = new Map(
			(shapes.parts ?? []).flatMap((part) => (part.mesh && part.shape ? [[part.mesh, part.shape] as const] : [])),
		);
	}

	clear(): void {
		this.shown = null;
		this.meshes.clear();
	}
}
