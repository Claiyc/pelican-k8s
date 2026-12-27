import {
    CatmullRomCurve3,
    Color,
    CylinderGeometry,
    DirectionalLight,
    ExtrudeGeometry,
    Group,
    HemisphereLight,
    Mesh,
    MeshBasicMaterial,
    MeshStandardMaterial,
    PCFShadowMap,
    PerspectiveCamera,
    Raycaster,
    RingGeometry,
    Scene,
    ShadowMaterial,
    PlaneGeometry,
    Shape,
    TubeGeometry,
    Vector2,
    Vector3,
    WebGLRenderer,
} from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { RoundedBoxGeometry } from 'three/addons/geometries/RoundedBoxGeometry.js';
import { Blocks } from './blocks.js';
import { BLOCK, MAX_HEIGHT, PLATFORM_HEIGHT, UNPLACED } from './layout.js';

const THEMES = {
    light: { ground: '#f4f5f7', platform: '#ffffff', edge: '#c9ced8', blocked: '#dc3c3d', cordoned: '#fbb315', link: '#5b7fd6', select: '#1d4ed8', sky: 1.9, sun: 2.1, shadow: 0.16 },
    dark: { ground: '#18181b', platform: '#33343b', edge: '#50525c', blocked: '#dc3c3d', cordoned: '#fbb315', link: '#8fb0ff', select: '#ffffff', sky: 1.5, sun: 2.2, shadow: 0.4 },
};
const STATUS = { running: '#0aac23', changing: '#fbb315', blocked: '#dc3c3d' };
const AGENT = '#4f7fe8';

const FIELD_OF_VIEW = 32;
const DIRECTION = new Vector3(0.3, 0.85, 1).normalize();
const FLY_MS = 700;
/** The view's middle, in -1 to 1, is above the canvas's: the front label and the legend need the room below. */
const MIDDLE = 0.13;

const now = () => performance.now();

/** The WebGL part: platforms, blocks, links, camera and picking. It draws only when something changes. */
export class Stage {
    focused = { uuids: null, marked: null };

    /**
     * @param {HTMLCanvasElement} canvas
     * @param {{onFrame: () => void, onHover: (target: object|null, event: PointerEvent) => void, onSelect: (target: object|null) => void}} events
     */
    constructor(canvas, events) {
        this.canvas = canvas;
        this.events = events;
        this.renderer = new WebGLRenderer({ canvas, antialias: true, alpha: true });
        this.renderer.shadowMap.enabled = true;
        this.renderer.shadowMap.type = PCFShadowMap;

        this.scene = new Scene();
        this.camera = new PerspectiveCamera(FIELD_OF_VIEW, 1, 0.1, 1000);
        this.sky = new HemisphereLight('#ffffff', '#8b93a7');
        this.sun = new DirectionalLight('#ffffff');
        this.sun.castShadow = true;
        this.sun.shadow.mapSize.set(2048, 2048);
        this.sun.shadow.radius = 4;
        this.sun.shadow.normalBias = 0.04;
        this.floor = new Mesh(new PlaneGeometry(1, 1).rotateX(-Math.PI / 2), new ShadowMaterial());
        this.floor.receiveShadow = true;
        this.platforms = new Group();
        this.links = new Group();
        this.ring = new Mesh(new RingGeometry(0.84, 0.94, 48).rotateX(-Math.PI / 2), new MeshBasicMaterial());
        this.ring.visible = false;
        this.scene.add(this.sky, this.sun, this.sun.target, this.floor, this.platforms, this.links, this.ring);

        const still = matchMedia('(prefers-reduced-motion: reduce)');
        this.animate = () => !still.matches && document.visibilityState === 'visible';
        const material = () => new MeshStandardMaterial({ roughness: 0.5, metalness: 0.05 });
        this.blocks = {
            game: new Blocks(this.scene, new RoundedBoxGeometry(BLOCK, 1, BLOCK, 3, 0.07).translate(0, 0.5, 0), material(), this.animate),
            agent: new Blocks(this.scene, new CylinderGeometry(0.2, 0.2, 1, 28).translate(0, 0.5, 0), material(), this.animate),
        };

        this.controls = new OrbitControls(this.camera, canvas);
        this.controls.enableDamping = true;
        this.controls.dampingFactor = 0.12;
        this.controls.maxPolarAngle = Math.PI * 0.46;
        this.controls.zoomToCursor = true;
        this.controls.addEventListener('change', () => this.invalidate());
        this.controls.addEventListener('start', () => (this.flight = null));

        this.raycaster = new Raycaster();
        this.listen();
        this.setTheme(false);
        this.radius = 0;
    }

