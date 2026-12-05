import type { DispatcherApi, StateDto } from '../types';
import { cancelState, cloneState, emptyState, importState } from '../mocks/engine';
import { parseImport } from '../mocks/validation';
import { WarehouseMock } from '../mocks/warehouse';

export class MockApi implements DispatcherApi {
  private state: StateDto = emptyState();
  private warehouse = new WarehouseMock();

  async getState() { return cloneState(this.state); }
  async importFile(file: File) {
    const parsed = parseImport(await file.text());
    this.state = importState(parsed, this.state.revision + 1);
    return cloneState(this.state);
  }
  async cancelReservation(id: string) {
    this.state = cancelState(this.state, id);
    return cloneState(this.state);
  }
  async exportResult() {
    if (!this.state.loaded) throw new Error('Сначала загрузите набор');
    return new Blob([JSON.stringify({ _notice: 'MOCK: предварительный формат, не эталон организаторов', ...this.state }, null, 2)], { type: 'application/json;charset=utf-8' });
  }
  async getWarehouseState() { return this.warehouse.getState(); }
  async transfer(t: Parameters<WarehouseMock['transfer']>[0]) { return this.warehouse.transfer(t); }
  async planLogistics() { return this.warehouse.plan(); }
  async applyPlan(plan: Parameters<WarehouseMock['apply']>[0]) { return this.warehouse.apply(plan); }
}
