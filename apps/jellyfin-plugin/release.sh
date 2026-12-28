#!/usr/bin/env bash
# Makes the download of the version in StreamLib.csproj and adds it to
# versions.json. Raise <Version> first: Jellyfin only sees a higher number.
#   ./release.sh "What is new, for who manages a server."
# Needs Docker and Python. DOCKER_OPTIONS adds to `docker run`, behind a proxy.
set -euo pipefail
cd "$(dirname "$0")"
news=${1:?Say what is new}
version=$(sed -n 's:.*<Version>\(.*\)</Version>.*:\1:p' StreamLib.csproj)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp ./*.cs ./*.csproj ./*.html "$work"
# shellcheck disable=SC2086
docker run --rm ${DOCKER_OPTIONS:-} -v "$work:/work" mcr.microsoft.com/dotnet/sdk:10.0 dotnet publish /work/StreamLib.csproj -c Release -o /work/out --nologo -v quiet
out=../../public/api/jellyfin-plugin
mkdir -p "$out"
python3 - "$work/out/StreamLib.Jellyfin.dll" "$out/streamlib-$version.zip" "$version" "$news" <<'PY'
import datetime, hashlib, json, os, sys, zipfile
dll, target, version, news = sys.argv[1:]
with zipfile.ZipFile(target, 'w', zipfile.ZIP_DEFLATED) as archive:
    archive.write(dll, 'StreamLib.Jellyfin.dll')
    # Jellyfin is GPL version 3, so its plugins are too: the license and the way to the source go along.
    archive.write(next(f for f in ('../media-servers/LICENSE', '../../LICENSE') if os.path.exists(f)), 'LICENSE.txt')
    archive.writestr('SOURCE.txt', 'The source of this plugin: https://github.com/StreamLibTV/streamlib-media-servers\n')
# Jellyfin checks the download against this sum.
entry = {
    'version': version,
    'changelog': news,
    'targetAbi': '12.0.0.0',
    'checksum': hashlib.md5(open(target, 'rb').read()).hexdigest(),
    'timestamp': datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ'),
}
known = [one for one in json.load(open('versions.json')) if one['version'] != version]
json.dump([entry, *known], open('versions.json', 'w'), indent=2)
open('versions.json', 'a').write('\n')
PY
echo "Made streamlib-$version.zip"
