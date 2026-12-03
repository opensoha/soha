#!/bin/sh
set -eu

interval="${RELOAD_INTERVAL_SECONDS:-3}"
web_pid=""
lock_revision=""

stop_web() {
	if [ -n "$web_pid" ] && kill -0 "$web_pid" 2>/dev/null; then
		kill "$web_pid"
		wait "$web_pid" 2>/dev/null || true
	fi
	web_pid=""
}

start_web() {
	(cd /workspace/soha && exec corepack pnpm --filter soha-web run dev --host 0.0.0.0) &
	web_pid="$!"
}

current_lock_revision() {
	(
		cd /workspace/soha 2>/dev/null &&
			[ -f package.json ] &&
			[ -f pnpm-lock.yaml ] &&
			[ -f pnpm-workspace.yaml ] &&
			cksum package.json pnpm-lock.yaml pnpm-workspace.yaml
	)
}

install_web() {
	(cd /workspace/soha && corepack pnpm install --frozen-lockfile --registry=https://registry.npmmirror.com)
	lock_revision="$(current_lock_revision)"
}

trap 'stop_web; exit 0' INT TERM

until current_lock_revision >/dev/null; do
	printf 'waiting for web sources\n'
	sleep "$interval"
done

install_web
start_web

while :; do
	current="$(current_lock_revision || true)"
	if [ -n "$current" ] && [ "$current" != "$lock_revision" ]; then
		printf 'Web workspace inputs changed; reinstalling dependencies\n'
		stop_web
		install_web
		start_web
	elif [ -z "$web_pid" ] || ! kill -0 "$web_pid" 2>/dev/null; then
		start_web
		printf 'web process restarted\n'
	fi
	sleep "$interval"
done
