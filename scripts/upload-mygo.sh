#!/bin/sh
# Uploads the Roam release artifacts to the download site.
#
#   ./scripts/upload-mygo.sh release
#
# The site is the environment server's web directory; the host comes from
# the ssh config (roam-server).
set -eu
cd "$(dirname "$0")/.."

release=${1:-release}
host=${ROAM_RELEASE_HOST:-roam-server}
remote=${ROAM_RELEASE_DIR:-/opt/roam/web}

if [ ! -d "$release" ]; then
	echo "no release directory: $release" >&2
	exit 1
fi

echo "uploading to $host:$remote"
scp "$release"/Roam-mygo-* "$host:$remote/"
scp "$release"/SHA256SUMS "$host:$remote/SHA256SUMS-mygo"
ssh "$host" "ls -la '$remote' | grep -i mygo"
echo "uploaded"
