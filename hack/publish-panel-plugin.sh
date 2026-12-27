#!/usr/bin/env bash
# Puts a packaged Panel plugin (hack/package-panel-plugin.sh) into the
# repository the Pelican Hub builds the plugin from:
#
#   hack/publish-panel-plugin.sh ZIP REMOTE     # REMOTE is that repository's URL
#
# The Hub (https://pelican.dev/plugins) takes no zip. It builds a commit of a
# GitHub repository that has plugin.json at its root, and accepts only its own
# update feed. So the branch main there holds the content of the zip with that
# feed as update_url, one commit for each version.
#
# A release in which only the plugin's version changed adds no commit: every
# version is reviewed by the Hub's team, and there would be nothing to review.
# Nor does a version older than the one on the branch, such as a fix for an
# older release line. The branch is never rewritten, because the Hub refers to
# its commits.
#
# Needs git, jq and unzip, and the right to push to REMOTE.
set -euo pipefail
# Without it, bash drops -e inside $(...), and tree would go on after a failed git add.
shopt -s inherit_errexit

ZIP=$(realpath "${1:?usage: $0 ZIP REMOTE}")
REMOTE=${2:?usage: $0 ZIP REMOTE}
BRANCH=main
cd "$(dirname "$0")/.."

WORKDIR=$(mktemp -d)
trap 'rm -rf "$WORKDIR"' EXIT
unzip -q "$ZIP" -d "$WORKDIR"
PLUGIN=$WORKDIR/pelican-k8s
MANIFEST=$PLUGIN/plugin.json
VERSION=$(jq -er .version "$MANIFEST")

set_field() {
  jq --indent 4 --arg value "$2" ".$1 = \$value" "$MANIFEST" > "$WORKDIR/plugin.json"
  cp "$WORKDIR/plugin.json" "$MANIFEST"
}

# The git tree of the plugin's folder, through an index of its own. --force,
# since a user's global ignore rules must not leave a file out.
GIT_DIR=$(git rev-parse --absolute-git-dir)
tree() (
  export GIT_DIR GIT_INDEX_FILE=$WORKDIR/index GIT_WORK_TREE=$PLUGIN
  cd "$PLUGIN"
  rm -f "$GIT_INDEX_FILE"
  git add --all --force .
  git write-tree
)

set_field update_url "https://pelican.dev/plugins/$(jq -er .id "$MANIFEST")/update.json"

# Exit code 2 is "no such ref", which is the first version. Anything else is a
# failed lookup.
rc=0
git ls-remote --exit-code --heads "$REMOTE" "refs/heads/$BRANCH" > /dev/null || rc=$?
case $rc in
  0)
    git fetch --quiet --no-tags --depth=1 "$REMOTE" "refs/heads/$BRANCH"
    PARENT=$(git rev-parse FETCH_HEAD)
    # A new repository may have a README or a license, but no plugin yet.
    PUBLISHED=0.0.0
    if git cat-file -e "$PARENT:plugin.json" 2> /dev/null; then
      PUBLISHED=$(git show "$PARENT:plugin.json" | jq -er .version)
    fi
    if [ "$(printf '%s\n' "$VERSION" "$PUBLISHED" | sort -V | tail -n 1)" != "$VERSION" ]; then
      echo "The branch has $PUBLISHED, which is newer than $VERSION, nothing to publish"
      exit 0
    fi
    PUBLISHED_TREE=$(git rev-parse "$PARENT^{tree}")
    set_field version "$PUBLISHED"
    TREE=$(tree)
    if [ "$TREE" = "$PUBLISHED_TREE" ]; then
      echo "The plugin has not changed since $PUBLISHED, nothing to publish"
      exit 0
    fi
    set_field version "$VERSION"
    PARENTS=(-p "$PARENT")
    ;;
  2) PARENTS=() ;;
  *) exit "$rc" ;;
esac

TREE=$(tree)
SOURCE=$(git rev-parse HEAD)
COMMIT=$(git commit-tree "$TREE" "${PARENTS[@]}" \
  -m "Panel plugin $VERSION" -m "Built from Claiyc/pelican-k8s@$SOURCE.")
git push --quiet "$REMOTE" "$COMMIT:refs/heads/$BRANCH"
echo "Published $VERSION as $COMMIT on $BRANCH"
