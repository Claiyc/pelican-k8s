# Panel plugin plan

**Temporary document.** This file plans an optional Pelican Panel plugin for pelican-k8s. When a phase
lands, its behaviour moves into [ARCHITECTURE.md](ARCHITECTURE.md) and `docs/`, and the phase is marked
done here.

**Status.** P0, P1 and the topology view (UI-12) are done: section 5.10 of ARCHITECTURE.md describes
the extension API, section 9 of [docs/panel.md](docs/panel.md) the plugin. P2 and P3 are not decided
(§8).

## 1. Goal

pelican-k8s knows things the Panel cannot see: that a server waits because no node has room, that its
address will never work, that its local backups disappear with the agent pod. Today an admin learns
this from `kubectl` after a server has already failed, and a user learns little of it.

The plugin answers six questions, each on the Panel page where it comes up:

| Who | Question | Where |
|---|---|---|
| User | Is something wrong that the console does not tell me, and can I do something about it? | Console page (UI-01, UI-02) |
| User | Are my backups safe? | Backups page (UI-03) |
| Admin | What is wrong with this server, and what did Kubernetes make of its settings? | The server's own admin page (UI-04) |
| Admin | Which servers have a problem right now? | The admin server list (UI-05) |
| Admin | Is this node set up right, which allocations cannot work, and does another server fit? | The node's own admin page (UI-06 to UI-09) |
| Admin | Which servers and agents run on which Kubernetes node? | The node's own admin page (UI-12) |

Non-goals:

