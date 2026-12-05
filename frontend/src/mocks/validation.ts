import type { ImportDto, Items } from '../types';

function record(value: unknown, path: string): Record<string, unknown> {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) throw new Error(`${path}: ожидается объект`);
  return value as Record<string, unknown>;
}

function items(value: unknown, path: string, positive: boolean, limit: number): Items {
  const raw = record(value, path);
  const entries = Object.entries(raw);
  if (entries.length > limit) throw new Error(`${path}: слишком много материалов (максимум ${limit})`);
  if (positive && entries.length === 0) throw new Error(`${path}: список материалов пуст`);
  const out: Items = {};
  for (const [sku, quantity] of entries) {
    if (!sku.trim()) throw new Error(`${path}: пустой код материала`);
    if (!Number.isSafeInteger(quantity) || (quantity as number) < (positive ? 1 : 0)) {
      throw new Error(`${path}.${sku}: ожидается ${positive ? 'положительное' : 'неотрицательное'} целое количество`);
    }
    out[sku] = quantity as number;
  }
  return out;
}

export function parseImport(text: string): ImportDto {
  let value: unknown;
  try { value = JSON.parse(text); } catch { throw new Error('Файл содержит некорректный JSON'); }
  const root = record(value, 'Набор');
  const stock = items(root.stock, 'stock', false, 100);
  if (!Array.isArray(root.requests)) throw new Error('requests: ожидается массив заявок');
  if (root.requests.length > 500) throw new Error('requests: максимум 500 заявок');
  const ids = new Set<string>();
  const requests = root.requests.map((entry, index) => {
    const raw = record(entry, `requests[${index}]`);
    if (typeof raw.id !== 'string' || !raw.id.trim()) throw new Error(`requests[${index}].id: нужен непустой номер`);
    if (ids.has(raw.id)) throw new Error(`Повторный номер заявки ${raw.id}`);
    ids.add(raw.id);
    if (raw.priority !== 1 && raw.priority !== 2 && raw.priority !== 3) throw new Error(`${raw.id}: приоритет должен быть 1, 2 или 3`);
    return { id: raw.id, priority: raw.priority as 1 | 2 | 3, items: items(raw.items, `${raw.id}.items`, true, 20) };
  });
  return { stock, requests };
}
