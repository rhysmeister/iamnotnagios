#!/usr/bin/env bash
# IANN test lab: 30 Linux containers (Docker) and 10 Linux VMs (Vagrant), each
# with an "iann" user that has a password and passwordless sudo, and an IANN
# that registers them all through the host wizard. See README.md.
#
#   lab.sh up       [docker|vm|all]   start the hosts (and IANN, in Docker)
#   lab.sh register [docker|vm|all]   register every host with the wizard API, then verify
#   lab.sh verify   [docker|vm|all]   only check what IANN reports for the hosts
#   lab.sh test     [docker|vm|all]   up + register + verify, then down (IANN_LAB_KEEP=1 keeps it)
#   lab.sh status | url
#   lab.sh reset                      forget every registered host (fresh IANN data)
#   lab.sh down     [docker|vm|all]
#   lab.sh clean                      down all, then delete the lab's images (Docker)
#
# Environment: IANN_LAB_PASSWORD (iann-lab), IANN_LAB_ADMIN_PASSWORD
# (iann-lab-admin), IANN_LAB_PORT (8080), IANN_LAB_ONLY=web01,db02 (a subset
# of containers), IANN_LAB_VMS=vm01-ubuntu2404,... (a subset of VMs),
# IANN_LAB_PROVIDER (virtualbox), IANN_LAB_KEEP=1. Extra arguments after the
# target go to labctl (register/verify/test), e.g. -timeout 10m.
set -euo pipefail
cd "$(dirname "$0")"
LAB=$PWD
WORK="$LAB/.work"
mkdir -p "$WORK"

export IANN_LAB_PASSWORD="${IANN_LAB_PASSWORD:-iann-lab}"
export IANN_LAB_ADMIN_PASSWORD="${IANN_LAB_ADMIN_PASSWORD:-iann-lab-admin}"
export IANN_LAB_PORT="${IANN_LAB_PORT:-8080}"
URL="http://localhost:${IANN_LAB_PORT}"
PROVIDER="${IANN_LAB_PROVIDER:-virtualbox}"

say() { printf '\033[1;36m==>\033[0m \033[1m%s\033[0m\n' "$*"; }
warn() { printf '\033[33m!   %s\033[0m\n' "$*" >&2; }
die() { printf '\033[31mlab.sh: %s\033[0m\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "$1 is not installed ($2)"; }
compose() { docker compose -f "$LAB/docker/compose.yaml" "$@"; }

# Arch has no arm64 image, and its sshd crashes under amd64 emulation: on an
# arm64 Docker, cache05 runs Manjaro (Arch-based, pacman) natively instead.
arch_defaults() {
  case "$(docker info --format '{{.Architecture}}' 2>/dev/null)" in
    aarch64|arm64)
      if [ -z "${LAB_BASE_CACHE05:-}" ]; then
        export LAB_BASE_CACHE05=manjarolinux/base:latest LAB_PLATFORM_CACHE05=linux/arm64 LAB_HOSTNAME_CACHE05=cache05-manjaro
      fi ;;
  esac
}

# ---------------------------------------------------------------- docker

docker_hosts() {
  local all only h
  all=$(compose config --services | grep -v '^iann$')
  if [ -z "${IANN_LAB_ONLY:-}" ]; then echo "$all"; return; fi
  only=",${IANN_LAB_ONLY},"
  for h in $all; do case "$only" in *",$h,"*) echo "$h" ;; esac; done
}

wait_iann() {
  local _
  for _ in $(seq 1 90); do
    if curl -fsS "$URL/api/health" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  compose logs --tail 40 iann >&2 || true
  die "IANN did not come up on $URL"
}

iann_up() {
  need docker "https://docs.docker.com/get-docker/"
  docker info >/dev/null 2>&1 || die "the Docker daemon is not running (start Docker Desktop)"
  arch_defaults
  say "Building and starting IANN from this checkout ($URL)"
  compose build iann
  compose up -d iann
  wait_iann
}

