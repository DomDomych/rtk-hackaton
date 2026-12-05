# RTK Hackathon

Стартовый каркас проекта «Резерв материалов». Структура сервисов, правила команды и контракты описаны в [AGENTS.md](AGENTS.md).

## Локальный запуск

Скопируйте `.env.example` в `.env`. Значения из примера предназначены для локальной разработки.

```powershell
Copy-Item .env.example .env
docker compose config --quiet
docker compose up --build
```

Откройте `http://localhost:3000`. Только фронтенд публикует порт, по умолчанию на loopback. Его Node-сервер проксирует `/api/*` во внутренний Gateway. Gateway сохраняет путь и выбирает сервис по префиксу.

```powershell
curl.exe -fsS http://localhost:3000/api/inventory/healthz
curl.exe -fsS http://localhost:3000/api/logistics/healthz
curl.exe -i http://localhost:3000/api/inventory/state
```

Первые два запроса проверяют маршрутизацию и запуск HTTP-адаптеров. Третий возвращает `501 NOT_IMPLEMENTED`. Все прикладные ручки зарегистрированы как заглушки. Контракт gRPC и схема сообщения RabbitMQ лежат в `contracts/`. В базовом каркасе gRPC-адаптер, операции с БД и Redis и потребление очереди подключаются командами сервисов на следующем этапе. Воркер пока запускается и штатно останавливается по сигналу.

Запуск каркаса без логистики после остановки полного стека:

```powershell
docker compose up --build frontend
```

Compose поднимет фронтенд, Gateway, складской API и PostgreSQL. Проверки:

```powershell
go -C api-gateway test ./...
go -C inventory-api test ./...
go -C logistics test ./...
go -C reservation test ./...
npm --prefix frontend ci
npm --prefix frontend run build
```

Фронтенд зафиксирован на React + Vite. Для разработки используется Node.js 22.12+ и `npm --prefix frontend run dev`. Vite проксирует `/api/*` по `GATEWAY_URL`, если разработчик запускает Gateway вне Docker и задаёт этот адрес явно.

## Стартовые точки

- `api-gateway` — маршрутизация, идентификатор запроса и CORS.
- `inventory-api` — HTTP-каркас и каталог SQL-миграций.
- `logistics` — HTTP-каркас и отдельная точка входа воркера.
- `reservation` — общий чистый Go-модуль для будущего ядра резервирования.
- `contracts` — protobuf-контракт и JSON Schema задачи планирования.
- `frontend` — стартовая страница, сборка и сервер фронтенда.
