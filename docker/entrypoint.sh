#!/bin/sh
set -eu

mkdir -p "${LUMASHARE_ROOT:-/share}" /app/data/logs

if [ -n "${LUMASHARE_PASSWORD_FILE:-}" ] && [ -r "${LUMASHARE_PASSWORD_FILE}" ]; then
    LUMASHARE_PASSWORD="$(cat "${LUMASHARE_PASSWORD_FILE}")"
    export LUMASHARE_PASSWORD
fi

if [ ! -f /app/data/config.json ] && [ -z "${LUMASHARE_PASSWORD:-}" ]; then
    LUMASHARE_PASSWORD="$(od -An -N18 -tx1 /dev/urandom | tr -d ' \n')"
    export LUMASHARE_PASSWORD
    printf '%s\n' "${LUMASHARE_PASSWORD}" > /app/data/initial-password.txt
    chmod 600 /app/data/initial-password.txt
    printf '\n[LumaShare] Generated first-run password: %s\n' "${LUMASHARE_PASSWORD}"
    printf '[LumaShare] It is also stored in /app/data/initial-password.txt\n\n'
fi

exec /app/lumashare -no-browser
