GO ?= $(shell if [ -x "$(CURDIR)/.toolchains/go/bin/go" ]; then echo "$(CURDIR)/.toolchains/go/bin/go"; else echo "go"; fi)

# Keep the embedded tsnet client, without unused Tailscale services and
# diagnostic tools. MyGo merges GOFLAGS tags with its own production tags.
APP_TAGS := $(shell cat scripts/go-build-tags.txt)
MYGO_BUILD = GOFLAGS="$(GOFLAGS) -tags=$(APP_TAGS)" CGO_ENABLED=0 $(GO) run github.com/egoist/mygo/cmd/mygo@v0.10.0 build -skip-notarize

# The version in the numbers a computer sends with its picture. Not called VERSION: `make release` takes
# that one being set as a request to change the version.
HOST_VERSION = $(or $(VERSION),$(shell sed -n 's/^ *"version": *"\([^"]*\)".*/\1/p' mygo.json | head -1))

.PHONY: all build build-app build-app-libs build-linux-app build-windows-app build-desktop-all build-ios-ipa build-android-apk release release-all release-mac release-canary build-client build-daemon build-linux-daemon build-windows-daemon ios-devices ios-sim install-iphone install-iphone-legacy run-ios test check check-miku check-all run-app run-client run-daemon clean

all: build

build: build-client

# MyGo picks the matching native library for each Mac, and combines both for universal builds.
SWIFT_DARWIN_FLAGS = -module-cache-path /tmp/anyremote-swift-modcache -emit-library -swift-version 5 -O \
	internal/platform/darwin/anyremote_darwin.swift \
	-framework Foundation -framework AppKit -framework CoreGraphics -framework ApplicationServices \
	-framework ScreenCaptureKit -framework CoreMedia -framework CoreImage -framework ImageIO \
	-framework Metal -framework IOKit -framework OpenDirectory -framework VideoToolbox \
	-framework CoreVideo -framework Carbon -framework AVFoundation -framework Accelerate

build-app-libs:
	mkdir -p resources/darwin-arm64 resources/darwin-amd64
	swiftc -target arm64-apple-macos13.0 $(SWIFT_DARWIN_FLAGS) -o resources/darwin-arm64/libanyremote_darwin.dylib & \
	P1=$$!; \
	swiftc -target x86_64-apple-macos13.0 $(SWIFT_DARWIN_FLAGS) -o resources/darwin-amd64/libanyremote_darwin.dylib & \
	P2=$$!; \
	wait $$P1 && wait $$P2

build-app: build-app-libs
	$(MYGO_BUILD) -skip-dmg -o ./dist
	chmod +x ./scripts/codesign-local.sh
	./scripts/codesign-local.sh ./dist/darwin-$(shell $(GO) env GOARCH)/SnowRemote.app
	./scripts/install-app.sh ./dist/darwin-$(shell $(GO) env GOARCH)/SnowRemote.app

build-ios-ipa:
	./scripts/build-ios-native.sh release ./dist/snowremote.ipa

build-android-apk:
	./scripts/build-android.sh release ./dist/snowremote.apk

# Optional smaller downloads from a finished build tree. Keep published
# packages, update manifests and their checksums unchanged.
.PHONY: compact-offline
PACKAGE_DIR ?= dist/release-$(HOST_VERSION)
COMPACT_DIR ?= dist/compact-$(HOST_VERSION)
compact-offline:
	python3 scripts/compact-offline.py "$(PACKAGE_DIR)" "$(COMPACT_DIR)"

# All-platform release into dist/release-<version>:
#   - macOS (Apple Silicon & Intel DMGs + signed auto-updates)
#   - Windows (x64 & ARM64 setup.exe installers + signed auto-updates)
#   - Linux (x64 & ARM64 .deb / .rpm packages + signed auto-updates)
#   - iPhone / iOS (snowremote.ipa + local-only snowremote-appstore.ipa)
#   - Android (signed snowremote.apk)
# Usage:
#   make release                         # build & verify all 5 platforms locally
#   make release VERSION=0.2.6           # bump version across configs & build all 5 platforms
#   make release VERSION=0.2.6 PUBLISH=1 # bump, build & publish GitHub Release (website auto-syncs in <=60s)
release-mac: build-app-libs
	GO="$(GO)" ./scripts/release-mac.sh $(if $(VERSION),--version "$(VERSION)",) $(if $(PUBLISH),--publish,) $(if $(filter 1,$(DEPLOY_SITE)),--deploy-site,)

release: release-mac
release-all: release-mac

