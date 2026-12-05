import type { DispatcherApi, StateDto } from '../types';

const base = (import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '');

function normalizeState(raw: unknown): StateDto {
  if (!raw || typeof raw !== 'object') throw new Error('Сервер вернул некорректное состояние');
  const state = raw as StateDto;
  if (typeof state.loaded !== 'boolean' || !Array.isArray(state.requests) || !state.free || !Number.isSafeInteger(state.revision)) {
    throw new Error('Сервер вернул некорректное состояние');
  }
  return { ...state, stock: state.stock || {}, features: state.features || { multiWarehouse: false, logistics: false } };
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
}
