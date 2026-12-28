#!/usr/bin/env bash
# Makes the download of the version in StreamLib.csproj. Raise <Version> first.
#   ./release.sh
# Needs Docker and Python. DOCKER_OPTIONS adds to `docker run`, behind a proxy.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp ./*.cs ./*.csproj "$work"
# shellcheck disable=SC2086
docker run --rm ${DOCKER_OPTIONS:-} -v "$work:/work" mcr.microsoft.com/dotnet/sdk:8.0 dotnet publish /work/StreamLib.csproj -c Release -o /work/out --nologo -v quiet
out=../../public/api/emby-plugin
mkdir -p "$out"
rm -f "$out/streamlib.zip"
python3 -m zipfile -c "$out/streamlib.zip" "$work/out/StreamLib.Emby.dll"
echo "Made streamlib.zip"
