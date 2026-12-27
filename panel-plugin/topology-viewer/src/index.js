import css from './viewer.css';
import { UNPLACED, formatMemory, layout, reservedMemory } from './layout.js';
import { Stage } from './stage.js';

const ICONS = {
    zoom_in: 'M12 5v14M5 12h14',
    zoom_out: 'M5 12h14',
    reset: 'M4 11 12 4l8 7M6 10v9h12v-9',
    fullscreen: 'M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5',
};
const DOTS = { running: '#0aac23', changing: '#fbb315', blocked: '#dc3c3d', agent: '#4f7fe8' };

/** Server names are shown once a block is this many pixels wide. */
const NAMES_FROM = 44;

/** So wide, in pixels, is a platform whose label has room for the numbers, and one with room for the name. */
const SUMMARY_FROM = 190;
const NODE_FROM = 70;

/** Text goes in as text, never as HTML: server and node names come from users and the cluster. */
function el(tag, attributes = {}, ...children) {
    const element = document.createElement(tag);
    for (const [name, value] of Object.entries(attributes)) {
        if (name.startsWith('on')) {
            element.addEventListener(name.slice(2), value);
        } else if (value !== null && value !== false) {
            element.setAttribute(name, value === true ? '' : value);
        }
    }
    element.append(...children.filter((child) => child !== null && child !== undefined));

    return element;
}

function icon(name) {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('aria-hidden', 'true');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', ICONS[name]);
    svg.append(path);

    return svg;
}

/**
 * Shows the topology in `container`. `source` carries it as JSON in data-topology; when that
 * attribute changes, the view moves to the new state. It throws without WebGL.
 *
 * @param {HTMLElement} container
 * @param {HTMLElement} source
 * @param {Record<string, string>} text the plugin's translations
 * @returns {() => void} removes the view
 */
export function mount(container, source, text) {
    if (!document.getElementById('pk8s-topology-css')) {
        document.head.append(el('style', { id: 'pk8s-topology-css' }, css));
    }
    const viewer = new Viewer(container, text);
    const read = () => {
        // Empty while the gateway does not answer; the last state stays.
        if (source.dataset.topology) {
            viewer.update(JSON.parse(source.dataset.topology));
        }
    };
    try {
        read();
    } catch (error) {
        viewer.dispose();
        throw error;
    }
    const changes = new MutationObserver(read);
    changes.observe(source, { attributes: true, attributeFilter: ['data-topology'] });

    return () => {
        changes.disconnect();
        viewer.dispose();
    };
}

class Viewer {
    constructor(container, text) {
        this.container = container;
        this.text = text;
        this.selected = null;
        this.hovered = null;
        this.query = '';
        this.names = new Map();
        this.nodeLabels = new Map();
        this.topology = { nodes: [], servers: [] };
        this.platforms = new Map();
        this.servers = new Map();

        this.canvas = el('canvas', { role: 'img', 'aria-label': text.canvas });
        this.stage = new Stage(this.canvas, {
            onFrame: () => this.placeLabels(),
            onHover: (target, event) => this.hover(target, event),
            onSelect: (target) => this.select(target && (target.type === 'node' ? target : { type: 'server', uuid: target.block.uuid })),
        });
        this.labels = el('div', { class: 'pk8s-labels' });
        this.tip = el('div', { class: 'pk8s-tip', hidden: true });
        this.card = el('aside', { class: 'pk8s-card', hidden: true, 'aria-live': 'polite' });
        this.empty = el('div', { class: 'pk8s-message', hidden: true }, text.empty);
        this.search = el('input', { type: 'search', placeholder: text.search, 'aria-label': text.search, oninput: () => this.filter(), onkeydown: (event) => this.searchKey(event) });
        const tool = (name, action) => el('button', { type: 'button', title: text[name], 'aria-label': text[name], onclick: action }, icon(name));
        this.tools = el(
            'div',
            { class: 'pk8s-tools' },
            tool('zoom_in', () => this.stage.zoom(0.7)),
            tool('zoom_out', () => this.stage.zoom(1.4)),
            tool('reset', () => this.reset()),
            document.fullscreenEnabled ? tool('fullscreen', () => this.toggleFullscreen()) : null,
        );
        const dot = (color, label, round) => el('span', {}, el('i', { style: `--pk8s-dot: ${color}`, class: round ? 'pk8s-round' : null }), label);
        container.classList.add('pk8s-topology');
        container.replaceChildren(
            this.canvas,
            this.labels,
            this.empty,
            el('div', { class: 'pk8s-bar' }, this.search, this.tools),
            el(
                'div',
                { class: 'pk8s-legend' },
                dot(DOTS.running, text.running),
                dot(DOTS.changing, text.changing),
                dot(DOTS.blocked, text.blocked),
                dot(DOTS.agent, text.agent, true),
                el('span', {}, text.height),
            ),
            this.card,
            this.tip,
        );

        this.resizes = new ResizeObserver(() => this.stage.resize(container.clientWidth, container.clientHeight));
        this.resizes.observe(container);
        this.theme = new MutationObserver(() => this.applyTheme());
        this.theme.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
        this.applyTheme();
        // Without a modifier key the wheel scrolls the page the view is on.
        this.onWheel = (event) => {
            if (!event.ctrlKey && !event.metaKey && document.fullscreenElement !== container) {
                event.stopImmediatePropagation();
            }
        };
        container.addEventListener('wheel', this.onWheel, { capture: true, passive: true });
        this.onKey = (event) => {
            if (event.key === 'Escape' && this.selected) {
                this.select(null);
            }
        };
        container.addEventListener('keydown', this.onKey);
    }

