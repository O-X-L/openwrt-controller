# OpenWRT Controller - developer entry points.
#
# Naming convention:
#   local_<cmd>  runs on the host toolchain (Go / Node / bash installed locally)
#   ct_<cmd>     runs in a container, and a local_<cmd> alternative exists
#   <cmd>        no local alternative exists (container-only)
#
# Run from the repository root:  make help

.DEFAULT_GOAL := help

.PHONY: help \
	local_build_server local_build_frontend ct_build_server \
	local_init ct_init \
	dev local_dev_backend local_dev_frontend \
	local_test_backend ct_test_backend local_test_frontend ct_test_frontend \
	test_backend_integration test_e2e_webui test_e2e_device test_device_matrix \
	test_device_network test_device_tls test_device_setup test_device_decrypt \
	test_device_cleanup test_device_config_templates test_device_package_upgrade \
	test_client_service test_client_mqtt local_test_client_cleanup test_all \
	local_lint_backend ct_lint_backend local_lint_frontend ct_lint_frontend \
	hash_password admin_password_reset \
	build_local_apk_repo build_device_package \
	local_docs_build \
	ai_agent

help: ## List all available targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-32s %s\n", $$1, $$2}'

## Build

local_build_server: ## Build the controller binary (local Go toolchain)
	bash server/backend/build.sh

local_build_frontend: ## Build the WebUI into server/backend/web/dist (local Node)
	cd server/frontend && npm run build

ct_build_server: ## Build the full container image (WebUI + binary)
	docker build --network=host -t owrt-controller .

## Bootstrap

local_init: ## Generate dev certs + install deps (local Go/Node/OpenSSL)
	cd server/backend && go run ./cmd/devcerts -dir ../../dev/certs
	bash scripts/dev/generate_apk_signing_key.sh
	cd server/backend && go mod tidy
	cd server/frontend && npm install && npm run init-shadcn
	cd test/e2e-webui && npm install

ct_init: ## Generate dev certs + install deps in containers
	bash scripts/dev/init_dev.sh

## Run

dev: ## Start the dev stack (api + frontend containers)
	bash scripts/dev/run_dev.sh

local_dev_backend: ## Run the backend directly (needs dev certs + env, see ct_init)
	cd server/backend && go run ./cmd/controller

local_dev_frontend: ## Run the Vite dev server (needs the api reachable)
	cd server/frontend && npm run dev -- --host

## Unit tests

local_test_backend: ## Go unit tests (local Go toolchain)
	cd server/backend && go test ./...

ct_test_backend: ## Go unit tests (throwaway container)
	bash scripts/dev/test_unit_backend.sh

local_test_frontend: ## WebUI unit tests (local Node)
	cd server/frontend && npm test

ct_test_frontend: ## WebUI unit tests (throwaway container)
	bash scripts/dev/test_unit_frontend.sh

local_test_client_cleanup: ## Agent cleanup-script unit tests (local bash)
	bash scripts/dev/test_unit_client_cleanup.sh

test_client_service: ## Agent service unit tests (OpenWrt userland)
	bash scripts/dev/test_unit_client_service.sh

test_client_mqtt: ## Agent MQTT-module unit tests (Lua 5.4 container)
	bash scripts/dev/test_unit_client_mqtt.sh

## Integration / end-to-end (container-only)

test_backend_integration: ## Backend integration suite (SQLite + Postgres)
	bash scripts/dev/test_integration_backend.sh

test_e2e_webui: ## WebUI end-to-end suite (headless Chrome)
	bash scripts/dev/test_integration_e2e_webui.sh

test_e2e_device: ## Device end-to-end suite
	bash scripts/dev/test_integration_e2e_device.sh

test_device_matrix: ## Device release-matrix summary
	bash scripts/dev/test_device_release_matrix.sh

test_device_network: ## Device MQTT network-failure suite
	bash scripts/dev/test_integration_device_network.sh

test_device_tls: ## Device TLS server-auth suite
	bash scripts/dev/test_integration_device_tls.sh

test_device_setup: ## Device onboarding/setup suite
	bash scripts/dev/test_integration_device_setup.sh

test_device_decrypt: ## Device onboarding-decrypt suite
	bash scripts/dev/test_integration_device_decrypt.sh

test_device_cleanup: ## Device cleanup-script integration suite
	bash scripts/dev/test_integration_device_cleanup.sh

test_device_config_templates: ## Config-template rendering/validation suite
	bash scripts/dev/test_integration_device_config_templates.sh

test_device_package_upgrade: ## Device package-upgrade suite (apk upgrade + conditional restart)
	bash scripts/dev/test_integration_device_package_upgrade.sh

test_all: ## Run the full test suite
	bash scripts/dev/test_all.sh

## Lint

local_lint_backend: ## go vet (local Go toolchain)
	cd server/backend && go vet ./...

ct_lint_backend: ## go vet (throwaway container)
	bash scripts/dev/lint_backend.sh

local_lint_frontend: ## svelte-check (local Node)
	cd server/frontend && npm run check

ct_lint_frontend: ## svelte-check (throwaway container)
	bash scripts/dev/lint_frontend.sh

## Admin helpers

hash_password: ## Print an Argon2 hash for OWC_INITIAL_ADMIN_PWD_HASH
	bash scripts/hash-password.sh

admin_password_reset: ## Reset the admin password in the DB
	bash scripts/admin-password-reset.sh

## Packaging

build_local_apk_repo: ## Sync or build a local agent apk repo (sync|build)
	bash scripts/build_local_apk_repo.sh

build_device_package: ## Build the controller-agent apk package
	bash scripts/build_device_package.sh

## Docs

local_docs_build: ## Build the Sphinx documentation (needs sphinx + sphinx-immaterial)
	bash docs/html.sh

## Misc

llm_agent: ## Start the LLM/AI dev container
	bash scripts/dev/llm-container.sh
