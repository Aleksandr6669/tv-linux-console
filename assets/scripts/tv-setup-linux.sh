#!/usr/bin/env bash
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive

echo "==> Updating Debian package lists..."
apt-get update -qq

echo "==> Installing OpenSSH, ADB, Git, Python, and core utilities..."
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
mkdir -p /run/sshd /root/.ssh /root/workspace /var/lib/tailscale /var/log
chmod 700 /root/.ssh

if [ ! -f /etc/ssh/ssh_host_ed25519_key ]; then
    ssh-keygen -A >/dev/null 2>&1 || true
fi

if [ ! -f /root/.ssh/id_ed25519 ]; then
    ssh-keygen -t ed25519 -N "" -f /root/.ssh/id_ed25519 -C "root@tv-linux" >/dev/null 2>&1 || true
fi

# Configure sshd to listen on 8022 (safe without root) and accept keys or password
cat >/etc/ssh/sshd_config.d/99-tvlinux.conf <<'EOF'
Port 8022
PermitRootLogin yes
PasswordAuthentication yes
PubkeyAuthentication yes
UsePAM no
UseDNS no
Subsystem sftp internal-sftp
EOF

# Set initial default password for SSH access (user can change with `passwd`)
echo "root:tvlinux" | chpasswd 2>/dev/null || true

# Configure SSH client to automatically route Tailscale IPs & MagicDNS through embedded userspace Tailscale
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

# Configure shell profile so tailscale and agy work seamlessly from any bash session
cat >/root/.bashrc <<'EOF'
export PATH="/root/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
export TAILSCALE_SOCKET="/run/tailscale/tailscaled.sock"
export TERM="xterm-256color"
export LANG="C.UTF-8"
export LC_ALL="C.UTF-8"

tailscale() {
    command /usr/local/bin/tailscale --socket=/run/tailscale/tailscaled.sock "$@"
}

PS1='\[\033[1;32m\]root@tv-linux\[\033[0m\]:\[\033[1;34m\]\w\[\033[0m\]\$ '
EOF

# Symlink convenient `ts` alias for tailscale
ln -sf /usr/local/bin/tv-tailscale /usr/local/bin/ts

echo "==> Installing Google Antigravity CLI (agy)..."
export PATH="/root/.local/bin:$PATH"
if [ ! -x /root/.local/bin/agy ]; then
    curl -fsSL https://antigravity.google/cli/install.sh | bash
fi

echo "==> Verifying Antigravity CLI compatibility on this TV kernel..."
verify_agy() {
    /root/.local/bin/agy --version >/dev/null 2>&1
}

if verify_agy; then
    echo "    Antigravity CLI works natively: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
else
    echo "    Native launch failed; checking Android VA39 / seccomp compatibility..."
    cp -f /root/.local/bin/agy /root/.local/bin/agy.orig
    if python3 /usr/local/bin/patch_agy_va39.py /root/.local/bin/agy.orig /root/.local/bin/agy.va39; then
        mv -f /root/.local/bin/agy.va39 /root/.local/bin/agy
        chmod 0755 /root/.local/bin/agy
    fi

    if verify_agy; then
        echo "    VA39 patched Antigravity CLI works: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
    else
        echo "    Checking ARMv8.0 LSE fallback (qemu-user)..."
        apt-get install -y -qq --no-install-recommends qemu-user || true
        if command -v qemu-aarch64 >/dev/null 2>&1; then
            mv -f /root/.local/bin/agy /root/.local/bin/agy.bin
            cat >/root/.local/bin/agy <<'WRAPPER'
#!/usr/bin/env bash
exec qemu-aarch64 /root/.local/bin/agy.bin "$@"
WRAPPER
            chmod 0755 /root/.local/bin/agy
            if verify_agy; then
                echo "    Antigravity CLI works via qemu-aarch64: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
            else
                echo "    Warning: agy --version check returned non-zero; you can inspect inside bash."
            fi
        fi
    fi
fi

# Clean apt cache to save TV storage space
apt-get clean
rm -rf /var/lib/apt/lists/*

echo "==> Setup complete!"
