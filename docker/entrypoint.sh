#!/bin/sh
set -eu

# 1. Start internal Gotenberg on loopback (127.0.0.1:3000)
/usr/bin/gotenberg &
GOTENBERG_PID=$!

# 2. Start Go preview-server (0.0.0.0:8080)
/usr/local/bin/preview-server &
SERVER_PID=$!

cleanup() {
  kill -TERM "$SERVER_PID" "$GOTENBERG_PID" 2>/dev/null || true
  wait "$SERVER_PID" 2>/dev/null || true
  wait "$GOTENBERG_PID" 2>/dev/null || true
  exit 0
}

trap cleanup TERM INT

# 3. Exit container if either process terminates unexpectedly
while kill -0 "$GOTENBERG_PID" 2>/dev/null && kill -0 "$SERVER_PID" 2>/dev/null; do
  sleep 2
done

cleanup
