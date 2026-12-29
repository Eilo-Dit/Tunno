BINARY_NAME := tunno
ALIAS_NAME  := tun
VERSION     ?= 0.1.0
LDFLAGS     := -s -w -X main.version=$(VERSION)
UNAME_S     := $(shell uname -s)
ifeq ($(UNAME_S),Darwin)
HOST_CGO    ?= 1
else
HOST_CGO    ?= 0
endif

.PHONY: all web build test clean install-local cross

all: web build

web:
	cd web && npm ci && npm run build

build:
	CGO_ENABLED=$(HOST_CGO) go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY_NAME) ./cmd/tunno
	ln -sf $(BINARY_NAME) bin/$(ALIAS_NAME)
ifeq ($(UNAME_S),Darwin)
	@$(MAKE) --no-print-directory macos-app
endif

macos-app:
	@rm -rf bin/Tunno.app
	@mkdir -p bin/Tunno.app/Contents/MacOS bin/Tunno.app/Contents/Resources
	@cp bin/$(BINARY_NAME) bin/Tunno.app/Contents/MacOS/Tunno
	@chmod 755 bin/Tunno.app/Contents/MacOS/Tunno
	@ICONSET=$$(mktemp -d)/AppIcon.iconset && mkdir -p "$$ICONSET" && \
		sips -z 16 16     internal/desktop/assets/appicon.png --out "$$ICONSET/icon_16x16.png" >/dev/null && \
		sips -z 32 32     internal/desktop/assets/appicon.png --out "$$ICONSET/icon_16x16@2x.png" >/dev/null && \
		sips -z 32 32     internal/desktop/assets/appicon.png --out "$$ICONSET/icon_32x32.png" >/dev/null && \
		sips -z 64 64     internal/desktop/assets/appicon.png --out "$$ICONSET/icon_32x32@2x.png" >/dev/null && \
		sips -z 128 128   internal/desktop/assets/appicon.png --out "$$ICONSET/icon_128x128.png" >/dev/null && \
		sips -z 256 256   internal/desktop/assets/appicon.png --out "$$ICONSET/icon_128x128@2x.png" >/dev/null && \
		sips -z 256 256   internal/desktop/assets/appicon.png --out "$$ICONSET/icon_256x256.png" >/dev/null && \
		sips -z 512 512   internal/desktop/assets/appicon.png --out "$$ICONSET/icon_256x256@2x.png" >/dev/null && \
		cp internal/desktop/assets/appicon.png "$$ICONSET/icon_512x512.png" && \
		iconutil -c icns "$$ICONSET" -o bin/Tunno.app/Contents/Resources/AppIcon.icns && \
		rm -rf "$$(dirname "$$ICONSET")"
	@printf '%s\n' \
		'<?xml version="1.0" encoding="UTF-8"?>' \
		'<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
		'<plist version="1.0"><dict>' \
		'  <key>CFBundleName</key><string>Tunno</string>' \
		'  <key>CFBundleDisplayName</key><string>Tunno</string>' \
		'  <key>CFBundleIdentifier</key><string>dev.tunno.app</string>' \
		'  <key>CFBundleVersion</key><string>$(VERSION)</string>' \
		'  <key>CFBundleShortVersionString</key><string>$(VERSION)</string>' \
		'  <key>CFBundleExecutable</key><string>Tunno</string>' \
		'  <key>CFBundleIconFile</key><string>AppIcon</string>' \
		'  <key>CFBundlePackageType</key><string>APPL</string>' \
		'  <key>NSHighResolutionCapable</key><true/>' \
		'</dict></plist>' > bin/Tunno.app/Contents/Info.plist
	@echo "Built bin/Tunno.app (double-click ready!)"

test:
	CGO_ENABLED=0 go test -v ./...

clean:
	rm -rf bin dist

INSTALL_DIR ?= /usr/local/bin

install-local: all
	@if [ ! -d "$(INSTALL_DIR)" ]; then \
		mkdir -p "$(INSTALL_DIR)" 2>/dev/null || sudo mkdir -p "$(INSTALL_DIR)"; \
	fi
	@if [ -w "$(INSTALL_DIR)" ]; then \
		install -m 755 bin/$(BINARY_NAME) "$(INSTALL_DIR)/$(BINARY_NAME)" && \
		ln -sf "$(INSTALL_DIR)/$(BINARY_NAME)" "$(INSTALL_DIR)/$(ALIAS_NAME)"; \
	else \
		echo "Need sudo to install into $(INSTALL_DIR)..."; \
		sudo install -m 755 bin/$(BINARY_NAME) "$(INSTALL_DIR)/$(BINARY_NAME)" && \
		sudo ln -sf "$(INSTALL_DIR)/$(BINARY_NAME)" "$(INSTALL_DIR)/$(ALIAS_NAME)"; \
	fi
	@echo "Installed $(BINARY_NAME) and $(ALIAS_NAME) -> $(INSTALL_DIR)"
	@"$(INSTALL_DIR)/$(BINARY_NAME)" daemon stop 2>/dev/null || true

cross: web
	@mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-darwin-arm64 ./cmd/tunno
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-darwin-amd64 ./cmd/tunno
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-linux-amd64 ./cmd/tunno
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-linux-arm64 ./cmd/tunno
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-windows-amd64.exe ./cmd/tunno
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/$(BINARY_NAME)-windows-arm64.exe ./cmd/tunno
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS) -H=windowsgui" -o dist/Tunno-windows-amd64.exe ./cmd/tunno
