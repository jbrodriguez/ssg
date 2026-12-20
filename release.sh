#!/bin/bash
# Release ssg:  ./release.sh vX.Y.Z "one-line reason"
#
# Run on main in a clean tree. Vets and tests, builds the file atc-release.json
# names with the tag stamped in, checks the binary prints that tag, makes the
# annotated tag and pushes main and the tag to GitHub. The release then ends
# with the atc tool atc_shelf_add (manifest: this folder's atc-release.json,
# version: the tag), which puts the build on atc's release shelf. Nothing is
# installed here: the operator installs it with the Update button on atc's
# Installed page.
#
# The blog's CI installs ssg@latest, which is the newest tag: a theme that needs
# a new ssg function needs this release first.
set -euo pipefail
tag=${1:-}
reason=${2:-}
die() { echo "release.sh: $*" >&2; exit 1; }
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && -n $reason ]] || die 'usage: ./release.sh vX.Y.Z "one-line reason"'
top=$(cd "$(dirname "$0")" && pwd)
cd "$top"
[ "$(git branch --show-current)" = main ] || die "not on main"
[ -z "$(git status --porcelain --untracked-files=no)" ] || die "uncommitted changes"
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then die "$tag exists; a released tag is never moved"; fi

bin=$top/bin/ssg-darwin-arm64
(go vet ./... && go test ./... && GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$tag" -o "$bin" ./cmd/ssg)
got=$("$bin" --version)
[ "$got" = "ssg $tag" ] || die "bin/ssg-darwin-arm64 --version printed '$got', want 'ssg $tag'"

git tag -a "$tag" -m "$reason"
git -c credential.helper= -c 'credential.helper=!gh auth git-credential' push https://github.com/jbrodriguez/ssg.git main "$tag"
echo "built bin/ssg-darwin-arm64 ($got), tagged $tag"
echo "last step: atc_shelf_add manifest=$top/atc-release.json version=$tag"
