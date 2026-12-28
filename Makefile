.PHONY: help nsgo dev-nsgo run-nsgo watch-nsgo build-nsgo test-nsgo check-nsgo clean-nsgo \
        web dev-web run-web build-web preview-web install-web clean-web test check clean

help:
	@printf "NFS5 · Côte d'Azur — 双实现（nsgo/ 与 web/）启动与构建入口\n\n"
	@printf "Go 原生版 (nsgo/):\n"
	@printf "  make dev-nsgo      启动 NSGo 原生桌面版 (alias: make nsgo / make run-nsgo)\n"
	@printf "  make watch-nsgo    启动 NSGo 原生开发模式（开启热重载）\n"
	@printf "  make build-nsgo    构建 NSGo 原生产物至 nsgo/dist/\n"
	@printf "  make check-nsgo    运行 go tool nsgo check 静态检查\n"
	@printf "  make test-nsgo     运行 NSGo 单元测试\n\n"
	@printf "Web 浏览器版 (web/):\n"
	@printf "  make dev-web       启动 Web 版 Vite 开发服 http://127.0.0.1:8136/ (alias: make web / make run-web)\n"
	@printf "  make install-web   安装 Web 版依赖 (npm install)\n"
	@printf "  make build-web     构建 Web 生产包至 web/dist/\n"
	@printf "  make preview-web   预览 Web 生产包\n\n"
	@printf "通用:\n"
	@printf "  make test          同时校验 NSGo 单元测试与 Web 生产构建\n"
	@printf "  make clean         清理 nsgo/ 与 web/ 构建缓存及产物\n"

# ── Go / NSGo implementation (./nsgo) ────────────────────────────────────────
nsgo dev-nsgo run-nsgo:
	@$(MAKE) -C nsgo dev

watch-nsgo:
	@$(MAKE) -C nsgo watch

build-nsgo:
	@$(MAKE) -C nsgo build

check-nsgo:
	@$(MAKE) -C nsgo check

test-nsgo:
	@$(MAKE) -C nsgo test

clean-nsgo:
	@$(MAKE) -C nsgo clean

# ── Web / Three.js implementation (./web) ────────────────────────────────────
web dev-web run-web:
	@$(MAKE) -C web dev

install-web:
	@$(MAKE) -C web install

build-web:
	@$(MAKE) -C web build

preview-web:
	@$(MAKE) -C web preview

clean-web:
	@$(MAKE) -C web clean

# ── Combined verification & cleanup ──────────────────────────────────────────
test: test-nsgo build-web

check: check-nsgo build-web

clean: clean-nsgo clean-web
