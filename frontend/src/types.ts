export type Items = Record<string, number>;
export type RequestStatus = 'reserved' | 'waiting' | 'cancelled';

export interface RequestDto {
  id: string;
  priority: 1 | 2 | 3;
  items: Items;
  status: RequestStatus;
  shortages: Items;
}

export interface StateDto {
  loaded: boolean;
  revision: number;
  stock: Items;
  free: Items;
  requests: RequestDto[];
  features: { multiWarehouse: boolean; logistics: boolean };
}

export interface ImportDto {
  stock: Items;
  requests: Pick<RequestDto, 'id' | 'priority' | 'items'>[];
}

export interface WarehouseDto { id: string; name: string; free: Items }
export interface WaitingWarehouseRequest { id: string; warehouseId: string; priority: 1 | 2 | 3; items: Items; shortages: Items }
export interface TransportCost { fromWarehouseId: string; toWarehouseId: string; unitCost: number }
export interface WarehouseStateDto {
  revision: number;
  warehouses: WarehouseDto[];
  waitingRequests: WaitingWarehouseRequest[];
  transportCosts: TransportCost[];
}
export interface TransferDto { fromWarehouseId: string; toWarehouseId: string; sku: string; quantity: number; unitCost: number }
export interface LogisticsPlanDto {
  revision: number;
  transfers: TransferDto[];
  totalCost: number;
  potentiallyCoveredRequestIds: string[];
  unresolvedRequestIds: string[];
}

export interface DispatcherApi {
  getState(): Promise<StateDto>;
  importFile(file: File): Promise<StateDto>;
  cancelReservation(id: string): Promise<StateDto>;
  exportResult(): Promise<Blob>;
  getWarehouseState?(): Promise<WarehouseStateDto>;
  transfer?(transfer: Omit<TransferDto, 'unitCost'>): Promise<WarehouseStateDto>;
  planLogistics?(): Promise<LogisticsPlanDto>;
  applyPlan?(plan: LogisticsPlanDto): Promise<WarehouseStateDto>;
}
