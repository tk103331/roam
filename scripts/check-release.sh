#!/bin/sh
# Checks that every version source names the release tag, before the release
# workflow builds or publishes anything.
#
#   ./scripts/check-release.sh v1.2.3
set -eu
cd "$(dirname "$0")/.."

tag=${1:-}
version=$(sed -n 's/.*"version": "\([^"]*\)".*/\1/p' mygo.json)
if [ -z "$version" ]; then
	echo "mygo.json has no version" >&2
	exit 1
fi
expected="v$version"
if [ -n "$tag" ] && [ "$tag" != "$expected" ]; then
	echo "tag $tag does not match mygo.json $expected" >&2
	exit 1
fi

app_version=$(sed -n 's/.*appVersion[[:space:]]*=[[:space:]]*"\([^"]*\)".*/\1/p' internal/app/settingsview.go)
if [ "$app_version" != "$version" ]; then
	echo "internal/app/settingsview.go appVersion $app_version does not match mygo.json $version" >&2
	exit 1
fi

if ! grep -Fq "Roam-${version}-" web/index.html; then
	echo "web/index.html has no download links for Roam-${version}-" >&2
	exit 1
fi
if ! grep -Fq "class=\"version\">v${version}<" web/index.html; then
	echo "web/index.html does not show version v${version}" >&2
	exit 1
fi
if ! grep -Eq "^## \[?${version}(\]| |$)" CHANGELOG.md; then
	echo "CHANGELOG.md has no section for $version" >&2
	exit 1
fi

echo "release $expected versions agree"
