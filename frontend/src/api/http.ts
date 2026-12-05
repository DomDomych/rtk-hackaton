import type { DispatcherApi, LogisticsPlanDto, StateDto, TransferDto, WarehouseStateDto } from '../types';

const base = (import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '');

function normalizeState(raw: unknown): StateDto {
  if (!raw || typeof raw !== 'object') throw new Error('Сервер вернул некорректное состояние');
  const state = raw as StateDto;
  if (typeof state.loaded !== 'boolean' || !Array.isArray(state.requests) || !state.free || !Number.isSafeInteger(state.revision)) {
    throw new Error('Сервер вернул некорректное состояние');
  }
  return { ...state, stock: state.stock || {}, features: state.features || { multiWarehouse: false, logistics: false } };
}

function normalizeWarehouseState(raw: unknown): WarehouseStateDto {
  if (!raw || typeof raw !== 'object') throw new Error('Сервер вернул некорректный снимок складов');
  const state = raw as WarehouseStateDto;
  if (!Number.isSafeInteger(state.revision) || !Array.isArray(state.warehouses) || !Array.isArray(state.waitingRequests) || !Array.isArray(state.transportCosts)) {
    throw new Error('Сервер вернул некорректный снимок складов');
  }
  return state;
}

function normalizePlan(raw: unknown): LogisticsPlanDto {
  if (!raw || typeof raw !== 'object') throw new Error('Сервер вернул некорректный логистический план');
  const plan = raw as LogisticsPlanDto;
  if (!Number.isSafeInteger(plan.revision) || !Array.isArray(plan.transfers) || !Array.isArray(plan.potentiallyCoveredRequestIds) || !Array.isArray(plan.unresolvedRequestIds)) {
    throw new Error('Сервер вернул некорректный логистический план');
  }
  return plan;
}

async function request(path: string, init?: RequestInit): Promise<Response> {
  let response: Response;
  try { response = await fetch(`${base}${path}`, init); }
  catch { throw new Error('Нет соединения с сервером. Проверьте запуск backend и повторите запрос.'); }
  if (!response.ok) {
    const body = await response.json().catch(() => null) as { error?: { message?: string } } | null;
    throw new Error(body?.error?.message || `Ошибка сервера (${response.status})`);
  }
  return response;
}

export class HttpApi implements DispatcherApi {
  async getState() { return normalizeState(await (await request('/state')).json()); }
  async importFile(file: File) {
    const form = new FormData();
    form.append('file', file, file.name);
    return normalizeState(await (await request('/import', { method: 'POST', body: form })).json());
  }
  async cancelReservation(id: string) {
    return normalizeState(await (await request(`/requests/${encodeURIComponent(id)}/cancel`, { method: 'POST' })).json());
  }
  async exportResult() { return (await request('/export')).blob(); }
  async getWarehouseState() { return normalizeWarehouseState(await (await request('/warehouses/state')).json()); }
  async transfer(transfer: Omit<TransferDto, 'unitCost'>) {
    return normalizeWarehouseState(await (await request('/warehouses/transfer', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(transfer) })).json());
  }
  async planLogistics() { return normalizePlan(await (await request('/logistics/plan', { method: 'POST' })).json()); }
  async applyPlan(plan: LogisticsPlanDto) {
    return normalizeWarehouseState(await (await request('/logistics/apply', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(plan) })).json());
  }
}
