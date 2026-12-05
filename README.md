# XStack — диспетчерская материалов

Система ведёт заявки, резервы, остатки и перевозки для одного или нескольких складов. Работа с заявкой — создание, планирование доставки, приёмка, отмена и выполнение — собрана в одном интерфейсе. Архитектура и контракты сервисов описаны в [AGENTS.md](AGENTS.md), новые сценарии и HTTP API — в [документации рабочего процесса](docs/WORKFLOW.md).

## Запуск

Скопируйте `.env.example` в `.env`, затем выполните:

```bash
docker compose config --quiet
docker compose up --build
```

Откройте `http://localhost:3000`. После сборки и загрузки образов для запуска офлайн используйте `docker compose up --no-build --pull never`. Только фронтенд публикует порт. Его сервер проксирует `/api/*` в Gateway, который направляет запросы в `inventory-api` и `logistics-api`. PostgreSQL хранит складское состояние, RabbitMQ и Redis обеспечивают расчёт планов перевозок. В интерфейсе можно загрузить пример с одним или несколькими складами либо начать с пустого состояния и создать склад вручную.

Файлы JSON дополняют текущий набор. Материалы из единого реестра можно использовать в заявках и на всех складах. Для отдельного браузерного origin укажите его в `CORS_ALLOWED_ORIGIN`. Несколько разрешённых origin перечисляются через запятую.

Для быстрой проверки доступны `http://localhost:3000/api/inventory/healthz` и `http://localhost:3000/api/logistics/healthz`. Полный сценарий в интерфейсе описан в [docs/FRONTEND_DEMO.md](docs/FRONTEND_DEMO.md).

## Открытый сценарий жюри

На чистом наборе загрузите [demo.json](frontend/public/demo.json) через «Импорт JSON». Первую выгрузку сделайте кнопкой «Выгрузить результат». Резерв получают R101, R103 и R104. В карточке R102 не хватает 2 CORD и 2 ONT. В первой выгрузке свободны 2 CORD, 2 ONT и 1 ADAPTER.

Откройте R101, нажмите «Отменить резерв» и подтвердите. R102 переходит в резерв, а резервы R103 и R104 сохраняются. Нажмите «Выгрузить результат» ещё раз. В файле R101 имеет статус `cancelled`, три остальные заявки имеют статус `reserved`. Свободен только 1 ONT.

Импорт дополняет текущий набор. Для репетиции с чистой базой запускайте Compose под новым именем проекта, например `docker compose -p rtk-rehearsal up --build`. Если рабочий стек уже занимает порт 3000, укажите другой `FRONTEND_PORT` в окружении. Для проверки только MVP достаточно `docker compose up --build frontend` с зависимостями Inventory и PostgreSQL.

## Проверки

```bash
go -C api-gateway test ./...
go -C inventory-api test ./...
go -C logistics test ./...
go -C reservation test ./...
go -C contracts test ./...
npm --prefix frontend ci
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build
```

При заданном `TEST_DATABASE_URL` складские тесты дополнительно проверяют PostgreSQL и конкурентные операции. Для локальной разработки фронтенда нужен Node.js 22.12+; команда — `npm --prefix frontend run dev`. Автоматические тесты сравнивают односкладские выгрузки с двумя эталонами из `inventory-api/internal/httpapi/testdata`. Выгрузку заявок из интерфейса можно загрузить обратно. Она содержит заявки, склады и реестр материалов.

## Сервисы

| Каталог | Назначение |
|---|---|
| `frontend` | React/TypeScript, интерфейс диспетчера и сервер статики/прокси |
| `api-gateway` | Маршрутизация, CORS и `X-Request-ID` |
| `inventory-api` | HTTP/gRPC, заявки, склады, резервы, перевозки и PostgreSQL |
| `logistics` | HTTP API и воркер расчёта планов |
| `reservation` | Правила распределения резерва |
| `contracts` | Protobuf и схема сообщений |
