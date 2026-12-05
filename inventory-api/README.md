# inventory-api

Go HTTP API и владелец складского состояния. Отвечает за склады, остатки, тарифы, удержания, перевозки, отправку и приёмку.

Роль №3 (склады и перевозки) реализована в `internal/inventory` и `internal/httpapi`. Подробное описание сценариев, форматов, кодов ошибок и согласований с другими ролями — в [docs/role3-warehouses-and-transport.md](../docs/role3-warehouses-and-transport.md).

## Структура

- `cmd/api` — точка входа для HTTP, gRPC и подключения к PostgreSQL.
- `internal/inventory` — домен и прикладные сценарии: склады, маршруты, пополнение, многоскладской набор, удержания, отправка, приёмка, отмена, снимок.
- `internal/httpapi` — HTTP-адаптер: DTO в `camelCase`, коды ошибок, лимиты тела, JSON для неизвестных путей и методов.
- `migrations` — SQL-миграции PostgreSQL.

## Запуск и проверки

```powershell
go -C inventory-api test ./...
go -C inventory-api vet ./...
go -C inventory-api run ./cmd/api
```

Порт HTTP задаётся `HTTP_ADDR` (по умолчанию `:8080`), порт gRPC — `GRPC_ADDR` (по умолчанию `:9090`). При запуске вне Compose задайте `DATABASE_URL`.

PostgreSQL сохраняет состояние, включая удержания и историю перевозок. Записи блокируют строку состояния транзакцией. Тесты прикладного слоя могут использовать хранилище в памяти.
