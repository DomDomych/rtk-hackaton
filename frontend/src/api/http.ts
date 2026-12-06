import type { ApiError, DispatcherApi, ItemQuantity, PlanningJob, RequestInput, RequestDto, Route, Shipment, StateDto, Warehouse } from '../types';

const inventory = '/api/inventory';
const logistics = '/api/logistics';

export const emptyState = (): StateDto => ({ loaded: false, datasetId: '', version: '', mode: 'single', warehouses: [], materials: [], stock: [], requests: [] });

function quantities(value: ItemQuantity[]): Record<string, number> {
  if (!Array.isArray(value)) throw new Error('Сервер вернул некорректный список материалов');
  return Object.fromEntries(value.map(item => [item.sku, item.quantity]));
}

function stateView(value: unknown): StateDto {
  const raw = value as Omit<StateDto, 'loaded' | 'requests'> & { requests: (Omit<RequestDto, 'items' | 'shortages'> & { items: ItemQuantity[]; shortages: ItemQuantity[] })[] };
  if (!raw || typeof raw.datasetId !== 'string' || typeof raw.version !== 'string' || !Array.isArray(raw.warehouses) || !Array.isArray(raw.stock) || !Array.isArray(raw.requests) || (raw.mode !== 'single' && raw.mode !== 'multi')) throw new Error('Сервер вернул некорректное состояние');
  return { ...raw, materials: raw.materials ?? [], loaded: raw.datasetId !== '', requests: raw.requests.map(request => ({ ...request, items: quantities(request.items), shortages: quantities(request.shortages) })) };
}

export async function call(path: string, init?: RequestInit): Promise<Response> {
  let response: Response;
  try { response = await fetch(path, init); }
  catch { throw new Error('Нет соединения с сервером. Проверьте запуск сервисов.'); }
  if (!response.ok) {
    const body = await response.json().catch(() => null) as { error?: { code?: string; message?: string; requestId?: string } } | null;
    const messages: Record<string, string> = {
      VALIDATION_FAILED: 'Проверьте введённые данные', INVALID_REQUEST: 'Некорректный запрос', INVALID_INPUT: 'Некорректный запрос',
      STALE_VERSION: 'Данные изменились. Обновите страницу и повторите действие', STALE_PLAN: 'План устарел. Рассчитайте его заново', PLAN_REQUEST_MISMATCH: 'План относится к другой заявке',
      REQUEST_NOT_FOUND: 'Заявка не найдена', WAREHOUSE_NOT_FOUND: 'Склад не найден', REQUEST_NOT_CANCELLABLE: 'Заявку нельзя отменить в текущем статусе',
      SHIPMENTS_IN_TRANSIT: 'Сначала примите грузы в пути', PLAN_EXPIRED: 'Срок действия плана истёк',
      PAYLOAD_TOO_LARGE: 'Файл слишком большой', BODY_TOO_LARGE: 'Запрос слишком большой', METHOD_NOT_ALLOWED: 'Действие не поддерживается',
      NOT_FOUND: 'Адрес не найден', ROUTE_NOT_FOUND: 'Маршрут не найден', ROUTE_EXISTS: 'Маршрут между этими складами уже существует', REQUEST_EXISTS: 'Заявка с таким номером уже существует', SHIPMENT_NOT_FOUND: 'Перевозка не найдена',
      WAREHOUSE_EXISTS: 'Склад с таким названием уже существует', MATERIAL_EXISTS: 'Материал с таким названием уже есть в реестре', MATERIAL_NOT_FOUND: 'Материал не найден в реестре', MATERIAL_IN_USE: 'Материал используется в остатках, заявках или перевозках', STOCK_EXISTS: 'Материал уже есть на складе. Измените его остаток в таблице', UNSUPPORTED_MEDIA_TYPE: 'Выберите файл JSON', INVALID_PLAN: 'План нельзя отправить', REQUEST_NOT_WAITING: 'Заявка больше не ожидает материалы',
      CONFLICT: 'Действие противоречит текущему состоянию', QUEUE_FULL: 'Очередь расчётов заполнена', JOB_NOT_FOUND: 'Расчёт не найден',
      INVENTORY_NOT_FOUND: 'Набор данных или заявка не найдены', INVALID_SNAPSHOT: 'Не удалось рассчитать план для этих данных',
      DEPENDENCY_UNAVAILABLE: 'Сервис временно недоступен', UPSTREAM_UNAVAILABLE: 'Сервис временно недоступен', GATEWAY_UNAVAILABLE: 'Сервис временно недоступен',
    };
    const code = body?.error?.code || 'HTTP_ERROR';
    const importing = path === `${inventory}/import` || path === `${inventory}/multi/import`;
    const detail = path.startsWith('/api/forecast/') || path === '/api/inventory/demo/reset' ||
      (importing && (code === 'VALIDATION_FAILED' || code === 'INVALID_REQUEST')) ? body?.error?.message : undefined;
    const error = new Error(detail || messages[code] || (response.status >= 500 ? 'Ошибка сервера. Повторите позже' : 'Не удалось выполнить действие')) as ApiError;
    error.status = response.status;
    error.code = code;
    error.requestId = body?.error?.requestId;
    throw error;
  }
  return response;
}