    applyTheme() {
        const dark = document.documentElement.classList.contains('dark');
        this.container.classList.toggle('pk8s-dark', dark);
        this.stage.setTheme(dark);
    }

    update(topology) {
        this.topology = topology;
        this.layout = layout(topology);
        this.servers = new Map(topology.servers.map((server) => [server.uuid, server]));
        this.platforms = new Map(this.layout.platforms.map((platform) => [platform.id, platform]));
        this.empty.hidden = this.layout.platforms.length > 0;
        this.stage.resize(this.container.clientWidth, this.container.clientHeight);
        this.stage.setLayout(this.layout);
        this.makeLabels();
        this.tip.hidden = true;
        if (this.selected && !(this.selected.type === 'node' ? this.platforms.has(this.selected.id) : this.servers.has(this.selected.uuid))) {
            this.selected = null;
        }
        this.showCard();
        this.emphasise();
    }

    // Labels

    makeLabels() {
        const nodes = this.layout.platforms.map((platform) => {
            const label = el('button', { type: 'button', class: 'pk8s-label pk8s-node', onclick: () => this.select({ type: 'node', id: platform.id }) }, el('strong', {}, this.nodeName(platform)));
            const flag = this.nodeFlag(platform);
            if (flag) {
                label.append(el('span', { class: `pk8s-flag pk8s-flag-${flag.tone}` }, flag.text));
            }
            label.append(el('span', {}, this.nodeSummary(platform)));

            return [platform.id, label];
        });
        // Rebuilding would take the focus from a label.
        const focused = [...this.nodeLabels].find(([, label]) => label === document.activeElement)?.[0];
        this.nodeLabels = new Map(nodes);
        this.names = new Map(
            this.layout.blocks
                .filter((block) => block.kind === 'game' || !this.servers.get(block.uuid).game)
                .map((block) => [block.uuid, { block, label: el('div', { class: 'pk8s-label pk8s-server', hidden: true }, this.serverName(this.servers.get(block.uuid))) }]),
        );
        this.labels.replaceChildren(...[...this.names.values()].map(({ label }) => label), ...this.nodeLabels.values());
        this.nodeLabels.get(focused)?.focus();
    }