    listen() {
        let pressed = null;
        this.canvas.addEventListener('pointerdown', (event) => (pressed = [event.clientX, event.clientY]));
        this.canvas.addEventListener('pointermove', (event) => {
            if (event.buttons === 0) {
                this.events.onHover(this.pick(event), event);
            }
        });
        this.canvas.addEventListener('pointerleave', (event) => this.events.onHover(null, event));
        this.canvas.addEventListener('click', (event) => {
            // The end of a drag is no click.
            if (pressed && Math.hypot(event.clientX - pressed[0], event.clientY - pressed[1]) < 5) {
                this.events.onSelect(this.pick(event));
            }
        });
    }

    /** @returns {{type: 'server', block: object}|{type: 'node', id: string}|null} */
    pick(event) {
        const box = this.canvas.getBoundingClientRect();
        this.raycaster.setFromCamera(new Vector2(((event.clientX - box.left) / box.width) * 2 - 1, 1 - ((event.clientY - box.top) / box.height) * 2), this.camera);
        const meshes = [this.blocks.game.mesh, this.blocks.agent.mesh, ...this.platforms.children];
        const [hit] = this.raycaster.intersectObjects(meshes, false);
        if (!hit) {
            return null;
        }
        if (hit.instanceId === undefined) {
            return { type: 'node', id: hit.object.userData.id };
        }
        const block = (hit.object === this.blocks.game.mesh ? this.blocks.game : this.blocks.agent).at(hit.instanceId);

        return block && { type: 'server', block };
    }

    setTheme(dark) {
        this.theme = dark ? THEMES.dark : THEMES.light;
        this.sky.intensity = this.theme.sky;
        this.sun.intensity = this.theme.sun;
        this.floor.material.opacity = this.theme.shadow;
        this.ring.material.color.set(this.theme.select);
        if (this.layout) {
            this.build();
        }
        this.invalidate();
    }

    setLayout(layout) {
        const first = !this.layout;
        this.layout = layout;
        const time = now();
        for (const kind of ['game', 'agent']) {
            this.blocks[kind].update(layout.blocks.filter((block) => block.kind === kind), time);
        }
        this.build();

        const { radius } = layout;
        this.floor.scale.setScalar(radius * 12);
        this.controls.maxDistance = radius * 8;
        this.controls.minDistance = 4;
        this.camera.far = radius * 30;
        this.sun.position.set(-0.5, 1.4, 0.75).multiplyScalar(radius * 1.5);
        Object.assign(this.sun.shadow.camera, { left: -radius, right: radius, top: radius, bottom: -radius, near: 0.1, far: radius * 5 });
        this.sun.shadow.camera.updateProjectionMatrix();
        if (first || Math.abs(radius - this.radius) > 0.01) {
            this.radius = radius;
            this.fit(!first);
        }
        this.invalidate();
    }

    /** Platforms and links are few and cheap, so they are made anew with every change. */
    build() {
        const { theme } = this;
        clear(this.platforms);
        clear(this.links);
        const [any] = this.layout.platforms;
        if (any) {
            const geometry = slab(any.width, any.depth);
            for (const platform of this.layout.platforms) {
                const unplaced = platform.id === UNPLACED;
                const mesh = new Mesh(geometry, [
                    new MeshStandardMaterial({ color: theme.platform, roughness: 0.85, transparent: unplaced, opacity: unplaced ? 0.45 : 1 }),
                    new MeshStandardMaterial({ color: this.edgeColor(platform), roughness: 0.7 }),
                ]);
                mesh.position.set(platform.x, 0, platform.z);
                mesh.castShadow = !unplaced;
                mesh.receiveShadow = true;
                mesh.userData = { id: platform.id, platform };
                this.platforms.add(mesh);
            }
        }
        for (const link of this.layout.links) {
            const start = new Vector3(link.from.x, link.from.y + link.from.height, link.from.z);
            const end = new Vector3(link.to.x, link.to.y + link.to.height, link.to.z);
            const top = start.clone().lerp(end, 0.5);
            top.y = Math.max(start.y, end.y) + Math.min(4, start.distanceTo(end) * 0.28);
            const line = new Mesh(new TubeGeometry(new CatmullRomCurve3([start, top, end]), 40, 0.028, 8), new MeshBasicMaterial({ color: theme.link, transparent: true }));
            line.userData = { uuid: link.uuid };
            this.links.add(line);
        }
        this.highlight(this.focused);
    }

