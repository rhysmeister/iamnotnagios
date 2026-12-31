#!/bin/sh
# Starts a lab host: sets the iann user's password, generates host keys,
# starts the stand-in services for $LAB_ROLE and runs sshd in the foreground.
#
# Roles and their listeners (labctl checks that the wizard finds them):
#   web    nginx :80 (http), nginx :443 (https, self-signed), admin-api 127.0.0.1:8081
#   db     postgres :5432, pg_exporter :9187 (http)
#   cache  redis-server :6379, memcached :11211
#   app    java :8080 (http), node_exporter :9100 (http), gunicorn 127.0.0.1:5000
#   mq     beam.smp :5672, beam.smp :15672 (http), epmd :4369
set -eu
echo "iann:${LAB_PASSWORD:-iann-lab}" | chpasswd
# Some images (Rocky 8) ship a /run/nologin left from their build ("System is
# booting up"): pam_nologin then refuses every login but root's.
rm -f /run/nologin /etc/nologin
ssh-keygen -A >/dev/null
mkdir -p /run/sshd /var/run/sshd /var/empty

# start NAME PROTO ADDR: run labsvc as NAME, so ps and ss show that name.
start() {
  ln -sf /opt/lab/labsvc "/opt/lab/bin/$1"
  "/opt/lab/bin/$1" "$2" "$3" >>/var/log/labsvc.log 2>&1 &
}
case "${LAB_ROLE:-}" in
  web)   start nginx http :80; start nginx https :443; start admin-api http 127.0.0.1:8081 ;;
  db)    start postgres silent :5432; start pg_exporter http :9187 ;;
  cache) start redis-server silent :6379; start memcached silent :11211 ;;
  app)   start java http :8080; start node_exporter http :9100; start gunicorn http 127.0.0.1:5000 ;;
  mq)    start beam.smp silent :5672; start beam.smp http :15672; start epmd silent :4369 ;;
  *)     echo "entrypoint: no services for role '${LAB_ROLE:-}'" ;;
esac

SSHD=$(command -v sshd || echo /usr/sbin/sshd)
exec "$SSHD" -D -e -f /etc/ssh/sshd_config_lab
