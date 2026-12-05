import { Tag } from 'antd';
import type { Items } from '../types';

export function MaterialList({ items, empty = '—', deficit = false }: { items: Items; empty?: string; deficit?: boolean }) {
  const entries = Object.entries(items).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) return <span className="muted">{empty}</span>;
  return <div className="material-list">{entries.map(([sku, quantity]) => <Tag key={sku} color={deficit ? 'volcano' : undefined}>{sku} <strong>{deficit ? `−${quantity}` : quantity}</strong></Tag>)}</div>;
}
