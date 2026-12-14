#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

# 1. Fetch PRoot binaries (armeabi-v7a + arm64-v8a), xterm.js web assets, and CA bundle
bash scripts/fetch_deps.sh

# 2. Generate launcher icon & Leanback TV banner if missing
if [ ! -f res/drawable/ic_launcher.png ] || [ ! -f res/drawable/tv_banner.png ]; then
    python3 scripts/gen_assets.py
fi

# 3. Cross-compile Go daemon for BOTH armeabi-v7a (32-bit ARMv7) and arm64-v8a (64-bit ARM64)
echo "==> Building libtvlinuxd.so (armeabi-v7a + arm64-v8a)..."
(
    cd daemon
    go mod tidy
    GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../jniLibs/armeabi-v7a/libtvlinuxd.so .
    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../jniLibs/arm64-v8a/libtvlinuxd.so .
)

# Remove any stray __pycache__ before packaging assets
rm -rf assets/scripts/__pycache__ scripts/__pycache__

# 4. Build & sign universal ARM APK with Android SDK tools
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/android-sdk}}"
BT="$(ls -d "$SDK"/build-tools/* | sort -V | tail -n 1)"
PLAT="$(ls -d "$SDK"/platforms/android-* | sort -V | tail -n 1)"
AJAR="$PLAT/android.jar"

echo "==> Using build-tools: $BT"
echo "==> Using platform:    $PLAT"

rm -rf build/apk && mkdir -p build/apk/gen build/apk/obj build/apk/dex build/apk/stage dist

"$BT/aapt2" compile --dir res -o build/apk/res.zip
"$BT/aapt2" link \
    -o build/apk/unsigned.apk \
    -I "$AJAR" \
    --manifest AndroidManifest.xml \
    -A assets \
    --java build/apk/gen \
    build/apk/res.zip \
    --auto-add-overlay

javac -source 11 -target 11 -cp "$AJAR" -d build/apk/obj $(find src build/apk/gen -name '*.java')
"$BT/d8" --lib "$AJAR" --min-api 24 --output build/apk/dex $(find build/apk/obj -name '*.class')

cp build/apk/dex/classes.dex build/apk/stage/classes.dex
mkdir -p build/apk/stage/lib/armeabi-v7a build/apk/stage/lib/arm64-v8a
cp jniLibs/armeabi-v7a/lib*.so build/apk/stage/lib/armeabi-v7a/
cp jniLibs/arm64-v8a/lib*.so build/apk/stage/lib/arm64-v8a/

(
    cd build/apk/stage
    zip -q -u ../unsigned.apk classes.dex
    # Store native libraries uncompressed (-0) for fast extraction & page alignment
    zip -q -0 -r -u ../unsigned.apk lib
)

"$BT/zipalign" -f -p 4 build/apk/unsigned.apk build/apk/aligned.apk

KEYSTORE="${TVLINUX_KEYSTORE:-build/debug.keystore}"
if [ ! -f "$KEYSTORE" ]; then
    keytool -genkeypair -v -keystore "$KEYSTORE" \
        -storepass android -alias androiddebugkey -keypass android \
        -keyalg RSA -keysize 2048 -validity 10000 \
        -dname "CN=TV Linux Console,O=Custom,C=US" >/dev/null 2>&1
fi

"$BT/apksigner" sign \
    --v1-signing-enabled true \
    --ks "$KEYSTORE" \
    --ks-pass pass:android \
    --key-pass pass:android \
    --out dist/TVLinuxConsole.apk \
    build/apk/aligned.apk

rm -f dist/TVLinuxConsole.apk.idsig
"$BT/apksigner" verify --verbose dist/TVLinuxConsole.apk
echo "==> Built universal APK (armeabi-v7a + arm64-v8a):"
ls -lh dist/TVLinuxConsole.apk
