#!/usr/bin/env bash
# Only for a disposable Debian 13 host. Does not open any public listening port.
set -euo pipefail
if [[ $(id -u) != 0 ]]; then echo "run as root on the test host" >&2; exit 1; fi
if ! command -v docker >/dev/null || ! command -v busybox >/dev/null; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install --no-install-recommends -y docker.io docker-cli busybox-static python3 openssl
fi
systemctl enable --now docker
install -d -m 755 /etc/simple-ops-demo /srv/simple-ops-demo
printf 'Demo HTTP service\n' >/srv/simple-ops-demo/index.html
if [[ ! -s /etc/simple-ops-demo/server.crt ]]; then
    openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -x509 -days 365 -nodes -subj '/CN=localhost' \
        -keyout /etc/simple-ops-demo/server.key -out /etc/simple-ops-demo/server.crt
fi
cat >/etc/systemd/system/simple-ops-demo.service <<'UNIT'
[Unit]
Description=Demo HTTP (loopback)
After=network.target

[Service]
Type=exec
ExecStart=/usr/bin/python3 -m http.server 18080 --bind 127.0.0.1 --directory /srv/simple-ops-demo
DynamicUser=yes
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
Restart=no

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now simple-ops-demo.service
if ! docker inspect --type container simple-ops-cache >/dev/null 2>&1; then
    # Build a local health-check fixture without pulling any image.
    python3 - <<'IMAGE' | docker import - simple-ops-fixture:local
import sys, tarfile
with tarfile.open(mode="w|", fileobj=sys.stdout.buffer) as archive:
    archive.add("/usr/bin/busybox", arcname="busybox")
    link = tarfile.TarInfo("bin/sh")
    link.type = tarfile.SYMTYPE
    link.linkname = "/busybox"
    archive.addfile(link)
IMAGE
    docker run -d --name simple-ops-cache --network none --read-only --cap-drop ALL --restart unless-stopped \
        --health-cmd='/busybox true' --health-interval=5s --health-timeout=2s \
        simple-ops-fixture:local /busybox sleep 2147483647
fi
docker start simple-ops-cache >/dev/null
systemctl is-active simple-ops-demo.service
docker inspect --format '{{.State.Status}}' simple-ops-cache
