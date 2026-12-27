#!/usr/bin/env bash
# Puts a packaged Panel plugin (hack/package-panel-plugin.sh) on the branch the
# Pelican Hub builds the plugin from:
#
#   hack/publish-panel-plugin.sh ZIP [REMOTE]     # REMOTE defaults to origin
#
# The Hub (https://pelican.dev/plugins) takes no zip. It builds a commit of a
# GitHub branch that has plugin.json at its root, and accepts only its own
# update feed. So the branch pelican-hub holds the content of the zip with that
# feed as update_url, one commit for each version.
#
# A release in which only the plugin's version changed adds no commit: every
# version is reviewed by the Hub's team, and there would be nothing to review.
# The branch is never rewritten, because the Hub refers to its commits.
#
# Needs git, jq and unzip, and a checkout that may push to REMOTE.
set -euo pipefail

ZIP=$(realpath "${1:?usage: $0 ZIP [REMOTE]}")
REMOTE=${2:-origin}
BRANCH=pelican-hub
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
    PUBLISHED=$(git show "$PARENT:plugin.json" | jq -er .version)
    set_field version "$PUBLISHED"
    if [ "$(tree)" = "$(git rev-parse "$PARENT^{tree}")" ]; then
      echo "The plugin has not changed since $PUBLISHED, nothing to publish"
      exit 0
    fi
    set_field version "$VERSION"
    PARENTS=(-p "$PARENT")
    ;;
  2) PARENTS=() ;;
  *) exit "$rc" ;;
esac

COMMIT=$(git commit-tree "$(tree)" "${PARENTS[@]}" \
  -m "Panel plugin $VERSION" -m "Built from $(git rev-parse HEAD) by hack/publish-panel-plugin.sh.")
git push --quiet "$REMOTE" "$COMMIT:refs/heads/$BRANCH"
echo "Published $VERSION as $COMMIT on $BRANCH"
