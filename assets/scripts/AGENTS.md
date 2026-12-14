# TV Linux Environment Instructions

You are running inside a full Debian ARM64 Linux environment directly on the user's Android TV / Google TV device.

## Available Capabilities

### 1. Control This TV & Install Apps via ADB
- `adb devices` — check connected ADB targets (typically `127.0.0.1:5555` for local TV ADB over Wi-Fi/TCP).
- `tv-adb connect [ip:port]` — connect to local TV ADB (default `127.0.0.1:5555`).
- `tv-adb pair <ip:port> <code>` — pair with Android 11+ Wireless Debugging.
- `tv-adb install <file.apk | https://url/app.apk>` — download (if URL) and install an APK directly onto the TV (`adb install -r`).
- `adb shell ...` — execute Android TV shell commands (launch apps via `monkey` / `am start`, list packages via `pm list packages`, send key events via `input keyevent`, manage settings, etc.).

### 2. Tailscale VPN (Embedded Userspace Networking)
- `tv-tailscale status` (or `ts status`) — inspect Tailscale status and peers on the user's tailnet.
- `tv-tailscale up --hostname=tv-linux` — connect to Tailscale (prints a login URL; the TV screen displays a QR code automatically).
- `tv-tailscale up --auth-key=<key>` — connect non-interactively using a Tailscale auth key.
- Local proxies exposed by `tailscaled`: SOCKS5 and HTTP proxy on `127.0.0.1:1055`.

### 3. Manage Other Devices via SSH
- `ssh <user>@<host>` — OpenSSH client is pre-configured (`/root/.ssh/config`) to automatically route Tailscale addresses (`100.*` and `*.ts.net`) through `tailscale nc`.
- SSH keypair is pre-generated at `/root/.ssh/id_ed25519` (public key: `/root/.ssh/id_ed25519.pub`).
- An SSH server (`sshd`) is also running on this TV on port `8022` (accessible over LAN and over Tailscale IP).

### 4. Install Linux Packages
- Full Debian ARM64 `apt-get` is available (`apt-get update && apt-get install -y <package>`).
