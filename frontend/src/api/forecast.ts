import { call } from './http';

type HistorySource = 'none' | 'synthetic' | 'actual';

export interface ForecastOptions {
  warehouseId: string;
  from: string;
  months: 1 | 3;
  safetyPercent: number;
  leadTimeDays?: number | null;
}

export interface HistoryView {
  source: HistorySource;
  revision: string;
  count: number;
  currentMonth: string;
  records: { month: string; demand: number }[];
}

export interface MonthlyForecast {
  month: string;
  forecast: number | null;
  receipts: number;
  purchase: number | null;
  balance: number | null;
  orderBy?: string;
  urgent?: boolean;
  inPeriod: boolean;
  observations: { month: string; demand: number; weight: number }[];
}

export interface ForecastRow {
  sku: string;
  name: string;
  forecast: number | null;
  safetyStock: number | null;
  backlog: number;
  freeStock: number;
  eligibleIncoming: number;
  recommendedPurchase: number | null;
  earlyPurchase: number | null;
  historyMonthsUsed: number;
  quality: 'full' | 'limited' | 'insufficient';
  months: MonthlyForecast[];
}

export interface PurchasePlan {
  datasetId: string;
  version: string;
  historyRevision: string;
  historySource: HistorySource;
  calculatedAt: string;
  asOf: string;
  period: ForecastOptions;
  warnings: string[];
  rows: ForecastRow[];
}

const root = '/api/forecast';

function parameters(options: ForecastOptions) {
  const search = new URLSearchParams({
    warehouseId: options.warehouseId,
    from: options.from,
    months: String(options.months),
    safetyPercent: String(options.safetyPercent),
  });
  if (options.leadTimeDays != null) search.set('leadTimeDays', String(options.leadTimeDays));
  return search;
}

export const forecastApi = {
  async history(warehouseId?: string, sku?: string, signal?: AbortSignal): Promise<HistoryView> {
    const search = warehouseId && sku ? '?' + new URLSearchParams({ warehouseId, sku }) : '';
    return (await call(root + '/history' + search, { signal })).json();
  },
  async importHistory(file: File): Promise<HistoryView> {
    return (await call(root + '/history/import', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: file,
    })).json();
  },
  async loadDemo(): Promise<HistoryView> {
    return (await call(root + '/history/demo', { method: 'POST' })).json();
  },
  async calculate(options: ForecastOptions): Promise<PurchasePlan> {
    return (await call(root + '/purchase-plan?' + parameters(options))).json();
  },
  async export(plan: PurchasePlan): Promise<Blob> {
    const search = parameters(plan.period);
    search.set('expectedDatasetId', plan.datasetId);
    search.set('expectedVersion', plan.version);
    search.set('expectedHistoryRevision', plan.historyRevision);
    search.set('expectedAsOf', plan.asOf);
    return (await call(root + '/purchase-plan/export?' + search)).blob();
  },
};
