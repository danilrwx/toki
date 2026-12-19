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

fail() {
    printf 'Toki: %s\n' "$1" >&2
    exit 1
}

install_toki() {
    case "$(uname -s)" in
        Linux) os=linux ;;
        Darwin) os=darwin ;;
        OpenBSD) os=openbsd ;;
        *) fail 'Prebuilt binaries are available for Linux, macOS and OpenBSD.' ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        armv7*) arch=armv7 ;;
        *) fail 'Unsupported architecture. Try go install instead.' ;;
    esac
    [ "$os/$arch" != darwin/armv7 ] || fail 'macOS requires amd64 or arm64.'

    bin=${TOKI_INSTALL_DIR:-"$HOME/.local/bin"}
    [ ! -d "$bin/tk" ] || fail "$bin/tk is a directory."
    archive="toki_${os}_${arch}.tar.gz"
    release=https://github.com/danilrwx/toki/releases/latest/download
    work=$(mktemp -d "${TMPDIR:-/tmp}/toki-install.XXXXXXXXXX")
    staged=
    trap 'if [ -n "$staged" ]; then rm -f "$staged"; fi; rm -rf "$work"' 0
    trap 'exit 1' HUP INT TERM

    printf 'Downloading Toki for %s/%s…\n' "$os" "$arch"
    curl -fsSL "$release/SHA256SUMS" -o "$work/SHA256SUMS" ||
        fail 'Cannot fetch release checksums. Alternatively: go install github.com/danilrwx/toki/cmd/tk@latest'
    expected=$(awk -v name="$archive" '$2 == name {print $1}' "$work/SHA256SUMS")
    [ "${#expected}" -eq 64 ] || fail "Missing or invalid checksum for $archive."
    curl -fsSL "$release/$archive" -o "$work/$archive"
    case "$os" in
        linux) actual=$(sha256sum "$work/$archive") ;;
        darwin) actual=$(shasum -a 256 "$work/$archive") ;;
        openbsd) actual=$(sha256 -q "$work/$archive") ;;
    esac
    [ "${actual%% *}" = "$expected" ] || fail 'SHA-256 mismatch. Installation stopped.'

    tar -xzf "$work/$archive" -C "$work" tk
    if [ ! -f "$work/tk" ] || [ -L "$work/tk" ] || [ ! -s "$work/tk" ]; then
        fail "Invalid tk binary in archive."
    fi
    mkdir -p "$bin"
    staged=$(mktemp "$bin/.tk.XXXXXXXXXX")
    install -m 755 "$work/tk" "$staged"
    mv -f "$staged" "$bin/tk"
    staged=
    printf 'Installed %s/tk\n' "$bin"
    case ":$PATH:" in
        *":$bin:"*) ;;
        *) printf 'Add %s to your PATH to run tk.\n' "$bin" ;;
    esac
}

install_toki
