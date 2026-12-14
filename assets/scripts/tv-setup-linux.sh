#!/bin/sh
set -eu

echo "==> Configuring Alpine Linux 3.21 repositories..."
cat >/etc/apk/repositories <<'EOF'
https://dl-cdn.alpinelinux.org/alpine/v3.21/main
https://dl-cdn.alpinelinux.org/alpine/v3.21/community
EOF

echo "==> Installing OpenSSH, ADB, Bash, Git, and core utilities (~15s)..."
apk update -q
apk add --no-cache -q \
    bash \
    ca-certificates \
    curl \
    wget \
    openssh-client \
    openssh-server \
    android-tools \
    netcat-openbsd \
    git \
    tmux \
    nano \
    less \
    jq \
    iproute2 \
    shadow \
    python3

update-ca-certificates >/dev/null 2>&1 || true

echo "==> Configuring OpenSSH server (port 8022) and SSH client..."
mkdir -p /run/sshd /root/.ssh /root/workspace /var/lib/tailscale /var/log /root/.local/bin
chmod 700 /root/.ssh

if [ ! -f /etc/ssh/ssh_host_ed25519_key ]; then
    ssh-keygen -A >/dev/null 2>&1 || true
fi

if [ ! -f /root/.ssh/id_ed25519 ]; then
    ssh-keygen -t ed25519 -N "" -f /root/.ssh/id_ed25519 -C "root@tv-linux" >/dev/null 2>&1 || true
fi

# Configure sshd cleanly on port 8022
if ! grep -q "# TVLINUX_SSHD_CONFIG" /etc/ssh/sshd_config 2>/dev/null; then
cat >>/etc/ssh/sshd_config <<'EOF'

# TVLINUX_SSHD_CONFIG
Port 8022
PermitRootLogin yes
PasswordAuthentication yes
PubkeyAuthentication yes
UseDNS no
Subsystem sftp internal-sftp
EOF
fi

echo "root:tvlinux" | chpasswd 2>/dev/null || true

# Configure SSH client to route Tailscale IPs & MagicDNS through embedded userspace Tailscale (or direct if system Tailscale VPN is active)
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

ln -sf /usr/local/bin/tv-tailscale /usr/local/bin/ts

ARCH="$(uname -m)"
echo "==> Detected architecture: $ARCH"

export PATH="/root/.local/bin:$PATH"

if [ "$ARCH" = "aarch64" ] || [ "$ARCH" = "arm64" ]; then
    echo "==> Installing Google Antigravity CLI (agy, linux_arm64_musl)..."
    if [ ! -x /root/.local/bin/agy ]; then
        curl -fsSL https://antigravity.google/cli/install.sh | bash
    fi

    if /root/.local/bin/agy --version >/dev/null 2>&1; then
        echo "    Antigravity CLI works natively: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
    else
        echo "    Checking Android VA39 / seccomp compatibility..."
        cp -f /root/.local/bin/agy /root/.local/bin/agy.orig
        if python3 /usr/local/bin/patch_agy_va39.py /root/.local/bin/agy.orig /root/.local/bin/agy.va39; then
            mv -f /root/.local/bin/agy.va39 /root/.local/bin/agy
            chmod 0755 /root/.local/bin/agy
        fi
        if /root/.local/bin/agy --version >/dev/null 2>&1; then
            echo "    VA39 patched Antigravity CLI works: $(/root/.local/bin/agy --version 2>&1 | head -n 1)"
        else
            echo "    Warning: agy --version returned non-zero; inspect inside bash."
        fi
    fi
else
    echo "==> 32-bit ARM ($ARCH) detected — installing Node.js + Google Gemini CLI (native 32-bit agent)..."
    apk add --no-cache -q nodejs npm
    npm install -g @google/gemini-cli --no-audit --no-fund --loglevel=error
    npm cache clean --force >/dev/null 2>&1 || true

    # Create `agy` wrapper launching Google Gemini CLI seamlessly (and supporting optional remote 64-bit agy over SSH)
    cat >/root/.local/bin/agy <<'EOF'
#!/bin/bash
export NO_BROWSER=true
export BROWSER=echo
if [ -n "${AGY_SSH_HOST:-}" ]; then
    exec ssh -t "$AGY_SSH_HOST" "agy $*"
fi
exec gemini "$@"
EOF
    chmod 0755 /root/.local/bin/agy
    echo "    Google CLI ready: $(gemini --version 2>&1 | head -n 1 || echo installed)"
fi

echo "==> Alpine Linux setup complete!"