    edgeColor({ id, node }) {
        const { blocked, cordoned, edge } = this.theme;
        if (id === UNPLACED) {
            return this.layout.blocks.some((block) => block.platform === UNPLACED && block.status === 'blocked') ? blocked : edge;
        }
        if (!node?.ready) {
            return blocked;
        }

        return node.schedulable ? edge : cordoned;
    }

    /**
     * Fades everything that is not in the set, and marks one server.
     *
     * @param {{uuids: Set<string>|null, marked: string|null}} focused
     */
    highlight(focused) {
        this.focused = focused;
        const { theme } = this;
        const away = new Color(theme.platform).lerp(new Color(theme.edge), 0.45);
        const isIn = (uuid) => !focused.uuids || focused.uuids.has(uuid);
        const painter = (block, color) => {
            color.set(block.kind === 'agent' && block.status === 'running' ? AGENT : STATUS[block.status]);
            if (!isIn(block.uuid)) {
                color.lerp(away, 0.86);
            }
        };
        this.blocks.game.paint(painter);
        this.blocks.agent.paint(painter);
        for (const link of this.links.children) {
            link.material.opacity = isIn(link.userData.uuid) ? 0.9 : 0.08;
        }
        this.invalidate();
    }

    /** The view of the whole cluster. */
    fit(fly = true) {
        this.frame(this.layout.platforms, DIRECTION, 0.9, fly);
    }

    /** A closer view of one platform, from where the camera is. */
    focus(id) {
        const platform = this.layout.platforms.find((candidate) => candidate.id === id);
        if (platform) {
            this.frame([platform], this.camera.position.clone().sub(this.controls.target).normalize(), 0.6, true);
        }
    }

    /** Moves the camera so that the platforms fill the given share of the view, seen from `direction`. */
    frame(platforms, direction, share, fly) {
        const corners = platforms.flatMap(({ x, z, width, depth }) =>
            [-1, 1].flatMap((i) => [-1, 1].flatMap((j) => [0, MAX_HEIGHT].map((y) => new Vector3(x + (i * width) / 2, y, z + (j * depth) / 2)))),
        );
        if (!corners.length) {
            return;
        }
        const camera = new PerspectiveCamera(FIELD_OF_VIEW, this.camera.aspect, 0.1, 10000);
        const target = corners.reduce((sum, corner) => sum.add(corner), new Vector3()).divideScalar(corners.length).setY(0);
        const extent = (distance) => {
            camera.position.copy(direction).multiplyScalar(distance).add(target);
            camera.lookAt(target);
            camera.updateMatrixWorld();
            const seen = corners.map((corner) => corner.clone().project(camera));
            const inFront = corners.every((corner) => corner.clone().applyMatrix4(camera.matrixWorldInverse).z < -0.1);

            return { inFront, x: seen.map((point) => point.x), y: seen.map((point) => point.y) };
        };
        const middle = (values) => (Math.min(...values) + Math.max(...values)) / 2;
        const right = new Vector3(direction.z, 0, -direction.x).normalize();
        const forward = new Vector3(-direction.x, 0, -direction.z).normalize();
        const half = Math.tan((FIELD_OF_VIEW * Math.PI) / 360);
        let distance = 0;
        for (let round = 0; round < 4; round++) {
            let [near, far] = [1, this.layout.radius * 20];
            for (let i = 0; i < 24; i++) {
                distance = (near + far) / 2;
                const { inFront, x, y } = extent(distance);
                const fits = inFront && Math.max(...x.map(Math.abs)) < share && Math.max(...y.map((value) => Math.abs(value - MIDDLE))) < share * 0.8;
                [near, far] = fits ? [near, distance] : [distance, far];
            }
            const { x, y } = extent(distance);
            target.addScaledVector(right, middle(x) * half * camera.aspect * distance);
            target.addScaledVector(forward, ((middle(y) - MIDDLE) * half * distance) / direction.y);
        }
        this.moveTo(target, direction.clone().multiplyScalar(distance).add(target), fly);
    }

    zoom(factor) {
        const { target } = this.controls;
        const offset = this.camera.position.clone().sub(target);
        offset.setLength(Math.min(this.controls.maxDistance, Math.max(this.controls.minDistance, offset.length() * factor)));
        this.moveTo(target.clone(), offset.add(target), true);
    }

