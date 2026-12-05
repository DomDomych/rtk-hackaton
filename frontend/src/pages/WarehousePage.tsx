import { useEffect, useRef, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Form, Input, InputNumber, Row, Select, Space, Table, Tag, Typography, message } from 'antd';
import type { DispatcherApi, Route, StateDto } from '../types';

const { Title, Text } = Typography;

export function WarehousePage({ api, state, setState, reload }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; reload: () => Promise<void>;
}) {
  const [routes, setRoutes] = useState<Route[]>([]);
  const [warehouseId, setWarehouseId] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);
  const [messages, holder] = message.useMessage();
  const selected = state?.warehouses.find(warehouse => warehouse.id === warehouseId) || state?.warehouses[0];
  useEffect(() => { api.getRoutes().then(setRoutes).catch(failure => setError((failure as Error).message)); }, [api, state?.version]);

  async function run(action: () => Promise<void>, success: string) {
    setBusy(true); setError('');
    try { await action(); await reload(); messages.success(success); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }
  async function importMulti(file: File) {
    await run(async () => { setState(await api.importFile(file, true)); }, 'Многоскладской набор загружен');
    if (fileInput.current) fileInput.current.value = '';
  }
  const warehouses = state?.warehouses || [];
  const warehouseOptions = warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name }));
  const stock = state?.stock.filter(item => item.warehouseId === selected?.id) || [];

  return <div className="page-content">{holder}
    <div className="page-heading"><div><div className="eyebrow">НАСТРОЙКИ И УЧЁТ</div><Title level={2}>Склады и маршруты</Title><Text type="secondary">Остатки, пополнение и тарифы перевозок</Text></div><Tag className="mode-tag">{!state?.loaded ? 'НАБОР НЕ ЗАГРУЖЕН' : state.mode === 'multi' ? 'МНОГОСКЛАДСКОЙ НАБОР' : 'ОДНОСКЛАДСКОЙ НАБОР'}</Tag></div>
    {error && <Alert className="notice" showIcon type="error" message="Операция не выполнена" description={error} />}
    <Card className="toolbar-card"><div className="toolbar"><div><strong>Загрузить отдельный многоскладской набор</strong><div className="muted small">Файл должен соответствовать формату inventory API. Текущий набор будет заменён сервером.</div></div><input ref={fileInput} type="file" accept=".json,application/json" className="visually-hidden" onChange={event => { const file = event.target.files?.[0]; if (file) void importMulti(file); }} /><Button onClick={() => fileInput.current?.click()} loading={busy}>Загрузить набор складов</Button></div></Card>
    <Row gutter={[18, 18]}><Col xs={24} lg={12}><Card title="Склады" extra={<Select value={selected?.id} onChange={setWarehouseId} options={warehouseOptions} style={{ width: 180 }} placeholder="Склад" />}>
      {stock.length ? <Table size="small" rowKey="sku" pagination={false} dataSource={stock} columns={[{ title: 'Материал', dataIndex: 'sku' }, { title: 'Всего', dataIndex: 'onHand' }, { title: 'Резерв', dataIndex: 'reserved' }, { title: 'Удержано', dataIndex: 'held' }, { title: 'Свободно', dataIndex: 'free' }]} /> : <Empty description="Остатков пока нет" />}
      <Form layout="vertical" className="section-row" onFinish={values => void run(() => api.createWarehouse(values.id, values.name, state!.version), 'Склад добавлен')}><strong>Добавить склад</strong><Space wrap align="start"><Form.Item name="id" rules={[{ required: true, message: 'Укажите ID' }]}><Input placeholder="ID склада" /></Form.Item><Form.Item name="name" rules={[{ required: true, message: 'Укажите название' }]}><Input placeholder="Название" /></Form.Item><Button htmlType="submit" disabled={!state?.loaded || busy}>Добавить</Button></Space></Form>
      <Form key={`${state?.datasetId}:${selected?.id}`} layout="vertical" onFinish={values => void run(async () => { setState(await api.receiveStock(values.warehouseId, [{ sku: values.sku, quantity: values.quantity }], state!.version)); }, 'Остаток пополнен')} initialValues={{ warehouseId: selected?.id, quantity: 1 }}><strong>Пополнить остаток</strong><Row gutter={8} className="section-row"><Col xs={12} md={6}><Form.Item name="warehouseId" rules={[{ required: true }]}><Select placeholder="Склад" options={warehouseOptions} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="sku" rules={[{ required: true }]}><Input placeholder="Материал" /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="quantity" rules={[{ required: true }]}><InputNumber min={1} precision={0} placeholder="Кол-во" style={{ width: '100%' }} /></Form.Item></Col><Col xs={12} md={6}><Button htmlType="submit" disabled={!state?.loaded || busy}>Пополнить</Button></Col></Row></Form>
    </Card></Col><Col xs={24} lg={12}><Card title="Маршруты и тарифы">
      {routes.length ? <Table size="small" rowKey={route => `${route.fromWarehouseId}:${route.toWarehouseId}`} pagination={false} dataSource={routes} columns={[{ title: 'Маршрут', render: (_, route) => `${route.fromWarehouseId} → ${route.toWarehouseId}` }, { title: 'Цена / ед.', render: (_, route) => `${(route.costPerUnitKopecks / 100).toFixed(2)} ₽` }, { title: 'Время', render: (_, route) => `${route.durationMinutes} мин` }]} /> : <Empty description="Маршрутов пока нет" />}
      <Form layout="vertical" className="section-row" onFinish={values => void run(async () => { if (values.fromWarehouseId === values.toWarehouseId) throw new Error('Выберите два разных склада'); await api.saveRoute(values as Route, state!.version); setRoutes(await api.getRoutes()); }, 'Маршрут сохранён')}><strong>Добавить или изменить маршрут</strong><Row gutter={8} className="section-row"><Col xs={12} md={6}><Form.Item name="fromWarehouseId" rules={[{ required: true }]}><Select placeholder="Откуда" options={warehouseOptions} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="toWarehouseId" rules={[{ required: true }]}><Select placeholder="Куда" options={warehouseOptions} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="costPerUnitKopecks" rules={[{ required: true }]}><InputNumber min={0} precision={0} placeholder="Коп. / ед." style={{ width: '100%' }} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="durationMinutes" rules={[{ required: true }]}><InputNumber min={1} precision={0} placeholder="Минут" style={{ width: '100%' }} /></Form.Item></Col></Row><Button htmlType="submit" disabled={!state?.loaded || busy}>Сохранить маршрут</Button></Form>
    </Card></Col></Row>
  </div>;
}
