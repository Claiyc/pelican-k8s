// Turns the answer of GET /topology into positions: which platform stands where, and which block
// stands on it. Pure, so that it can be tested without a browser.

/** The platform for pods the scheduler has not placed. No Kubernetes node can have this name. */
export const UNPLACED = '';

/** Side of the square a server gets on a platform. */
export const CELL = 1.5;
/** Side of a game pod's block. */
export const BLOCK = 1;
export const PLATFORM_HEIGHT = 0.3;

const PADDING = 0.45;
const COLUMN_GAP = 2.4;
/** Wider, because a platform's label stands in front of it. */
const ROW_GAP = 3.4;
const MIN_COLUMNS = 3;
const MIN_ROWS = 2;
export const MAX_HEIGHT = 2.6;
const MIN_HEIGHT = 0.25;
const AGENT_HEIGHT = 0.42;

/** Reasons of the GameServer's conditions that keep a pod from running until something changes. */
const BLOCKED = ['Unschedulable', 'ImagePullFailed'];

/**
 * What a pod's colour says: "running", "changing" (it starts, stops or is not ready yet) or
 * "blocked" (it has no room, its image cannot be pulled, or its node does not answer).
 */
export function podStatus(kind, server, node) {
    const pod = server[kind];
    if (BLOCKED.includes(pod.reason) || (pod.node && !node?.ready)) {
        return 'blocked';
    }

    return pod.node && pod.ready && (kind === 'agent' || server.state === 'running') ? 'running' : 'changing';
}

/**
 * @param {{nodes: object[], servers: object[]}} topology
 * @returns {{platforms: object[], blocks: object[], links: object[], radius: number}}
 */
export function layout(topology) {
    const platforms = new Map(topology.nodes.map((node) => [node.name, { id: node.name, node, servers: [] }]));

    for (const server of topology.servers) {
        const names = new Set(['agent', 'game'].filter((kind) => server[kind]).map((kind) => server[kind].node || UNPLACED));
        for (const name of names) {
            if (!platforms.has(name)) {
                // The pod is still bound to a node that has left the cluster, or has no node yet.
                platforms.set(name, { id: name, node: null, servers: [] });
            }
            platforms.get(name).servers.push(server);
        }
    }

    // Pods without a node come last, whatever their number.
    const ordered = [...platforms.values()].sort((a, b) => (a.id === UNPLACED) - (b.id === UNPLACED));

    // Every platform has the same size, so that a full node looks full next to an empty one.
    const most = Math.max(0, ...ordered.map((platform) => platform.servers.length));
    const columns = Math.max(MIN_COLUMNS, Math.ceil(Math.sqrt(most * 1.4)));
    const rows = Math.max(MIN_ROWS, Math.ceil(most / columns));
    const width = columns * CELL + 2 * PADDING;
    const depth = rows * CELL + 2 * PADDING;

    const perRow = Math.max(1, Math.ceil(Math.sqrt((ordered.length * 1.5 * depth) / width)));
    const lines = Math.ceil(ordered.length / perRow);

    // Heights compare servers with each other: the largest one has the full height.
    const largest = Math.max(1, ...topology.servers.map((server) => server.game?.memory_bytes ?? 0));

    const blocks = [];
    ordered.forEach((platform, index) => {
        const line = Math.floor(index / perRow);
        const inLine = line === lines - 1 ? ordered.length - line * perRow : perRow;
        platform.width = width;
        platform.depth = depth;
        platform.x = ((index % perRow) - (inLine - 1) / 2) * (width + COLUMN_GAP);
        platform.z = (line - (lines - 1) / 2) * (depth + ROW_GAP);

        platform.servers.forEach((server, slot) => {
            const x = platform.x + ((slot % columns) - (columns - 1) / 2) * CELL;
            const z = platform.z + (Math.floor(slot / columns) - (rows - 1) / 2) * CELL;
            const on = (kind) => server[kind] && (server[kind].node || UNPLACED) === platform.id;
            const block = (kind, rest) => ({
                id: `${server.uuid}/${kind}`,
                uuid: server.uuid,
                kind,
                platform: platform.id,
                status: podStatus(kind, server, platform.node),
                y: PLATFORM_HEIGHT,
                ...rest,
            });
            if (on('game')) {
                const height = Math.max(MIN_HEIGHT, (MAX_HEIGHT * server.game.memory_bytes) / largest);
                blocks.push(block('game', { x: x - 0.12, z: z - 0.12, height }));
            }
            if (on('agent')) {
                blocks.push(block('agent', { x: x + 0.52, z: z + 0.52, height: AGENT_HEIGHT }));
            }
        });
    });

    const byId = new Map(blocks.map((block) => [block.id, block]));
    const links = topology.servers.flatMap((server) => {
        const [agent, game] = [byId.get(`${server.uuid}/agent`), byId.get(`${server.uuid}/game`)];

        return agent && game && agent.platform !== game.platform && game.platform !== UNPLACED && agent.platform !== UNPLACED ? [{ uuid: server.uuid, from: agent, to: game }] : [];
    });

    const radius = Math.max(1, ...ordered.map((platform) => Math.hypot(Math.abs(platform.x) + width / 2, Math.abs(platform.z) + depth / 2)));

    return { platforms: ordered, blocks, links, radius };
}

/** Memory the servers' pods reserve on each platform. */
export function reservedMemory(platform) {
    return platform.servers.reduce(
        (sum, server) =>
            sum +
            ['agent', 'game'].reduce(
                (pods, kind) => pods + (server[kind] && (server[kind].node || UNPLACED) === platform.id ? server[kind].memory_bytes : 0),
                0,
            ),
        0,
    );
}

export function formatMemory(bytes) {
    const gib = bytes / 2 ** 30;
    if (gib >= 1) {
        return `${gib >= 100 ? Math.round(gib) : Math.round(gib * 10) / 10} GiB`;
    }

    return `${Math.round(bytes / 2 ** 20)} MiB`;
}
