// Package panelplugin checks what the Pelican Hub, the marketplace for Panel
// plugins, asks of the Panel plugin, and the script that puts a release into
// the repository the Hub builds from (docs/development.md, "Panel plugin on the
// Pelican Hub").
package panelplugin

import (
	"archive/zip"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	pluginDir = "../../panel-plugin/pelican-k8s"
	script    = "../../hack/publish-panel-plugin.sh"
	hubFeed   = "https://pelican.dev/plugins/pelican-k8s/update.json"
)

// refused matches calls of the PHP functions the Hub's scan is known to
// refuse, but not methods of the same name. The Hub publishes no list; this
// one is what authors of other plugins report.
var refused = regexp.MustCompile(`(?:^|[^\w>:$])(?:eval|exec|shell_exec|system|passthru|proc_open|popen|` +
	`file_put_contents|fwrite|unlink|copy|rename|mkdir|rmdir)\s*\(`)

func TestPluginCallsNothingTheHubRefuses(t *testing.T) {
	err := filepath.WalkDir(pluginDir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".php" {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(content), "\n") {
			if refused.MatchString(line) {
				t.Errorf("%s:%d: the Pelican Hub refuses this call: %s", path, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The Hub shows the README on its own site, where a relative link leads nowhere.
func TestReadmeLinksAreAbsolute(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(pluginDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	links := regexp.MustCompile(`\]\(([^)]*)\)`).FindAllStringSubmatch(string(readme), -1)
	if len(links) == 0 {
		t.Fatal("no links found")
	}
	for _, link := range links {
		if !strings.HasPrefix(link[1], "https://") {
			t.Errorf("link %q is not absolute", link[1])
		}
	}
}

// release is a checkout with the script, and the remote it publishes to.
type release struct {
	t             *testing.T
	dir, checkout string
}

func newRelease(t *testing.T) release {
	t.Helper()
	for _, tool := range []string{"bash", "git", "jq", "unzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.com")
	}
	r := release{t: t, dir: t.TempDir()}
	r.checkout = filepath.Join(r.dir, "checkout")
	content, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	r.write(filepath.Join(r.checkout, "hack", filepath.Base(script)), string(content))
	r.run("git", "init", "--quiet", "--bare", filepath.Join(r.dir, "remote.git"))
	r.run("git", "init", "--quiet", ".")
	r.run("git", "add", ".")
	r.run("git", "commit", "--quiet", "-m", "source")
	return r
}

func (r release) write(path, content string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r release) run(name string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = r.checkout
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// publish runs the script on a zip like the one of hack/package-panel-plugin.sh.
func (r release) publish(version, source string) {
	r.t.Helper()
	if out, err := r.tryPublish(version, source); err != nil {
		r.t.Fatalf("publishing %s: %v\n%s", version, err, out)
	}
}

func (r release) tryPublish(version, source string) (string, error) {
	r.t.Helper()
	path := filepath.Join(r.dir, version+".zip")
	file, err := os.Create(path)
	if err != nil {
		r.t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, content := range map[string]string{
		"plugin.json":                `{"id": "pelican-k8s", "version": "` + version + `", "update_url": "https://github.com/feed.json"}`,
		"src/A.php":                  source,
		"resources/dist/topology.js": "// bundled",
	} {
		header := &zip.FileHeader{Name: "pelican-k8s/" + name}
		header.SetMode(0o644)
		w, err := archive.CreateHeader(header)
		if err != nil {
			r.t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		r.t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		r.t.Fatal(err)
	}
	// A file:// address makes git honour the script's --depth.
	cmd := exec.Command("bash", "hack/"+filepath.Base(script), path, "file://"+filepath.Join(r.dir, "remote.git"))
	cmd.Dir = r.checkout
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r release) remote(args ...string) string {
	r.t.Helper()
	return r.run("git", append([]string{"--git-dir=" + filepath.Join(r.dir, "remote.git")}, args...)...)
}

func TestPublishKeepsOneCommitPerChangedVersion(t *testing.T) {
	r := newRelease(t)

	r.publish("1.0.0", "<?php // one")
	files := r.remote("ls-tree", "-r", "--name-only", "main")
	if want := "plugin.json\nresources/dist/topology.js\nsrc/A.php"; files != want {
		t.Fatalf("files on the branch:\n%s\nwant:\n%s", files, want)
	}
	first := r.remote("rev-parse", "main")

	r.publish("1.0.1", "<?php // one")
	if got := r.remote("rev-parse", "main"); got != first {
		t.Errorf("a release without a change in the plugin moved the branch to %s", got)
	}

	r.publish("1.1.0", "<?php // two")
	if got := r.remote("rev-parse", "main^"); got != first {
		t.Errorf("the new version's parent is %s, want the first version %s", got, first)
	}
	var manifest struct {
		Version   string `json:"version"`
		UpdateURL string `json:"update_url"`
	}
	if err := json.Unmarshal([]byte(r.remote("show", "main:plugin.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "1.1.0" || manifest.UpdateURL != hubFeed {
		t.Errorf("plugin.json has version %q and update_url %q, want 1.1.0 and %s", manifest.Version, manifest.UpdateURL, hubFeed)
	}
	if status := r.run("git", "status", "--porcelain"); status != "" {
		t.Errorf("the script left changes in the checkout:\n%s", status)
	}
}

func TestPublishSkipsAnOlderVersion(t *testing.T) {
	r := newRelease(t)
	r.publish("1.10.0", "<?php // new")
	newest := r.remote("rev-parse", "main")

	r.publish("1.9.1", "<?php // fix for an older line")
	if got := r.remote("rev-parse", "main"); got != newest {
		t.Errorf("1.9.1 was published on top of 1.10.0 as %s", got)
	}
}

func TestPublishStopsWhenAFileCannotBeAdded(t *testing.T) {
	r := newRelease(t)
	r.publish("1.0.0", "<?php // one")
	first := r.remote("rev-parse", "main")

	r.write(filepath.Join(r.checkout, ".git", "info", "attributes"), "*.php filter=fail\n")
	r.run("git", "config", "filter.fail.clean", "false")
	r.run("git", "config", "filter.fail.required", "true")
	if out, err := r.tryPublish("1.1.0", "<?php // two"); err == nil {
		t.Errorf("publishing succeeded although git add failed:\n%s", out)
	}
	if got := r.remote("rev-parse", "main"); got != first {
		t.Errorf("the branch moved to %s although git add failed", got)
	}
}

func TestPublishIntoARepositoryWithoutThePlugin(t *testing.T) {
	r := newRelease(t)
	r.run("git", "push", "--quiet", filepath.Join(r.dir, "remote.git"), "HEAD:refs/heads/main")
	initial := r.remote("rev-parse", "main")

	r.publish("1.0.0", "<?php // one")
	if got := r.remote("rev-parse", "main^"); got != initial {
		t.Errorf("the parent is %s, want the commit that was there, %s", got, initial)
	}
	if files := r.remote("ls-tree", "--name-only", "main"); files != "plugin.json\nresources\nsrc" {
		t.Errorf("files on the branch:\n%s", files)
	}
}
