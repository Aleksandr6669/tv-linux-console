# TV Linux Environment Instructions

You are running inside an ultra-lightweight **Alpine Linux** environment directly on the user's Android TV / Google TV device.

## Available Capabilities

### 1. Control This TV & Install Apps via ADB
- `adb devices` — check connected ADB targets (typically `127.0.0.1:5555` for local TV ADB over Wi-Fi/TCP).
- `tv-adb connect [ip:port]` — connect to local TV ADB (default `127.0.0.1:5555`).
- `tv-adb pair <ip:port> <code>` — pair with Android 11+ Wireless Debugging.
- `tv-adb install <file.apk | https://url/app.apk>` — download (if URL) and install an APK directly onto the TV (`adb install -r`).
- `adb shell ...` — execute Android TV shell commands (launch apps via `monkey` / `am start`, list packages via `pm list packages`, send key events via `input keyevent`, manage settings, etc.).

### 2. Tailscale VPN
- If the TV runs the official Android Tailscale app (Always-On VPN), Tailscale IPs (`100.x.y.z`) are reachable directly.
- Embedded userspace Tailscale (`tailscaled`) is also built-in:
  - `tv-tailscale status` (or `ts status`) — inspect embedded Tailscale status and peers.
  - `tv-tailscale up --hostname=tv-linux` — connect embedded Tailscale (displays QR code on TV).
  - `tv-tailscale up --auth-key=<key>` — connect with an auth key.

### 3. Manage Other Devices via SSH
- `ssh <user>@<host>` — OpenSSH client is pre-configured (`/root/.ssh/config`) to work seamlessly with both embedded Tailscale (`tailscale nc`) and system Android Tailscale VPN.
- SSH keypair is pre-generated at `/root/.ssh/id_ed25519` (public key: `/root/.ssh/id_ed25519.pub`).
- An SSH server (`sshd`) is running on this TV on port `8022` (accessible over LAN and Tailscale).

### 4. Install Linux Packages
- Alpine Linux package manager `apk` is available (`apk add --no-cache <package>`).
