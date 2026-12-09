# Design: Монтирование dist/latest в Docker CTX Hub

- `Makefile`:
  - `release`: после генерации `dist/$(VERSION)/checksums.txt` выполняет `rm -rf dist/latest && mkdir -p dist/latest && cp dist/$(VERSION)/* dist/latest/`.
  - `reload-cp`: перед `docker compose` выполняет `mkdir -p dist/latest`.
- `deploy/docker/docker-compose.yml`:
  - `control-plane.environment.CTX_DOWNLOADS_DIR: /var/lib/ctx-downloads`
  - `control-plane.volumes`: `- ../../dist/latest:/var/lib/ctx-downloads:ro`
- Верификация: `docker compose -f deploy/docker/docker-compose.yml config >/dev/null` (если доступен `docker`) и проверка структуры `Makefile` / `docker-compose.yml`.
