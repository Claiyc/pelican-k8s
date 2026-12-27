<?php

/*
 * Renders the Panel pages the plugin touches, in a real Panel with the packaged plugin installed.
 * hack/test-panel-plugin.sh runs it, one PHP process per scenario, because the Panel registers the
 * plugin once per process:
 *
 *   php check.php prepare <plugin.zip>   database, test data and plugin import
 *   php check.php list                   the scenario names
 *   php check.php <scenario>
 *
 * The gateway is Laravel's HTTP fake, answering with info.json and topology.json, which the
 * gateway's own tests compare with what the gateway sends.
 */

use App\Enums\PluginStatus;
use App\Models\Allocation;
use App\Models\Backup;
use App\Models\BackupHost;
use App\Models\Egg;
use App\Models\Mount;
use App\Models\Node;
use App\Models\Plugin;
use App\Models\Role;
use App\Models\Server;
use App\Models\User;
use App\Services\Helpers\PluginService;
use Claiyc\PelicanK8s\Livewire\NodeSetup;
use Claiyc\PelicanK8s\Livewire\Topology;
use Claiyc\PelicanK8s\PelicanK8sPlugin;
use Claiyc\PelicanK8s\Services\Backups;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\TopologyViewer;
use Illuminate\Contracts\Http\Kernel;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Request;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Date;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Livewire\Livewire;
use Spatie\Permission\Models\Permission;

$panel = getenv('PANEL_DIR') ?: '/var/www/html';
chdir($panel);
require "$panel/vendor/autoload.php";
$app = require "$panel/bootstrap/app.php";
$app->instance('request', Request::create(getenv('APP_URL')));
$app->make(Kernel::class)->bootstrap();

const LOCAL_WARNING = 'Backups of this server are stored temporarily';

function check(bool $ok, string $what): void
{
    if (!$ok) {
        throw new RuntimeException("expected: $what");
    }
}

function has(string $html, string $text, string $where): void
{
    check(str_contains($html, e($text)), "\"$text\" on $where");
}

function hasNot(string $html, string $text, string $where): void
{
    check(!str_contains($html, e($text)), "no \"$text\" on $where");
}

/** @return array<string, mixed> */
function answerFile(string $name): array
{
    return json_decode(file_get_contents(__DIR__ . "/$name"), true, flags: JSON_THROW_ON_ERROR);
}

/** @param array<string, mixed>|int|null $answer changes to info.json, an HTTP status, or null for no answer */
function gateway(array|int|null $answer): void
{
    $info = answerFile('info.json');
    // One closure: Laravel would call a second one, too, before it picks an answer.
    Http::fake(fn ($request) => match (true) {
        $answer === null || !str_ends_with($request->url(), '/api/pelican-k8s/v1/info') => throw new ConnectionException('connection refused'),
        is_int($answer) => Http::response(['error' => 'x'], $answer),
        default => Http::response(array_replace_recursive($info, $answer)),
    });
}

/** The node was detected, and stops answering after the answer has expired. */
function gatewayGoesDown(Node $node): void
{
    gateway([]);
    check(app(Gateway::class)->isPelicanK8s($node), 'the node to be detected');
    Http::swap(new Factory());
    gateway(null);
    Date::setTestNow(now()->addMinutes(6));
}

function page(string $path, User $user): string
{
    $request = Request::create(config('app.url') . $path);
    app()->instance('request', $request);
    auth()->guard('web')->setUser($user);
    $response = app(Kernel::class)->handle($request);
    $why = $response->headers->get('Location') ?? $response->exception?->getMessage() ?? '';
    check($response->getStatusCode() === 200, "status 200 from $path, got {$response->getStatusCode()} $why");

    return $response->getContent();
}

/** Info as usual; /topology answers with an array, an HTTP status, or null for no answer. */
function gatewayWithTopology(array|int|null $topology): void
{
    Http::fake(fn ($request) => match (true) {
        str_ends_with($request->url(), '/api/pelican-k8s/v1/info') => Http::response(answerFile('info.json')),
        $topology === null || !str_ends_with($request->url(), '/api/pelican-k8s/v1/topology') => throw new ConnectionException('connection refused'),
        is_int($topology) => Http::response(['error' => 'x'], $topology),
        default => Http::response($topology),
    });
}

/** What the lazy component of the topology tab loads. */
function topologyTab(User $user, Node $node): string
{
    auth()->guard('web')->setUser($user);

    return Livewire::mount(Topology::class, ['node' => $node]);
}

/** What the lazy component of the node tab loads. */
function nodeTab(User $user, Node $node): string
{
    auth()->guard('web')->setUser($user);

    return Livewire::mount(NodeSetup::class, ['node' => $node]);
}

