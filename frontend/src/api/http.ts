import type { ApiError, DispatcherApi, ItemQuantity, PlanningJob, RequestDto, Route, Shipment, StateDto, Warehouse } from '../types';

const inventory = '/api/inventory';
const logistics = '/api/logistics';

export const emptyState = (): StateDto => ({ loaded: false, datasetId: '', version: '', mode: 'single', warehouses: [], stock: [], requests: [] });

function quantities(value: ItemQuantity[]): Record<string, number> {
  if (!Array.isArray(value)) throw new Error('Сервер вернул некорректный список материалов');
  return Object.fromEntries(value.map(item => [item.sku, item.quantity]));
}

function stateView(value: unknown): StateDto {
  const raw = value as Omit<StateDto, 'loaded' | 'requests'> & { requests: (Omit<RequestDto, 'items' | 'shortages'> & { items: ItemQuantity[]; shortages: ItemQuantity[] })[] };
  if (!raw || typeof raw.datasetId !== 'string' || typeof raw.version !== 'string' || !Array.isArray(raw.warehouses) || !Array.isArray(raw.stock) || !Array.isArray(raw.requests) || (raw.mode !== 'single' && raw.mode !== 'multi')) throw new Error('Сервер вернул некорректное состояние');
  return { ...raw, loaded: raw.datasetId !== '', requests: raw.requests.map(request => ({ ...request, items: quantities(request.items), shortages: quantities(request.shortages) })) };
}

async function call(path: string, init?: RequestInit): Promise<Response> {
  let response: Response;
  try { response = await fetch(path, init); }
  catch { throw new Error('Нет соединения с сервером. Проверьте запуск сервисов.'); }
  if (!response.ok) {
    const body = await response.json().catch(() => null) as { error?: { code?: string; message?: string; requestId?: string } } | null;
    const error = new Error(body?.error?.message || `Ошибка сервера (${response.status})`) as ApiError;
    error.status = response.status;
    error.code = body?.error?.code || 'HTTP_ERROR';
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
  async exportResult() { return (await call(`${inventory}/export`)).blob(); }
  async getWarehouses() { return ((await (await call(`${inventory}/warehouses`)).json()) as { warehouses: Warehouse[] }).warehouses; }
  async createWarehouse(warehouseId: string, name: string, version: string) { await call(`${inventory}/warehouses`, json({ id: warehouseId, name, expectedVersion: version })); }
  async receiveStock(warehouseId: string, items: ItemQuantity[], version: string) { return stateView(await (await call(`${inventory}/warehouses/${id(warehouseId)}/stock-receipts`, json({ items, expectedVersion: version }))).json()); }
  async getRoutes() { return ((await (await call(`${inventory}/routes`)).json()) as { routes: Route[] }).routes; }
  async saveRoute(route: Route, version: string) { await call(`${inventory}/routes/${id(route.fromWarehouseId)}/${id(route.toWarehouseId)}`, { ...json({ costPerUnitKopecks: route.costPerUnitKopecks, durationMinutes: route.durationMinutes, expectedVersion: version }), method: 'PUT' }); }
  async getShipments() { return ((await (await call(`${inventory}/shipments`)).json()) as { shipments: Shipment[] }).shipments; }
  async receiveShipment(shipmentId: string) { await call(`${inventory}/shipments/${id(shipmentId)}/receive`, { method: 'POST' }); }
  async createJob(requestId: string, datasetId: string) { return (await (await call(`${logistics}/jobs`, json({ requestId, datasetId }))).json()) as PlanningJob; }
  async getJob(jobId: string) { return (await (await call(`${logistics}/jobs/${id(jobId)}`)).json()) as PlanningJob; }
  async dispatchPlan(planId: string) { await call(`${logistics}/plans/${id(planId)}/dispatch`, { method: 'POST' }); }
}

export const api: DispatcherApi = new HttpApi();
