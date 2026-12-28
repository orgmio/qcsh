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

amd64_level() {
    # 由动态加载器判断系统实际支持的指令集，旧版 glibc 回退到 v1。
    for loader in /lib64/ld-linux-x86-64.so.2 /lib/x86_64-linux-gnu/ld-linux-x86-64.so.2; do
        if [ -x "$loader" ]; then
            "$loader" --help 2>/dev/null || true
            break
        fi
    done
}

arm64_level() {
    # 仅凭 atomics 或 SVE 无法确定架构版本。
    if command -v gcc >/dev/null 2>&1; then
        gcc -march=native -Q --help=target 2>/dev/null | awk '$1 == "-march=" {print $2; exit}'
    fi
}

asset_name() {
    case "$1-$2" in
        x86_64-glibc|amd64-glibc)
            for level in v4 v3 v2; do
                case "$3" in
                    *"x86-64-$level (supported, searched)"*)
                        echo "qcsh-linux-amd64$level-glibc"
                        return ;;
                esac
            done
            echo qcsh-linux-amd64-glibc ;;
        x86_64-musl|amd64-musl) echo qcsh-linux-amd64-musl ;;
        aarch64-glibc|arm64-glibc)
            case "${3%%+*}" in
                armv9.[2-9]-a) echo qcsh-linux-arm64v9.2-glibc ;;
                *) echo qcsh-linux-arm64-glibc ;;
            esac ;;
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
arch=$(uname -m)
libc=$(detect_libc)
caps=
case "$arch-$libc" in
    x86_64-glibc|amd64-glibc) caps=$(amd64_level) ;;
    aarch64-glibc|arm64-glibc) caps=$(arm64_level) ;;
esac
asset=$(asset_name "$arch" "$libc" "$caps")
echo "$asset"
case "$#:${1:-}" in
    0:) ;;
    1:--detect) exit 0 ;;
    1:-u) [ -f /usr/bin/qcsh ] || fail "qcsh is not installed. Run sh qcsh.sh first." ;;
    *) fail "Usage: qcsh.sh [-u | --detect]" ;;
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
    echo "Run systemctl enable --now qcsh to start the service."
else
    echo "Run qcsh server to start."
fi
