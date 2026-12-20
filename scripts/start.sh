#!/usr/bin/env bash
# Dev: Rust API + Vite HMR (frontend proxies /api)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=out_paths.sh
source "$SCRIPT_DIR/out_paths.sh"
# shellcheck source=dev_process.sh
source "$SCRIPT_DIR/dev_process.sh"

APP_NAME="${DQ_APP_NAME:-danmo-film}"
BACKEND_PORT="${DQ_BACKEND_PORT}"
FRONTEND_PORT="${DQ_FRONTEND_PORT}"

dq_ensure_out_layout
"$SCRIPT_DIR/stop.sh" 2>/dev/null || true
dq_free_listen_port "$BACKEND_PORT"
dq_free_listen_port "$FRONTEND_PORT"
echo "==> Starting $APP_NAME (dev) [${DQ_PROJECT}]"
echo "    Backend : http://127.0.0.1:${BACKEND_PORT} (Rust)"
echo "    Frontend: http://127.0.0.1:${FRONTEND_PORT}/  (Vite HMR)"

cd "$DQ_ROOT/frontend"
if [[ ! -d node_modules ]] || [[ package-lock.json -nt node_modules ]]; then
  echo "==> Installing frontend deps..."
  npm install --no-audit --no-fund
  touch node_modules
fi

echo "==> Building rust-server"
(cd "$DQ_ROOT/rust-server" && cargo build --bin danmo-film-rust)

export DQ_DEV_ENV=$'DQ_BACKEND_PORT='"${BACKEND_PORT}"$'\nDANMO_FILM_WORKSPACE='"${DQ_ROOT}/db"
dq_dev_start backend "$DQ_ROOT" "$DQ_ROOT/rust-server/target/debug/danmo-film-rust"
unset DQ_DEV_ENV

export DQ_DEV_ENV=$'DQ_BACKEND_PORT='"${BACKEND_PORT}"$'\nDQ_FRONTEND_PORT='"${FRONTEND_PORT}"
dq_dev_start frontend "$DQ_ROOT/frontend" npm run dev
unset DQ_DEV_ENV

dq_wait_http "http://127.0.0.1:${BACKEND_PORT}/api/system/health" "$DQ_RUN_DIR/backend.log"
dq_wait_http "http://127.0.0.1:${FRONTEND_PORT}/" "$DQ_RUN_DIR/frontend.log"

echo "==> PIDs: backend=$(cat "$DQ_RUN_DIR/backend.pid") frontend=$(cat "$DQ_RUN_DIR/frontend.pid")"
echo "    Marker: $(cat "$DQ_RUN_DIR/project.marker")"
echo "    Logs: $DQ_RUN_DIR/backend.log $DQ_RUN_DIR/frontend.log"
echo "    Open: http://127.0.0.1:${FRONTEND_PORT}/"
echo "    Stop: make stop"
