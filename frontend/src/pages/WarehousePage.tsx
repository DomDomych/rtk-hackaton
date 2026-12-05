import { useEffect, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Form, InputNumber, Row, Select, Space, Table, Tag, Typography, message } from 'antd';
import type { DispatcherApi, LogisticsPlanDto, WarehouseStateDto } from '../types';
import { MaterialList } from '../components/MaterialList';

const { Title, Text } = Typography;
export function WarehousePage({ api, logisticsEnabled = true }: { api: DispatcherApi; logisticsEnabled?: boolean }) {
  const [state, setState] = useState<WarehouseStateDto | null>(null);
  const [plan, setPlan] = useState<LogisticsPlanDto | null>(null);
  const [warehouseId, setWarehouseId] = useState('A');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [form] = Form.useForm();
  const [messageApi, contextHolder] = message.useMessage();
  useEffect(() => { api.getWarehouseState?.().then(setState).catch(e => setError((e as Error).message)); }, [api]);

  async function run(action: () => Promise<WarehouseStateDto>, success: string) {
    setBusy(true); setError('');
    try { setState(await action()); setPlan(null); messageApi.success(success); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  const selected = state?.warehouses.find(w => w.id === warehouseId);
  return <div className="page-content">
    {contextHolder}
    <div className="page-heading"><div><div className="eyebrow">РАСШИРЕНИЕ · СИНТЕТИЧЕСКИЕ ДАННЫЕ</div><Title level={2}>Склады и перемещения</Title><Text type="secondary">Отдельная симуляция. Не меняет основной набор заявок.</Text></div><Tag color="purple" className="mode-tag">СИМУЛЯЦИЯ</Tag></div>
    <Alert className="notice" showIcon type="info" message="Дополнительный сценарий" description="План строится жадно по условной стоимости. Результат — прогноз, который проверяется целиком при применении. Это не официальный расчёт и не часть обязательного импорта." />
    {error && <Alert className="notice" showIcon type="error" message={error} />}
    <Row gutter={[18, 18]}><Col xs={24} lg={9}><Card title="Свободные остатки" extra={<Select value={warehouseId} onChange={setWarehouseId} options={state?.warehouses.map(w => ({ value: w.id, label: w.name }))} style={{ width: 140 }} />}>
      {selected ? <div className="stock-list">{Object.entries(selected.free).sort(([a], [b]) => a.localeCompare(b)).map(([sku, quantity]) => <div className="stock-line" key={sku}><strong>{sku}</strong><strong className="stock-number">{quantity}</strong></div>)}</div> : <Empty />}
    </Card></Col><Col xs={24} lg={15}><Card title="Ручное перемещение"><Form form={form} layout="vertical" onFinish={values => void run(() => api.transfer!(values), 'Материал перемещён')} initialValues={{ fromWarehouseId: 'B', toWarehouseId: 'A', sku: 'CORD', quantity: 1 }}>
      <Row gutter={12}><Col xs={12} md={6}><Form.Item name="fromWarehouseId" label="Откуда" rules={[{ required: true }]}><Select options={state?.warehouses.map(w => ({ value: w.id, label: w.name }))} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="toWarehouseId" label="Куда" rules={[{ required: true }]}><Select options={state?.warehouses.map(w => ({ value: w.id, label: w.name }))} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="sku" label="Материал" rules={[{ required: true }]}><Select options={[...new Set(state?.warehouses.flatMap(w => Object.keys(w.free)) || [])].map(sku => ({ value: sku, label: sku }))} /></Form.Item></Col><Col xs={12} md={6}><Form.Item name="quantity" label="Количество" rules={[{ required: true }]}><InputNumber min={1} precision={0} style={{ width: '100%' }} /></Form.Item></Col></Row>
      <Button type="primary" htmlType="submit" loading={busy}>Переместить</Button>
    </Form></Card></Col></Row>
    <Row gutter={[18, 18]} className="section-row"><Col xs={24} lg={9}><Card title="Ожидающие заявки" extra={<Tag>{state?.waitingRequests.length || 0}</Tag>}>
      {state?.waitingRequests.length ? state.waitingRequests.map(r => <div className="waiting-card" key={r.id}><strong>{r.id}</strong> <Tag>Склад {r.warehouseId}</Tag><div className="muted small">Приоритет {r.priority} · требуется</div><MaterialList items={r.items} /><div className="muted small">Недостаёт</div><MaterialList items={r.shortages} deficit /></div>) : <Empty description="Ожидающих заявок нет" />}
    </Card></Col><Col xs={24} lg={15}><Card title="Логистический план" extra={<Button disabled={!logisticsEnabled} onClick={() => { setBusy(true); api.planLogistics?.().then(setPlan).catch(e => setError((e as Error).message)).finally(() => setBusy(false)); }} loading={busy}>Рассчитать план</Button>}>
      {plan ? <><div className="plan-summary"><span>Версия снимка: <strong>{plan.revision}</strong></span><span>Условная стоимость: <strong>{plan.totalCost}</strong></span></div><Table rowKey="key" size="small" pagination={false} dataSource={plan.transfers.map((transfer, index) => ({ ...transfer, key: index }))} columns={[{ title: 'Откуда → куда', render: (_, t) => `${t.fromWarehouseId} → ${t.toWarehouseId}` }, { title: 'Материал', dataIndex: 'sku' }, { title: 'Кол-во', dataIndex: 'quantity' }, { title: 'Цена / ед.', dataIndex: 'unitCost' }]} /><p className="footnote">Могут быть обеспечены: {plan.potentiallyCoveredRequestIds.join(', ') || 'нет'}. Не обеспечены: {plan.unresolvedRequestIds.join(', ') || 'нет'}.</p><Button type="primary" disabled={!plan.transfers.length || busy} onClick={() => void run(() => api.applyPlan!(plan), 'План применён целиком')}>Применить план</Button></> : <Empty description={logisticsEnabled ? 'Рассчитайте план для текущего снимка' : 'Сервер не поддерживает расчёт плана'} />}
    </Card></Col></Row>
  </div>;
}
