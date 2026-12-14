#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WEB_DIR="$ROOT_DIR/assets/web"
TMP_DIR="$ROOT_DIR/build/deps_tmp"

mkdir -p "$ROOT_DIR/jniLibs/armeabi-v7a" "$ROOT_DIR/jniLibs/arm64-v8a" "$WEB_DIR" "$TMP_DIR"

TERMUX_BASE="https://packages.termux.dev/apt/termux-main"

fetch_proot_arch() {
    local termux_arch="$1"   # arm | aarch64
    local android_abi="$2"   # armeabi-v7a | arm64-v8a
    local out_dir="$ROOT_DIR/jniLibs/$android_abi"

    if [ -f "$out_dir/libproot.so" ] && [ -f "$out_dir/libtalloc.so" ] && [ -f "$out_dir/libandroid-shmem.so" ]; then
        echo "==> PRoot binaries for $android_abi already staged."
        return
    fi

    echo "==> Fetching Termux PRoot binaries for $android_abi ($termux_arch)..."
    local idx="$TMP_DIR/Packages_$termux_arch"
    local proot_path="" talloc_path="" shmem_path=""

    if curl -fsSL --max-time 30 "$TERMUX_BASE/dists/stable/main/binary-$termux_arch/Packages" -o "$idx"; then
        proot_path=$(awk '/^Package: proot$/{f=1} f && /^Filename:/{print $2; exit}' "$idx")
        talloc_path=$(awk '/^Package: libtalloc$/{f=1} f && /^Filename:/{print $2; exit}' "$idx")
        shmem_path=$(awk '/^Package: libandroid-shmem$/{f=1} f && /^Filename:/{print $2; exit}' "$idx")
    fi

    proot_path="${proot_path:-pool/main/p/proot/proot_5.1.107.105_${termux_arch}.deb}"
    talloc_path="${talloc_path:-pool/main/libt/libtalloc/libtalloc_2.5.0_${termux_arch}.deb}"
    shmem_path="${shmem_path:-pool/main/liba/libandroid-shmem/libandroid-shmem_0.7_${termux_arch}.deb}"

    local work="$TMP_DIR/ext_$termux_arch"
    rm -rf "$work" && mkdir -p "$work"

    curl -fsSL "$TERMUX_BASE/$proot_path" -o "$work/proot.deb"
    curl -fsSL "$TERMUX_BASE/$talloc_path" -o "$work/libtalloc.deb"
    curl -fsSL "$TERMUX_BASE/$shmem_path" -o "$work/libandroid-shmem.deb"

    dpkg-deb -x "$work/proot.deb" "$work/root"
    dpkg-deb -x "$work/libtalloc.deb" "$work/root"
    dpkg-deb -x "$work/libandroid-shmem.deb" "$work/root"

    local prefix="$work/root/data/data/com.termux/files/usr"
    cp -f "$prefix/bin/proot" "$out_dir/libproot.so"
    cp -f "$prefix/libexec/proot/loader" "$out_dir/libproot_loader.so"
    if [ -f "$prefix/libexec/proot/loader32" ]; then
        cp -f "$prefix/libexec/proot/loader32" "$out_dir/libproot_loader32.so"
    fi
    cp -fL "$prefix/lib/libtalloc.so.2" "$out_dir/libtalloc.so"
    cp -fL "$prefix/lib/libandroid-shmem.so" "$out_dir/libandroid-shmem.so"
    chmod 0755 "$out_dir"/lib*.so
    echo "    Staged $android_abi PRoot binaries."
}

fetch_proot_arch "arm" "armeabi-v7a"
fetch_proot_arch "aarch64" "arm64-v8a"

echo "==> Fetching xterm.js + fit addon + qrcode-generator..."
if [ ! -f "$WEB_DIR/xterm.js" ] || [ ! -f "$WEB_DIR/xterm.css" ] || [ ! -f "$WEB_DIR/addon-fit.js" ] || [ ! -f "$WEB_DIR/qrcode.js" ]; then
    NPM_DIR="$TMP_DIR/npm_web"
    rm -rf "$NPM_DIR" && mkdir -p "$NPM_DIR"
    (
        cd "$NPM_DIR"
        npm init -y >/dev/null 2>&1
        npm install --no-audit --no-fund @xterm/xterm@5.5.0 @xterm/addon-fit@0.10.0 qrcode-generator@1.4.4 >/dev/null 2>&1
    )
    cp -f "$NPM_DIR/node_modules/@xterm/xterm/lib/xterm.js" "$WEB_DIR/xterm.js"
    cp -f "$NPM_DIR/node_modules/@xterm/xterm/css/xterm.css" "$WEB_DIR/xterm.css"
    cp -f "$NPM_DIR/node_modules/@xterm/addon-fit/lib/addon-fit.js" "$WEB_DIR/addon-fit.js"
    cp -f "$NPM_DIR/node_modules/qrcode-generator/qrcode.js" "$WEB_DIR/qrcode.js"
fi

echo "==> Copying CA certificate bundle for Go daemon..."
if [ -f /etc/ssl/certs/ca-certificates.crt ]; then
    cp -f /etc/ssl/certs/ca-certificates.crt "$ROOT_DIR/daemon/cacert.pem"
else
    curl -fsSL https://curl.se/ca/cacert.pem -o "$ROOT_DIR/daemon/cacert.pem"
fi

echo "==> Done fetching dependencies."
ls -lh "$ROOT_DIR/jniLibs/armeabi-v7a" "$ROOT_DIR/jniLibs/arm64-v8a"
