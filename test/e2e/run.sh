#!/usr/bin/env bash
# Brings up the lab VMs, runs the end-to-end tests against them and (unless
# IANN_E2E_KEEP=1) destroys the VMs afterwards. See README.md.
set -euo pipefail
cd "$(dirname "$0")"

provider="${IANN_E2E_PROVIDER:-virtualbox}"
# ${hosts[@]+...}: bash 3.2 (macOS) treats an empty array as unbound under set -u.
hosts=()
[ -n "${IANN_E2E_HOSTS:-}" ] && IFS=, read -r -a hosts <<<"$IANN_E2E_HOSTS"

mkdir -p .work
[ -f .work/id_ed25519 ] || ssh-keygen -q -t ed25519 -N '' -C iann-e2e -f .work/id_ed25519

echo "==> vagrant up (${provider}) ${hosts[*]:-all machines}"
vagrant up --provider "$provider" ${hosts[@]+"${hosts[@]}"}
vagrant provision ${hosts[@]+"${hosts[@]}"} >/dev/null   # re-applies the key if the VMs already existed
vagrant ssh-config ${hosts[@]+"${hosts[@]}"} > .work/ssh-config

status=0
echo "==> go test -tags e2e"
IANN_E2E_DIR="$PWD/.work" go test -tags e2e -count=1 -v -timeout 30m . "$@" || status=$?

if [ "${IANN_E2E_KEEP:-0}" = 1 ]; then
  echo "==> keeping the VMs (IANN_E2E_KEEP=1). Remove them with: make e2e-down"
else
  echo "==> vagrant destroy"
  vagrant destroy -f ${hosts[@]+"${hosts[@]}"}
fi
exit $status