# Canary test build (测试版) across desktop platforms (or MAC_ONLY=1 for fast Mac arm64+Intel, MOBILE=1 to include APK+IPA).
release-canary: build-app-libs
	GO="$(GO)" ./scripts/release-canary.sh $(if $(filter 1,$(MAC_ONLY)),--mac-only,) $(if $(filter 1,$(MOBILE)),--mobile,)

run-app: build-app
	@if [ -d /Applications/SnowRemote.app ]; then \
		open /Applications/SnowRemote.app; \
	else \
		open ./dist/darwin-$(shell $(GO) env GOARCH)/SnowRemote.app; \
	fi

build-client:
	CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w" -o ./bin/snowremote ./cmd/snowremote

build-daemon:
	CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w -X main.version=$(HOST_VERSION)" -o ./bin/snowremoted ./cmd/snowremoted

build-linux-daemon:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w -X main.version=$(HOST_VERSION)" -o ./bin/snowremoted-linux-amd64 ./cmd/snowremoted
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w -X main.version=$(HOST_VERSION)" -o ./bin/snowremoted-linux-arm64 ./cmd/snowremoted

build-windows-daemon:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w -X main.version=$(HOST_VERSION)" -o ./bin/snowremoted-windows-amd64.exe ./cmd/snowremoted
	GOOS=windows GOARCH=arm64 CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w -X main.version=$(HOST_VERSION)" -o ./bin/snowremoted-windows-arm64.exe ./cmd/snowremoted

build-linux-app:
	$(MYGO_BUILD) -platform linux/amd64,linux/arm64 -o ./dist

# The installer (snowremote-setup-<version>-<arch>.exe) needs NSIS: brew install makensis.
# On macOS makensis aborts with std::bad_alloc in the C locale, hence LC_ALL.
# Optional larger compression dictionary. Applies only when building the
# Windows installer on a POSIX host with NSIS installed.
ifeq ($(ANYREMOTE_COMPACT),1)
COMPACT_NSIS = ANYREMOTE_MAKENSIS="$$(command -v makensis)" PATH="$(CURDIR)/scripts/compact-nsis:$$PATH"
endif
.PHONY: prepare-windows build-windows-compat
prepare-windows:
	CGO_ENABLED=0 $(GO) run ./internal/winmic/cmd/prepare
	CGO_ENABLED=0 $(GO) run ./internal/winvdd/cmd/prepare

build-windows-compat: prepare-windows
	GO="$(GO)" python3 scripts/windows-compat/build.py

build-windows-app: build-windows-compat
	LC_ALL=en_US.UTF-8 $(COMPACT_NSIS) $(MYGO_BUILD) -platform windows/amd64,windows/arm64 -o ./dist

build-desktop-all: build-app build-linux-app build-windows-app

test:
	CGO_ENABLED=0 $(GO) test -v ./internal/...

# What "Go checks" does on GitHub, on this computer: run it before a pull request or a merge. go vet
# compiles the other systems' tests too, which cannot run here; its unsafe.Pointer check is off, as
# calls into system libraries need those conversions.
check:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build ./...
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build ./...
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) vet -unsafeptr=false ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) vet -unsafeptr=false ./...
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) vet -unsafeptr=false ./...
	CGO_ENABLED=0 $(GO) test ./...
	@echo "make check: OK"

# make check on the other Mac (ssh miku), to keep this one free; on this one when that can't be done.
check-miku:
	./scripts/check-miku.sh

# make check, then the iPhone app (for the simulator) and the Android app (debug), whose own code make
# check does not compile. Needs Xcode and the Android SDK; run it after changing ios/, android/ or
# mobilecore/, and before a release.
check-all: check
	./scripts/build-ios-native.sh sim
	./scripts/build-android.sh build
	@echo "make check-all: OK"

run-client: build-client
	./bin/snowremote

run-daemon: build-daemon
	./bin/snowremoted

clean:
	rm -rf ./bin

ios-devices:
	CGO_ENABLED=0 $(GO) run github.com/egoist/mygo/cmd/mygo@v0.10.0 devices

# The iPhone app is native (SwiftUI, ios/) over the Go core (mobilecore). The old MyGo build of it
# is install-iphone-legacy; both use the same bundle ID, so each replaces the other on the phone.
install-iphone:
	./scripts/build-ios-native.sh device

ios-sim:
	./scripts/build-ios-native.sh sim

install-iphone-legacy:
	chmod +x ./scripts/install-iphone.sh
	./scripts/install-iphone.sh

run-ios: install-iphone
