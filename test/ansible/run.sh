#!/usr/bin/env bash
# End-to-end test of the iann.iann Ansible collection against a real IANN:
# configure everything, check idempotency, check mode and refusals, then
# remove it all. Needs Go and ansible-core.
set -euo pipefail
cd "$(dirname "$0")/../.."
ROOT=$PWD
WORK=${IANN_ANSIBLE_WORK:-$(mktemp -d)}
PORT=${IANN_ANSIBLE_PORT:-18472}
mkdir -p "$WORK"
echo "work dir: $WORK"
go build -o "$WORK/iann" ./cmd/iann
cat > "$WORK/iann.yaml" <<YAML
server:
  listen: 127.0.0.1:$PORT
  data_dir: ./data
YAML
IANN_ADMIN_PASSWORD=ansible-e2e-admin IANN_E2E_SLACK=https://hooks.example.invalid/x \
  "$WORK/iann" serve -c "$WORK/iann.yaml" >"$WORK/server.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null || true' EXIT
for _ in $(seq 50); do curl -fsS "http://127.0.0.1:$PORT/api/health" >/dev/null 2>&1 && break; sleep 0.2; done
# A token made with the CLI while the server runs.
export IANN_TOKEN=$("$WORK/iann" token create admin -name ansible-e2e -expires 1d -c "$WORK/iann.yaml" 2>/dev/null)
export IANN_URL=http://127.0.0.1:$PORT
export ANSIBLE_COLLECTIONS_PATH=$ROOT/ansible ANSIBLE_NOCOWS=1 ANSIBLE_PYTHON_INTERPRETER=auto_silent ANSIBLE_NOCOLOR=1 ANSIBLE_LOCALHOST_WARNING=0 ANSIBLE_INVENTORY_UNPARSED_WARNING=0
play() { ansible-playbook -i localhost, -e iann_port="$PORT" "$@"; }
recap() { grep -E '^localhost +:' "$1"; }
expect() { # file, changed count check
  if ! recap "$1" | grep -qE "$2"; then echo "FAIL: expected $2 in: $(recap "$1")"; exit 1; fi
}
echo "== apply"; play test/ansible/apply.yml | tee "$WORK/apply1.log" | tail -3
expect "$WORK/apply1.log" 'unreachable=0 +failed=0'
echo "== apply again (idempotent)"; play test/ansible/apply.yml >"$WORK/apply2.log"
expect "$WORK/apply2.log" 'changed=0 .*failed=0'; recap "$WORK/apply2.log"
"$WORK/iann" validate -c "$WORK/iann.yaml" | tail -1
grep -q 'web01/iann-port' <(curl -fsS -H "Authorization: Bearer $IANN_TOKEN" "$IANN_URL/api/snapshot") && echo "web01/iann-port is monitored"
echo "== checks"; play test/ansible/checks.yml >"$WORK/checks.log" || { cat "$WORK/checks.log"; exit 1; }
expect "$WORK/checks.log" 'failed=0'; recap "$WORK/checks.log"
echo "== cleanup"; play test/ansible/cleanup.yml >"$WORK/clean1.log"; expect "$WORK/clean1.log" 'failed=0'; recap "$WORK/clean1.log"
play test/ansible/cleanup.yml >"$WORK/clean2.log"; expect "$WORK/clean2.log" 'changed=0 .*failed=0'
if [ -e "$WORK/data/objects.yaml" ]; then echo "FAIL: data/objects.yaml left behind"; cat "$WORK/data/objects.yaml"; exit 1; fi
echo "PASS"
