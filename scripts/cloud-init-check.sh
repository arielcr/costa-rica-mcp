#!/usr/bin/env bash
# Starts a throwaway Ubuntu 24.04 in a container and lets cloud-init run
# deploy/cloud-init.yaml as it would on a new server, then looks at the result
# from outside, over SSH, and from inside. It needs docker, ssh and the
# internet: it downloads what the server would.
#
# The container is privileged, because systemd and Docker run inside it. It uses
# this computer's kernel, so it says nothing about the server's own.
#
#   make cloud-init-check
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
	echo "cloud-init-check: $*" >&2
	exit 1
}

# expect compares what a check got with what it should have got.
expect() {
	[[ "$2" == "$3" ]] || fail "$1: got '$2', want '$3'"
	echo "ok: $1"
}

for tool in docker ssh ssh-keygen; do
	command -v "$tool" >/dev/null || fail "$tool is missing"
done

work="$(mktemp -d)"
name="costa-rica-mcp-cloud-init-$$"

cleanup() {
	status=$?
	if ((status != 0)); then
		docker exec "$name" cloud-init status --long >&2 2>/dev/null || true
		docker exec "$name" tail -n 15 /var/log/cloud-init-output.log >&2 2>/dev/null || true
	fi
	docker rm --force --volumes "$name" >/dev/null 2>&1 || true
	docker image rm "$name" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

# What an Ubuntu server has, and its container image lacks. That image also has
# a policy-rc.d that keeps packages from starting their services.
docker build --quiet --tag "$name" - >/dev/null <<'DOCKERFILE'
FROM ubuntu:24.04
RUN apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
	systemd systemd-sysv dbus cloud-init openssh-server sudo gpg gpg-agent dirmngr ca-certificates \
	iproute2 iptables lsb-release tzdata >/dev/null \
	&& rm -f /etc/ssh/ssh_host_* /usr/sbin/policy-rc.d
# An image can come with settings of its own that say the opposite.
RUN printf 'PermitRootLogin yes\nPasswordAuthentication yes\nKbdInteractiveAuthentication yes\n' >/etc/ssh/sshd_config.d/50-image.conf
CMD ["/sbin/init"]
DOCKERFILE

# A key for the user, and another that the provider gives to root by itself.
for key in user root; do
	ssh-keygen -q -t ed25519 -N '' -C "$key" -f "$work/$key"
done
[[ "$(grep -c SSH_PUBLIC_KEY deploy/cloud-init.yaml)" == 1 ]] || fail "SSH_PUBLIC_KEY isn't there once"
mkdir "$work/seed"
sed "s|SSH_PUBLIC_KEY|$(cat "$work/user.pub")|" deploy/cloud-init.yaml >"$work/seed/user-data"
printf 'instance-id: check\nlocal-hostname: check\npublic-keys:\n  - %s\n' "$(cat "$work/root.pub")" >"$work/seed/meta-data"

# The key server is out of reach: a new server can't depend on it, because it
# fails at times.
docker run --detach --name "$name" --hostname check --add-host keyserver.ubuntu.com:127.0.0.1 --privileged --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
	--volume /var/lib/docker --volume "$work/seed:/var/lib/cloud/seed/nocloud:ro" \
	--publish 127.0.0.1::22 "$name" >/dev/null

inside() {
	docker exec "$name" "$@"
}

inside cloud-init schema --config-file /var/lib/cloud/seed/nocloud/user-data >/dev/null || fail "cloud-init doesn't accept the file"
echo "ok: cloud-init's schema"

status=""
for _ in {1..150}; do
	status="$(inside cloud-init status 2>/dev/null | head -n 1 || true)"
	[[ "$status" =~ (done|error|disabled) ]] && break
	sleep 2
done
expect "cloud-init ends without errors" \
	"$status, $(inside cloud-init status --format json | tr -d ' \n' | grep -oE '"errors":\[[^]]*\]' | head -n 1)" \
	'status: done, "errors":[]'

address="$(docker port "$name" 22/tcp | head -n 1)"
login() {
	local key="$1" user="$2"
	shift 2
	ssh -F /dev/null -i "$work/$key" -p "${address##*:}" -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes \
		-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=10 \
		"$user@127.0.0.1" "$@" 2>&1
}
expect "deploy logs in with its key, and can use sudo" "$(login user deploy 'whoami; sudo -n whoami' | xargs)" "deploy root"
for key in user root; do
	[[ "$(login "$key" root whoami)" == *"Permission denied (publickey)"* ]] || fail "root got in, or was offered a password: $(login "$key" root whoami)"
done
echo "ok: root can't log in, not even with a key of its own"
[[ "$(login root deploy whoami)" == *"Permission denied (publickey)"* ]] || fail "another key got in as deploy"
echo "ok: another key doesn't get in, and nobody is offered a password"
expect "sshd, in spite of the image's own settings" \
	"$(inside sshd -T | grep -E '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication) ' | sort | xargs)" \
	"kbdinteractiveauthentication no passwordauthentication no permitrootlogin no"
expect "deploy has no password, and isn't in the docker group" \
	"$(inside passwd --status deploy | cut -d ' ' -f 2) $(inside id -nG deploy)" "L deploy"

expect "the firewall" \
	"$(inside ufw status verbose | grep -E '^(Status|Default)|ALLOW' | grep -v '(v6)' | sed 's/, [a-z]* (routed)//' | tr -s ' ' | sed 's/ $//' | paste -s -d '|' -)" \
	"Status: active|Default: deny (incoming), allow (outgoing)|22/tcp ALLOW IN Anywhere|80/tcp ALLOW IN Anywhere|443/tcp ALLOW IN Anywhere"

expect "Docker's packages are signed with the key that it publishes" \
	"$(inside gpg --show-keys --with-colons /etc/apt/cloud-init.gpg.d/docker.gpg | awk -F: '$1 == "fpr" { print $10; exit }')" \
	"9DC858229FC7DD38854AE2D88D81803C0EBFCD88"
expect "Docker runs, with live-restore" "$(inside docker info --format '{{.LiveRestoreEnabled}}')" "true"
inside docker compose version >/dev/null || fail "there is no Docker Compose"
echo "ok: Docker Compose"

origins="$(inside unattended-upgrade --dry-run --verbose 2>&1 | grep -i 'allowed origins' || true)"
[[ "$origins" == *noble-security* && "$origins" == *Docker* ]] || fail "the automatic updates leave something out: $origins"
echo "ok: automatic updates, for Ubuntu's security and for Docker"
expect "restarts" \
	"$(inside apt-config dump | grep -E '^Unattended-Upgrade::Automatic-Reboot(-Time)? ' | xargs) $(inside date +%Z%z)" \
	"Unattended-Upgrade::Automatic-Reboot true; Unattended-Upgrade::Automatic-Reboot-Time 03:00; CST-0600"
expect "the folder for the files" "$(inside stat --format '%U %a' /opt/costa-rica-mcp)" "deploy 755"
