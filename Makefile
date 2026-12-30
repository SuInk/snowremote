GO ?= $(shell if [ -x "$(CURDIR)/.toolchains/go/bin/go" ]; then echo "$(CURDIR)/.toolchains/go/bin/go"; else echo "go"; fi)

# Keep the embedded tsnet client, without unused Tailscale services and
# diagnostic tools. MyGo merges GOFLAGS tags with its own production tags.
APP_TAGS := $(shell cat scripts/go-build-tags.txt)
MYGO_BUILD = GOFLAGS="$(GOFLAGS) -tags=$(APP_TAGS)" CGO_ENABLED=0 $(GO) run github.com/egoist/mygo/cmd/mygo@v0.10.0 build

.PHONY: all build build-app build-app-libs build-linux-app build-windows-app build-desktop-all build-ios-ipa build-android-apk build-client ios-devices ios-sim install-iphone install-iphone-legacy run-ios test check check-all run-app run-client clean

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
	./scripts/build-mac-mic.sh
	mkdir -p resources/darwin-arm64 resources/darwin-amd64
	swiftc -target arm64-apple-macos13.0 $(SWIFT_DARWIN_FLAGS) -o resources/darwin-arm64/libanyremote_darwin.dylib & \
	P1=$$!; \
	swiftc -target x86_64-apple-macos13.0 $(SWIFT_DARWIN_FLAGS) -o resources/darwin-amd64/libanyremote_darwin.dylib & \
	P2=$$!; \
	wait $$P1 && wait $$P2

build-app: build-app-libs
	$(MYGO_BUILD) -skip-dmg -o ./dist
	@set -e; app="./dist/darwin-$(shell $(GO) env GOARCH)/SnowRemote.app"; \
	for lib in "$$app/Contents/Resources/"*.dylib; do \
		if [ -f "$$lib" ]; then codesign --force --timestamp=none --sign - "$$lib"; fi; \
	done; \
	codesign --force --timestamp=none --sign - "$$app"; \
	codesign --verify --deep --strict "$$app"

build-ios-ipa:
	./scripts/build-ios-native.sh release ./dist/snowremote.ipa

build-android-apk:
	./scripts/build-android.sh release ./dist/snowremote.apk

run-app: build-app
	open ./dist/darwin-$(shell $(GO) env GOARCH)/SnowRemote.app

build-client:
	CGO_ENABLED=0 $(GO) build -tags=$(APP_TAGS) -trimpath -ldflags="-s -w" -o ./bin/snowremote ./cmd/snowremote

build-linux-app:
	$(MYGO_BUILD) -platform linux/amd64,linux/arm64 -o ./dist

# The installer (snowremote-setup-<version>-<arch>.exe) needs NSIS: brew install makensis.
# On macOS makensis aborts with std::bad_alloc in the C locale, hence LC_ALL.
# Optional larger compression dictionary. Applies only when building the
# Windows installer on a POSIX host with NSIS installed.
ifeq ($(ANYREMOTE_COMPACT),1)
COMPACT_NSIS = ANYREMOTE_MAKENSIS="$$(command -v makensis)" PATH="$(CURDIR)/scripts/compact-nsis:$$PATH"
endif
build-windows-app:
	CGO_ENABLED=0 $(GO) run ./internal/winmic/cmd/prepare
	CGO_ENABLED=0 $(GO) run ./internal/winvdd/cmd/prepare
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

# make check, then the iPhone app (for the simulator) and the Android app (debug), whose own code make
# check does not compile. Needs Xcode and the Android SDK; run it after changing ios/, android/ or
# mobilecore/, and before a release.
check-all: check
	./scripts/build-ios-native.sh sim
	./scripts/build-android.sh build
	@echo "make check-all: OK"

run-client: build-client
	./bin/snowremote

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
