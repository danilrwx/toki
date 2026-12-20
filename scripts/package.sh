#!/bin/sh
# Copyright 2026 Daniil Antoshin
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -eu

if [ "$#" -ne 3 ]; then
    printf '%s\n' "Usage: $0 <linux|openbsd|darwin>/<amd64|arm64|armv7> <version> <output-directory>" >&2
    exit 2
fi

target=$1
version=$2
output=$3
case "$version" in
    v[0-9]*)
        case "$version" in
            *[!0-9v.a-zA-Z-]*) exit 2 ;;
        esac ;;
    *) exit 2 ;;
esac
case "$target" in
    linux/amd64|linux/arm64|openbsd/amd64|openbsd/arm64|darwin/amd64|darwin/arm64) arch=${target#*/} ;;
    linux/armv7|openbsd/armv7) arch=arm; export GOARM=7 ;;
    *) printf 'Unsupported target: %s\n' "$target" >&2; exit 2 ;;
esac
export GOOS="${target%/*}" GOARCH="$arch"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$output"
key=${TOKI_RELEASE_PUBLIC_KEY:-}
case "$key" in
    '') ;;
    *[!0-9a-f]*) echo 'Invalid release public key' >&2; exit 1 ;;
    *) [ "${#key}" -eq 64 ] || exit 1 ;;
esac
make build RELEASE_KEY="$key" VERSION="$version" OUTPUT="$work/tk"
cp LICENSE README.md "$work/"
mkdir -p "$work/docs/man" "$work/docs/screenshots" "$work/scripts"
cp scripts/install.sh "$work/scripts/"
cp docs/man/tk.1 "$work/docs/man/"
cp docs/guide.md docs/providers.md docs/mascot.svg "$work/docs/"
cp docs/hidden-terminal*.jpg docs/benchmark*.svg "$work/docs/"
cp docs/screenshots/terminal-demo*.gif "$work/docs/screenshots/"
go mod vendor -o "$work/vendor"
(
    goroot=$(go env GOROOT)
    printf 'Go standard library\n===================\n'
    cat "$goroot/LICENSE"
    cd "$work/vendor"
    find . -type f \( -iname 'license*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) |
        LC_ALL=C sort |
        while IFS= read -r file; do
            printf '\n%s\n' "$file"
            cat "$file"
        done
) > "$work/THIRD_PARTY_LICENSES"
tar -czf "$output/toki_${GOOS}_${target#*/}.tar.gz" -C "$work" tk LICENSE README.md scripts/install.sh docs/guide.md docs/providers.md docs/mascot.svg docs/hidden-terminal.jpg docs/hidden-terminal-dark.jpg docs/benchmark.svg docs/benchmark-dark.svg docs/screenshots/terminal-demo.gif docs/screenshots/terminal-demo-light.gif docs/man/tk.1 THIRD_PARTY_LICENSES
