VERSION ?= 1.0.0
TARGET_OS ?= $(shell go env GOHOSTOS)
TARGET_ARCH ?= $(shell go env GOHOSTARCH)

.PHONY: build web host example calculator database crud settings test

build: web host

web:
	npm --prefix web ci --no-audit --no-fund
	npm --prefix web run build

host:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/webplugin ./cmd/host

example:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/hello-backend ./examples/hello-plugin
	go run ./cmd/pack -id hello -name "Hello 示例" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/hello-plugin/ui \
		-backend dist/hello-backend -out dist/hello.zip

calculator:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/calculator-backend ./examples/calculator-plugin
	go run ./cmd/pack -id calculator -name "计算器" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/calculator-plugin/ui \
		-backend dist/calculator-backend -out dist/calculator.zip

database:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/database-backend ./examples/database-plugin
	go run ./cmd/pack -id database -name "数据库 Demo" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/database-plugin/ui \
		-backend dist/database-backend -out dist/database.zip

crud:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/crud-backend ./examples/crud-plugin
	go run ./cmd/pack -id crud -name "CRUD Demo" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/crud-plugin/ui \
		-backend dist/crud-backend -out dist/crud.zip

settings:
	CGO_ENABLED=0 GOOS="$(TARGET_OS)" GOARCH="$(TARGET_ARCH)" go build -o dist/config-backend ./examples/config-plugin
	go run ./cmd/pack -id wechat -name "微信配置" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/wechat-plugin/ui \
		-config examples/wechat-plugin/config.json -backend dist/config-backend -out dist/wechat.zip
	go run ./cmd/pack -id github -name "GitHub 配置" -version "$(VERSION)" \
		-os "$(TARGET_OS)" -arch "$(TARGET_ARCH)" -ui-dir examples/github-plugin/ui \
		-config examples/github-plugin/config.json -backend dist/config-backend -out dist/github.zip

test:
	go test ./...
	npm --prefix web run typecheck
