#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NATIVE_DIR="$ROOT_DIR/jniLibs/arm64-v8a"
WEB_DIR="$ROOT_DIR/assets/web"
TMP_DIR="$ROOT_DIR/build/deps_tmp"

mkdir -p "$NATIVE_DIR" "$WEB_DIR" "$TMP_DIR"

echo "==> Fetching Termux ARM64 PRoot binaries..."
TERMUX_BASE="https://packages.termux.dev/apt/termux-main"
PROOT_DEB="$TMP_DIR/proot.deb"
TALLOC_DEB="$TMP_DIR/libtalloc.deb"
SHMEM_DEB="$TMP_DIR/libandroid-shmem.deb"

if [ ! -f "$NATIVE_DIR/libproot.so" ] || [ ! -f "$NATIVE_DIR/libtalloc.so" ] || [ ! -f "$NATIVE_DIR/libandroid-shmem.so" ]; then
    # Resolve current exact package filenames from Termux Packages index (fallback to known good versions)
    PKGS_INDEX="$TMP_DIR/Packages"
    if curl -fsSL --max-time 30 "$TERMUX_BASE/dists/stable/main/binary-aarch64/Packages" -o "$PKGS_INDEX"; then
        PROOT_PATH=$(awk '/^Package: proot$/{f=1} f && /^Filename:/{print $2; exit}' "$PKGS_INDEX")
        TALLOC_PATH=$(awk '/^Package: libtalloc$/{f=1} f && /^Filename:/{print $2; exit}' "$PKGS_INDEX")
        SHMEM_PATH=$(awk '/^Package: libandroid-shmem$/{f=1} f && /^Filename:/{print $2; exit}' "$PKGS_INDEX")
    fi
    PROOT_PATH="${PROOT_PATH:-pool/main/p/proot/proot_5.1.107.105_aarch64.deb}"
    TALLOC_PATH="${TALLOC_PATH:-pool/main/libt/libtalloc/libtalloc_2.5.0_aarch64.deb}"
    SHMEM_PATH="${SHMEM_PATH:-pool/main/liba/libandroid-shmem/libandroid-shmem_0.7_aarch64.deb}"

    curl -fsSL "$TERMUX_BASE/$PROOT_PATH" -o "$PROOT_DEB"
    curl -fsSL "$TERMUX_BASE/$TALLOC_PATH" -o "$TALLOC_DEB"
    curl -fsSL "$TERMUX_BASE/$SHMEM_PATH" -o "$SHMEM_DEB"

    rm -rf "$TMP_DIR/ext" && mkdir -p "$TMP_DIR/ext"
    dpkg-deb -x "$PROOT_DEB" "$TMP_DIR/ext"
    dpkg-deb -x "$TALLOC_DEB" "$TMP_DIR/ext"
    dpkg-deb -x "$SHMEM_DEB" "$TMP_DIR/ext"

    PREFIX="$TMP_DIR/ext/data/data/com.termux/files/usr"
    cp -f "$PREFIX/bin/proot" "$NATIVE_DIR/libproot.so"
    cp -f "$PREFIX/libexec/proot/loader" "$NATIVE_DIR/libproot_loader.so"
    cp -f "$PREFIX/libexec/proot/loader32" "$NATIVE_DIR/libproot_loader32.so"
    cp -fL "$PREFIX/lib/libtalloc.so.2" "$NATIVE_DIR/libtalloc.so"
    cp -fL "$PREFIX/lib/libandroid-shmem.so" "$NATIVE_DIR/libandroid-shmem.so"
    chmod 0755 "$NATIVE_DIR"/lib*.so
    echo "    PRoot binaries staged into $NATIVE_DIR"
fi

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
    echo "    Web assets staged into $WEB_DIR"
fi

echo "==> Copying CA certificate bundle for Go daemon..."
if [ -f /etc/ssl/certs/ca-certificates.crt ]; then
    cp -f /etc/ssl/certs/ca-certificates.crt "$ROOT_DIR/daemon/cacert.pem"
else
    curl -fsSL https://curl.se/ca/cacert.pem -o "$ROOT_DIR/daemon/cacert.pem"
fi

echo "==> Done fetching dependencies."
ls -lh "$NATIVE_DIR" "$WEB_DIR" "$ROOT_DIR/daemon/cacert.pem"
