import type { Items, LogisticsPlanDto, TransferDto, WarehouseStateDto } from '../types';
import { compareRequests } from './engine';

const initial: WarehouseStateDto = {
  revision: 1,
  warehouses: [
    { id: 'A', name: 'Склад А', free: { CORD: 2, ONT: 2 } },
    { id: 'B', name: 'Склад Б', free: { CORD: 5, ONT: 3 } },
    { id: 'C', name: 'Склад В', free: { CORD: 8, ONT: 8 } },
  ],
  waitingRequests: [{ id: 'MA101', warehouseId: 'A', priority: 1, items: { CORD: 4, ONT: 4 }, shortages: { CORD: 2, ONT: 2 } }],
  transportCosts: [{ fromWarehouseId: 'B', toWarehouseId: 'A', unitCost: 100 }, { fromWarehouseId: 'C', toWarehouseId: 'A', unitCost: 150 }],
};

const clone = (state: WarehouseStateDto): WarehouseStateDto => structuredClone(state);
const deficit = (items: Items, free: Items): Items => {
  const missing: Items = {};
  for (const [sku, quantity] of Object.entries(items)) if (quantity > (free[sku] ?? 0)) missing[sku] = quantity - (free[sku] ?? 0);
  return missing;
};

export class WarehouseMock {
  private state: WarehouseStateDto;
  constructor(seed: WarehouseStateDto = initial) { this.state = clone(seed); }
  getState(): WarehouseStateDto { return clone(this.state); }

  transfer(input: Omit<TransferDto, 'unitCost'>): WarehouseStateDto {
    const candidate = clone(this.state);
    this.validateTransfer(candidate, input);
    const from = candidate.warehouses.find(w => w.id === input.fromWarehouseId)!;
    const to = candidate.warehouses.find(w => w.id === input.toWarehouseId)!;
    from.free[input.sku] -= input.quantity;
    to.free[input.sku] = (to.free[input.sku] ?? 0) + input.quantity;
    candidate.revision++;
    this.allocate(candidate);
    this.state = candidate;
    return clone(candidate);
  }

  plan(): LogisticsPlanDto {
    const virtual = clone(this.state);
    const transfers: TransferDto[] = [];
    const covered: string[] = [];
    const unresolved: string[] = [];
    for (const request of [...virtual.waitingRequests].sort(compareRequests)) {
      const trial = clone(virtual);
      const trialTransfers: TransferDto[] = [];
      const destination = trial.warehouses.find(w => w.id === request.warehouseId)!;
      let possible = true;
      for (const [sku, required] of Object.entries(request.items).sort(([a], [b]) => a.localeCompare(b))) {
        let need = Math.max(0, required - (destination.free[sku] ?? 0));
        const donors = trial.transportCosts.filter(c => c.toWarehouseId === request.warehouseId)
          .sort((a, b) => a.unitCost - b.unitCost || a.fromWarehouseId.localeCompare(b.fromWarehouseId));
        for (const edge of donors) {
          const donor = trial.warehouses.find(w => w.id === edge.fromWarehouseId)!;
          const quantity = Math.min(need, donor.free[sku] ?? 0);
          if (!quantity) continue;
          donor.free[sku] -= quantity;
          destination.free[sku] = (destination.free[sku] ?? 0) + quantity;
          trialTransfers.push({ ...edge, sku, quantity });
          need -= quantity;
          if (!need) break;
        }
        if (need) { possible = false; break; }
      }
      if (!possible) { unresolved.push(request.id); continue; }
      for (const [sku, required] of Object.entries(request.items)) destination.free[sku] -= required;
      virtual.warehouses = trial.warehouses;
      transfers.push(...trialTransfers);
      covered.push(request.id);
    }
    return { revision: this.state.revision, transfers, totalCost: transfers.reduce((sum, t) => sum + t.quantity * t.unitCost, 0), potentiallyCoveredRequestIds: covered, unresolvedRequestIds: unresolved };
  }

  apply(plan: LogisticsPlanDto): WarehouseStateDto {
    if (plan.revision !== this.state.revision) throw new Error('План устарел: рассчитайте его заново');
    const candidate = clone(this.state);
    if (plan.totalCost !== plan.transfers.reduce((sum, t) => sum + t.quantity * t.unitCost, 0)) throw new Error('Некорректная стоимость плана');
    for (const transfer of plan.transfers) {
      this.validateTransfer(candidate, transfer);
      const cost = candidate.transportCosts.find(c => c.fromWarehouseId === transfer.fromWarehouseId && c.toWarehouseId === transfer.toWarehouseId);
      if (!cost || cost.unitCost !== transfer.unitCost) throw new Error('Недоступный маршрут или неверная стоимость');
      const from = candidate.warehouses.find(w => w.id === transfer.fromWarehouseId)!;
      const to = candidate.warehouses.find(w => w.id === transfer.toWarehouseId)!;
      from.free[transfer.sku] -= transfer.quantity;
      to.free[transfer.sku] = (to.free[transfer.sku] ?? 0) + transfer.quantity;
    }
    candidate.revision++;
    this.allocate(candidate);
    this.state = candidate;
    return clone(candidate);
  }

  private validateTransfer(state: WarehouseStateDto, t: Omit<TransferDto, 'unitCost'>): void {
    const from = state.warehouses.find(w => w.id === t.fromWarehouseId);
    const to = state.warehouses.find(w => w.id === t.toWarehouseId);
    if (!from || !to || from.id === to.id) throw new Error('Выберите два разных существующих склада');
    if (!Number.isSafeInteger(t.quantity) || t.quantity <= 0) throw new Error('Количество должно быть положительным целым');
    if (!t.sku || (from.free[t.sku] ?? 0) < t.quantity) throw new Error('На складе-источнике недостаточно свободного материала');
  }

  private allocate(state: WarehouseStateDto): void {
    const remaining = [];
    for (const request of [...state.waitingRequests].sort(compareRequests)) {
      const warehouse = state.warehouses.find(w => w.id === request.warehouseId)!;
      if (Object.keys(deficit(request.items, warehouse.free)).length === 0) {
        for (const [sku, quantity] of Object.entries(request.items)) warehouse.free[sku] -= quantity;
      } else {
        remaining.push({ ...request, shortages: deficit(request.items, warehouse.free) });
      }
    }
    state.waitingRequests = remaining;
  }
}
