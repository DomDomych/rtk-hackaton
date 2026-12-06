from pathlib import Path
import json

root = Path(__file__).resolve().parent
string = {"type": "string"}
integer = {"type": "integer", "format": "int64"}
def obj(properties, required=()):
    value = {"type": "object", "properties": properties}
    if required:
        value["required"] = list(required)
    return value
def arr(item):
    return {"type": "array", "items": item}
def ref(name):
    return {"$ref": "#/components/schemas/" + name}

schemas = {
    "Error": obj({"error": obj({"code": string, "message": string, "requestId": string}, ("code", "message", "requestId"))}),
    "ItemQuantity": obj({"sku": string, "quantity": integer}, ("sku", "quantity")),
    "Warehouse": obj({"id": string, "name": string}, ("id", "name")),
    "Material": obj({"sku": string, "name": string}, ("sku", "name")),
    "Request": obj({"id": string, "warehouseId": string, "priority": {"type": "integer", "enum": [1, 2, 3]}, "status": {"type": "string", "enum": ["waiting", "reserved", "waiting_delivery", "cancelled", "completed"]}, "createdAt": {"type": "string", "format": "date-time"}, "items": arr(ref("ItemQuantity")), "shortages": arr(ref("ItemQuantity"))}),
    "Stock": obj({"warehouseId": string, "sku": string, "onHand": integer, "reserved": integer, "held": integer, "free": integer}),
    "State": obj({"datasetId": string, "version": string, "mode": {"type": "string", "enum": ["single", "multi"]}, "warehouses": arr(ref("Warehouse")), "materials": arr(ref("Material")), "requests": arr(ref("Request")), "stock": arr(ref("Stock")), "importReport": {"type": "object"}}),
    "Route": obj({"fromWarehouseId": string, "toWarehouseId": string, "costPerUnitKopecks": integer, "durationMinutes": integer}),
    "Shipment": obj({"id": string, "planId": string, "requestId": string, "fromWarehouseId": string, "toWarehouseId": string, "pathWarehouseIds": arr(string), "items": arr(ref("ItemQuantity")), "costKopecks": integer, "expectedArrivalAt": {"type": "string", "format": "date-time"}, "status": {"type": "string", "enum": ["in_transit", "received"]}}),
    "Plan": obj({"planId": string, "strategy": {"type": "string", "enum": ["cheapest", "fastest"]}, "requestId": string, "expiresAt": {"type": "string", "format": "date-time"}, "totalCostKopecks": integer, "readyInMinutes": integer, "transfers": arr({"type": "object"}), "localHolds": arr(ref("ItemQuantity"))}),
    "Job": obj({"jobId": string, "status": {"type": "string", "enum": ["queued", "running", "completed", "failed"]}, "plans": arr(ref("Plan")), "shortages": arr(ref("ItemQuantity")), "error": {"type": "object"}}),
    "AssistantInput": obj({"text": string, "action": string, "values": {"type": "object", "additionalProperties": string}, "items": arr(ref("ItemQuantity")), "attachment": {}}),
    "AssistantJob": obj({"id": string, "kind": string, "status": {"type": "string", "enum": ["queued", "running", "done", "failed"]}, "result": {"type": "object"}, "error": string}),
    "HistoryRecord": obj({"warehouseId": string, "sku": string, "month": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}$"}, "demand": integer}),
    "HistoryView": obj({"source": {"type": "string", "enum": ["none", "actual", "synthetic"]}, "revision": string, "count": {"type": "integer"}, "currentMonth": string, "records": arr(ref("HistoryRecord"))}),
    "PurchasePlan": obj({"datasetId": string, "version": string, "historyRevision": string, "historySource": string, "calculatedAt": {"type": "string", "format": "date-time"}, "asOf": {"type": "string", "format": "date"}, "period": obj({"warehouseId": string, "from": string, "months": {"type": "integer"}, "safetyPercent": {"type": "integer"}, "leadTimeDays": {"type": "integer"}}), "warnings": arr(string), "rows": arr(obj({"sku": string, "name": string, "forecast": integer, "recommendedPurchase": integer, "quality": string}))}),
}

paths = {}
def endpoint(method, path, tag, summary, success, response=None, body=None, parameters=()):
    operation = {"tags": [tag], "summary": summary, "operationId": method.lower() + "_" + path.strip("/").replace("/", "_").replace("{", "").replace("}", "").replace("-", "_"), "responses": {str(success): {"description": "Успех"}}}
    if response is not None:
        operation["responses"][str(success)]["content"] = {"application/json": {"schema": response}}
    if body is not None:
        operation["requestBody"] = {"required": True, "content": {"application/json": {"schema": body}}}
    if parameters:
        operation["parameters"] = [{"name": name, "in": place, "required": place == "path", "schema": schema} for name, place, schema in parameters]
    if tag != "Assistant":
        for status in (400, 404, 409, 422, 503):
            if status != success:
                operation["responses"][str(status)] = {"description": "Ошибка", "content": {"application/json": {"schema": ref("Error")}}}
    paths.setdefault(path, {})[method.lower()] = operation

version = {"expectedVersion": string}
vbody = lambda fields: obj(dict(fields, **version))
item = arr(ref("ItemQuantity"))
idpath = lambda name: (name, "path", string)
query = lambda name, schema=string: (name, "query", schema)
endpoint("GET", "/api/inventory/healthz", "Inventory", "Проверить готовность склада", 200)
endpoint("GET", "/api/inventory/state", "Inventory", "Получить состояние", 200, ref("State"))
endpoint("POST", "/api/inventory/demo/reset", "Inventory", "Очистить тестовую БД при включённых демо-инструментах", 204, body=obj({"confirmation": {"type": "string", "enum": ["reset-demo-data"]}, **version}, ("confirmation", "expectedVersion")))
endpoint("POST", "/api/inventory/import", "Inventory", "Добавить официальный односкладской JSON на default", 200, ref("State"), obj({"stock": {"type": "object", "additionalProperties": integer}, "requests": arr({"type": "object"})}, ("stock", "requests")))
endpoint("POST", "/api/inventory/multi/import", "Inventory", "Добавить многоскладской набор", 200, ref("State"), obj({"warehouses": arr(ref("Warehouse")), "stock": arr(ref("Stock")), "requests": arr(ref("Request")), "routes": arr(ref("Route"))}))
endpoint("GET", "/api/inventory/export", "Inventory", "Скачать результат; default даёт официальный формат", 200, {"type": "object"}, parameters=(query("warehouseId"),))
endpoint("GET", "/api/inventory/requests/export", "Inventory", "Скачать заявки для повторного импорта", 200, {"type": "object"})
endpoint("POST", "/api/inventory/requests", "Inventory", "Создать заявку", 201, ref("State"), vbody({"id": string, "warehouseId": string, "priority": {"type": "integer", "minimum": 1, "maximum": 3}, "items": item, "newItems": arr(obj({"name": string, "quantity": integer, "initialStock": integer}))}))
for action in ("cancel-reservation", "cancel", "complete"):
    endpoint("POST", f"/api/inventory/requests/{{requestId}}/{action}", "Inventory", action, 200, ref("State"), vbody({}), (idpath("requestId"),))
endpoint("GET", "/api/inventory/warehouses", "Inventory", "Список складов", 200, obj({"warehouses": arr(ref("Warehouse"))}))
endpoint("POST", "/api/inventory/warehouses", "Inventory", "Создать склад", 201, obj({"warehouse": ref("Warehouse"), "version": string}), vbody({"name": string, "id": string}))
endpoint("GET", "/api/inventory/materials", "Inventory", "Реестр материалов", 200, obj({"materials": arr(ref("Material"))}))
endpoint("POST", "/api/inventory/materials", "Inventory", "Добавить материал", 201, ref("State"), vbody({"name": string}))
endpoint("PUT", "/api/inventory/materials/{sku}", "Inventory", "Переименовать материал", 200, ref("State"), vbody({"name": string}), (idpath("sku"),))
endpoint("DELETE", "/api/inventory/materials/{sku}", "Inventory", "Удалить неиспользуемый материал", 200, ref("State"), parameters=(idpath("sku"), query("expectedVersion")))
endpoint("POST", "/api/inventory/warehouses/{warehouseId}/stock-receipts", "Inventory", "Пополнить остатки", 200, ref("State"), vbody({"items": item}), (idpath("warehouseId"),))
endpoint("POST", "/api/inventory/warehouses/{warehouseId}/stock", "Inventory", "Создать позицию остатка", 201, ref("State"), vbody({"name": string, "onHand": integer}), (idpath("warehouseId"),))
endpoint("PUT", "/api/inventory/warehouses/{warehouseId}/stock/{sku}", "Inventory", "Установить абсолютный остаток", 200, ref("State"), vbody({"onHand": integer}), (idpath("warehouseId"), idpath("sku")))
endpoint("GET", "/api/inventory/routes", "Inventory", "Список направленных маршрутов", 200, obj({"routes": arr(ref("Route"))}))
endpoint("PUT", "/api/inventory/routes/{fromId}/{toId}", "Inventory", "Создать или изменить маршрут", 200, obj({"route": ref("Route"), "version": string}), vbody({"costPerUnitKopecks": integer, "durationMinutes": integer, "fromWarehouseId": string, "toWarehouseId": string, "createOnly": {"type": "boolean"}}), (idpath("fromId"), idpath("toId")))
endpoint("DELETE", "/api/inventory/routes/{fromId}/{toId}", "Inventory", "Удалить маршрут", 200, obj({"version": string}), parameters=(idpath("fromId"), idpath("toId"), query("expectedVersion")))
endpoint("GET", "/api/inventory/shipments", "Inventory", "Список перевозок", 200, obj({"shipments": arr(ref("Shipment"))}), parameters=(query("status"), query("warehouseId")))
endpoint("POST", "/api/inventory/shipments/{shipmentId}/receive", "Inventory", "Принять всю партию, повтор безопасен", 200, obj({"shipment": ref("Shipment"), "version": string}), parameters=(idpath("shipmentId"),))

endpoint("GET", "/api/logistics/healthz", "Logistics", "Готовность логистики", 200)
endpoint("GET", "/api/logistics/readyz", "Logistics", "Готовность зависимостей", 200)
endpoint("POST", "/api/logistics/jobs", "Logistics", "Поставить расчёт в очередь или вернуть активный", 202, ref("Job"), obj({"datasetId": string, "requestId": string, "expectedVersion": string}, ("datasetId", "requestId")))
endpoint("GET", "/api/logistics/jobs/{jobId}", "Logistics", "Статус и варианты плана", 200, ref("Job"), parameters=(idpath("jobId"),))
endpoint("POST", "/api/logistics/plans/{planId}/dispatch", "Logistics", "Отправить выбранный план", 200, obj({"shipments": arr(ref("Shipment")), "version": string}), parameters=(idpath("planId"), query("requestId")))

endpoint("GET", "/api/assistant/actions", "Assistant", "Каталог команд и полей", 200, arr({"type": "object"}))
endpoint("GET", "/api/assistant/jobs", "Assistant", "Последние задания сессии", 200, arr(ref("AssistantJob")))
endpoint("POST", "/api/assistant/messages", "Assistant", "Отправить команду в чат", 202, ref("AssistantJob"), ref("AssistantInput"))
endpoint("GET", "/api/assistant/jobs/{id}", "Assistant", "Статус задания чата", 200, ref("AssistantJob"), parameters=(idpath("id"),))
endpoint("POST", "/api/assistant/jobs/{id}/continue", "Assistant", "Дополнить черновик", 202, ref("AssistantJob"), ref("AssistantInput"), (idpath("id"),))
endpoint("POST", "/api/assistant/jobs/{id}/confirm", "Assistant", "Подтвердить действие", 202, ref("AssistantJob"), ref("AssistantInput"), (idpath("id"),))
endpoint("GET", "/api/assistant/drafts/{id}/history", "Assistant", "История черновика", 200, arr({"type": "object"}), parameters=(idpath("id"),))
endpoint("DELETE", "/api/assistant/history", "Assistant", "Очистить историю текущей сессии", 204)

endpoint("GET", "/api/forecast/healthz", "Forecast", "Доступность сервиса прогноза", 204)
endpoint("GET", "/api/forecast/history", "Forecast", "Метаданные и записи истории", 200, ref("HistoryView"), parameters=(query("warehouseId"), query("sku")))
endpoint("POST", "/api/forecast/history/import", "Forecast", "Атомарно заменить историю JSON", 200, ref("HistoryView"), obj({"source": {"type": "string", "enum": ["actual", "synthetic"]}, "records": arr(ref("HistoryRecord"))}, ("source", "records")))
endpoint("POST", "/api/forecast/history/demo", "Forecast", "Создать синтетическую историю", 200, ref("HistoryView"))
forecast_query = (query("warehouseId"), query("from"), query("months", {"type": "integer", "enum": [1, 3]}), query("safetyPercent", {"type": "integer", "minimum": 0, "maximum": 40}), query("leadTimeDays", {"type": "integer", "minimum": 0, "maximum": 365}))
endpoint("GET", "/api/forecast/purchase-plan", "Forecast", "Рассчитать сезонную закупку", 200, ref("PurchasePlan"), parameters=forecast_query)
endpoint("GET", "/api/forecast/purchase-plan/export", "Forecast", "Скачать актуальный план JSON", 200, ref("PurchasePlan"), parameters=forecast_query + tuple(query(key) for key in ("expectedDatasetId", "expectedVersion", "expectedHistoryRevision", "expectedAsOf")))

spec = {"openapi": "3.0.3", "info": {"title": "XStack HTTP API", "version": "1.0.0", "description": "Контракты текущего main: склад, логистика, чат и сезонный прогноз. /api-docs работает через единственный опубликованный порт frontend. Чат использует cookie сессии; операции записи требуют подтверждения формы. Значения и ограничения уточняются в docs/API.md."}, "servers": [{"url": "/"}], "tags": [{"name": name} for name in ("Inventory", "Logistics", "Assistant", "Forecast")], "paths": paths, "components": {"schemas": schemas}}
(root / "openapi.json").write_text(json.dumps(spec, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
print(len(paths), sum(len(value) for value in paths.values()))
