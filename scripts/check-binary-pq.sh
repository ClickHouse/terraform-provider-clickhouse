#!/usr/bin/env bash
# Fail if a built provider binary would not offer the X25519MLKEM768
# post-quantum TLS key exchange: it was built with Go older than 1.24, or its
# default GODEBUG has tlsmlkem=0 (from a godebug line in go.mod, a
# //go:debug directive in package main or an old go line).
#
# Usage: scripts/check-binary-pq.sh <binary>...
set -euo pipefail

if [ "$#" -eq 0 ]; then
	echo "usage: $0 <binary>..." >&2
	exit 2
fi

status=0
for bin in "$@"; do
	ok=1
	if ! info=$(go version -m "$bin" 2>&1); then
		echo "$bin: cannot read Go build info${info:+: $info}" >&2
		status=1
		continue
	fi
	# The first line is "<path>: go1.26.12".
	go_version=$(head -n 1 <<<"$info" | sed 's/.*: //')
	if [[ ! "$go_version" =~ ^go([0-9]+)\.([0-9]+) ]]; then
		echo "$bin: cannot read the Go version from '$go_version'" >&2
		status=1
		continue
	fi
	major=${BASH_REMATCH[1]}
	minor=${BASH_REMATCH[2]}
	if ((major == 1 && minor < 24)); then
		echo "$bin: built with $go_version, X25519MLKEM768 needs go1.24 or later" >&2
		ok=0
	fi

	default_godebug=$(sed -n 's/^[[:space:]]*build[[:space:]]*DefaultGODEBUG=//p' <<<"$info")
	if [[ ",$default_godebug," == *",tlsmlkem=0,"* ]]; then
		echo "$bin: DefaultGODEBUG=$default_godebug turns off X25519MLKEM768" >&2
		ok=0
	fi

	if ((ok)); then
		echo "$bin: $go_version, DefaultGODEBUG=${default_godebug:-<none>}: offers X25519MLKEM768"
	else
		status=1
	fi
done
exit "$status"
