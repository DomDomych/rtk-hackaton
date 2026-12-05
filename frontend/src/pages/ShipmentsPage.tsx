import { useEffect, useState } from 'react';
import { Alert, Button, Card, Empty, Select, Space, Table, Tag, Typography, message } from 'antd';
import type { DispatcherApi, Shipment, StateDto } from '../types';

const { Title, Text } = Typography;

export function ShipmentsPage({ api, state, reload }: { api: DispatcherApi; state: StateDto | null; reload: () => Promise<void> }) {
  const [shipments, setShipments] = useState<Shipment[]>([]);
  const [status, setStatus] = useState('all');
  const [warehouseId, setWarehouseId] = useState('all');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [messages, holder] = message.useMessage();
  async function refresh() {
    try { setShipments(await api.getShipments()); }
    catch (failure) { setError((failure as Error).message); }
  }
  useEffect(() => { void refresh(); }, [api, state?.version]);
  async function receive(shipmentId: string) {
    setBusy(shipmentId); setError('');
    try { await api.receiveShipment(shipmentId); await reload(); await refresh(); messages.success('Партия принята на склад'); }
    catch (failure) { setError((failure as Error).message); await refresh(); }
    finally { setBusy(''); }
  }
  const visible = shipments.filter(shipment => (status === 'all' || shipment.status === status) && (warehouseId === 'all' || shipment.toWarehouseId === warehouseId));
  return <div className="page-content">{holder}
    <div className="page-heading"><div><div className="eyebrow">ПЕРЕВОЗКИ</div><Title level={2}>Отправка и приёмка</Title><Text type="secondary">Приёмка переводит прибывшие материалы в остаток и обновляет резервы</Text></div></div>
    {error && <Alert className="notice" showIcon type="error" message="Не удалось выполнить операцию" description={error} action={<Button size="small" onClick={() => void refresh()}>Обновить</Button>} />}
    <Card title="Партии" extra={<Space wrap>{(state?.warehouses.length || 0) > 1 && <Select value={warehouseId} onChange={setWarehouseId} style={{ width: 185 }} options={[{ value: 'all', label: 'Все склады' }, ...(state?.warehouses || []).map(warehouse => ({ value: warehouse.id, label: warehouse.name }))]} />}<Select value={status} onChange={setStatus} style={{ width: 170 }} options={[{ value: 'all', label: 'Все партии' }, { value: 'in_transit', label: 'В пути' }, { value: 'received', label: 'Принятые' }]} /><Button onClick={() => void refresh()}>Обновить</Button></Space>}>
      {visible.length ? <Table rowKey="id" dataSource={visible} pagination={{ pageSize: 10 }} scroll={{ x: 900 }} columns={[
        { title: 'Партия', dataIndex: 'id' }, { title: 'Заявка', dataIndex: 'requestId' },
        { title: 'Маршрут', render: (_, shipment: Shipment) => shipment.pathWarehouseIds?.length ? shipment.pathWarehouseIds.join(' → ') : `${shipment.fromWarehouseId} → ${shipment.toWarehouseId}` },
        { title: 'Материалы', render: (_, shipment: Shipment) => shipment.items.map(item => `${item.sku} × ${item.quantity}`).join(', ') },
        { title: 'Стоимость', render: (_, shipment: Shipment) => `${(shipment.costKopecks / 100).toFixed(2)} ₽` },
        { title: 'Прибытие', render: (_, shipment: Shipment) => new Date(shipment.expectedArrivalAt).toLocaleString('ru-RU') },
        { title: 'Статус', render: (_, shipment: Shipment) => <Tag color={shipment.status === 'received' ? 'success' : 'processing'}>{shipment.status === 'received' ? 'Принята' : 'В пути'}</Tag> },
        { title: '', render: (_, shipment: Shipment) => shipment.status === 'in_transit' && <Button size="small" type="primary" loading={busy === shipment.id} disabled={!!busy} onClick={() => void receive(shipment.id)}>Принять</Button> },
      ]} /> : <Empty description="Партии не найдены" />}
    </Card>
  </div>;
}