    moveTo(target, position, fly) {
        this.flight = { start: now(), ms: fly && this.animate() ? FLY_MS : 0, fromTarget: this.controls.target.clone(), fromPosition: this.camera.position.clone(), target, position };
        this.invalidate();
    }

    resize(width, height) {
        if (!width || !height) {
            return;
        }
        this.renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
        this.renderer.setSize(width, height, false);
        const aspect = width / height;
        const refit = this.layout && Math.abs(aspect - this.camera.aspect) > 0.01;
        this.camera.aspect = aspect;
        this.camera.updateProjectionMatrix();
        if (refit) {
            this.fit(false);
        }
        this.invalidate();
    }

    /** Screen position in CSS pixels of a point, and how many pixels one unit is there. */
    project(x, y, z) {
        const point = new Vector3(x, y, z);
        const distance = point.distanceTo(this.camera.position);
        point.project(this.camera);
        const { clientWidth, clientHeight } = this.canvas;

        return {
            x: ((point.x + 1) / 2) * clientWidth,
            y: ((1 - point.y) / 2) * clientHeight,
            unit: clientHeight / (2 * Math.tan((FIELD_OF_VIEW * Math.PI) / 360) * distance),
            visible: point.z < 1 && Math.abs(point.x) < 1.1 && Math.abs(point.y) < 1.1,
        };
    }

    invalidate() {
        this.pending ??= requestAnimationFrame(() => {
            this.pending = null;
            this.draw();
        });
    }

    draw() {
        const time = now();
        let again = false;
        if (this.flight) {
            const { start, ms, fromTarget, fromPosition, target, position } = this.flight;
            const t = ms ? Math.min(1, (time - start) / ms) : 1;
            const k = 1 - (1 - t) ** 3;
            this.controls.target.lerpVectors(fromTarget, target, k);
            this.camera.position.lerpVectors(fromPosition, position, k);
            if (t === 1) {
                this.flight = null;
            }
            again = t < 1;
        }
        // With damping, update() keeps reporting changes until the camera rests.
        again = this.controls.update() || again;
        const game = this.blocks.game.step(time);
        const agent = this.blocks.agent.step(time);
        // Links join the final positions, so they wait for the blocks.
        this.links.visible = !game && !agent;

        const marked = this.focused.marked;
        const under = marked && (this.blocks.game.current(`${marked}/game`) ?? this.blocks.agent.current(`${marked}/agent`));
        this.ring.visible = Boolean(under);
        if (under) {
            this.ring.position.set(under.x, PLATFORM_HEIGHT + 0.012, under.z);
        }

        this.renderer.render(this.scene, this.camera);
        this.events.onFrame();
        if (again || game || agent) {
            this.invalidate();
        }
    }

    dispose() {
        cancelAnimationFrame(this.pending);
        this.pending = 0;
        this.controls.dispose();
        clear(this.platforms);
        clear(this.links);
        this.blocks.game.dispose();
        this.blocks.agent.dispose();
        for (const mesh of [this.floor, this.ring]) {
            mesh.geometry.dispose();
            mesh.material.dispose();
        }
        this.sun.dispose();
        this.renderer.dispose();
        // Browsers allow only a few WebGL contexts per page.
        this.renderer.forceContextLoss();
    }
}

function clear(group) {
    while (group.children.length) {
        const [mesh] = group.children;
        group.remove(mesh);
        mesh.geometry.dispose();
        [mesh.material].flat().forEach((material) => material.dispose());
    }
}

function slab(width, depth) {
    const radius = 0.4;
    const [w, d] = [width / 2, depth / 2];
    const shape = new Shape();
    shape.moveTo(-w + radius, -d);
    shape.lineTo(w - radius, -d).absarc(w - radius, -d + radius, radius, -Math.PI / 2, 0);
    shape.lineTo(w, d - radius).absarc(w - radius, d - radius, radius, 0, Math.PI / 2);
    shape.lineTo(-w + radius, d).absarc(-w + radius, d - radius, radius, Math.PI / 2, Math.PI);
    shape.lineTo(-w, -d + radius).absarc(-w + radius, -d + radius, radius, Math.PI, Math.PI * 1.5);

    return new ExtrudeGeometry(shape, { depth: PLATFORM_HEIGHT, bevelEnabled: false, curveSegments: 10 }).rotateX(-Math.PI / 2);
}
