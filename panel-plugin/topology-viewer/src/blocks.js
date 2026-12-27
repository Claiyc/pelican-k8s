import { Color, DynamicDrawUsage, InstancedMesh, Matrix4, Quaternion, Vector3 } from 'three';

const MOVE_MS = 900;
const HOP = 1.6;

const matrix = new Matrix4();
const position = new Vector3();
const scale = new Vector3();
const upright = new Quaternion();
const color = new Color();

const ease = (t) => (t < 0.5 ? 4 * t ** 3 : 1 - (-2 * t + 2) ** 3 / 2);
const mix = (a, b, t) => a + (b - a) * t;

/**
 * All blocks of one kind in one draw call. A block that appears grows out of its platform, one whose
 * pod runs on another node now jumps there, and one whose pod is gone shrinks.
 */
export class Blocks {
    constructor(scene, geometry, material, animate) {
        this.scene = scene;
        this.geometry = geometry;
        this.material = material;
        this.animate = animate;
        this.entries = new Map();
        this.moving = false;
        this.allocate(64);
    }

    allocate(capacity) {
        const mesh = new InstancedMesh(this.geometry, this.material, capacity);
        mesh.instanceMatrix.setUsage(DynamicDrawUsage);
        mesh.castShadow = true;
        mesh.receiveShadow = true;
        // Culling uses bounds that every move would have to update.
        mesh.frustumCulled = false;
        if (this.mesh) {
            this.scene.remove(this.mesh);
            this.mesh.dispose();
        }
        this.mesh = mesh;
        this.capacity = capacity;
        this.scene.add(mesh);
    }

    update(blocks, now) {
        const seen = new Set();
        for (const block of blocks) {
            seen.add(block.id);
            const entry = this.entries.get(block.id);
            if (!entry) {
                this.entries.set(block.id, { block, from: { ...block, height: 0 }, current: { ...block, height: 0 }, start: now, hop: false });
            } else {
                const { current } = entry;
                if (entry.gone || ['x', 'y', 'z', 'height'].some((key) => entry.block[key] !== block[key])) {
                    entry.from = { ...current };
                    entry.start = now;
                    entry.hop = entry.block.platform !== block.platform;
                }
                entry.gone = false;
                entry.block = block;
            }
        }
        for (const [id, entry] of this.entries) {
            if (!seen.has(id) && !entry.gone) {
                Object.assign(entry, { gone: true, from: { ...entry.current }, start: now, hop: false });
            }
        }
        if (this.entries.size > this.capacity) {
            this.allocate(this.entries.size * 2);
        }
        this.moving = true;
    }

    /** @returns {boolean} whether something still moves */
    step(now) {
        if (!this.moving) {
            return false;
        }
        this.moving = false;
        for (const [id, entry] of this.entries) {
            const t = this.animate() ? Math.min(1, (now - entry.start) / MOVE_MS) : 1;
            if (t === 1 && entry.gone) {
                this.entries.delete(id);
                continue;
            }
            this.moving ||= t < 1;
            const { from, block, current } = entry;
            const k = ease(t);
            current.x = mix(from.x, block.x, k);
            current.z = mix(from.z, block.z, k);
            current.y = mix(from.y, block.y, k) + (entry.hop ? Math.sin(Math.PI * k) * HOP : 0);
            current.height = mix(from.height, entry.gone ? 0 : block.height, k);
        }
        this.write();

        return this.moving;
    }

    write() {
        this.order = [...this.entries.values()];
        this.order.forEach(({ current }, index) => {
            position.set(current.x, current.y, current.z);
            scale.set(1, Math.max(current.height, 0.001), 1);
            this.mesh.setMatrixAt(index, matrix.compose(position, upright, scale));
        });
        this.mesh.count = this.order.length;
        this.mesh.instanceMatrix.needsUpdate = true;
        // The raycaster skips the mesh when the ray misses this sphere.
        this.mesh.computeBoundingSphere();
        this.paint();
    }

    /** @param {(block: object, color: Color) => void} [painter] kept for the next frames */
    paint(painter = this.painter) {
        this.painter = painter;
        if (!painter || !this.order) {
            return;
        }
        this.order.forEach(({ block }, index) => {
            painter(block, color);
            this.mesh.setColorAt(index, color);
        });
        if (this.mesh.instanceColor) {
            this.mesh.instanceColor.needsUpdate = true;
        }
    }

    /** The block a raycaster hit, as laid out. */
    at(instance) {
        return this.order?.[instance]?.block ?? null;
    }

    /** Where a block is now, or null. */
    current(id) {
        return this.entries.get(id)?.current ?? null;
    }

    dispose() {
        this.scene.remove(this.mesh);
        this.mesh.dispose();
        this.geometry.dispose();
        this.material.dispose();
    }
}