function prepare(string $zip): void
{
    Artisan::call('migrate', ['--force' => true, '--seed' => true]);

    $admin = User::create(['username' => 'admin', 'email' => 'admin@example.com', 'password' => Str::random(32)]);
    $admin->syncRoles(Role::getRootAdmin());
    $support = User::create(['username' => 'support', 'email' => 'support@example.com', 'password' => Str::random(32)]);
    $role = Role::create(['name' => 'Support', 'guard_name' => 'web']);
    foreach (['viewList node', 'view node'] as $permission) {
        $role->givePermissionTo(Permission::findOrCreate($permission, 'web'));
    }
    $support->assignRole($role);
    $owner = User::create(['username' => 'owner', 'email' => 'owner@example.com', 'password' => Str::random(32)]);

    $node = Node::create([
        'name' => 'cluster', 'fqdn' => 'gateway.example.com', 'scheme' => 'https', 'daemon_connect' => 443, 'daemon_listen' => 8080,
        'daemon_sftp' => 2022, 'daemon_base' => '/var/lib/pelican/volumes', 'memory' => 0, 'disk' => 0, 'cpu' => 0,
        'memory_overallocate' => 0, 'disk_overallocate' => 0, 'cpu_overallocate' => 0, 'upload_size' => 256,
    ]);
    $allocation = Allocation::create(['node_id' => $node->id, 'ip' => '192.0.2.1', 'port' => 25565]);
    $egg = Egg::query()->first() ?? Egg::create([
        'uuid' => Str::uuid()->toString(), 'author' => 'test@example.com', 'name' => 'Test', 'docker_images' => ['x' => 'x'],
        'startup_commands' => ['x' => 'x'], 'config_files' => '{}', 'config_startup' => '{}', 'config_logs' => '{}', 'config_stop' => 'stop',
    ]);
    $server = Server::create([
        'uuid' => $uuid = Str::uuid()->toString(), 'uuid_short' => substr($uuid, 0, 8), 'name' => 'game', 'node_id' => $node->id,
        'owner_id' => $owner->id, 'memory' => 1024, 'swap' => 0, 'disk' => 1024, 'io' => 500, 'cpu' => 100, 'egg_id' => $egg->id,
        'allocation_id' => $allocation->id, 'startup' => 'x', 'image' => 'x', 'backup_limit' => 1,
    ]);
    $server->forceFill(['status' => null, 'installed_at' => now()])->saveQuietly();
    $allocation->update(['server_id' => $server->id]);

    // As in the plugin list: import the zip, then enable. An install also rebuilds the Panel's
    // assets, which the plugin does not need.
    $plugins = app(PluginService::class);
    check($plugins->downloadPluginFromFile(new UploadedFile($zip, 'plugin.zip', test: true)) === 'pelican-k8s', 'the import to return the plugin id');
    Plugin::refreshRows();
    $plugins->enablePlugin(Plugin::findOrFail('pelican-k8s'));
}

