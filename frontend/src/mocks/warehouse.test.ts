import { describe, expect, it } from 'vitest';
import { WarehouseMock } from './warehouse';

describe('склады и логистика mock', () => {
  it('строит и применяет синтетический план целиком', () => {
    const warehouse = new WarehouseMock();
    const plan = warehouse.plan();
    expect(plan.transfers.map(t => [t.fromWarehouseId, t.sku, t.quantity])).toEqual([['B', 'CORD', 2], ['B', 'ONT', 2]]);
    expect(plan.totalCost).toBe(400);
    const state = warehouse.apply(plan);
    expect(state.waitingRequests).toHaveLength(0);
    expect(state.warehouses.find(w => w.id === 'A')?.free).toEqual({ CORD: 0, ONT: 0 });
    expect(() => warehouse.apply(plan)).toThrow('устарел');
  });

  it('отклоняет недостаточное перемещение без частичного изменения', () => {
    const warehouse = new WarehouseMock();
    const before = warehouse.getState();
    expect(() => warehouse.transfer({ fromWarehouseId: 'B', toWarehouseId: 'A', sku: 'ONT', quantity: 99 })).toThrow('недостаточно');
    expect(warehouse.getState()).toEqual(before);
  });

  it('не предлагает частичные перемещения ради необеспеченной заявки', () => {
    const warehouse = new WarehouseMock({
      revision: 1,
      warehouses: [{ id: 'A', name: 'A', free: { CORD: 0, ONT: 0 } }, { id: 'B', name: 'B', free: { CORD: 4, ONT: 1 } }],
      waitingRequests: [{ id: 'MA101', warehouseId: 'A', priority: 1, items: { CORD: 2, ONT: 2 }, shortages: { CORD: 2, ONT: 2 } }],
      transportCosts: [{ fromWarehouseId: 'B', toWarehouseId: 'A', unitCost: 100 }],
    });
    const plan = warehouse.plan();
    expect(plan.transfers).toEqual([]);
    expect(plan.unresolvedRequestIds).toEqual(['MA101']);
  });
});
