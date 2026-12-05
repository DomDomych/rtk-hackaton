# Логи и метрики XStack

Сервисы пишут события в stdout/stderr контейнеров. Смотреть их можно через `docker compose logs -f frontend api-gateway inventory-api logistics-api logistics-worker` и, при включённых профилях, `assistant-api assistant-worker forecast-api`. PostgreSQL, Redis, RabbitMQ и Ollama сохраняют собственные штатные контейнерные логи.

Фронтенд логирует метод, группу маршрута, статус, длительность и request ID; Gateway добавляет сервис назначения. Inventory, Logistics, Assistant и Forecast записывают эти же поля для HTTP. Inventory отдельно записывает метод и gRPC-код для межсервисных вызовов. Воркеры логируют ID задания, исход, время выполнения и число попыток. Полный текст чата, тела JSON, токены и пароли не включаются в новые журнальные события. Динамические ID ресурса не попадают в метку маршрута или метрики.

Внутренний `GET http://api-gateway:8080/metrics` отдаёт Prometheus text с `xstack_gateway_requests_total` и `xstack_gateway_request_duration_seconds` (гистограмма). Метки ограничены методом, сервисом и классом HTTP-статуса, поэтому число временных рядов не зависит от числа заявок. Порт Gateway наружу не опубликован. Фактические значения локального прогона приведены в [TEST_RESULTS.md](TEST_RESULTS.md).