const json = (value: unknown): RequestInit => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) });
const id = (value: string) => encodeURIComponent(value);

export class HttpApi implements DispatcherApi {
  async getState() {
    try { return stateView(await (await call(`${inventory}/state`)).json()); }
    catch (error) {
      if ((error as ApiError).status === 404 && (error as ApiError).code === 'DATASET_NOT_FOUND') return emptyState();
      throw error;
    }
  }
  async importFile(file: File, multi = false) { return stateView(await (await call(`${inventory}/${multi ? 'multi/import' : 'import'}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: file })).json()); }
  async cancelReservation(requestId: string, version: string) { return stateView(await (await call(`${inventory}/requests/${id(requestId)}/cancel-reservation`, json({ expectedVersion: version }))).json()); }
  async cancelRequest(requestId: string, version: string) { return stateView(await (await call(`${inventory}/requests/${id(requestId)}/cancel`, json({ expectedVersion: version }))).json()); }
  async completeRequest(requestId: string, version: string) { return stateView(await (await call(`${inventory}/requests/${id(requestId)}/complete`, json({ expectedVersion: version }))).json()); }
  async createRequest(request: RequestInput, version: string) { return stateView(await (await call(`${inventory}/requests`, json({ ...request, expectedVersion: version }))).json()); }
  async getWarehouses() { return ((await (await call(`${inventory}/warehouses`)).json()) as { warehouses: Warehouse[] }).warehouses; }
  async createWarehouse(name: string, version: string) { await call(`${inventory}/warehouses`, json({ name, expectedVersion: version })); }
  async receiveStock(warehouseId: string, items: ItemQuantity[], version: string) { return stateView(await (await call(`${inventory}/warehouses/${id(warehouseId)}/stock-receipts`, json({ items, expectedVersion: version }))).json()); }
  async addStockMaterial(warehouseId: string, name: string, onHand: number, version: string) {
    return stateView(await (await call(`${inventory}/warehouses/${id(warehouseId)}/stock`, json({ name, onHand, expectedVersion: version }))).json());
  }
  async setStock(warehouseId: string, sku: string, onHand: number, version: string) { return stateView(await (await call(`${inventory}/warehouses/${id(warehouseId)}/stock/${id(sku)}`, { ...json({ onHand, expectedVersion: version }), method: 'PUT' })).json()); }
  async createMaterial(name: string, version: string) {
    return stateView(await (await call(`${inventory}/materials`, json({ name, expectedVersion: version }))).json());
  }
  async renameMaterial(sku: string, name: string, version: string) {
    return stateView(await (await call(`${inventory}/materials/${id(sku)}`, { ...json({ name, expectedVersion: version }), method: 'PUT' })).json());
  }
  async deleteMaterial(sku: string, version: string) {
    return stateView(await (await call(`${inventory}/materials/${id(sku)}?expectedVersion=${id(version)}`, { method: 'DELETE' })).json());
  }
  async deleteRoute(route: Route, version: string) {
    await call(`${inventory}/routes/${id(route.fromWarehouseId)}/${id(route.toWarehouseId)}?expectedVersion=${id(version)}`, { method: 'DELETE' });
  }
  async getRoutes() { return ((await (await call(`${inventory}/routes`)).json()) as { routes: Route[] }).routes; }
  async saveRoute(route: Route, version: string, original?: Route) {
    const { fromWarehouseId, toWarehouseId } = original ?? route;
    const { costPerUnitKopecks, durationMinutes } = route;
    const endpoints = original ? { fromWarehouseId: route.fromWarehouseId, toWarehouseId: route.toWarehouseId } : {};
    await call(`${inventory}/routes/${id(fromWarehouseId)}/${id(toWarehouseId)}`, {
      ...json({ ...endpoints, costPerUnitKopecks, durationMinutes, expectedVersion: version }), method: 'PUT',
    });
  }
  async getShipments() { return ((await (await call(`${inventory}/shipments`)).json()) as { shipments: Shipment[] }).shipments; }
  async receiveShipment(shipmentId: string) { await call(`${inventory}/shipments/${id(shipmentId)}/receive`, { method: 'POST' }); }
  async createJob(requestId: string, datasetId: string, expectedVersion?: string) { return (await (await call(`${logistics}/jobs`, json({ requestId, datasetId, expectedVersion }))).json()) as PlanningJob; }
  async getJob(jobId: string) { return (await (await call(`${logistics}/jobs/${id(jobId)}`)).json()) as PlanningJob; }
  async dispatchPlan(planId: string, requestId: string) { await call(`${logistics}/plans/${id(planId)}/dispatch?requestId=${id(requestId)}`, { method: 'POST' }); }
}

export const api: DispatcherApi = new HttpApi();
