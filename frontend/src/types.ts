export type Items = Record<string, number>;
export type RequestStatus = 'reserved' | 'waiting' | 'waiting_delivery' | 'cancelled' | 'completed';
export interface ItemQuantity { sku: string; quantity: number }
export interface Material { sku: string; name: string }
export interface RequestInput { id: string; warehouseId: string; priority: number; items: ItemQuantity[]; newItems?: { name: string; quantity: number }[] }
export interface Warehouse { id: string; name: string }
export interface Route { fromWarehouseId: string; toWarehouseId: string; costPerUnitKopecks: number; durationMinutes: number }
export interface StockItem { warehouseId: string; sku: string; onHand: number; reserved: number; held: number; free: number }
export interface RequestDto { id: string; createdAt?: string; warehouseId: string; priority: number; status: RequestStatus; items: Items; shortages: Items }
export interface ImportReport {
  changed: boolean;
  addedRequests: number;
  addedWarehouses: number;
  skippedRequestIds: string[];
  skippedStockRows: number;
}
export interface StateDto { importReport?: ImportReport; loaded: boolean; datasetId: string; version: string; mode: 'single' | 'multi'; warehouses: Warehouse[]; materials: Material[]; stock: StockItem[]; requests: RequestDto[] }
export interface Shipment { id: string; planId: string; requestId: string; fromWarehouseId: string; toWarehouseId: string; pathWarehouseIds: string[]; items: ItemQuantity[]; costKopecks: number; expectedArrivalAt: string; status: 'in_transit' | 'received' }
export interface Transfer { fromWarehouseId: string; toWarehouseId: string; pathWarehouseIds: string[]; items: ItemQuantity[]; costKopecks: number; durationMinutes: number }
export interface Plan { planId: string; strategy: 'cheapest' | 'fastest'; requestId: string; expiresAt: string; totalCostKopecks: number; readyInMinutes: number; transfers: Transfer[]; localHolds: ItemQuantity[]; projectedReservedRequestIds: string[] }
export interface PlanningJob { jobId: string; status: 'queued' | 'running' | 'completed' | 'failed'; plans?: Plan[]; shortages?: ItemQuantity[]; error?: { code: string; message: string } | string | null }
export interface ApiError extends Error { status: number; code: string; requestId?: string }
export interface DispatcherApi {
  getState(): Promise<StateDto>;
  importFile(file: File, multi?: boolean): Promise<StateDto>;
  cancelReservation(id: string, version: string): Promise<StateDto>;
  cancelRequest(id: string, version: string): Promise<StateDto>;
  completeRequest(id: string, version: string): Promise<StateDto>;
  createRequest(request: RequestInput, version: string): Promise<StateDto>;
  getWarehouses(): Promise<Warehouse[]>;
  createWarehouse(name: string, version: string): Promise<void>;
  receiveStock(warehouseId: string, items: ItemQuantity[], version: string): Promise<StateDto>;
  addStockMaterial(warehouseId: string, name: string, onHand: number, version: string): Promise<StateDto>;
  setStock(warehouseId: string, sku: string, onHand: number, version: string): Promise<StateDto>;
  createMaterial(name: string, version: string): Promise<StateDto>;
  renameMaterial(sku: string, name: string, version: string): Promise<StateDto>;
  deleteMaterial(sku: string, version: string): Promise<StateDto>;
  deleteRoute(route: Route, version: string): Promise<void>;
  getRoutes(): Promise<Route[]>;
  saveRoute(route: Route, version: string, original?: Route): Promise<void>;
  getShipments(): Promise<Shipment[]>;
  receiveShipment(id: string): Promise<void>;
  createJob(requestId: string, datasetId: string, expectedVersion?: string): Promise<PlanningJob>;
  getJob(jobId: string): Promise<PlanningJob>;
  dispatchPlan(planId: string, requestId: string): Promise<void>;
}
