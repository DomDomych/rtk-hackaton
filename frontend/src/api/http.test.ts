import { afterEach, describe, expect, it, vi } from 'vitest';
import { HttpApi } from './http';

afterEach(() => vi.unstubAllGlobals());
describe('HTTP adapter', () => {
  it('отправляет исходный файл multipart и кодирует ID', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ loaded: false, revision: 0, free: {}, requests: [] }), { status: 200 })));
    vi.stubGlobal('fetch', fetchMock);
    const api = new HttpApi();
    const file = new File(['{"stock":{},"requests":[]}'], 'input.json', { type: 'application/json' });
    await api.importFile(file);
    expect(fetchMock.mock.calls[0][0]).toBe('/api/import');
    expect(fetchMock.mock.calls[0][1].body).toBeInstanceOf(FormData);
    expect((fetchMock.mock.calls[0][1].body as FormData).get('file')).toBeInstanceOf(File);
    expect(fetchMock.mock.calls[0][1].headers).toBeUndefined();
    await api.cancelReservation('R/1');
    expect(fetchMock.mock.calls[1][0]).toBe('/api/requests/R%2F1/cancel');
  });

  it('передаёт оригинальные байты экспорта', async () => {
    const bytes = new Uint8Array([123, 34, 120, 34, 58, 49, 125]);
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(bytes, { status: 200 })));
    expect(new Uint8Array(await (await new HttpApi().exportResult()).arrayBuffer())).toEqual(bytes);
  });

  it('показывает ошибку сервера без перехода на mock', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { message: 'Неверный файл' } }), { status: 400 })));
    await expect(new HttpApi().getState()).rejects.toThrow('Неверный файл');
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    await expect(new HttpApi().getState()).rejects.toThrow('Нет соединения');
  });
});
