#!/bin/sh
set -eu
export LC_ALL=C

fail() {
    echo "Error: $*" >&2
    exit 1
}

detect_libc() {
    version=$(ldd --version 2>&1 || true)
    case "$version" in
        *musl*) echo musl ;;
        *GLIBC*|*GNU\ libc*|*GNU\ C\ Library*) echo glibc ;;
        *)
            if getconf GNU_LIBC_VERSION >/dev/null 2>&1; then
                echo glibc
            else
                fail "Cannot identify libc. Install ldd and try again."
            fi ;;
    esac
}

asset_name() {
    case "$1-$2" in
        x86_64-glibc|amd64-glibc) echo qcsh-linux-amd64-glibc ;;
        x86_64-musl|amd64-musl) echo qcsh-linux-amd64-musl ;;
        aarch64-glibc|arm64-glibc) echo qcsh-linux-arm64-glibc ;;
        aarch64-musl|arm64-musl) echo qcsh-linux-arm64-musl ;;
        *) fail "No Linux release for $1 with $2" ;;
    esac
}

download() {
    if command -v curl >/dev/null 2>&1; then
        curl -fLsS -o "$2" "$1"
    elif command -v wget >/dev/null 2>&1; then
        wget -O "$2" "$1"
    else
        fail "Install curl or wget first."
    fi
}

[ "$(uname -s)" = Linux ] || fail "This installer requires Linux."
if [ "$#:${1:-}" = 1:-r ]; then
    [ "$(id -u)" = 0 ] || fail "Run the uninstaller as root."
    unit=/etc/systemd/system/qcsh.service
    if [ -e "$unit" ] && command -v systemctl >/dev/null 2>&1; then
        if [ -d /run/systemd/system ]; then
            systemctl disable --now qcsh.service
        else
            systemctl disable qcsh.service
        fi
    fi
    rm -f /usr/bin/qcsh "$unit"
    if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
        systemctl daemon-reload
    fi
    echo "Uninstalled qcsh. Kept /etc/qcsh."
    exit 0
fi
arch=$(uname -m)
libc=$(detect_libc)
asset=$(asset_name "$arch" "$libc")
echo "$asset"
case "$#:${1:-}" in
    0:) ;;
    1:--detect) exit 0 ;;
    1:-u) [ -f /usr/bin/qcsh ] || fail "qcsh is not installed. Run sh qcsh.sh first." ;;
    *) fail "Usage: qcsh.sh [-u | -r | --detect]" ;;
esac
[ "$(id -u)" = 0 ] || fail "Run the installer as root."

# 在同一文件系统中验证新版本，下载或启动失败时保留旧版本。
tmp=$(mktemp /usr/bin/.qcsh.XXXXXX)
trap 'rm -f "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
download "https://github.com/orgmio/qcsh/releases/latest/download/$asset?ts=$(date +%s)" "$tmp"
chmod 755 "$tmp"
"$tmp" version || fail "Cannot run $asset. Check libc and PAM dependencies."
if [ "${1:-}" = -u ] && cmp -s "$tmp" /usr/bin/qcsh; then
    echo "Downloaded binary matches /usr/bin/qcsh. Skipping restart."
    exit 0
fi
if [ "${1:-}" != -u ]; then
    mkdir -p /etc/qcsh
fi
mv -f "$tmp" /usr/bin/qcsh
if [ "${1:-}" = -u ]; then
    echo "Updated /usr/bin/qcsh."
    if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
        echo "Restarting qcsh.service if active. Active sessions will disconnect."
        systemctl try-restart qcsh.service || fail "Updated qcsh but could not restart qcsh.service."
    else
        echo "Restart any manually started qcsh server to apply the update."
    fi
    exit 0
fi
echo "Installed /usr/bin/qcsh."

if command -v systemctl >/dev/null 2>&1; then
    unit=/etc/systemd/system/qcsh.service
    # 保留已有服务文件的本地修改。
    if [ ! -e "$unit" ] && [ ! -L "$unit" ]; then
        mkdir -p /etc/systemd/system
        tmp=$(mktemp /etc/systemd/system/.qcsh.XXXXXX)
        download "https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/qcsh.service" "$tmp"
        chmod 644 "$tmp"
        mv "$tmp" "$unit"
    fi
    if [ -d /run/systemd/system ]; then
        systemctl daemon-reload
    fi
    echo "Run the following command to enable and start the service."
    echo "systemctl enable --now qcsh"
else
    echo "Run qcsh server to start."
fi
