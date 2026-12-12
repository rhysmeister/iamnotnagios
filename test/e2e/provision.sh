#!/bin/sh
# Provisions a lab machine the way a real host would be set up for IANN:
# an unprivileged "iann" user that IANN logs in to with its SSH key.
# The iann user gets no sudo: the profile checks must work without it.
set -eu
PUBKEY="${1:-}"
if [ -z "$PUBKEY" ]; then
  echo "provision.sh: no public key given; run the lab with test/e2e/run.sh" >&2
  exit 1
fi
if ! id iann >/dev/null 2>&1; then
  useradd -m -s /bin/sh iann 2>/dev/null || adduser -D -s /bin/sh iann
fi
install -d -m 700 -o iann -g "$(id -gn iann)" /home/iann/.ssh
printf '%s\n' "$PUBKEY" > /home/iann/.ssh/authorized_keys
chown iann:"$(id -gn iann)" /home/iann/.ssh/authorized_keys
chmod 600 /home/iann/.ssh/authorized_keys
# SELinux (Rocky): make sure sshd may read the new authorized_keys.
command -v restorecon >/dev/null 2>&1 && restorecon -R /home/iann/.ssh || true
# Tools the fault-injection steps use (as the vagrant user, with sudo).
for t in mkfs.ext4 dd fallocate; do
  command -v "$t" >/dev/null 2>&1 || echo "provision.sh: warning: $t not found; some e2e faults will be skipped" >&2
done
echo "iann user ready on $(hostname)"
