SHELL := /usr/bin/env bash

VERSION ?= dev
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
DIST_DIR := dist
TMP_DIR := .tmp
INSTALL_BIN ?=

SERVER_BIN := $(DIST_DIR)/server/jeex-terminal-$(GOOS)-$(GOARCH)
DATABASE_SERVER_BIN := $(DIST_DIR)/server/jeex-terminal-database-$(GOOS)-$(GOARCH)
ANDROID_DEBUG_APK := mobile2/app/build/outputs/apk/debug/app-debug.apk
ANDROID_RELEASE_APK := mobile2/app/build/outputs/apk/release/app-release.apk

.PHONY: help server server-database install-server-database web android android-release fnos test test-go test-database test-android clean clean-tmp

help:
	@echo "Jeex Terminal 统一构建与打包入口"
	@echo ""
	@echo "常用目标："
	@echo "  make server           编译 Go 服务端到 $(DIST_DIR)/server/"
	@echo "  make server-database  编译原生数据库工作台和数据库驱动"
	@echo "  make install-server-database INSTALL_BIN=/path/jeex-terminal  安装可选启用版"
	@echo "  make web              构建 Web 前端到 web/dist/"
	@echo "  make android          构建 Android Debug APK 并输出到 $(DIST_DIR)/android/"
	@echo "  make android-release  构建 Android Release APK 并输出到 $(DIST_DIR)/android/"
	@echo "  make fnos             构建飞牛 fnOS .fpk 包到 $(DIST_DIR)/fnos/"
	@echo "  make test-go          运行后端 Go 测试"
	@echo "  make test-database    运行数据库管理可选组件测试"
	@echo "  make test-android     编译并运行 Android 单元测试"
	@echo "  make test             运行后端 + Android 全部测试"
	@echo "  make clean-tmp        清空临时目录 $(TMP_DIR)/"
	@echo "  make clean            清空 $(TMP_DIR)/ 与 $(DIST_DIR)/（不会触碰 data/ 与 .env）"

server:
	@mkdir -p $(DIST_DIR)/server
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath \
		-ldflags="-s -w -X github.com/ttyob/jeex-terminal/internal/version.Current=$(VERSION)" \
		-o $(SERVER_BIN) ./cmd/jeex-terminal
	@sha256sum $(SERVER_BIN) > $(SERVER_BIN).sha256
	@echo "已生成服务端二进制: $(SERVER_BIN)"

server-database:
	@mkdir -p $(DIST_DIR)/server
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -tags database \
		-ldflags="-s -w -X github.com/ttyob/jeex-terminal/internal/version.Current=$(VERSION)" \
		-o $(DATABASE_SERVER_BIN) ./cmd/jeex-terminal
	@sha256sum $(DATABASE_SERVER_BIN) > $(DATABASE_SERVER_BIN).sha256
	@echo "已生成含数据库管理的服务端二进制: $(DATABASE_SERVER_BIN)"

install-server-database: server-database
	@test -n "$(INSTALL_BIN)" || (echo "请指定 INSTALL_BIN=/path/to/jeex-terminal" >&2; exit 2)
	install -m 0755 $(DATABASE_SERVER_BIN) "$(INSTALL_BIN)"
	@echo "已安装数据库管理启用版: $(INSTALL_BIN)"

web:
	npm --prefix web run build
	@echo "已构建前端静态资源: web/dist/"

android:
	@mkdir -p $(DIST_DIR)/android
	cd mobile2 && ./gradlew :app:assembleDebug
	@cp -f $(ANDROID_DEBUG_APK) $(DIST_DIR)/android/jeex-terminal-$(VERSION)-debug.apk
	@sha256sum $(DIST_DIR)/android/jeex-terminal-$(VERSION)-debug.apk > $(DIST_DIR)/android/jeex-terminal-$(VERSION)-debug.apk.sha256
	@echo "已生成 Android Debug APK: $(DIST_DIR)/android/jeex-terminal-$(VERSION)-debug.apk"

android-release:
	@mkdir -p $(DIST_DIR)/android
	cd mobile2 && ./gradlew :app:assembleRelease
	@cp -f $(ANDROID_RELEASE_APK) $(DIST_DIR)/android/jeex-terminal-$(VERSION)-release.apk
	@sha256sum $(DIST_DIR)/android/jeex-terminal-$(VERSION)-release.apk > $(DIST_DIR)/android/jeex-terminal-$(VERSION)-release.apk.sha256
	@echo "已生成 Android Release APK: $(DIST_DIR)/android/jeex-terminal-$(VERSION)-release.apk"

fnos:
	@mkdir -p $(DIST_DIR)/fnos
	./packaging/fnos/build.sh

test-go:
	go test ./...

test-database:
	go test -tags database ./internal/database ./internal/api

test-android:
	cd mobile2 && ./gradlew :app:compileDebugKotlin :app:testDebugUnitTest

test: test-go test-android

clean-tmp:
	rm -rf $(TMP_DIR)

clean: clean-tmp
	rm -rf $(DIST_DIR)
	@mkdir -p $(DIST_DIR)/server $(DIST_DIR)/android $(DIST_DIR)/windows $(DIST_DIR)/fnos
	@echo "已清理 $(TMP_DIR)/ 与 $(DIST_DIR)/（已保留 data/ 与 .env）"
