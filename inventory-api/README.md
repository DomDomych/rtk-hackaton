# inventory-api

Go HTTP API и владелец складского состояния. Отвечает за склады, остатки, тарифы, удержания, перевозки, отправку и приёмку.

Роль №3 (склады и перевозки) реализована в `internal/inventory` и `internal/httpapi`. Подробное описание сценариев, форматов, кодов ошибок и согласований с другими ролями — в [docs/role3-warehouses-and-transport.md](../docs/role3-warehouses-and-transport.md).

## Структура

- `cmd/api` — точка входа: собирает `inventory.Store`, `inventory.Service` и HTTP-обработчик.
- `internal/inventory` — домен и прикладные сценарии: склады, маршруты, пополнение, многоскладской набор, удержания, отправка, приёмка, отмена, снимок.
- `internal/httpapi` — HTTP-адаптер: DTO в `camelCase`, коды ошибок, лимиты тела, JSON для неизвестных путей и методов.
- `migrations` — каталог для SQL-миграций роли №2.

## Запуск и проверки

```powershell
go -C inventory-api test ./...
go -C inventory-api vet ./...
go -C inventory-api run ./cmd/api
```

Порт задаётся `HTTP_ADDR` (по умолчанию `:8080`). gRPC-порт `GRPC_ADDR` зарезервирован за ролью №2.

Состояние хранится в памяти процесса за портом `Store`/`Tx`. Адаптер PostgreSQL и gRPC-транспорт подключаются в `cmd/api`; прикладной слой от них не зависит.