- changing the Panel (the plugin uses the Panel's plugin system and nothing else)
- making the Panel a Kubernetes console (no pod logs, no events, no YAML, no resource editing)
- acting on the cluster: the plugin only displays (R5)
- a second admin area beside the Panel's own (R4)

## 2. Ground rules

- **R1 Optional.** Every pelican-k8s feature works without the plugin, and the plugin holds no state a
  server needs. Uninstalling it removes UI, nothing else.
- **R2 No cluster credentials in the Panel.** The Panel is the internet-facing component. The plugin
  talks only to the gateway's extension API (§4.3), authenticated with the node's daemon token, the
  same token the Panel already uses for Wings calls. The Panel pod gets no ServiceAccount rights.
- **R3 The gateway decides, the plugin displays.** Allocation rules, placement and resource
  calculations run in Go next to the operator code that enforces them, so the plugin and the operator
  cannot disagree. The plugin maps reason codes to text and renders.
- **R4 On the Panel's pages, through its hooks.** The plugin adds tabs and widgets to the pages where
  the question comes up, with the registration hooks of §3. It adds no pages and no navigation group,
  and it does not change the Panel's own fields, tables or dialogs (X-03, X-05, X-06, X-07).
- **R5 Display only.** No endpoint of the extension API changes anything, and the gateway gets no new
  write permission for it, not even for dry runs. Actions are future options, listed in
  §6.2; each needs its own decision and changes this rule first.
- **R6 Every UI decision has a record.** Each element the plugin adds has a record in §5 with a use
  case and a UI design statement; each element considered and not built has one in §6. A UI change
  without a record, or one that contradicts its record, is not merged: the record changes in the
  same PR.
- **R7 The display test.** An element is shown only when all three hold: the Panel or its console does
  not say it already; someone on that page would do something different because of it; the gateway can
  know it without new write rights. What fails the test goes to §6.
- **R8 Never break the host page.** The plugin sits on pages admins need. Every tab and widget is a
  lazily loaded Livewire component of its own, calls the gateway with a 3 s timeout and catches every
  error, so a slow or broken gateway leaves the Panel's page as it is without the plugin.

## 3. What the plugin system offers

From the Panel's plugin documentation, <https://pelican.dev/docs/panel/advanced/plugins>, and the
source of the Panel version the chart deploys (`v1.0.1`):

| What | How | Stability per the docs |
|---|---|---|
| Layout | `plugins/<id>/` with `plugin.json` (`id`, `name`, `author`, `category`, `namespace`, `class`, optional `panels`, `panel_version`, `api_version`, `composer_packages`, `update_url`) and `src/` | `plugin.json` schema is stable |
| Panels | `admin` (admin area), `app` (server list), `server` (client area, `Server` as tenant) | |
| New pages, resources, widgets | `discoverPages` / `discoverResources` / `discoverWidgets` under `src/Filament/<Panel>/` | discovery is stable |
| Tabs on the admin server and node pages | `registerCustomTabs(TabPosition::After, …)` on `EditServer`, `ViewServer`, `EditNode`, `ViewNode` | best effort |
| Widgets on existing pages | `Console::registerCustomWidgets(ConsoleWidgetPosition::AboveConsole, …)`; `registerCustomHeaderWidgets(…)` on the admin `ListServers` and the server panel's `ListBackups` | best effort |
| Form components, wizard steps | `registerCustomFormComponents(<key>, …)`, `modifyFormComponent`, `registerCustomSteps` on the server and node pages; an unknown key throws while the page renders | best effort, not used (X-03, X-05) |
| Tables | `modifyTable` on some resources, but not on the admin server list or a node's allocations | not used (X-07) |
| Permissions | `Role::registerCustomPermissions`, `Subuser::registerCustomPermissions` | best effort |
| Settings page | `HasPluginSettings` (`getSettingsForm`, `getSettingsFormData`, `saveSettings`) | stable |
| Migrations, views, translations, providers, commands | auto-discovered | stable |
| Install | Admin → Plugins → Import (zip upload or a URL to a zip), Browse (Pelican Hub), or copy into `plugins/` and run `php artisan p:plugin:install`; installs, updates and uninstalls run on the queue worker (§4.6) | |
| Update | `update_url` points to a JSON feed keyed by Panel version (§4.6) | |

The docs name the `CanModify*` and `CanCustomize*` traits in `app/Traits/Filament` as the reference for
the hooks. They call the plugin system "still in development": hooks are kept working on a best-effort
basis, and internal services, models and Filament internals may change in any release. So the plugin
uses few hooks, prefers tabs and widgets over changes to forms, and is tested against the Panel version
the chart deploys (§8, P0).

## 4. Architecture

### 4.1 Components

```
Browser ──► Panel (upstream image)
              └─ plugin pelican-k8s (PHP, Filament)
                    │  HTTPS, node daemon token (Bearer <token>)
                    ▼
            gateway  /api/pelican-k8s/v1/*   (beside the Wings API)
                    │  informer caches, read only
                    ▼
            Kubernetes API: GameServers, GameServerClasses, Nodes, Pods, MetalLB pools
                            with cluster read (§4.5): every namespace's Pods and Services
```

### 4.2 Finding pelican-k8s nodes

The plugin calls `GET /api/pelican-k8s/v1/info` on every Panel node, with that node's daemon token, and
caches the answer for five minutes. A `200` with a known `apiVersion` marks a pelican-k8s node. A
`404` marks a node without the extension API (a Docker Wings node, or an older gateway); the plugin
shows nothing for it and never calls it again within the cache period. When a node does not answer, its
last known result stays and the next try is a minute later, so that a node that is down does not slow
every page. All plugin UI is scoped to
pelican-k8s nodes: on a Docker Wings node and its servers the tabs and widgets are hidden.

### 4.3 Extension API

Routes on the gateway's Panel-facing listener, behind the same node-token check as the Wings routes.
All of them only read; the check is a `POST` because it takes a list. Responses never contain egg
variables, the env Secret, tokens or certificates.

| Method and path | Purpose | Phase |
|---|---|---|
| `GET /info` | pelican-k8s version, extension API version, capabilities, setup facts for UI-06 | P0 |
| `GET /servers` | per server: UUID, the most severe problem (§5.3) and since when; also `GameServer`s the Panel no longer lists | P1 |
| `GET /topology` | Kubernetes nodes, and the agent and game pod of every server for UI-12 | done |
| `GET /servers/{uuid}` | problems, node and why, class, effective resources, pending changes, last exit, last snapshot, endpoints | P1 |
| `POST /allocations/check` | `{allocations: [{ip, port, server?}]}`, at most 1000 → the ones that cannot work, with the reason (§7) | P2 |
| `GET /capacity` | room per Kubernetes node, demand of all servers together, shared addresses | P3 |

The API is versioned by path. `/info` lists the capabilities the gateway has, and the plugin hides
every element whose capability is missing, so a newer plugin works against an older gateway.

The gateway trusts the token holder, which is the Panel. Authorization by Panel user (owner, subuser,
admin role) happens in the plugin before it calls the gateway (UI-11).

### 4.4 Refresh and load

The gateway answers from informer caches and does not call the API server per request. The plugin
caches answers for 10 seconds per node and endpoint. UI-01 and UI-04 poll every 15 seconds and UI-12
every 10 seconds while their page is open, using Livewire polling on their own component, so an open
edit form is not re-rendered. Everything else loads once with the page. No background job runs in the
Panel.

### 4.5 Permissions in the cluster

| Phase | What the gateway needs | Has it today |
|---|---|---|
| P0, P1, UI-12 | read `GameServer`s and Pods in the servers namespace, classes, Nodes | yes |
| P2 | the same, plus MetalLB pools for the pool check | yes, pools with `gateway.metallb.discoverPools` |
| P2 (ports held by other Services), P3 | read Services and Pods in every namespace | no |

The last row is a chart value, `gateway.clusterRead`, default `false`: reading every pod of the cluster
is a lot for the component that faces the Panel. Without it, the elements that need it say what they
cannot check, and everything else works.

### 4.6 Packaging, distribution and updates

The install and update behaviour below was read from the Panel's source (`app/Models/Plugin.php`,
`app/Services/Helpers/PluginService.php`, `app/Filament/Admin/Resources/Plugins/`). The rows on
`panel_version`, the update feed and crashes were checked against `v1.0.1`.

**Code location.** The plugin lives in this repository under `panel-plugin/pelican-k8s/`, because the
extension API and the plugin change together. The source of UI-12's 3D view is beside it, in
`panel-plugin/topology-viewer/`.

**What the Panel does on install, update and uninstall, and what follows for the plugin:**