    placeLabels() {
        const camera = this.stage.camera.position;
        for (const platform of this.layout?.platforms ?? []) {
            // On the side of the platform that faces the camera.
            const [dx, dz] = [camera.x - platform.x, camera.z - platform.z];
            const edge = Math.min(platform.width / 2 / (Math.abs(dx) || 1e-6), platform.depth / 2 / (Math.abs(dz) || 1e-6));
            const reach = 1 + 0.9 / (Math.hypot(dx, dz) * edge);
            const at = this.stage.project(platform.x + dx * edge * reach, 0, platform.z + dz * edge * reach);
            const label = this.nodeLabels.get(platform.id);
            const width = at.unit * platform.width;
            label.classList.toggle('pk8s-small', width < SUMMARY_FROM);
            place(label, at.visible && (width > NODE_FROM || this.selected?.id === platform.id || Boolean(this.nodeFlag(platform))), at.x, at.y, '-50%', '-50%');
        }
        const only = this.query || this.selected ? this.focusedServers() : null;
        for (const [uuid, { block, label }] of this.names) {
            const at = this.stage.project(block.x, block.y + block.height, block.z);
            const show = at.visible && (only ? only.has(uuid) && at.unit > NAMES_FROM / 2 : at.unit > NAMES_FROM);
            place(label, show || (this.selected?.uuid === uuid && at.visible), at.x, at.y - 6, '-50%', '-100%');
            label.style.maxWidth = `${Math.max(72, at.unit * 1.4)}px`;
        }
    }

    // Words

    serverName(server) {
        return server.name || server.uuid.slice(0, 8);
    }

    nodeName(platform) {
        return platform.id === UNPLACED ? this.text.unplaced : platform.id;
    }

    nodeFlag({ id, node }) {
        if (id === UNPLACED) {
            return null;
        }
        if (!node) {
            return { tone: 'danger', text: this.text.node_gone };
        }
        if (!node.ready) {
            return { tone: 'danger', text: this.text.node_not_ready };
        }

        return node.schedulable ? null : { tone: 'warning', text: this.text.node_cordoned };
    }

    nodeSummary(platform) {
        const games = platform.servers.filter((server) => server.game && (server.game.node || UNPLACED) === platform.id).length;
        const agents = platform.servers.filter((server) => server.agent && (server.agent.node || UNPLACED) === platform.id).length;

        return this.text.node_pods.replace(':games', games).replace(':agents', agents);
    }

    podText(server, kind) {
        const pod = server[kind];
        if (!pod) {
            return this.text.no_pod;
        }

        return pod.node || this.text.unplaced;
    }

    // Hover and selection

    hover(target, event) {
        this.canvas.classList.toggle('pk8s-over', Boolean(target));
        this.tip.hidden = target?.type !== 'server';
        const uuid = target?.block?.uuid ?? null;
        if (uuid !== this.hovered) {
            this.hovered = uuid;
            this.emphasise();
        }
        if (this.tip.hidden) {
            return;
        }
        const { block } = target;
        const server = this.servers.get(block.uuid);
        const pod = server?.[block.kind];
        if (!pod) {
            this.tip.hidden = true;

            return;
        }
        this.tip.replaceChildren(el('strong', {}, this.serverName(server)), el('div', {}, `${this.text[block.kind]}: ${this.text[block.status]}`), el('div', {}, this.text.reserves.replace(':memory', formatMemory(pod.memory_bytes))));
        const box = this.container.getBoundingClientRect();
        const [x, y] = [event.clientX - box.left, event.clientY - box.top];
        place(this.tip, true, x + 14 + this.tip.offsetWidth > box.width ? x - 14 - this.tip.offsetWidth : x + 14, Math.min(y + 14, box.height - this.tip.offsetHeight - 8), '0', '0');
    }

    select(target) {
        this.selected = target;
        if (target?.type === 'node') {
            this.stage.focus(target.id);
        }
        this.showCard();
        this.emphasise();
    }

    reset() {
        this.search.value = '';
        this.query = '';
        this.select(null);
        this.stage.fit();
    }

    filter() {
        this.query = this.search.value.trim().toLowerCase();
        this.selected = null;
        this.showCard();
        this.emphasise();
    }

    searchKey(event) {
        if (event.key === 'Enter') {
            event.preventDefault();
            const [first] = this.query ? this.focusedServers() : [];
            if (first) {
                this.selectServer(first);
            }
        }
    }

    selectServer(uuid) {
        const server = this.servers.get(uuid);
        const pod = server?.game ?? server?.agent;
        if (pod) {
            this.stage.focus(pod.node || UNPLACED);
        }
        this.select({ type: 'server', uuid });
    }

