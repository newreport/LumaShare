#!/bin/sh
set -eu

port="${LUMASHARE_ADMIN_PORT:-7788}"
wget -q -O /dev/null "http://127.0.0.1:${port}/api/ping"
