#!/bin/bash
export PATH="/root/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
export TAILSCALE_SOCKET="/run/tailscale/tailscaled.sock"
export TERM="xterm-256color"
export COLORTERM="truecolor"
export LANG="C.UTF-8"
export LC_ALL="C.UTF-8"

mkdir -p /root/workspace
cd /root/workspace

# Quietly attempt local ADB connection to the TV itself if TCP ADB (5555) is enabled
(adb connect 127.0.0.1:5555 >/dev/null 2>&1 || true) &

# Check one-shot mode override from menu/API ("shell" vs "agy")
MODE="agy"
if [ -f /run/next_mode ]; then
    MODE="$(cat /run/next_mode 2>/dev/null || echo agy)"
    rm -f /run/next_mode
fi

if [ "$MODE" = "agy" ] && [ -x /root/.local/bin/agy ]; then
    # Signal headless/SSH environment so Google Sign-In uses the clean URL + code flow
    # (detected automatically by TV Linux to show a QR code on screen)
    export SSH_CONNECTION="127.0.0.1 0 127.0.0.1 8022"
    export NO_BROWSER=true
    export BROWSER=echo
    export AGY_CLI_DISABLE_AUTO_UPDATE=true
    /root/.local/bin/agy || true
    unset SSH_CONNECTION
fi

# When agy exits (e.g. /exit or Ctrl+D) or shell mode is selected, drop into interactive bash
exec /bin/bash -l