docker_up() {
  iann_up
  local hosts ok=() bad=() h
  hosts=$(docker_hosts)
  [ -n "$hosts" ] || die "IANN_LAB_ONLY=$IANN_LAB_ONLY matches no lab container"
  say "Building $(echo "$hosts" | wc -w | tr -d ' ') host images"
  # shellcheck disable=SC2086
  if compose build $hosts; then
    # shellcheck disable=SC2206 # compose service names have no spaces
    ok=($hosts)
  else
    warn "a build failed; building the hosts one at a time to find which"
    for h in $hosts; do
      if compose build "$h" >"$WORK/build-$h.log" 2>&1; then ok+=("$h"); else bad+=("$h"); fi
    done
    for h in ${bad[@]+"${bad[@]}"}; do
      warn "$h did not build: see $WORK/build-$h.log (LAB_BASE_$(echo "$h" | tr 'a-z' 'A-Z')=IMAGE tries another image)"
    done
  fi
  [ ${#ok[@]} -gt 0 ] || die "no host image built"
  say "Starting ${#ok[@]} containers"
  compose up -d "${ok[@]}"
  docker_inventory
}

docker_inventory() {
  local h running
  running=$(compose ps --services --status running 2>/dev/null | grep -v '^iann$' || true)
  : >"$WORK/docker.inventory"
  for h in $running; do echo "$h ${h%%[0-9]*} lab-docker" >>"$WORK/docker.inventory"; done
  echo "    $(wc -l <"$WORK/docker.inventory" | tr -d ' ') containers in $WORK/docker.inventory"
}

# ---------------------------------------------------------------- vm

vm_machines() {
  local name ip role
  while read -r name _ ip role; do
    case "$name" in ''|'#'*) continue ;; esac
    if [ -n "${IANN_LAB_VMS:-}" ]; then case ",$IANN_LAB_VMS," in *",$name,"*) ;; *) continue ;; esac; fi
    echo "$name $ip $role"
  done <"$LAB/vm/machines.txt"
}

vm_up() {
  need vagrant "https://developer.hashicorp.com/vagrant/install"
  iann_up
  local name ip role bad=()
  while read -r name ip role; do
    say "vagrant up $name ($PROVIDER, $ip)"
    if ! (cd "$LAB/vm" && vagrant up --provision --provider "$PROVIDER" "$name"); then
      bad+=("$name")
      warn "$name did not come up; the rest of the lab carries on (IANN_LAB_BOX_$(echo "$name" | tr 'a-z-' 'A-Z_')=box to try another box)"
    fi
  done < <(vm_machines)
  vm_inventory
  [ ${#bad[@]} -eq 0 ] || warn "VMs that failed: ${bad[*]}"
}

vm_inventory() {
  local running name ip role
  running=$(cd "$LAB/vm" && vagrant status --machine-readable 2>/dev/null | awk -F, '$3=="state" && $4=="running" {print $2}')
  : >"$WORK/vm.inventory"
  while read -r name ip role; do
    if echo "$running" | grep -qx "$name"; then echo "$ip vm-$role lab-vm" >>"$WORK/vm.inventory"; fi
  done < <(vm_machines)
  echo "    $(wc -l <"$WORK/vm.inventory" | tr -d ' ') VMs in $WORK/vm.inventory"
}

# ---------------------------------------------------------------- commands

inventories() {
  case "$1" in
    docker) [ -s "$WORK/docker.inventory" ] || docker_inventory >/dev/null; echo "$WORK/docker.inventory" ;;
    vm) [ -s "$WORK/vm.inventory" ] || vm_inventory >/dev/null; echo "$WORK/vm.inventory" ;;
    all) inventories docker; inventories vm ;;
  esac
}

