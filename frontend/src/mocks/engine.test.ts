import { describe, expect, it } from 'vitest';
import demo from '../../public/demo.json';
import { cancelState, importState } from './engine';
import { parseImport } from './validation';
import { MockApi } from '../api/mock';

const parsedDemo = parseImport(JSON.stringify(demo));

describe('односкладской mock', () => {
  it('распределяет demo по приоритету, затем перераспределяет после отмены R101', () => {
    const before = importState(parsedDemo);
    expect(before.requests.map(r => [r.id, r.status])).toEqual([['R103', 'reserved'], ['R101', 'reserved'], ['R102', 'waiting'], ['R104', 'reserved']]);
    expect(before.requests.find(r => r.id === 'R102')?.shortages).toEqual({ CORD: 2, ONT: 2 });
    expect(before.free).toEqual({ CORD: 2, ONT: 2, ADAPTER: 1 });
    const after = cancelState(before, 'R101');
    expect(after.requests.map(r => [r.id, r.status])).toEqual([['R103', 'reserved'], ['R101', 'cancelled'], ['R102', 'reserved'], ['R104', 'reserved']]);
    expect(after.free).toEqual({ CORD: 0, ONT: 1, ADAPTER: 0 });
    expect(before.requests.find(r => r.id === 'R101')?.status).toBe('reserved');
    expect(() => cancelState(after, 'R101')).toThrow('нет действующего резерва');
  });

  it('сортирует одинаковый приоритет по номеру независимо от порядка файла', () => {
    const shuffled = importState({ ...parsedDemo, requests: [...parsedDemo.requests].reverse() });
    expect(shuffled.requests.map(r => r.id)).toEqual(importState(parsedDemo).requests.map(r => r.id));
    const numeric = importState({ stock: { A: 1 }, requests: [{ id: 'R10', priority: 1, items: { A: 1 } }, { id: 'R2', priority: 1, items: { A: 1 } }] });
    expect(numeric.requests.map(r => [r.id, r.status])).toEqual([['R2', 'reserved'], ['R10', 'waiting']]);
  });

  it('не делает частичный резерв и продолжает обработку младших заявок', () => {
    const state = importState({ stock: { A: 2, B: 0 }, requests: [
      { id: 'H', priority: 1, items: { A: 2, B: 1 } },
      { id: 'L', priority: 3, items: { A: 2 } },
    ] });
    expect(state.requests.map(r => r.status)).toEqual(['waiting', 'reserved']);
    expect(state.free).toEqual({ A: 0, B: 0 });
    expect(state.requests[0].shortages).toEqual({ A: 2, B: 1 });
  });

  it('сохраняет набор при неверном импорте', async () => {
    const api = new MockApi();
    await api.importFile(new File([JSON.stringify(demo)], 'demo.json'));
    const before = await api.getState();
    await expect(api.importFile(new File(['{oops'], 'bad.json'))).rejects.toThrow('некорректный JSON');
    await expect(api.importFile(new File([JSON.stringify({ stock: { A: -1 }, requests: [] })], 'bad.json'))).rejects.toThrow('неотрицательное');
    expect(await api.getState()).toEqual(before);
  });

  it('отказывает при повторных ID, неверных типах и отмене неизвестной заявки', () => {
    expect(() => parseImport('{"stock":{},"requests":[{"id":"X","priority":1,"items":{"A":1}},{"id":"X","priority":2,"items":{"A":2}}]}')).toThrow('Повторный номер');
    expect(() => parseImport('{"stock":{},"requests":[{"id":"X","priority":1,"items":{"A":1.5}}]}')).toThrow('целое');
    expect(() => cancelState(importState(parsedDemo), 'UNKNOWN')).toThrow('не найдена');
  });

  it('экспортирует валидный временный JSON и изолирует снимки от мутаций вызывающего кода', async () => {
    const api = new MockApi();
    await api.importFile(new File([JSON.stringify(demo)], 'demo.json'));
    const snapshot = await api.getState();
    snapshot.free.CORD = -100;
    expect((await api.getState()).free.CORD).toBe(2);
    const blob = await api.exportResult();
    const output = JSON.parse(await blob.text());
    expect(output._notice).toContain('MOCK');
    expect(output.free.CORD).toBe(2);
  });

  it('обрабатывает заявленный объём 500 заявок, 100 материалов и 20 позиций', () => {
    const stock = Object.fromEntries(Array.from({ length: 100 }, (_, i) => [`SKU${i}`, 500]));
    const items = Object.fromEntries(Array.from({ length: 20 }, (_, i) => [`SKU${i}`, 1]));
    const state = importState({ stock, requests: Array.from({ length: 500 }, (_, i) => ({ id: `R${i + 1}`, priority: 1 as const, items })) });
    expect(state.requests).toHaveLength(500);
    expect(state.requests.every(r => r.status === 'reserved')).toBe(true);
    expect(Object.values(state.free).every(quantity => quantity >= 0)).toBe(true);
  });
});