| Panel behaviour | Consequence for the plugin |
|---|---|
| Install runs `composer require` in the Panel's base path for the `composer_packages` of every loaded plugin; uninstall runs `composer remove` | No `composer_packages`. They need `composer` and a writable app directory in the container, and change the Panel's own dependencies. The plugin uses only what the Panel ships (Laravel's HTTP client, Filament) |
| Install and update run the plugin's migrations and its seeder; uninstall resets the migrations | No migrations, no seeder. Nothing the plugin keeps needs a table: the toggles of UI-10 go to `.env`, which the chart keeps on `/pelican-data` |
| Install and uninstall run `yarn install` and `yarn build` for the whole Panel; for category `plugin` a failed build is only logged | Nothing the plugin shows may need that build. It uses Filament components and Blade (§5.1); the one script, of UI-12, is bundled when the release is packaged and served by a route of the plugin |
| Status and load order are written into `plugins/<id>/plugin.json` under `meta`; the chart keeps `plugins/` on `/pelican-data` | Anything that replaces the plugin folder (an update, the chart, §9) has to keep `meta`, or the Panel treats the plugin as not installed |
| `panel_version` is checked at boot. A mismatch marks the plugin `incompatible`; once it matches again the plugin is `disabled`, and an admin has to enable it by hand | `panel_version` is a caret range from the tested version (`^1.0.1`). An exact version would switch the plugin off at every Panel patch release until someone enables it again |
| `api_version` above the Panel's supported version marks the plugin `incompatible` | `api_version: 1` |
| `panels` limits which Filament panels load the plugin | `panels: ["admin", "server"]` |
| A plugin that throws while booting is marked `crashed` and skipped; an error after boot breaks the page it happened on. `PANEL_PLUGIN_SAFE_MODE=true` boots the Panel without any plugin | R8 for errors after boot. docs/operations.md names both for a Panel that fails after installing or updating the plugin |

**Package.** Each release attaches `pelican-k8s-panel-plugin-<version>.zip` and its SHA-256. The zip
holds the folder `pelican-k8s/` with `plugin.json` (without `meta`), `src/`, `config/`, `lang/`,
`resources/views/` and the bundled 3D view in `resources/dist/`. The Panel accepts `plugin.json` at the
zip root or one directory deep, takes the id from `plugin.json` (`pelican-k8s` matches its id pattern
`^[a-z0-9][a-z0-9._-]*$`) and moves the folder to `plugins/pelican-k8s`. Category `plugin`. The plugin
version is the pelican-k8s version.

**Channels.**

| Channel | How an admin uses it | Integrity |
|---|---|---|
| GitHub release (P0) | Admin → Plugins → Import, either from URL (the release asset URL; the Panel requires the URL to end in `.zip`) or by uploading the zip, then Install | Import checks no checksum; each release has a `.sha256` file, and docs/panel.md the command to check it before uploading |
| Update feed (P0) | The Panel shows Update in its plugin list when the feed offers a newer version | The Panel checks `sha256` when the feed has it; the feed always has it |
| Pelican Hub (branch ready, listing open, §9) | Admin → Plugins → Browse, install from the Hub, which builds the plugin from the branch `pelican-hub` (docs/development.md) | The Hub's feed has a checksum, and the Panel installs nothing from the Hub without one |
| `charts/pelican-panel` (open, §9) | a chart value installs the plugin with the Panel | |

The official plugin repository (`pelican/plugins`) accepts no new plugins, so it is no channel.

**Update feed.** `plugin.json` sets `update_url` to
`https://github.com/Claiyc/pelican-k8s/releases/latest/download/panel-plugin-update.json`. The Panel
fetches it (5 s timeout, cached for 10 minutes, redirects followed), takes the entry whose key is its
exact version without a leading `v`, falls back to the key `"*"`, and offers the update when
`version_compare` finds the entry's `version` newer than the installed one. The release workflow writes
the feed with one entry under `"*"`, the current release:

```json
{
  "*": {
    "version": "X.Y.Z",
    "download_url": "https://github.com/Claiyc/pelican-k8s/releases/download/vX.Y.Z/pelican-k8s-panel-plugin-X.Y.Z.zip",
    "sha256": "<64 hex digits>"
  }
}
```

When a release raises the lower bound of `panel_version`, the feed gets an exact key for each older
Panel version still in use, naming the last plugin version that runs on it. Without that key such a
Panel would install the new version and mark it `incompatible` at the next boot.

**Plugin and gateway versions drift.** An admin updates the plugin in the Panel independently of the
cluster. A plugin newer than its gateway hides what the gateway's `/info` capabilities do not list
(§4.3); a gateway keeps every `/v1` route as long as it serves `/v1`, so an older plugin keeps working.

### 4.7 Gateway unreachable

The admin tabs show one line in place of their content ("The pelican-k8s gateway did not answer:
<error>"). UI-01, UI-02 and UI-05 show nothing: the Panel's own node-offline handling already says it.

## 5. UI decisions

### 5.1 Principles all records follow

- **Quiet when healthy.** Elements that report problems show nothing when there is no problem. No
  green "all good" badges.
- **Every message names who can act.** A message says what happens, whether it resolves by itself and,
  if not, who can fix it: "you" (only for things a user can change) or "an administrator".
- **Severity has one meaning everywhere.** Danger (red): the server cannot work until someone acts.
  Warning (yellow): it waits, or something will be lost, and it may resolve by itself. Info (grey):
  worth knowing, nothing is wrong.
- **Users never see cluster internals.** No node, pod, namespace or class names in the server panel.
- **Native Filament components only.** Sections, infolists, tables, badges; no custom JavaScript, so
  the plugin follows the Panel's theme and dark mode. The 3D view of UI-12 is the one exception: no
  Filament component can draw it. It has the same content as a native list below it, and a new exception
  needs a record that says why.

### 5.2 Record format

Each record states:

- **Where**: page and position
- **Who**: audience and permission (UI-11)
- **Use case**: the situation it serves
- **UI design statement**: what the element shows, and what it deliberately does not
- **States**: what it shows for each condition it can be in
- **Data**: where the information comes from
- **Phase**

### 5.3 Problem catalog

UI-01, UI-04 and UI-05 show the same problems. The gateway derives them from the `GameServer`'s
conditions and sends a code, a severity and the time since when; the plugin holds the texts. A
condition that is not in this table is no problem and appears only among the raw conditions of UI-04.
A suspended server has no problems: it is off on purpose, and its class may run no agent for it
(`suspendScalesToZero`).

| Problem | From | Shown after | Admin | User text (UI-01) |
|---|---|---|---|---|
| No room | `GamePodReady` `Unschedulable` | 1 min | warning, with the scheduler's message | "Your server is waiting for free capacity and starts on its own once there is some. If this lasts, contact an administrator." |
| Image cannot be pulled | `GamePodReady` `ImagePullFailed` | at once | danger, with the image and the registry's message | "The server's Docker image cannot be downloaded. Check the image on the Startup page or contact an administrator." |
| Storage not ready | `GamePodReady` `WaitingForVolume`, `VolumeReady` false | 5 min | warning | "Your server is waiting for its storage. If this lasts, contact an administrator." |
| Start hangs | `GamePodReady` `Starting`, `ShimNotAttached` | 5 min | warning | "The start takes longer than usual. If this lasts, contact an administrator." |
| Agent not running | `AgentReady` false | 3 min | danger | "Console, files and backups are unavailable. An administrator needs to look at this." |
| Address cannot work, server does not start | `ExposureReady` `PortOutOfRange` | at once | danger | "Your server cannot start because its address is not usable. An administrator needs to change it." |
| Address does not work, server runs | `ExposureReady` `AllocationIPNotOnNode`, `AddressMismatch`, `ServiceError`, `Pending` | at once, `Pending` after 2 min | danger | "Players cannot connect: the server's address does not work. An administrator needs to look at this." |
| Node lost | `NodeLost` true | at once | danger | "The machine your server runs on does not respond. An administrator needs to look at this." |
| Moving to its address's node | `RecreatePending` `SharedIPNodeMismatch`, `SharedIPPortsOutdated` | at once | info | "Your server is being restarted to keep its address reachable." |
| Out of memory | `status.process.lastExit.oomKilled`, while the process is offline and nothing started it since | at once | warning | "The server stopped because it ran out of memory." |
| RuntimeClass missing | `RuntimeClassReady` false, while the process is offline | at once | danger | "Your server cannot start. An administrator needs to look at this." |

Deliberately not problems:

- `RecreatePending` with `TemplateChanged`, `AgentTemplateChanged`, `ResizeNeedsRecreate`,
  `RestartRequested` or `TransportChanged`, and `ResizePending`: every chart upgrade sets the first two
  on every running server. As problems they would put a banner in front of every user and fill UI-05
  after each upgrade. UI-04 shows them as "applies at the next stop".
- `DiskShrinkRefused`: the server works, and only an admin can change the setting. UI-04 shows it.
- `Installed` false with `Failed`: the Panel shows a failed install itself.
- `AgentRelocating`: while it delays a start, `GamePodReady` says so.

**Since when.** `lastTransitionTime` moves only when a condition's status changes, not its reason. A
stopped server already has `GamePodReady` false (`NotRequested`), so the time would count from the last
stop, not from the start that is waiting. The gateway counts from the game pod's creation.

### 5.4 Server panel (users)

#### UI-01 Status banner

- **Where**: server panel, console page, `ConsoleWidgetPosition::AboveConsole`.
- **Who**: everyone who can open the server's console; no extra permission. Can be switched off in
  UI-10.
- **Use case**: the server runs, but nobody can connect, because its address does not work: the console
  looks healthy and the user searches the fault in the game. Or a start hangs: the console prints each
  step it waits for once ("The game pod cannot be scheduled yet: 0/3 nodes are available ..."), which
  scrolls away, is written for people who know Kubernetes, and does not say whether to wait or to ask.
- **UI design statement**: one Filament section with the user text of the most severe problem in the
  catalog, coloured by severity. No buttons, no links, no details, no Kubernetes messages. It does not
  repeat start progress: that is the console's job, hence the delays in the catalog.
- **States**: no problem → hidden; server suspended or installing → hidden (the Panel says so);
  gateway unreachable or capability missing → hidden.
- **Data**: `GET /servers/{uuid}`.
- **Phase**: P1.

#### UI-02 Connect address

- **Where**: server panel, console page, `ConsoleWidgetPosition::AboveConsole`, below UI-01.
- **Who**: as UI-01. Can be switched off in UI-10.
- **Use case**: a cloud load balancer assigns its own address or hostname. The Panel shows the
  allocation IP the admin entered, which is not where players connect.
- **UI design statement**: one info line "Players connect to `203.0.113.7:25565`" with Filament's copy
  action. Only for the primary allocation of a server in a `LoadBalancer` class, and only when none of
  its endpoints has the allocation's IP. With `NodePort` and `HostPort`, `status.endpoints` lists every
  address in the class's `externalIPs`, also those that do not reach this server, so it is not shown
  there.
- **States**: the allocation has an alias → hidden (the admin already chose what users see); no endpoint
  yet → hidden; gateway unreachable → hidden.
- **Data**: `GET /servers/{uuid}`; alias from the Panel database.
- **Phase**: P2.

#### UI-03 Local backup warning

- **Where**: server panel, Backups page, above the list (`ListBackups::registerCustomHeaderWidgets`).
- **Who**: everyone who can open the Backups page. Can be switched off in UI-10.
- **Use case**: the Panel's local backups (backup host type `wings`) lie on the agent pod's scratch
  volume. They are lost when that pod is recreated, which a pelican-k8s upgrade does, or moves to
  another node, which any start can do. The Panel goes on listing them as successful, and the user
  finds out when they need one.
- **UI design statement**: one warning: "Backups of this server are stored temporarily and can
  disappear, for example during maintenance. Download the ones you want to keep." No statement about
  single backups: the plugin cannot tell yet which are gone (§9).
- **States**: the server has a local backup, or its next one would be local → shown; only S3 → hidden.
- **Data**: the Panel database (`backups`, `backup_hosts`); from the gateway only the detection of §4.2.
- **Phase**: P0.

### 5.5 Admin panel

#### UI-04 Kubernetes tab on a server

- **Where**: admin panel, a server's edit and view page, last tab, "Kubernetes".
- **Who**: admins with "View Kubernetes" who can open the page.
- **Use case**: an admin gets a ticket "my server won't start". They open the server in the Panel, as
  always, and need to know why it is in its state and what to change.
- **UI design statement**: an infolist, in this order, each part hidden when it has nothing to say:
  1. *Problems*: from the catalog, with the Kubernetes message and one sentence on the fix, linking to
     the matching section of the docs.
  2. *Scheduling*: Kubernetes node, the class name, and the *Node constraint* its address sets ("Node
     announcing 10.0.0.5 (shared with 3 other servers)", "Node address 192.168.1.20 (node-c)").
  3. *Resources*: a table with memory, CPU and disk: Panel limit, limit, request. Disk: the size of the
     PersistentVolumeClaim, and `DiskShrinkRefused` as a sentence.
  4. *Pending changes*: changes that are saved but not applied (`RecreatePending`,
     `ResizePending`).
  5. *Unsupported settings*: Panel settings the server has that Kubernetes ignores: swap, IO weight, CPU
     pinning, mounts. The OOM killer setting is not listed: the Panel's default is the ignored value,
     so the line would appear on nearly every server.
  6. *Last exit*: code, time, out of memory. *Last volume snapshot*: time, when the class has a
     schedule.
  7. *Conditions*: the raw list (type, status, reason, message), collapsed.
- **States**: no `GameServer` → "GameServer not found", and that the gateway
  creates it at its next synchronization; gateway too old for `/servers` → a line that says so; gateway
  unreachable → §4.7; Docker Wings node → no tab.
- **Data**: `GET /servers/{uuid}`; settings and mounts from the Panel database.
- **Phase**: P1.

#### UI-05 Servers with problems

- **Where**: admin panel, server list, above the table (`ListServers::registerCustomHeaderWidgets`).
- **Who**: admins with "View Kubernetes"; only servers on nodes they can access.
- **Use case**: an admin wants to know which servers have a problem before the tickets arrive, for
  example after a node went down.
- **UI design statement**: a small table: server (links to UI-04), problem, since when. Sorted by
  severity, then age; ten rows, then "and N more". No filters, no columns that the server list below
  already has.
- **States**: no problems → hidden; gateway unreachable → hidden.
- **Data**: `GET /servers`.
- **Phase**: P1.

#### UI-06 Kubernetes tab on a node: setup

- **Where**: admin panel, a node's edit and view page, last tab, "Kubernetes", first section.
- **Who**: admins with "View Kubernetes" who can open the page.
- **Use case**: an admin has set up pelican-k8s, or changed it, and wants to know what will fail later.
  The Panel's own node overview cannot say: it shows the advertised Wings version, and the CPU count
  and kernel of the one machine the gateway runs on.
- **UI design statement**: one line with the pelican-k8s version and Kubernetes nodes ready / total.
  Below it the findings, each one sentence on what is wrong and one on the fix, with a link to the docs:
  - backups of this node are stored locally (UI-03), unless it has an S3 backup host
  - the default class does not exist, so servers without a class of their own cannot start
  - the default class is `LoadBalancer`, but neither `externalIPs` nor MetalLB pool discovery is set, so
    the Panel offers node addresses for allocations
  - the port range in which users may create allocations lies outside the NodePort range
    (`gateway.nodePortRange`) of a `NodePort` default class
  - Panel mounts are assigned to this node; they have no effect
  - servers on the cluster that the Panel does not list on this node (`Orphaned`), with their names, for
    those who may see the server list: they keep their volume and their address, and nothing in the
    Panel shows them
  - the plugin is newer than the gateway, and which elements are hidden because of it
- **States**: no findings → only the first line; the servers cannot be read → a line with the error below
  the findings; gateway unreachable → §4.7.
- **Data**: `GET /info`, `GET /servers`; backup hosts, mounts and the port range from the Panel.
- **Phase**: P0 (backups, addresses, port range, mounts, versions), P1 (orphaned servers).

#### UI-07 Kubernetes tab on a node: allocations that cannot work

- **Where**: the tab of UI-06, second section.
- **Who**: as UI-06.
- **Use case**: the Panel accepts any IP and port as an allocation. Whether it works depends on the
  exposure mode of the class and on the cluster, and today a wrong one shows only once a server that
  uses it fails. The admin wants to find them while they are still free.
- **UI design statement**: a table with only the allocations that fail a check of §7: address, server or
  "free", reason. Assigned allocations are checked against their server's class, free ones against the
  default class, which every new server gets; a sentence above the table says so. The table fixes
  nothing: the Panel's own allocation list is on the same page.
- **States**: none fail → the section is hidden; a check that cannot run → one line naming what is
  missing (for example MetalLB pool discovery); gateway unreachable → §4.7.
- **Data**: allocations from the Panel database, `POST /allocations/check`.
- **Phase**: P2.

#### UI-08 Kubernetes tab on a node: room

- **Where**: the tab of UI-06, third section.
- **Who**: as UI-06.
- **Use case**: an admin wants to add a server and asks whether it fits. The Panel's node overview adds
  up the memory of all Kubernetes nodes, which hides that 12 GiB free on three nodes do not hold one
  12 GiB server. And stopped servers reserve nothing, so a cluster can look empty at noon and be too
  small in the evening.
- **UI design statement**: two sentences: "The largest server that fits now has 12 GiB of memory." and
  "With all servers on, they reserve 96 of 64 GiB." (a warning above 100 %). Below them a table, one row
  per Kubernetes node: name, ready, free and total memory, free and total CPU, running servers. No
  charts, no split by kind of pod: cluster monitoring does that better.
- **States**: no `gateway.clusterRead` → only the second sentence, with a hint on how to enable the
  rest; gateway unreachable → §4.7.
- **Data**: `GET /capacity`.
- **Phase**: P3.

#### UI-09 Kubernetes tab on a node: shared addresses

- **Where**: the tab of UI-06, fourth section.
- **Who**: as UI-06.
- **Use case**: under `LoadBalancer` with `Local` and a sharing annotation, all servers on one IP run
  on one node, and the one that does not fit stays `Pending` ([classes.md, "Planning addresses under
  Local"](docs/classes.md#planning-addresses-under-local)). The admin needs to see it before starting
  all of them on a busy evening.
- **UI design statement**: a table, one row per IP whose servers do not fit on one node together:
  address, servers, memory they reserve together, the size of the largest node, by how much it is
  short. The rows expand to the servers. It suggests no moves: allocations remain the admin's choice
  (classes.md).
- **States**: every group fits → the section is hidden; gateway unreachable → §4.7.
- **Data**: `GET /capacity`.
- **Phase**: P3.

#### UI-12 Topology tab on a node

- **Where**: admin panel, a node's edit and view page, its own tab, "Topology", after "Kubernetes".
- **Who**: admins with "View Kubernetes" and the Panel's permission to list servers, since it names them.
- **Use case**: an admin wants to see how servers and agents are spread over the Kubernetes nodes, for
  example before draining a node, or to find servers whose agent and game run apart. The Panel knows one
  node, and `kubectl` gives lists of pods.
- **UI design statement**: an interactive 3D view. A platform per Kubernetes node, a block per game pod,
  as high as the memory it reserves, a small cylinder per agent pod, a line between the two when they run
  on different nodes, and a platform of its own for pods that wait for a node. A click shows the details
  of a node or server, with a link to the server's page. It shows only pods of pelican-k8s and moves
  nothing.
- **States**: no WebGL → the list, which has the same content; no nodes → a line that says so; gateway too
  old → no tab; gateway unreachable → §4.7.
- **Data**: `GET /topology`.
- **Phase**: outside the phases, done.

### 5.6 Plugin settings and permissions

#### UI-10 Plugin settings

- **Where**: the plugin's settings page (`HasPluginSettings`), opened from the Panel's plugin list.
- **Who**: admins who may manage plugins.
- **Use case**: an admin installs the plugin and wants to confirm it found the pelican-k8s nodes, and
  decide what users see (some hosters prefer that users only see the Panel's own state).
- **UI design statement**: a read-only list of Panel nodes with "pelican-k8s" and its version, or "not
  pelican-k8s". Three toggles, all on by default: status banner (UI-01), connect address (UI-02), local
  backup warning (UI-03); each comes with its element. Nothing else: everything else comes from the cluster.
- **States**: no pelican-k8s node found → a warning explaining what detection calls and linking to the
  install docs.
- **Data**: `GET /info` per node; the toggles are stored in `.env` (§4.6).
- **Phase**: P0.

#### UI-11 Permission

- **Where**: the Panel's role editor (admin roles) via `Role::registerCustomPermissions`.
- **Who**: admins who edit roles.
- **Use case**: a hoster's support staff should see why servers fail, others should not see the cluster.
- **UI design statement**: one permission, "View Kubernetes", for UI-04 to UI-09 and UI-12, on top of
  the Panel's own permission for the page. Root admins have it. No subuser permission: UI-01 to UI-03
  follow the access to their page and contain nothing a user of the server should not see.
- **Phase**: P0.

## 6. Not in the first version

### 6.1 Rejected and deferred UI decisions

#### X-01 Class editor and class page (rejected)

- **Use case**: an admin wants to tune or look up a class (overheads, snapshot schedule, egress).
- **Why not**: a class controls egress CIDRs, `network.enabled`, `install.runAsRoot`, seccomp and
  storage. Editing classes from the Panel turns a compromised Panel admin account into weakened
  cluster security policy, and GitOps would revert the edits. A read-only page repeats YAML to the
  people who wrote it, with generated sentences that have to stay in step with classes.md. UI-04 shows
  what the class means for a server.

#### X-02 Request and limit fields per server (rejected)

- **Use case**: an admin wants one server to reserve more CPU than its class gives.
- **Why not**: per-server overrides undermine classes as policy, and using them well needs knowledge of
  the scheduler. A different need is a different class. UI-04 shows the effective values instead.

#### X-03 Marking ignored settings in the Panel's server form (rejected)

- **Use case**: an admin sets swap and expects it to apply.
- **Why not**: possible with `registerCustomFormComponents('advanced_limits', …)`, but a key the Panel
  renames makes the server's edit page throw, on Docker Wings nodes too (R8). UI-04 lists the ignored
  settings a server has, one tab away.

#### X-04 Users choose their class (rejected)

- **Use case**: a user wants better hardware for their server.
- **Why not**: classes carry cost and policy; that is a hoster decision (plans, products) and belongs
  in billing systems that drive the Panel, not in the plugin.

#### X-05 Class select in the Panel's server creation form (rejected)

- **Use case**: an admin picks the class while creating a server.
- **Why not**: the wizard has hooks for steps and fields, but the Panel calls the gateway during
  creation and its request has no place for a class. The choice would arrive after the volume was
  created with the default class. X-11 is the way to get there.

#### X-06 Checks inside the Panel's allocation form and transfer dialog (rejected)

- **Use case**: an admin adds allocations or starts a transfer to the cluster and wants the checks
  there.
- **Why not**: neither has a hook. UI-07 shows the result on the same page as the allocation list. A
  second "add allocations" form in the plugin is an action (X-14).

#### X-07 Kubernetes columns in the Panel's server tables (rejected)

- **Use case**: an admin wants to see problems in the Panel's own server list.
- **Why not**: the admin server list has no table hook. UI-05 sits above it.

#### X-08 Snapshots: list and restore (deferred)

- **Use case**: a user broke their world and an hourly snapshot exists.
- **Why deferred**: a restore replaces the volume of a server that has an agent, maybe running work,
  and Panel backups; it needs its own design in the operator first. A list without a restore leads
  nowhere, so UI-04 shows only when the last snapshot was taken.

#### X-09 Pod logs, events and a YAML view (rejected)

- **Use case**: an admin wants to debug without `kubectl`.
- **Why not**: §1 non-goal. The game's log is the console; logs of pelican-k8s components belong in the
  cluster's logging. Events mostly repeat what the conditions say; where a condition says too little, as
  with image pulls, the condition gets better (§5.3).

#### X-13 Hint in the creation wizard that a server will not fit (deferred)

- **Use case**: an admin enters 32 GiB and learns after creation that no node has that much.
- **Why deferred**: the best place for UI-08's first sentence, but it needs the form hook of X-03, with
  the same risk. Decided after P3, when it is clear how stable the form keys are.

### 6.2 Future options: actions in the Panel

The first version only displays (R5). Two extensions are kept open. Neither is planned into a phase;
display records and the extension API do not have to change for them.

**Option B: display plus class change.** Adds X-10 only. The next step if admins ask for it once UI-04
and UI-07 are in use.

**Option C: all actions.** Adds X-11, X-12 and X-14 to option B. X-12 carries the most risk and can be
left out on its own.

Both need: write endpoints in the extension API, a permission per kind of action beside "View
Kubernetes", a confirmation that says whether the action can be undone, and an entry in the Panel's
activity log.

#### X-10 Change a server's class (option B)

- **Use case**: an admin moves a server to another class, today with `kubectl edit`.
- **What it needs**: a preflight that shows, before the change, whether the server's allocations work
  with the new class (§7), which resources change, that the volume keeps its storage class, and when the
  change applies. Without it the Panel is no better than `kubectl`.
- **Where**: a header action in UI-04.

#### X-11 Class by egg for new servers (option C)

- **Use case**: Minecraft servers get a class with SSD storage, everything else the default class. Today
  the class can be changed only after the volume was created.
- **What it needs**: the gateway chooses the class when it creates the `GameServer`, so the rules (egg
  UUID → class) are a chart value of the gateway first. That works without the plugin (R1) and with
  GitOps, and gets its own issue. Option C adds editing the rules in the Panel, only where Helm or Argo
  CD does not manage them.

#### X-12 Delete volumes left by deleted servers (option C)

- **Use case**: with `deletionPolicy: Retain`, volumes of deleted servers add up, and the admin wants to
  delete some.
- **What it needs**: an answer to the main risk. `Retain` is the safety net for a server that was
  deleted in the Panel by mistake or by an attacker, and a delete button in the same Panel removes the
  net. A minimum age before a volume can be deleted would keep most of it. Until then,
  `docs/operations.md` gets the `kubectl` commands to list and delete them.

#### X-14 Add allocations with checks (option C)

- **Use case**: an admin adds ports and wants to know before saving which of them cannot work.
- **What it needs**: a copy of the Panel's allocation form that creates allocations through the Panel's
  internal services, which may change in any release. UI-07 shows the same result right after saving.

## 7. Allocation checks

`POST /allocations/check` answers from what the gateway reads, with the rules shared with the operator.
It reports only what makes an allocation unusable for every server of the class.

| Code | Modes | Detection |
|---|---|---|
| `IPNotInPool` | LoadBalancer | the IP is in no MetalLB pool. Compared with the pools' ranges, not with the list `/api/system/ips` offers, which stops at `maxAddresses`. Not checked when `gateway.externalIPs` or the class's `externalIPs` is set, or without pool discovery |
| `PortOutsideNodePorts` | NodePort | the port is outside the NodePort range. The API does not tell the range, so it is the chart value `gateway.nodePortRange`, default `30000-32767` |
| `NodePortTaken` | NodePort | a Service that is not this server's holds the port. Only with `gateway.clusterRead` |
| `AllocationIPNotOnNode` | NodePort, HostPort (`Local`, more than one node) | no node has the IP as InternalIP or ExternalIP |

Not checked:

- **With a dry run.** Asking the API server to dry-run a Service per port would be exact, but it needs
  the right to create Services, which dry runs share with real ones, and one request per port: up to
  1000 for one page view.
- **Whether a node is full, a volume lies elsewhere, or a host port is taken.** These depend on the
  server and the moment, not on the allocation. UI-04 shows them once a server waits, UI-09 for shared
  addresses.

## 8. Phases

Each phase merges on its own and leaves the plugin usable. Gateway changes come with Go unit tests;
the plugin gets a CI job that starts the chart's Panel image with the plugin installed against a fake
gateway and checks that every page it touches renders, also with the gateway down (R8).

- **P0 Foundation** (done): `/info` and the extension API's routing and auth; plugin skeleton (`plugin.json`,
  panels `admin` and `server`), node detection (§4.2), UI-03, UI-06, UI-10, UI-11; release workflow for
  the zip, its SHA-256 and the update feed (§4.6); install and update docs; CI job. Done when the
  plugin installs into the chart's Panel from the release URL, updates through the feed, and shows
  UI-06 for a kind cluster. Still to be seen after the first releases: the install
  from the release, the update through the feed, and the tabs on a real cluster. The tests use a
  stand-in gateway.
- **P1 Problems** (done): the operator's `ImagePullFailed` first, as its own PR; then `/servers`,
  `/servers/{uuid}`, the catalog of §5.3, UI-01, UI-04, UI-05, orphaned servers in UI-06.
- **P2 Addresses**: `/allocations/check` (§7), UI-07, UI-02.
- **P3 Room**: `/capacity`, `gateway.clusterRead`, UI-08, UI-09.

P0 and P1 need no new cluster permission and answer the questions tickets are about. Whether P2 and P3
are worth building is decided once P0 and P1 have been in use, and so are the actions of §6.2.

## 9. Open questions

- **Which local backups are gone.** A local backup finished before the current agent pod was created is
  gone, so UI-03 could name the lost ones. Backups that came with an incoming transfer are the
  exception, since they are older than the pod they lie on.
- **Install cost in the container.** Every plugin install and uninstall runs `yarn install` and
  `yarn build` for the whole Panel (§4.6). The upstream image has `yarn`; how long the build takes on
  the queue worker, how much memory it needs, and whether a failed build leaves the Panel's assets
  intact is not measured yet.
- **Pelican Hub listing.** A listing gives in-panel install from Browse. Each release prepares the
  branch the Hub builds from (docs/development.md). Creating the listing needs a Discord account with
  GitHub connected, and the Hub's team reviews every version. Whether they accept a branch of this
  repository, rather than a repository of its own, shows with the first submission. The Hub's feed has
  only the key `"*"`, so it cannot offer older Panels an older plugin version.
- **Installing with the chart.** Whether `charts/pelican-panel` should offer to install the plugin: an
  init container placing the release zip's folder in `plugins/` when the version differs, keeping
  `meta` in `plugin.json`, and running `p:plugin:install` only while the plugin is not installed.
  Without that care every pod start would reinstall it (composer, migrations, `yarn build`).
