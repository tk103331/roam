#!/bin/sh
# Builds Roam for Android, macOS and Windows and packages the artifacts
# under the names the download page links to.
#
#   ./scripts/release-mygo.sh              # build and package into release/
#   ./scripts/release-mygo.sh upload       # build, package and upload them
#
set -eu
cd "$(dirname "$0")/.."

version=$(sed -n 's/.*"version": "\([^"]*\)".*/\1/p' mygo.json)
out=${OUT:-dist-mygo}
release=${RELEASE:-release}
prefix="Roam-mygo-${version}"

# The Android build needs a JDK of 17 or later.
if java_home=$(/usr/libexec/java_home -v 17 2>/dev/null); then
	JAVA_HOME=$java_home
	export JAVA_HOME
fi

mkdir -p "$release"
# Start clean: an older version's artifacts and checksums must not ride
# along into this release or its upload.
rm -f "$release"/Roam-mygo-* "$release"/T3Go-mygo-* "$release"/SHA256SUMS

# package copies a built file into the release under its published name.
package() {
	src=$1
	name=$2
	if [ ! -f "$src" ]; then
		echo "missing $src" >&2
		exit 1
	fi
	cp "$src" "$release/$name"
	echo "packaged $name"
}

# zip_dir packs the contents of a platform build into a ZIP archive.
zip_dir() {
	dir=$1
	name=$2
	rm -f "$release/$name"
	(cd "$dir" && zip -q -r "$OLDPWD/$release/$name" .)
	echo "packaged $name"
}

for target in macos_arm64 macos_x64 windows_x64 windows_arm64; do
	echo "building $target"
	./scripts/build-app.sh "$target" "$out"
done

echo "building android_arm64"
./scripts/build-app.sh android_arm64 "$out"
package "$out/android/roam-${version}.apk" "$prefix-android_arm64.apk"

echo "building android_x64"
./scripts/build-app.sh android_x64 "$out"
package "$out/android/roam-${version}.apk" "$prefix-android_x64.apk"

package "$out/darwin-arm64/roam-${version}-arm64.dmg" "$prefix-macos_arm64.dmg"
package "$out/darwin-amd64/roam-${version}-amd64.dmg" "$prefix-macos_x64.dmg"
zip_dir "$out/darwin-arm64" "$prefix-macos_arm64.zip"
zip_dir "$out/darwin-amd64" "$prefix-macos_x64.zip"
zip_dir "$out/windows-amd64" "$prefix-windows_x64.zip"
zip_dir "$out/windows-arm64" "$prefix-windows_arm64.zip"

cd "$release"
shasum -a 256 ./Roam-mygo-"${version}"-* > SHA256SUMS
cd ..
echo "release ready in $release:"
ls -la "$release"

if [ "${1:-}" = "upload" ]; then
	./scripts/upload-mygo.sh "$release"
fi
