import { afterEach, describe, expect, it, vi } from 'vitest';
import { HttpApi } from './http';

afterEach(() => vi.unstubAllGlobals());

describe('inventory HTTP adapter', () => {
  it('treats DATASET_NOT_FOUND as an empty workspace', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'DATASET_NOT_FOUND' } }), { status: 404 })));
    expect(await new HttpApi().getState()).toMatchObject({ loaded: false, requests: [], version: '' });
  });

  it('treats the new inventory empty state as unloaded', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ datasetId: '', version: '0', mode: 'multi', warehouses: [], stock: [], requests: [] }))));
    expect(await new HttpApi().getState()).toMatchObject({ loaded: false, version: '0', requests: [] });
  });

  it('imports original JSON and maps server arrays to the dispatcher view', async () => {
    const snapshot = {
      datasetId: 'data-1', version: '42', mode: 'single', warehouses: [{ id: 'default', name: 'Основной склад' }],
      stock: [{ warehouseId: 'default', sku: 'CORD', onHand: 5, reserved: 3, held: 0, free: 2 }],
      requests: [{ id: 'R1', warehouseId: 'default', priority: 1, status: 'waiting', items: [{ sku: 'CORD', quantity: 3 }], shortages: [{ sku: 'CORD', quantity: 1 }] }],
    };
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify(snapshot))));
    vi.stubGlobal('fetch', fetchMock);
    const file = new File(['{"stock":{},"requests":[]}'], 'demo.json', { type: 'application/json' });
    const api = new HttpApi();
    const state = await api.importFile(file);
    expect(fetchMock.mock.calls[0][0]).toBe('/api/inventory/import');
    expect(fetchMock.mock.calls[0][1].body).toBe(file);
    expect(fetchMock.mock.calls[0][1].headers).toEqual({ 'Content-Type': 'application/json' });
    expect(state.requests[0].shortages).toEqual({ CORD: 1 });
    await api.cancelReservation('R/1', state.version);
    expect(fetchMock.mock.calls[1][0]).toBe('/api/inventory/requests/R%2F1/cancel-reservation');
    expect(fetchMock.mock.calls[1][1].body).toBe('{"expectedVersion":"42"}');
  });

  it('hides unknown server messages and does not confuse other 404 responses with an empty state', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'NOT_IMPLEMENTED', message: 'Сценарий не готов' } }), { status: 501 })));
    await expect(new HttpApi().getRoutes()).rejects.toThrow('Ошибка сервера. Повторите позже');
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'REQUEST_NOT_FOUND', message: 'Заявка не найдена' } }), { status: 404 })));
    await expect(new HttpApi().getState()).rejects.toThrow('Заявка не найдена');
  });

  it('uses the multi-warehouse, planning and shipment contract', async () => {
    const snapshot = { datasetId: 'data-1', version: '7', mode: 'multi', warehouses: [], stock: [], requests: [] };
    const fetchMock = vi.fn().mockImplementation((path: string) => Promise.resolve(new Response(JSON.stringify(
      path.endsWith('/jobs/J1') ? { jobId: 'J1', status: 'completed', plans: [] } :
      path.endsWith('/jobs') ? { jobId: 'J1', status: 'queued' } :
      path.endsWith('/shipments') ? { shipments: [] } : snapshot
    ))));
    vi.stubGlobal('fetch', fetchMock);
    const api = new HttpApi();
    await api.importFile(new File(['{}'], 'multi.json'), true);
    await api.receiveStock('A/1', [{ sku: 'ONT', quantity: 2 }], '7');
    await api.saveRoute({ fromWarehouseId: 'A', toWarehouseId: 'B', costPerUnitKopecks: 100, durationMinutes: 5 }, '7');
    await api.createJob('R1', 'data-1');
    await api.getJob('J1');
    await api.dispatchPlan('P1', 'R/1');
    await api.getShipments();
    await api.receiveShipment('S1');
    expect(fetchMock.mock.calls.map(call => call[0])).toEqual([
      '/api/inventory/multi/import', '/api/inventory/warehouses/A%2F1/stock-receipts', '/api/inventory/routes/A/B',
      '/api/logistics/jobs', '/api/logistics/jobs/J1', '/api/logistics/plans/P1/dispatch?requestId=R%2F1',
      '/api/inventory/shipments', '/api/inventory/shipments/S1/receive',
    ]);
    expect(fetchMock.mock.calls[1][1].body).toBe('{"items":[{"sku":"ONT","quantity":2}],"expectedVersion":"7"}');
    expect(fetchMock.mock.calls[2][1].method).toBe('PUT');
    expect(fetchMock.mock.calls[3][1].body).toBe('{"requestId":"R1","datasetId":"data-1"}');
  });

  it('uses the request lifecycle and stock editing endpoints', async () => {
    const snapshot = { datasetId: 'data-1', version: '8', mode: 'multi', warehouses: [], stock: [], requests: [] };
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify(snapshot))));
    vi.stubGlobal('fetch', fetchMock);
    const api = new HttpApi();
    await api.createRequest({ id: 'R1', warehouseId: 'A', priority: 1, items: [{ sku: 'ONT', quantity: 2 }] }, '7');
    await api.completeRequest('R1', '8');
    await api.setStock('A', 'ONT', 3, '9');
    expect(fetchMock.mock.calls.map(call => call[0])).toEqual([
      '/api/inventory/requests', '/api/inventory/requests/R1/complete', '/api/inventory/warehouses/A/stock/ONT',
    ]);
    expect(fetchMock.mock.calls[0][1].body).toContain('"expectedVersion":"7"');
    expect(fetchMock.mock.calls[2][1].method).toBe('PUT');
  });
});