$scenarios = [
    'the node tab lists what is wrong with the setup' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway([]);
        config()->set('panel.client_features.allocations', ['enabled' => true, 'create_new' => true, 'range_start' => 25000, 'range_end' => 31000]);
        $node->mounts()->attach(Mount::create(['uuid' => Str::uuid()->toString(), 'name' => 'm', 'source' => '/a', 'target' => '/b', 'read_only' => false, 'user_mountable' => false]));
        foreach (["/admin/nodes/$node->id", "/admin/nodes/$node->id/edit"] as $path) {
            $html = page($path, $admin);
            check(substr_count($html, 'pelican-k8s.node-setup') > 0, "the Kubernetes tab on $path");
        }
        $html = nodeTab($admin, $node);
        has($html, 'Kubernetes nodes ready: 1 of 3', 'the tab');
        has($html, 'Backups of this node are stored on the cluster', 'the tab');
        has($html, 'ports 25000-31000, but the default class uses NodePort, which only allows 30000-32767', 'the tab');
        has($html, 'Mounts are assigned to this node', 'the tab');
        hasNot($html, 'does not exist', 'the tab');
        hasNot($html, 'offers the addresses', 'the tab');
    },
    'the node tab reports unusable addresses' => function (User $admin, User $support, User $owner, Node $node) {
        gateway(['default_class' => ['exposure_mode' => 'LoadBalancer']]);
        has(nodeTab($admin, $node), 'The Panel offers the addresses of the Kubernetes nodes', 'the tab');
    },
    'the node tab reports a missing class' => function (User $admin, User $support, User $owner, Node $node) {
        gateway(['default_class' => ['found' => false, 'exposure_mode' => null]]);
        has(nodeTab($admin, $node), 'The default class "default" does not exist', 'the tab');
    },
    'a sound setup shows no findings' => function (User $admin, User $support, User $owner, Node $node) {
        gateway(['default_class' => ['exposure_mode' => 'LoadBalancer'], 'address_source' => 'class']);
        BackupHost::create(['name' => 's3', 'schema' => 's3', 'configuration' => []])->nodes()->attach($node);
        hasNot(nodeTab($admin, $node), 'fi-callout', 'the tab');
    },
    'the topology tab shows where the servers run' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        $topology = answerFile('topology.json');
        $topology['servers'][0]['uuid'] = $server->uuid;
        $topology['servers'][1]['name'] = '<script>alert(1)</script>';
        gatewayWithTopology($topology);
        foreach (["/admin/nodes/$node->id", "/admin/nodes/$node->id/edit"] as $path) {
            check(str_contains(page($path, $admin), 'pelican-k8s.topology'), "the topology tab on $path");
        }
        $html = topologyTab($admin, $node);
        check(preg_match('/data-topology="([^"]+)"/', $html, $match) === 1, 'the data for the 3D view');
        $data = collect(json_decode(html_entity_decode($match[1], ENT_QUOTES), true, flags: JSON_THROW_ON_ERROR)['servers'])->keyBy('uuid');
        check($data[$server->uuid]['name'] === 'game' && $data[$server->uuid]['known'], "the Panel's name of a server");
        check(str_ends_with($data[$server->uuid]['url'], "/admin/servers/$server->id/edit"), "a link to the server, got {$data[$server->uuid]['url']}");
        check(!$data['33333333-3333-4333-8333-333333333333']['known'] && $data['33333333-3333-4333-8333-333333333333']['url'] === null, 'a server the Panel does not list');
        has($html, '0/3 nodes are available', 'the list');
        has($html, 'This server is not in the Panel.', 'the list');
        check(!str_contains($html, '<script>alert'), 'names to be escaped');
        check(str_contains($html, basename(TopologyViewer::url())), 'the address of the 3D view');
    },
    'the 3D view is served with its type and can be cached' => function () {
        $response = app(Kernel::class)->handle(Request::create(config('app.url') . TopologyViewer::url()));
        check($response->getStatusCode() === 200, "status 200, got {$response->getStatusCode()}");
        check(str_starts_with($response->headers->get('Content-Type'), 'text/javascript'), 'a script');
        check(str_contains($response->headers->get('Cache-Control'), 'immutable'), 'a cacheable answer');
        check($response->getFile()->getSize() > 100_000, 'the bundled viewer');
    },
    'the topology tab says when the gateway is down' => function (User $admin, User $support, User $owner, Node $node) {
        gatewayWithTopology(null);
        $html = topologyTab($admin, $node);
        has($html, 'The pelican-k8s gateway did not answer', 'the tab');
        has($html, 'connection refused', 'the tab');
        check(str_contains($html, 'data-topology=""'), 'no data for the 3D view');
    },
    'the topology tab reports an error of the gateway' => function (User $admin, User $support, User $owner, Node $node) {
        gatewayWithTopology(500);
        has(topologyTab($admin, $node), 'HTTP 500', 'the tab');
    },
    'a gateway without the topology has no tab for it' => function (User $admin, User $support, User $owner, Node $node) {
        Http::fake(fn () => Http::response(array_replace(answerFile('info.json'), ['capabilities' => ['setup']])));
        $html = page("/admin/nodes/$node->id", $admin);
        check(str_contains($html, 'pelican-k8s.node-setup') && !str_contains($html, 'pelican-k8s.topology'), 'only the Kubernetes tab');
    },
    'the topology tab needs access to the server list' => function (User $admin, User $support, User $owner, Node $node) {
        gatewayWithTopology(answerFile('topology.json'));
        $role = Role::where('name', 'Support')->firstOrFail();
        $role->givePermissionTo(Permission::findOrCreate('view kubernetes', 'web'));
        $html = page("/admin/nodes/$node->id", $support);
        check(str_contains($html, 'pelican-k8s.node-setup') && !str_contains($html, 'pelican-k8s.topology'), 'only the Kubernetes tab');
        $role->givePermissionTo(Permission::findOrCreate('viewList server', 'web'));
        check(Topology::canBeSeenFor($node), 'access with the permission');
    },
    'users are warned about local backups' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway([]);
        $path = "/server/$server->uuid_short/backups";
        has(page($path, $owner), LOCAL_WARNING, $path);
    },
    'the backup warning can be switched off' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway([]);
        config()->set('pelican-k8s.backup_warning', false);
        $path = "/server/$server->uuid_short/backups";
        hasNot(page($path, $owner), LOCAL_WARNING, $path);
    },
    'with S3 only a server that still has a local backup is warned about' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway([]);
        $local = BackupHost::where('schema', 'wings')->firstOrFail();
        BackupHost::create(['name' => 's3', 'schema' => 's3', 'configuration' => []])->nodes()->attach($node);
        $atRisk = fn () => Backups::atRisk($server->refresh());
        check(!$atRisk(), 'no risk without a local backup');
        $backup = Backup::create([
            'server_id' => $server->id, 'node_id' => $node->id, 'uuid' => Str::uuid()->toString(), 'name' => 'b', 'ignored_files' => [],
            'backup_host_id' => $local->id, 'is_successful' => false, 'completed_at' => now(),
        ]);
        check(!$atRisk(), 'no risk from a failed backup');
        $backup->update(['is_successful' => true]);
        check($atRisk(), 'a risk from a local backup');
    },
    // The two pages are scenarios of their own, because one process stays signed in as one user.
    'the node page of a Wings node has no tab' => function (User $admin, User $support, User $owner, Node $node) {
        gateway(404);
        hasNot(page("/admin/nodes/$node->id", $admin), 'pelican-k8s.node-setup', 'the node page');
        check(!app(Gateway::class)->isPelicanK8s($node), 'a Wings node');
        $asked = Http::recorded(fn ($request) => str_ends_with($request->url(), '/v1/info'))->count();
        check($asked === 1, "one question to the node, got $asked");
    },
    'users of a Wings node are not warned' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway(404);
        hasNot(page("/server/$server->uuid_short/backups", $owner), LOCAL_WARNING, 'the Backups page');
    },
    'the page of a node that never answered has no tab' => function (User $admin, User $support, User $owner, Node $node) {
        gateway(null);
        hasNot(page("/admin/nodes/$node->id/edit", $admin), 'pelican-k8s.node-setup', 'the node page');
    },
    'users of a node that never answered are not warned' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gateway(null);
        hasNot(page("/server/$server->uuid_short/backups", $owner), LOCAL_WARNING, 'the Backups page');
    },
    'the tab says when a known gateway is down' => function (User $admin, User $support, User $owner, Node $node) {
        gatewayGoesDown($node);
        check(str_contains(page("/admin/nodes/$node->id", $admin), 'pelican-k8s.node-setup'), 'the tab on the node page');
        $html = nodeTab($admin, $node);
        has($html, 'The pelican-k8s gateway did not answer', 'the tab');
        has($html, 'connection refused', 'the tab');
    },
    'users are warned while a known gateway is down' => function (User $admin, User $support, User $owner, Node $node, Server $server) {
        gatewayGoesDown($node);
        has(page("/server/$server->uuid_short/backups", $owner), LOCAL_WARNING, 'the Backups page');
    },
    'the tab needs the View Kubernetes permission' => function (User $admin, User $support, User $owner, Node $node) {
        gateway([]);
        hasNot(page("/admin/nodes/$node->id", $support), 'pelican-k8s.node-setup', 'the node page');
        Role::where('name', 'Support')->firstOrFail()->givePermissionTo(Permission::findOrCreate('view kubernetes', 'web'));
        check(NodeSetup::canBeSeenFor($node), 'access with the permission');
    },
    'the role editor offers the permission' => function (User $admin) {
        gateway([]);
        has(page('/admin/roles/create', $admin), 'view kubernetes', 'the role editor');
    },
    'the settings list the nodes and save the toggle' => function (User $admin, User $support, User $owner, Node $node) {
        gateway([]);
        auth()->guard('web')->setUser($admin);
        $plugin = new PelicanK8sPlugin();
        check(count($plugin->getSettingsForm()) === 3, 'the settings form');
        check($plugin->getSettingsFormData() === ['backup_warning' => true], 'the warning to be on by default');
        // An .env of its own, which the other scenarios do not read.
        $dir = sys_get_temp_dir() . '/settings';
        mkdir($dir);
        touch("$dir/.env");
        app()->useEnvironmentPath($dir);
        $plugin->saveSettings(['backup_warning' => false]);
        check(str_contains(file_get_contents("$dir/.env"), 'PELICAN_K8S_BACKUP_WARNING=false'), 'the toggle in .env');
    },
];

$name = $argv[1] ?? 'list';
if ($name === 'prepare') {
    prepare($argv[2]);
    exit(0);
}
if ($name === 'list') {
    echo implode("\n", array_keys($scenarios)), "\n";
    exit(0);
}

// Scenarios run side by side, each on its own copy of the prepared database.
try {
    $plugin = Plugin::findOrFail('pelican-k8s');
    check($plugin->status === PluginStatus::Enabled, "the plugin to be enabled, not {$plugin->status->value}: $plugin->status_message");
    $scenarios[$name](
        User::where('username', 'admin')->firstOrFail(),
        User::where('username', 'support')->firstOrFail(),
        User::where('username', 'owner')->firstOrFail(),
        Node::firstOrFail(),
        Server::firstOrFail(),
    );
    echo "ok    $name\n";
} catch (Throwable $exception) {
    echo "FAIL  $name: {$exception->getMessage()} ({$exception->getFile()}:{$exception->getLine()})\n";
    exit(1);
}
