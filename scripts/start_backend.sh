#!/usr/bin/env bash
# Dev: Rust API only
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=out_paths.sh
source "$SCRIPT_DIR/out_paths.sh"
# shellcheck source=dev_process.sh
source "$SCRIPT_DIR/dev_process.sh"

APP_NAME="${DQ_APP_NAME:-danmo-film}"
BACKEND_PORT="${DQ_BACKEND_PORT}"

dq_ensure_out_layout
"$SCRIPT_DIR/stop.sh" 2>/dev/null || true
dq_free_listen_port "$BACKEND_PORT"

echo "==> Starting $APP_NAME (Rust backend) [${DQ_PROJECT}]"
echo "    Backend : http://127.0.0.1:${BACKEND_PORT}"

echo "==> Building rust-server"
(cd "$DQ_ROOT/rust-server" && cargo build --bin danmo-film-rust)

export DQ_DEV_ENV=$'DQ_BACKEND_PORT='"${BACKEND_PORT}"$'\nDANMO_FILM_WORKSPACE='"${DQ_ROOT}/db"
dq_dev_start backend "$DQ_ROOT" "$DQ_ROOT/rust-server/target/debug/danmo-film-rust"
unset DQ_DEV_ENV

dq_wait_http "http://127.0.0.1:${BACKEND_PORT}/api/system/health" "$DQ_RUN_DIR/backend.log"

echo "==> Backend PID: $(cat "$DQ_RUN_DIR/backend.pid")"
echo "    Logs: $DQ_RUN_DIR/backend.log"
echo "    Stop: make stop"
