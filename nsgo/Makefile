.PHONY: dev run watch dev-web build check test clean help

dev run:
	go tool nsgo dev -hot-reload=false

watch:
	go tool nsgo dev

dev-web:
	go tool nsgo dev -target web

build:
	go tool nsgo build -output dist

check:
	go tool nsgo check

test:
	go tool nsgo test -v ./...

clean:
	rm -rf dist .nsgo nsgo

help:
	@printf "NSGo 版 (纯 Go / nsgo-game) 常用命令:\n"
	@printf "  make dev       启动原生桌面应用 (alias: make run)\n"
	@printf "  make watch     启动原生开发模式（带热重载）\n"
	@printf "  make dev-web   以 WebGPU/Wasm 目标在浏览器运行 NSGo 版\n"
	@printf "  make build     打包原生可执行产物至 ./dist\n"
	@printf "  make check     运行 go tool nsgo check 检查\n"
	@printf "  make test      运行全部单元测试\n"
	@printf "  make clean     清理构建缓存与产物\n"
