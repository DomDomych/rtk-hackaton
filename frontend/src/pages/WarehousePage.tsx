import { useEffect, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Form, Input, InputNumber, Modal, Row, Select, Space, Table, Tag, Typography, message } from 'antd';
import type { DispatcherApi, Route, StateDto } from '../types';

const { Title, Text } = Typography;
const warehouseCount = (count: number) => `${count} ${count % 10 === 1 && count % 100 !== 11 ? 'склад' : count % 10 >= 2 && count % 10 <= 4 && (count % 100 < 12 || count % 100 > 14) ? 'склада' : 'складов'}`;

export function WarehousePage({ api, state, setState, reload }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; reload: () => Promise<void>;
}) {
  const [routes, setRoutes] = useState<Route[]>([]);
  const [warehouseId, setWarehouseId] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [editing, setEditing] = useState<{ sku: string; onHand: number } | null>(null);
  const [messages, holder] = message.useMessage();
  const [modal, modalHolder] = Modal.useModal();
  const selected = state?.warehouses.find(warehouse => warehouse.id === warehouseId) || state?.warehouses[0];
  useEffect(() => { api.getRoutes().then(setRoutes).catch(failure => setError((failure as Error).message)); }, [api, state?.version]);

  async function run(action: () => Promise<void>, success: string) {
    setBusy(true); setError('');
    try { await action(); await reload(); messages.success(success); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }
  async function saveStock(sku: string, onHand: number) {
    if (!selected || !state) return;
    setBusy(true); setError('');
    try { setState(await api.setStock(selected.id, sku, onHand, state.version)); setEditing(null); messages.success('Остаток обновлён'); }
    catch (failure) { setError((failure as Error).message); await reload(); }
    finally { setBusy(false); }
  }
  function removeStock(sku: string) {
    modal.confirm({ title: `Убрать ${sku} со склада?`, content: 'Можно убрать только свободный материал. Резерв и удержание останутся защищены.', okText: 'Убрать', cancelText: 'Назад', okButtonProps: { danger: true }, onOk: () => saveStock(sku, 0) });
  }
  const warehouses = state?.warehouses || [];
  const warehouseOptions = warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name }));
  const stock = state?.stock.filter(item => item.warehouseId === selected?.id) || [];

  return <div className="page-content">{holder}
    <div className="page-heading"><div><div className="eyebrow">НАСТРОЙКИ И УЧЁТ</div><Title level={2}>Склады и остатки</Title><Text type="secondary">Добавляйте склады и материалы, меняйте количество и задавайте пути перевозки</Text></div><Tag className="mode-tag">{warehouseCount(warehouses.length)}</Tag></div>
    {error && <Alert className="notice" showIcon type="error" message="Операция не выполнена" description={error} />}
    <Row gutter={[18, 18]}><Col xs={24} lg={12}><Card title="Склады" extra={<Select value={selected?.id} onChange={setWarehouseId} options={warehouseOptions} style={{ width: 180 }} placeholder="Склад" />}>
      {stock.length ? <Table size="small" rowKey="sku" pagination={false} scroll={{ x: 620 }} dataSource={stock} columns={[{ title: 'Материал', dataIndex: 'sku' }, { title: 'Всего', dataIndex: 'onHand' }, { title: 'Резерв', dataIndex: 'reserved' }, { title: 'Удержано', dataIndex: 'held' }, { title: 'Свободно', dataIndex: 'free' }, { title: '', render: (_, item) => <Space><Button size="small" onClick={() => setEditing({ sku: item.sku, onHand: item.onHand })}>Изменить</Button><Button size="small" danger disabled={item.reserved + item.held > 0} onClick={() => removeStock(item.sku)}>Убрать</Button></Space> }]} /> : <Empty description="Материалов на этом складе пока нет" />}
      <Form layout="vertical" className="section-row" onFinish={values => void run(() => api.createWarehouse(values.id, values.name, state?.version || '0'), 'Склад добавлен')}><strong>Добавить склад</strong><Space wrap align="start"><Form.Item name="id" rules={[{ required: true, message: 'Укажите ID' }]}><Input placeholder="ID склада" /></Form.Item><Form.Item name="name" rules={[{ required: true, message: 'Укажите название' }]}><Input placeholder="Название" /></Form.Item><Button htmlType="submit" disabled={busy}>Добавить</Button></Space></Form>
      <Form layout="vertical" className="section-row" onFinish={values => void saveStock(values.sku, values.onHand)}><strong>Добавить материал на {selected?.name || 'склад'}</strong><p className="muted small">Укажите итоговое количество на складе. Зарезервированные и удержанные позиции уменьшить нельзя.</p><Row gutter={8}><Col xs={24} sm={12}><Form.Item name="sku" rules={[{ required: true }]}><Input placeholder="Код материала" /></Form.Item></Col><Col xs={12} sm={6}><Form.Item name="onHand" rules={[{ required: true }]}><InputNumber min={0} precision={0} placeholder="Всего" style={{ width: '100%' }} /></Form.Item></Col><Col xs={12} sm={6}><Button htmlType="submit" disabled={!selected || busy}>Сохранить</Button></Col></Row></Form>
    </Card></Col><Col xs={24} lg={12}><Card title="Маршруты и тарифы">
      {routes.length ? <Table size="small" rowKey={route => `${route.fromWarehouseId}:${route.toWarehouseId}`} pagination={false} dataSource={routes} columns={[{ title: 'Маршрут', render: (_, route) => `${warehouses.find(item => item.id === route.fromWarehouseId)?.name || route.fromWarehouseId} → ${warehouses.find(item => item.id === route.toWarehouseId)?.name || route.toWarehouseId}` }, { title: 'Цена / ед.', render: (_, route) => `${(route.costPerUnitKopecks / 100).toFixed(2)} ₽` }, { title: 'Время', render: (_, route) => `${route.durationMinutes} мин` }]} /> : <Empty description="Маршрутов пока нет" />}
      <Form layout="vertical" className="section-row" onFinish={values => void run(async () => { if (values.fromWarehouseId === values.toWarehouseId) throw new Error('Выберите два разных склада'); await api.saveRoute(values as Route, state!.version); setRoutes(await api.getRoutes()); }, 'Маршрут сохранён')}><strong>Добавить или изменить маршрут</strong><Row gutter={8} className="section-row"><Col xs={12} md={6}><Form.Item name="fromWarehouseId" rules={[{ required: true }]}><Select placeholder="Откуда" options={warehouseOptions} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="toWarehouseId" rules={[{ required: true }]}><Select placeholder="Куда" options={warehouseOptions} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="costPerUnitKopecks" rules={[{ required: true }]}><InputNumber min={0} precision={0} placeholder="Коп. / ед." style={{ width: '100%' }} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="durationMinutes" rules={[{ required: true }]}><InputNumber min={1} precision={0} placeholder="Минут" style={{ width: '100%' }} /></Form.Item></Col></Row><Button htmlType="submit" disabled={!state?.loaded || busy}>Сохранить маршрут</Button></Form>
    </Card></Col></Row>
    <Modal title={editing ? `Количество ${editing.sku}` : ''} open={!!editing} onCancel={() => setEditing(null)} onOk={() => editing && void saveStock(editing.sku, editing.onHand)} okText="Сохранить" okButtonProps={{ loading: busy }}><p className="muted">Итоговое количество на складе {selected?.name}</p><InputNumber min={0} precision={0} value={editing?.onHand} onChange={value => setEditing(current => current ? { ...current, onHand: value || 0 } : null)} style={{ width: '100%' }} /></Modal>{modalHolder}
  </div>;
}