labctl() {
  need go "https://go.dev/dl/"
  local files=() f
  for f in $(inventories "$TARGET"); do [ -s "$f" ] && files+=("$f"); done
  [ ${#files[@]} -gt 0 ] || die "no running lab hosts for '$TARGET': run 'lab.sh up $TARGET' first"
  (cd "$LAB" && go run ./labctl -url "$URL" -admin-password "$IANN_LAB_ADMIN_PASSWORD" -ssh-password "$IANN_LAB_PASSWORD" ${EXTRA[@]+"${EXTRA[@]}"} "${files[@]}")
}

down() {
  case "$1" in
    docker|all) say "Removing the containers and IANN's lab data"; compose down -v --remove-orphans -t 2 ;;
  esac
  case "$1" in
    vm|all) if command -v vagrant >/dev/null 2>&1; then say "Destroying the VMs"; (cd "$LAB/vm" && vagrant destroy -f); fi ;;
  esac
  case "$1" in docker) rm -f "$WORK/docker.inventory" ;; vm) rm -f "$WORK/vm.inventory" ;; all) rm -f "$WORK"/*.inventory ;; esac
}

status() {
  say "IANN: $URL  (admin / $IANN_LAB_ADMIN_PASSWORD)"
  if docker info >/dev/null 2>&1; then compose ps --format 'table {{.Service}}\t{{.State}}\t{{.Status}}' || true; fi
  if command -v vagrant >/dev/null 2>&1 && [ -d "$LAB/vm/.vagrant" ]; then (cd "$LAB/vm" && vagrant status) || true; fi
}

CMD="${1:-help}"
TARGET="${2:-all}"
[ $# -gt 1 ] && shift 2 || shift $#
EXTRA=("$@")
case "$TARGET" in docker|vm|all) ;; *) die "target must be docker, vm or all (got '$TARGET')" ;; esac

case "$CMD" in
  up)
    case "$TARGET" in docker) docker_up ;; vm) vm_up ;; all) docker_up; vm_up ;; esac
    say "Lab is up: $URL  (admin / $IANN_LAB_ADMIN_PASSWORD; hosts: iann / $IANN_LAB_PASSWORD)"
    echo "    Register everything: test/lab/lab.sh register $TARGET   or use Hosts → Add hosts in the UI" ;;
  register) labctl ;;
  verify) EXTRA=(-verify-only ${EXTRA[@]+"${EXTRA[@]}"}); labctl ;;
  test)
    rc=0
    # Start from a fresh IANN: containers rebuilt since an earlier run have new
    # host keys, which IANN (rightly) refuses until you approve them.
    if docker info >/dev/null 2>&1; then compose rm -sf iann >/dev/null 2>&1 || true; docker volume rm -f iann-lab_iann-data >/dev/null 2>&1 || true; fi
    case "$TARGET" in docker) docker_up ;; vm) vm_up ;; all) docker_up; vm_up ;; esac
    labctl || rc=$?
    if [ "${IANN_LAB_KEEP:-0}" = 1 ]; then say "Keeping the lab (IANN_LAB_KEEP=1): $URL"; else down "$TARGET"; fi
    exit $rc ;;
  reset)
    say "Forgetting every registered host (new IANN data volume)"
    compose rm -sf iann
    docker volume rm -f iann-lab_iann-data >/dev/null
    compose up -d iann && wait_iann ;;
  clean)
    down all
    say "Deleting the lab's images"
    { docker image ls -q --filter label=org.iann.lab=host
      docker image ls --format '{{.Repository}}:{{.Tag}}' | grep '^iann-lab' || true
    } | sort -u | xargs docker image rm -f >/dev/null 2>&1 || true
    docker image rm -f iann-lab/iann >/dev/null 2>&1 || true
    docker image prune -f --filter label=org.iann.lab=host >/dev/null
    # The build cache of the lab's own steps (its base images' cache stays:
    # other projects may share it).
    for d in opt/lab labsvc; do docker buildx prune -a -f --filter "description~=$d" >/dev/null 2>&1 || true; done
    docker system df ;;
  status) status ;;
  url) echo "$URL" ;;
  down) down "$TARGET" ;;
  help|-h|--help) sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//' ;;
  *) die "unknown command '$CMD' (try: lab.sh help)" ;;
esac
