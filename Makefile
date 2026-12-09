BIN := serialtap
GO := go

# Windows 发行/本机构建用 GUI 子系统：托盘/双击启动不弹控制台窗口。
# 从终端跑 CLI 时程序自行挂接父控制台（internal/cli/console_windows.go）。
ifeq ($(OS),Windows_NT)
LDFLAGS := -H=windowsgui
endif

.PHONY: build test cover lint fmt vet clean

build:
	$(GO) build $(if $(LDFLAGS),-ldflags "$(LDFLAGS)") -o $(BIN) .

test:
	$(GO) test -race -count=1 ./...

cover:
	$(GO) test -count=1 -coverpkg=$$(go list ./... | grep -v internal/testutil | tr "\n" ",") -covermode=atomic -coverprofile=cover.out ./...
	@$(GO) tool cover -func cover.out | tail -1
	@rm -f cover.out

lint:
	golangci-lint run

fmt:
	gofmt -l -w $(wildcard *.go)

vet:
	$(GO) vet ./...

clean:
	rm -f $(BIN) cover.out
