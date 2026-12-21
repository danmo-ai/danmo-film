APP_NAME := danmo-film
FRONTEND_DIR := $(CURDIR)/frontend
OUT_DIR := $(CURDIR)/out

export DQ_APP_NAME := $(APP_NAME)
DQ_BACKEND_PORT ?= 7803
DQ_FRONTEND_PORT ?= 5803
export DQ_BACKEND_PORT
export DQ_FRONTEND_PORT

.PHONY: help backend rust-server dev start stop \
	frontend-install frontend-dev frontend-build \
	test rust-test health eval-blueprint clean

help:
	@echo "Danmo Film"
	@echo ""
	@echo "Dev:"
	@echo "  dev | start   Rust API + Vite (browser :$(DQ_FRONTEND_PORT) / API :$(DQ_BACKEND_PORT))"
	@echo "  backend       Start Rust backend only (:$(DQ_BACKEND_PORT))"
	@echo "  rust-server   Start Rust API (:$(DQ_BACKEND_PORT))"
	@echo "  stop          Stop all dev processes"
	@echo ""
	@echo "Frontend:  frontend-install | frontend-dev | frontend-build"
	@echo "Test:      test | health"
	@echo "Eval:      eval-blueprint   golden scripts through a running API with real LLM keys (spends tokens; not in CI)"
	@echo "Clean:     clean"

dev start:
	@chmod +x scripts/*.sh
	@./scripts/start.sh

backend:
	@chmod +x scripts/*.sh
	@./scripts/start_backend.sh

stop:
	@chmod +x scripts/*.sh
	@./scripts/stop.sh

frontend-install:
	cd $(FRONTEND_DIR) && npm install

frontend-dev: frontend-install
	cd $(FRONTEND_DIR) && DQ_FRONTEND_PORT=$(DQ_FRONTEND_PORT) DQ_BACKEND_PORT=$(DQ_BACKEND_PORT) npm run dev

frontend-build: frontend-install
	cd $(FRONTEND_DIR) && npm run build

rust-server:
	cd rust-server && DQ_BACKEND_PORT=$(DQ_BACKEND_PORT) DANMO_FILM_WORKSPACE=$(CURDIR)/db cargo run --bin danmo-film-rust

test:
	cd rust-server && cargo test

rust-test:
	cd rust-server && cargo test
	cd ../danmo-agent && cargo test -p model-client --features media

# EVAL_ARGS examples: --only confrontation  --model dashscope/qwen-plus
eval-blueprint:
	python3 scripts/eval_blueprint.py --base http://127.0.0.1:$(DQ_BACKEND_PORT) $(EVAL_ARGS)

health:
	curl -sS "http://127.0.0.1:$(DQ_BACKEND_PORT)/api/system/health"

clean:
	rm -rf $(OUT_DIR)
