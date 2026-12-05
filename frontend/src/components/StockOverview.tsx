import { useState } from 'react';
import { Card, Segmented, Select, Table } from 'antd';
import type { StateDto } from '../types';

export function StockOverview({ state, names }: {
  state: StateDto; names: ReadonlyMap<string, string>;
}) {
  const [mode, setMode] = useState<'materials' | 'warehouses'>('materials');
  const [warehouseId, setWarehouseId] = useState<string>();
  const byWarehouse = mode === 'warehouses';
  const stock = state.stock.filter(row => !byWarehouse || !warehouseId || row.warehouseId === warehouseId);
  const warehouses = new Map(state.warehouses.map(({ id, name }) => [id, name]));
  const totals = new Map(state.materials.map(({ sku }) => [sku, { sku, warehouseId: '', free: 0, onHand: 0 }]));
  for (const row of stock) {
    const total = totals.get(row.sku) ?? { sku: row.sku, warehouseId: '', free: 0, onHand: 0 };
    total.free += row.free;
    total.onHand += row.onHand;
    totals.set(row.sku, total);
  }
  const rows = byWarehouse ? stock : [...totals.values()];
  const quantity = stock.reduce((total, row) => total + row.onHand, 0);
  const free = stock.reduce((total, row) => total + row.free, 0);
  const distinct = new Set(stock.filter(row => row.onHand > 0).map(row => row.sku)).size;

  return <Card className="stock-overview" title="Свободные остатки" size="small">
    <div className="filter-bar">
      <Segmented value={mode} onChange={setMode} options={[
        { value: 'materials', label: 'По материалам' },
        { value: 'warehouses', label: 'По складам' },
      ]} />
      {byWarehouse && <Select allowClear aria-label="Склад для остатков" placeholder="Все склады" value={warehouseId}
        onChange={setWarehouseId} options={state.warehouses.map(({ id, name }) => ({ value: id, label: name }))} />}
    </div>
    <div className="stock-summary">
      <span>Позиций <strong>{distinct}</strong></span>
      <span>Всего <strong>{quantity.toLocaleString('ru-RU')}</strong></span>
      <span>Свободно <strong>{free.toLocaleString('ru-RU')}</strong></span>
    </div>
    <Table size="small" rowKey={row => JSON.stringify([row.warehouseId, row.sku])} dataSource={rows}
      pagination={{ pageSize: 8, showSizeChanger: false, hideOnSinglePage: true }}
      locale={{ emptyText: 'Остатков пока нет' }} columns={[
        { title: 'Материал', dataIndex: 'sku', render: (sku: string) => names.get(sku) ?? sku },
        ...(byWarehouse ? [{ title: 'Склад', dataIndex: 'warehouseId', render: (id: string) => warehouses.get(id) ?? id }] : []),
        { title: 'Всего', dataIndex: 'onHand', render: (value: number) => value.toLocaleString('ru-RU') },
        { title: 'Свободно', dataIndex: 'free', render: (value: number) => value.toLocaleString('ru-RU') },
      ]} />
  </Card>;
}
