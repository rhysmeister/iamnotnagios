#!/bin/sh
# Image build step for a lab host: installs sshd, sudo, ps and ss with the
# distribution's package manager, and creates the "iann" user with
# passwordless sudo. Its password is set when the container starts
# (entrypoint.sh), from $LAB_PASSWORD.
set -eu

if command -v apt-get >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q
  apt-get install -y -q --no-install-recommends openssh-server sudo procps iproute2 passwd ca-certificates
  rm -rf /var/lib/apt/lists/*
elif command -v dnf >/dev/null 2>&1; then
  dnf -y -q install openssh-server sudo procps-ng iproute shadow-utils
  dnf clean all
elif command -v microdnf >/dev/null 2>&1; then
  microdnf -y install openssh-server sudo procps-ng iproute shadow-utils
  microdnf clean all
elif command -v yum >/dev/null 2>&1; then
  yum -y -q install openssh-server sudo procps-ng iproute shadow-utils
  yum clean all
elif command -v zypper >/dev/null 2>&1; then
  zypper -n -q --gpg-auto-import-keys install openssh-server sudo procps iproute2 shadow
  zypper -n clean -a
elif command -v apk >/dev/null 2>&1; then
  apk add --no-cache openssh openssh-server sudo procps iproute2 shadow
elif command -v pacman >/dev/null 2>&1; then
  # pacman 7's download sandbox (an unprivileged download user, Landlock and
  # seccomp) fails in containers, and under emulation (the amd64 image on
  # arm64). Turn every part of it off; older pacman ignores unknown options.
  sed -i 's/^DownloadUser/#DownloadUser/' /etc/pacman.conf
  for o in DisableSandbox DisableSandboxFilesystem DisableSandboxSyscalls; do
    grep -q "^$o" /etc/pacman.conf || sed -i "/^\[options\]/a $o" /etc/pacman.conf
  done
  # systemd's tools (tmpfiles, detect-virt…), run by pacman hooks, never
  # finish under qemu emulation. No systemd runs in a container: mask them.
  mkdir -p /etc/pacman.d/hooks
  for h in /usr/share/libalpm/hooks/*systemd*.hook; do
    if [ -e "$h" ]; then ln -sf /dev/null "/etc/pacman.d/hooks/${h##*/}"; fi
  done
  pacman -Syu --noconfirm --needed openssh sudo procps-ng iproute2
  pacman -Scc --noconfirm
else
  echo "setup.sh: no supported package manager" >&2
  exit 1
fi

id iann >/dev/null 2>&1 || useradd -m -s /bin/sh iann
install -d -m 0750 /etc/sudoers.d
echo 'iann ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/iann
chmod 0440 /etc/sudoers.d/iann
grep -Eq '^[#@]includedir[[:space:]]+/etc/sudoers.d' /etc/sudoers || echo '#includedir /etc/sudoers.d' >> /etc/sudoers

# Our own sshd configuration, so distribution defaults (and drop-ins that
# turn password logins off) don't matter. Password logins are on: the host
# wizard uses the password once to install IANN's key.
{
  echo 'Port 22'
  for t in ed25519 ecdsa rsa; do echo "HostKey /etc/ssh/ssh_host_${t}_key"; done
  echo 'PermitRootLogin no'
  echo 'PubkeyAuthentication yes'
  echo 'PasswordAuthentication yes'
  echo 'Subsystem sftp internal-sftp'
  # Alpine's sshd is built without PAM. Elsewhere PAM is needed for
  # password logins on some distributions.
  if [ -f /etc/pam.d/sshd ]; then echo 'UsePAM yes'; fi
} > /etc/ssh/sshd_config_lab
# No audit subsystem in a container: pam_loginuid must not fail the login.
if [ -f /etc/pam.d/sshd ]; then sed -i 's/^\(session[[:space:]]*\)required\([[:space:]]*pam_loginuid.so\)/\1optional\2/' /etc/pam.d/sshd; fi
# Host keys are generated when each container starts, so every lab host has
# its own, like real machines.
rm -f /etc/ssh/ssh_host_*
mkdir -p /opt/lab/bin
echo "setup.sh: ready ($(. /etc/os-release && echo "$PRETTY_NAME"))"
