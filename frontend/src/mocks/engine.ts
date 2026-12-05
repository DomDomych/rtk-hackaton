import type { ImportDto, Items, RequestDto, StateDto } from '../types';

const collator = new Intl.Collator('ru', { numeric: true, sensitivity: 'base' });
export const compareRequests = (a: Pick<RequestDto, 'id' | 'priority'>, b: Pick<RequestDto, 'id' | 'priority'>) =>
  a.priority - b.priority || collator.compare(a.id, b.id) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);

export const emptyState = (): StateDto => ({ loaded: false, revision: 0, stock: {}, free: {}, requests: [], features: { multiWarehouse: false, logistics: false } });
export const cloneState = (state: StateDto): StateDto => ({ ...state, stock: { ...state.stock }, free: { ...state.free }, requests: state.requests.map(r => ({ ...r, items: { ...r.items }, shortages: { ...r.shortages } })), features: { ...state.features } });

function shortages(items: Items, free: Items): Items {
  const missing: Items = {};
  for (const [sku, quantity] of Object.entries(items)) {
    const deficit = quantity - (free[sku] ?? 0);
    if (deficit > 0) missing[sku] = deficit;
  }
  return missing;
}

function allocateWaiting(state: StateDto): void {
  for (const request of state.requests.filter(r => r.status === 'waiting').sort(compareRequests)) {
    if (Object.keys(shortages(request.items, state.free)).length !== 0) continue;
    for (const [sku, quantity] of Object.entries(request.items)) state.free[sku] -= quantity;
    request.status = 'reserved';
  }
  for (const request of state.requests) request.shortages = request.status === 'waiting' ? shortages(request.items, state.free) : {};
}

export function importState(input: ImportDto, revision = 1): StateDto {
  const state: StateDto = {
    loaded: true, revision, stock: { ...input.stock }, free: { ...input.stock },
    requests: input.requests.map((r): RequestDto => ({ ...r, items: { ...r.items }, status: 'waiting', shortages: {} })).sort(compareRequests),
    features: { multiWarehouse: false, logistics: false },
  };
  allocateWaiting(state);
  return state;
}

export function cancelState(current: StateDto, id: string): StateDto {
  const state = cloneState(current);
  const request = state.requests.find(r => r.id === id);
  if (!request) throw new Error(`Заявка ${id} не найдена`);
  if (request.status !== 'reserved') throw new Error(`У заявки ${id} нет действующего резерва`);
  for (const [sku, quantity] of Object.entries(request.items)) state.free[sku] = (state.free[sku] ?? 0) + quantity;
  request.status = 'cancelled';
  state.revision++;
  allocateWaiting(state);
  return state;
}
