import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { CELL, UNPLACED, formatMemory, layout, reservedMemory } from '../src/layout.js';

// The gateway's own tests compare this file with what the gateway sends.
const answer = JSON.parse(readFileSync(new URL('../../tests/topology.json', import.meta.url)));
const GIB = 2 ** 30;

const pod = (node, rest = {}) => ({ node, ready: true, reason: 'Ready', message: '', memory_bytes: GIB, ...rest });
const node = (name, rest = {}) => ({ name, ready: true, schedulable: true, memory_bytes: 32 * GIB, ...rest });
const server = (uuid, rest = {}) => ({ uuid, name: uuid, state: 'running', agent: pod('a'), game: pod('a'), ...rest });

test('every pod stands on the platform of its node', () => {
    const scene = layout(answer);
    assert.deepEqual(scene.platforms.map((platform) => platform.id), ['node-a', 'node-b', 'node-c', UNPLACED]);
    const where = Object.fromEntries(scene.blocks.map((block) => [block.id.replace(/-.*\//, '/'), [block.platform, block.status]]));
    assert.deepEqual(where, {
        '11111111/agent': ['node-b', 'running'],
        '11111111/game': ['node-a', 'running'],
        '22222222/agent': ['node-a', 'running'],
        '22222222/game': [UNPLACED, 'blocked'],
        '33333333/agent': ['node-a', 'changing'],
    });
    for (const block of scene.blocks) {
        const platform = scene.platforms.find(({ id }) => id === block.platform);
        assert.ok(Math.abs(block.x - platform.x) < platform.width / 2 && Math.abs(block.z - platform.z) < platform.depth / 2, block.id);
    }
});

test('a link joins an agent and a game pod on two nodes', () => {
    assert.deepEqual(layout(answer).links.map((link) => link.uuid.slice(0, 1)), ['1']);
    assert.equal(layout({ nodes: [node('a')], servers: [server('s')] }).links.length, 0);
});

test('an unready node blocks its pods, and a pod may outlive its node', () => {
    const scene = layout({ nodes: [node('a', { ready: false })], servers: [server('s', { game: pod('gone') })] });
    assert.deepEqual(scene.blocks.map((block) => block.status), ['blocked', 'blocked']);
    assert.deepEqual(scene.platforms.map((platform) => platform.id), ['a', 'gone']);
});

test('a start is no problem until the scheduler says so', () => {
    const waiting = (reason) => layout({ nodes: [], servers: [server('s', { game: pod('', { ready: false, reason }) })] }).blocks.find((block) => block.kind === 'game').status;
    assert.equal(waiting('Starting'), 'changing');
    assert.equal(waiting('Unschedulable'), 'blocked');
});

test('an image that cannot be pulled blocks the game pod on its node', () => {
    const scene = layout({ nodes: [node('a')], servers: [server('s', { state: 'offline', game: pod('a', { ready: false, reason: 'ImagePullFailed' }) })] });
    assert.deepEqual(scene.blocks.map((block) => [block.kind, block.platform, block.status]), [['game', 'a', 'blocked'], ['agent', 'a', 'running']]);
});

test('blocks and platforms do not overlap, whatever the size of the cluster', () => {
    for (const [nodes, servers] of [[1, 1], [3, 40], [7, 7], [25, 500]]) {
        const names = Array.from({ length: nodes }, (_, i) => `n${i}`);
        const scene = layout({
            nodes: names.map((name) => node(name)),
            servers: Array.from({ length: servers }, (_, i) => server(`s${i}`, { agent: pod(names[i % nodes]), game: pod(names[i % nodes]) })),
        });
        const games = scene.blocks.filter((block) => block.kind === 'game');
        assert.equal(games.length, servers);
        assert.equal(new Set(games.map((block) => `${block.x.toFixed(3)} ${block.z.toFixed(3)}`)).size, servers);
        for (const a of scene.platforms) {
            for (const b of scene.platforms) {
                assert.ok(a === b || Math.abs(a.x - b.x) > a.width + 1 || Math.abs(a.z - b.z) > a.depth + 1, `${a.id} and ${b.id}`);
            }
        }
        assert.ok(scene.platforms[0].width >= CELL && Number.isFinite(scene.radius));
    }
});

test('the height of a game pod follows its memory', () => {
    const scene = layout({ nodes: [node('a')], servers: [server('small', { game: pod('a', { memory_bytes: 4 * GIB }) }), server('large', { game: pod('a', { memory_bytes: 8 * GIB }) })] });
    const height = (uuid) => scene.blocks.find((block) => block.id === `${uuid}/game`).height;
    assert.equal(height('large'), 2 * height('small'));
});

test('an empty cluster has a layout', () => {
    const scene = layout({ nodes: [], servers: [] });
    assert.deepEqual([scene.platforms.length, scene.blocks.length, scene.radius], [0, 0, 1]);
});

test('reserved memory counts the pods on the node', () => {
    const [a, b] = layout(answer).platforms;
    assert.equal(formatMemory(reservedMemory(a)), '4.1 GiB');
    assert.equal(formatMemory(reservedMemory(b)), '128 MiB');
});
