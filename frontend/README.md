# Frontend（Vue 3 SPA）

Vite + Vue 3 + Element Plus + Vue Router + Pinia。

生产由 Go 同端口托管构建产物（`make build-frontend` → `web/dist`），无需 Nginx。

后端依赖 **Redis**（登录会话 + 告警去重）；本地开发请先启动 Redis 与 API。

## 开发

```bash
# 仓库根目录先起后端
go run ./cmd -config config/config.yaml

# 本目录
npm install
npm run dev
```

打开 http://127.0.0.1:5173/（Vite 将 `/api` 代理到 `:8088`）。

## 构建

```bash
# 仓库根目录
make build-frontend   # → web/dist
go run ./cmd -config config/config.yaml
```

打开 http://127.0.0.1:8088/ 。一键部署见根目录 `docker-compose.yaml`（含 Redis）。
