#!/bin/sh
# Provisions a lab VM (runs as root via Vagrant; safe to run again):
#   - an "iann" user with the lab password and passwordless sudo, and SSH
#     password logins enabled, so the host wizard can install IANN's key;
#   - nginx on :80 (every role) and, for role "app", an HTTP app on :8080 and
#     an admin endpoint on 127.0.0.1:5000, so discovery has ports to find.
# Usage: provision.sh PASSWORD ROLE
set -eu
PASSWORD="${1:?password}"
ROLE="${2:-web}"

if ! id iann >/dev/null 2>&1; then
  useradd -m -s /bin/bash iann
fi
echo "iann:$PASSWORD" | chpasswd
echo 'iann ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/iann
chmod 0440 /etc/sudoers.d/iann

# Password logins on. sshd uses the first value it reads, so a drop-in that
# sorts first beats cloud images' "PasswordAuthentication no".
if grep -Eqs '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config.d' /etc/ssh/sshd_config /usr/etc/ssh/sshd_config; then
  mkdir -p /etc/ssh/sshd_config.d
  printf 'PasswordAuthentication yes\nKbdInteractiveAuthentication yes\n' > /etc/ssh/sshd_config.d/00-iann-lab.conf
elif [ -f /etc/ssh/sshd_config ]; then
  grep -q '^PasswordAuthentication yes' /etc/ssh/sshd_config || sed -i '1i PasswordAuthentication yes' /etc/ssh/sshd_config
fi
systemctl restart sshd 2>/dev/null || systemctl restart ssh

# Packages: best effort, so one broken mirror doesn't fail the whole lab.
install_pkgs() {
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q "$@"
  elif command -v dnf >/dev/null 2>&1; then
    dnf -y -q install "$@"
  elif command -v zypper >/dev/null 2>&1; then
    zypper -n -q --gpg-auto-import-keys install "$@"
  fi
}
install_pkgs nginx python3 || echo "provision: warning: could not install nginx/python3" >&2
systemctl enable --now nginx 2>/dev/null || echo "provision: warning: nginx did not start" >&2

PY=$(command -v python3 || true)
if [ "$ROLE" = app ] && [ -n "$PY" ]; then
  mkdir -p /var/lib/lab-app
  echo "ok $(hostname) app" > /var/lib/lab-app/index.html
  cat > /etc/systemd/system/lab-app.service <<EOF
[Unit]
Description=IANN lab: HTTP app on :8080
[Service]
ExecStart=$PY -m http.server 8080 --directory /var/lib/lab-app
Restart=always
[Install]
WantedBy=multi-user.target
EOF
  cat > /etc/systemd/system/lab-admin.service <<EOF
[Unit]
Description=IANN lab: admin endpoint on 127.0.0.1:5000 (not reachable from IANN)
[Service]
ExecStart=$PY -m http.server 5000 --bind 127.0.0.1 --directory /var/lib/lab-app
Restart=always
[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now lab-app lab-admin
fi

if systemctl is-active -q firewalld 2>/dev/null; then
  firewall-cmd -q --permanent --add-service=http
  firewall-cmd -q --permanent --add-port=8080/tcp
  firewall-cmd -q --reload
fi
echo "provision: $(hostname) ready (role $ROLE, $(. /etc/os-release && echo "$PRETTY_NAME"))"
