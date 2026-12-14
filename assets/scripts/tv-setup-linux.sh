#!/usr/bin/env bash
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive

echo "==> Updating Debian 13 package lists..."
apt-get update -qq

echo "==> Installing OpenSSH, ADB, Python, Node.js (MCP runtimes), and core tools..."
apt-get install -y -qq --no-install-recommends \
    ca-certificates \
    curl \
    wget \
    gnupg \
    openssh-client \
    openssh-server \
    adb \
    netcat-openbsd \
    python3 \
    python3-pip \
    python3-venv \
    nodejs \
    npm \
    git \
    tmux \
    nano \
    less \
    jq \
    iproute2 \
    procps \
    dbus-x11 \
    unzip \
    xz-utils

echo "==> Configuring OpenSSH server (port 8022) and SSH client..."
mkdir -p /run/sshd /root/.ssh /root/workspace /root/.local/bin /root/.config/tvlinux \
         /root/.gemini/antigravity-cli /var/lib/tailscale /var/log
chmod 700 /root/.ssh

if [ ! -f /etc/ssh/ssh_host_ed25519_key ]; then
    ssh-keygen -A >/dev/null 2>&1 || true
fi

if [ ! -f /root/.ssh/id_ed25519 ]; then
    ssh-keygen -t ed25519 -N "" -f /root/.ssh/id_ed25519 -C "root@tv-linux" >/dev/null 2>&1 || true
fi

cat >/etc/ssh/sshd_config.d/99-tvlinux.conf <<'EOF'
Port 8022
PermitRootLogin yes
PasswordAuthentication yes
PubkeyAuthentication yes
UsePAM no
UseDNS no
Subsystem sftp internal-sftp
EOF

echo "root:tvlinux" | chpasswd 2>/dev/null || true

if [ ! -f /root/.ssh/config ]; then
cat >/root/.ssh/config <<'EOF'
Host 100.* *.ts.net
    ProxyCommand /usr/local/bin/ts-ssh-proxy %h %p
    ServerAliveInterval 30
    ServerAliveCountMax 3

Host *
    ServerAliveInterval 30
    AddKeysToAgent yes
EOF
chmod 600 /root/.ssh/config
fi

# Initialize shared MCP config skeletons for Antigravity CLI and Gemini CLI
if [ ! -f /root/.gemini/antigravity-cli/settings.json ]; then
    printf '{\n  "mcpServers": {}\n}\n' >/root/.gemini/antigravity-cli/settings.json
fi
if [ ! -f /root/.gemini/settings.json ]; then
    printf '{\n  "mcpServers": {}\n}\n' >/root/.gemini/settings.json
fi

cat >/root/.bashrc <<'EOF'
export PATH="/root/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
export TAILSCALE_SOCKET="/run/tailscale/tailscaled.sock"
export TERM="xterm-256color"
export LANG="C.UTF-8"
export LC_ALL="C.UTF-8"

tailscale() {
    command /usr/local/bin/tailscale --socket=/run/tailscale/tailscaled.sock "$@"
}

PS1='\[\033[1;32m\]root@tv-os\[\033[0m\]:\[\033[1;34m\]\w\[\033[0m\]\$ '
EOF

ln -sf /usr/local/bin/tv-tailscale /usr/local/bin/ts

ARCH="$(uname -m)"
echo "==> Detected Linux architecture: $ARCH"
export PATH="/root/.local/bin:$PATH"

if [ "$ARCH" = "aarch64" ] || [ "$ARCH" = "arm64" ]; then
    echo "==> Installing official Google Antigravity CLI (agy, linux_arm64)..."
    if [ ! -x /root/.local/bin/agy ]; then
        curl -fsSL https://antigravity.google/cli/install.sh | bash
    fi

    if /root/.local/bin/agy --version >/dev/null 2>&1; then
        echo "    Antigravity CLI works natively: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
    else
        echo "    Native launch failed; applying Android VA39 / seccomp patch..."
        cp -f /root/.local/bin/agy /root/.local/bin/agy.orig
        if python3 /usr/local/bin/patch_agy_va39.py /root/.local/bin/agy.orig /root/.local/bin/agy.va39; then
            mv -f /root/.local/bin/agy.va39 /root/.local/bin/agy
            chmod 0755 /root/.local/bin/agy
        fi
        if /root/.local/bin/agy --version >/dev/null 2>&1; then
            echo "    VA39 patched Antigravity CLI works: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
        else
            echo "    Installing qemu-user fallback for ARMv8.0 CPUs without LSE..."
            apt-get install -y -qq --no-install-recommends qemu-user || true
            if command -v qemu-aarch64 >/dev/null 2>&1; then
                mv -f /root/.local/bin/agy /root/.local/bin/agy.bin
                cat >/root/.local/bin/agy <<'WRAPPER'
#!/usr/bin/env bash
exec qemu-aarch64 /root/.local/bin/agy.bin "$@"
WRAPPER
                chmod 0755 /root/.local/bin/agy
            fi
        fi
    fi
else
    echo "==> 32-bit Debian ($ARCH) detected — installing Google Gemini CLI (native 32-bit MCP agent)..."
    npm install -g @google/gemini-cli --no-audit --no-fund --loglevel=error
    npm cache clean --force >/dev/null 2>&1 || true

    cat >/root/.local/bin/agy <<'EOF'
#!/usr/bin/env bash
export NO_BROWSER=true
export BROWSER=echo
if [ -f /root/.config/tvlinux/brain.conf ]; then
    # shellcheck disable=SC1091
    source /root/.config/tvlinux/brain.conf
fi
if [ -n "${AGY_SSH_HOST:-}" ]; then
    exec ssh -t "$AGY_SSH_HOST" "agy $*"
fi
exec gemini "$@"
EOF
    chmod 0755 /root/.local/bin/agy
    echo "    Google CLI ready: $(gemini --version 2>&1 | head -n 1 || echo installed)"
fi

apt-get clean
rm -rf /var/lib/apt/lists/*
echo "==> Debian TV OS setup complete!"
