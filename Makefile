.PHONY: format format-check install-hooks build run dev test coverage test-lxc test-lxc-live test-deploy-dev test-demo test-browser check-tla

format:
	@echo "Formatting Go code..."
	gofmt -w backend/
	@echo "Formatting Frontend code..."
	cd webapp && npm run format

format-check:
	@echo "Checking Go formatting..."
	@unformatted=$$(gofmt -l backend/); \
	if [ -n "$$unformatted" ]; then \
		echo "These Go files need formatting (run 'make format'):"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	@echo "Checking Frontend formatting..."
	@cd webapp && [ -d node_modules ] || npm ci
	@cd webapp && npm run format:check
	@echo "All files are properly formatted!"

# Enable the repo's git hooks (pre-commit runs `make format-check`).
install-hooks:
	@git config core.hooksPath .githooks
	@echo "Git hooks enabled (core.hooksPath = .githooks)."
	@echo "Commits now run 'make format-check' first."

# Backend tests. Tests that run photos through epaper-image-convert (>= the
# CONVERTER_MIN_VERSION below) skip when it is not on PATH; renderer tests skip
# without a local Chrome/Chromium.
test:
	cd backend && go test ./...

# Model-checks specs/ with TLC (needs Java 11+; fetches the TLA+ tools).
check-tla:
	@scripts/check_tla.sh

# The Proxmox LXC installer in an Alpine container (needs Docker). The live
# test installs for real, from Alpine's mirrors and Docker Hub.
test-lxc:
	shellcheck -s sh scripts/proxmox-lxc/*.sh
	sh scripts/proxmox-lxc/test.sh

test-lxc-live:
	sh scripts/proxmox-lxc/test-live.sh

# Headless Chrome kept apart from the server's data, in containers with the
# rights it can have (needs Docker).
test-browser:
	shellcheck -s sh scripts/browser/test.sh
	sh scripts/browser/test.sh

# What deploy-dev.sh copies to the HA host (local folders only).
test-deploy-dev:
	shellcheck -x -P SCRIPTDIR scripts/deploy-dev/*.sh
	sh scripts/deploy-dev/test.sh

# The demo for the app stores' reviewers (demo/): fills one and checks it.
test-demo:
	shellcheck -s sh demo/*.sh
	sh demo/test.sh

# Backend tests with a coverage report: per-function totals in the terminal,
# backend/coverage.html to browse.
coverage:
	cd backend && go test ./... -coverprofile=coverage.out
	cd backend && go tool cover -func=coverage.out | tail -1
	cd backend && go tool cover -html=coverage.out -o coverage.html
	@echo "Open backend/coverage.html for the line-by-line report."

build:
	docker build -t photoframe-server .

run:
	docker rm -f photoframe-server || true
	docker run -d -p 9607:9607 -v "$(PWD)/data:/data" --name photoframe-server photoframe-server

# The oldest epaper-image-convert the backend's options work with (--gray-levels
# for 4-gray panels)
CONVERTER_MIN_VERSION := 0.1.22

dev:
	@# npm 12+ blocks dependency install scripts by default; the converter's
	@# canvas dependency needs its install script to get its native binary.
	@# Older npm runs install scripts anyway.
	@have="$$(epaper-image-convert --version 2>/dev/null)"; \
	if [ -z "$$have" ] || [ "$$(printf '%s\n%s\n' "$(CONVERTER_MIN_VERSION)" "$$have" | sort -V | head -1)" != "$(CONVERTER_MIN_VERSION)" ]; then \
		echo "Installing epaper-image-convert (have: $${have:-none}, need >= $(CONVERTER_MIN_VERSION))..."; \
		npm install -g --allow-scripts=canvas @aitjcize/epaper-image-convert@latest; \
	else \
		echo "epaper-image-convert $$have already installed, skipping..."; \
	fi
	@if [ ! -f bin/fonts/MaterialSymbolsOutlined.ttf ]; then \
		echo "Downloading Material Symbols font..."; \
		mkdir -p bin/fonts; \
		url=$$(curl -sL "https://fonts.googleapis.com/css2?family=Material+Symbols+Outlined:FILL,GRAD,opsz,wght@1,0,48,400" | grep -o 'https://[^)]*\.ttf' | head -n1); \
		if [ -n "$$url" ] && curl -sfL "$$url" -o bin/fonts/MaterialSymbolsOutlined.ttf.tmp; then \
			mv bin/fonts/MaterialSymbolsOutlined.ttf.tmp bin/fonts/MaterialSymbolsOutlined.ttf; \
		else \
			rm -f bin/fonts/MaterialSymbolsOutlined.ttf.tmp; \
			echo "Warning: couldn't download the Material Symbols font; overlay icons will show as text"; \
		fi; \
	fi
	@echo "Building frontend..."
	@cd webapp && npm install && npm run build
	@echo "Starting server locally..."
	@cd backend && CGO_ENABLED=1 DATA_DIR=$(PWD)/data DB_PATH=$(PWD)/data/photoframe.db STATIC_DIR=../webapp/dist \
		MATERIAL_SYMBOLS_FONT=$(PWD)/bin/fonts/MaterialSymbolsOutlined.ttf go run .