    /** The servers to keep bright: the selection, else what the search finds, else all (null). */
    focusedServers() {
        if (this.selected?.type === 'server') {
            return new Set([this.selected.uuid]);
        }
        if (this.selected?.type === 'node') {
            return new Set(this.platforms.get(this.selected.id)?.servers.map((server) => server.uuid));
        }
        if (this.query) {
            return new Set(this.topology.servers.filter((server) => `${server.name} ${server.uuid}`.toLowerCase().includes(this.query)).map((server) => server.uuid));
        }

        return null;
    }

    emphasise() {
        this.stage.highlight({ uuids: this.focusedServers(), marked: this.selected?.uuid ?? this.hovered });
    }

    showCard() {
        this.card.hidden = !this.selected;
        if (!this.selected) {
            this.card.replaceChildren();

            return;
        }
        const top = this.card.scrollTop;
        this.card.replaceChildren(...(this.selected.type === 'node' ? this.nodeCard(this.platforms.get(this.selected.id)) : this.serverCard(this.servers.get(this.selected.uuid))));
        this.card.scrollTop = top;
    }

    cardHeader(title) {
        return el('header', {}, el('strong', {}, title), el('button', { type: 'button', 'aria-label': this.text.close, title: this.text.close, onclick: () => this.select(null) }, '×'));
    }

    serverCard(server) {
        const { text } = this;
        const row = (name, value) => [el('dt', {}, name), el('dd', {}, value)];
        const status = Object.fromEntries(this.layout.blocks.filter((block) => block.uuid === server.uuid).map((block) => [block.kind, text[block.status]]));
        const pod = (kind) => [
            ...row(text[kind], this.podText(server, kind)),
            ...(server[kind] ? row('', `${status[kind]}, ${text.reserves.replace(':memory', formatMemory(server[kind].memory_bytes))}`) : []),
        ];
        const messages = ['game', 'agent'].filter((kind) => server[kind] && !server[kind].ready && server[kind].message).map((kind) => el('p', {}, server[kind].message));

        return [
            this.cardHeader(this.serverName(server)),
            server.known ? null : el('p', { class: 'pk8s-flag-warning' }, text.unknown_server),
            el('dl', {}, ...pod('game'), ...pod('agent')),
            ...messages,
            server.url ? el('a', { href: server.url }, text.open_server) : null,
        ].filter(Boolean);
    }

    nodeCard(platform) {
        const { text } = this;
        const flag = this.nodeFlag(platform);
        const reserved = formatMemory(reservedMemory(platform));

        return [
            this.cardHeader(this.nodeName(platform)),
            flag && el('p', { class: `pk8s-flag-${flag.tone}` }, flag.text),
            el('p', {}, this.nodeSummary(platform)),
            el('p', {}, platform.node?.memory_bytes ? text.node_memory.replace(':reserved', reserved).replace(':total', formatMemory(platform.node.memory_bytes)) : text.reserves.replace(':memory', reserved)),
            platform.servers.length
                ? el(
                      'ul',
                      {},
                      ...platform.servers.map((server) => {
                          const kinds = ['game', 'agent'].filter((kind) => server[kind] && (server[kind].node || UNPLACED) === platform.id);

                          return el('li', {}, el('button', { type: 'button', class: 'pk8s-link', onclick: () => this.select({ type: 'server', uuid: server.uuid }) }, this.serverName(server)), el('span', {}, kinds.map((kind) => text[kind]).join(' + ')));
                      }),
                  )
                : null,
        ].filter(Boolean);
    }

    toggleFullscreen() {
        if (document.fullscreenElement === this.container) {
            document.exitFullscreen();
        } else {
            this.container.requestFullscreen().catch(() => {});
        }
    }

    dispose() {
        this.resizes.disconnect();
        this.theme.disconnect();
        this.container.removeEventListener('wheel', this.onWheel, { capture: true });
        this.container.removeEventListener('keydown', this.onKey);
        this.stage.dispose();
        this.container.replaceChildren();
        this.container.classList.remove('pk8s-topology', 'pk8s-dark');
    }
}

function place(element, visible, x, y, shiftX, shiftY) {
    element.hidden = !visible;
    if (visible) {
        element.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px) translate(${shiftX}, ${shiftY})`;
    }
}
