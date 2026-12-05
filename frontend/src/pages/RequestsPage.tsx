import { useMemo, useRef, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Form, Input, InputNumber, Modal, Row, Select, Space, Spin, Statistic, Table, Tag, Typography, message } from 'antd';
import { DownloadOutlined, FileAddOutlined, PlusOutlined } from '@ant-design/icons';
import type { ColumnsType } from 'antd/es/table';
import type { DispatcherApi, ItemQuantity, RequestDto, StateDto } from '../types';
import { MaterialList } from '../components/MaterialList';
import { RequestDetail } from '../components/RequestDetail';

const { Title, Text } = Typography;
const labels = { reserved: 'В резерве', waiting: 'Нужны материалы', waiting_delivery: 'В доставке', cancelled: 'Отменена', completed: 'Выполнена' };
const colors = { reserved: 'cyan', waiting: 'warning', waiting_delivery: 'processing', cancelled: 'default', completed: 'success' } as const;
const warehouseCount = (count: number) => `${count} ${count % 10 === 1 && count % 100 !== 11 ? 'склад' : count % 10 >= 2 && count % 10 <= 4 && (count % 100 < 12 || count % 100 > 14) ? 'склада' : 'складов'}`;

type NewRequest = { id: string; warehouseId: string; priority: number; items: ItemQuantity[] };

export function RequestsPage({ api, state, setState, loading, setLoading, reload, createOpen, setCreateOpen }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; loading: boolean;
  setLoading: (value: boolean) => void; reload: () => Promise<void>; createOpen: boolean; setCreateOpen: (value: boolean) => void;
}) {
  const [filename, setFilename] = useState('Рабочий набор');
  const [error, setError] = useState('');
  const [status, setStatus] = useState('all');
  const [material, setMaterial] = useState('');
  const [warehouseId, setWarehouseId] = useState('all');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [form] = Form.useForm<NewRequest>();
  const fileInput = useRef<HTMLInputElement>(null);
  const [messages, messageHolder] = message.useMessage();
  const selected = state?.requests.find(request => request.id === selectedId);
  const requests = useMemo(() => (state?.requests || []).filter(request => (status === 'all' || request.status === status) && (warehouseId === 'all' || request.warehouseId === warehouseId) && (!material || Object.keys(request.items).some(sku => sku.toLowerCase().includes(material.toLowerCase())))), [state, status, warehouseId, material]);
  const stock = (state?.stock || []).filter(item => warehouseId === 'all' || item.warehouseId === warehouseId);
  const warehouseName = (id: string) => state?.warehouses.find(warehouse => warehouse.id === id)?.name || id;

  async function importFile(file: File) {
    setError(''); setLoading(true);
    try {
      let multi = false;
      try { multi = Array.isArray(JSON.parse(await file.text()).warehouses); } catch { multi = false; }
      setState(await api.importFile(file, multi));
      setFilename(file.name); setSelectedId(null); messages.success('Набор загружен');
    } catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); if (fileInput.current) fileInput.current.value = ''; }
  }

  async function loadExample(path: string) {
    try {
      const response = await fetch(path);
      if (!response.ok) throw new Error('Не удалось загрузить пример');
      await importFile(new File([await response.blob()], path.split('/').pop() || 'demo.json', { type: 'application/json' }));
    } catch (failure) { setError((failure as Error).message); }
  }

  async function createRequest(values: NewRequest) {
    if (!state?.loaded) return;
    setLoading(true); setError('');
    try {
      setState(await api.createRequest(values, state.version));
      setCreateOpen(false); form.resetFields(); setSelectedId(values.id); messages.success('Заявка создана');
    } catch (failure) { setError((failure as Error).message); await reload(); }
    finally { setLoading(false); }
  }

  function download(path: string, name: string) {
    const anchor = document.createElement('a');
    anchor.href = path; anchor.download = name;
    document.body.appendChild(anchor); anchor.click(); anchor.remove();
  }

  const columns: ColumnsType<RequestDto> = [
    { title: 'Заявка', dataIndex: 'id', render: (id: string) => <button className="link-button" onClick={() => setSelectedId(id)}>{id}</button> },
    { title: 'Склад назначения', dataIndex: 'warehouseId', render: warehouseName },
    { title: 'Приоритет', dataIndex: 'priority', render: (value: number) => value },
    { title: 'Материалы', render: (_, request) => <MaterialList items={request.items} /> },
    { title: 'Статус', dataIndex: 'status', render: (value: RequestDto['status']) => <Tag color={colors[value]}>{labels[value]}</Tag> },
    { title: 'Не хватает', render: (_, request) => <MaterialList items={request.shortages} deficit empty="—" /> },
    { title: '', render: (_, request) => <Button size="small" onClick={() => setSelectedId(request.id)}>Открыть</Button> },
  ];
  const count = (value: RequestDto['status']) => state?.requests.filter(request => request.status === value).length || 0;

  return <div className="page-content requests-page">{messageHolder}
    <div className="page-heading"><div><div className="eyebrow">РАБОЧЕЕ МЕСТО</div><Title level={2}>Заявки</Title><Text type="secondary">Откройте заявку, чтобы управлять резервом, перевозкой и приёмкой</Text></div>{state?.loaded && <Tag className="mode-tag">{warehouseCount(state.warehouses.length)}</Tag>}</div>
    {error && <Alert className="notice" type="error" showIcon message={error} action={<Button size="small" onClick={() => void reload()}>Обновить</Button>} />}
    <Card className="toolbar-card"><div className="toolbar"><div><div className="eyebrow">ДАННЫЕ</div><strong>{state?.loaded ? filename : 'Начните с загрузки набора'}</strong><div className="muted small">{state?.loaded ? `Версия ${state.version} · ${warehouseCount(state.warehouses.length)}` : 'Подходит файл с одним или несколькими складами'}</div></div><Space wrap>
      <input ref={fileInput} type="file" accept=".json,application/json" className="visually-hidden" onChange={event => { const file = event.target.files?.[0]; if (file) void importFile(file); }} />
      <Button icon={<FileAddOutlined />} onClick={() => fileInput.current?.click()} loading={loading}>Загрузить JSON</Button>
      <Button onClick={() => void loadExample('/multi-demo.json')} disabled={loading}>Пример с несколькими складами</Button>
      <Button type="primary" icon={<PlusOutlined />} disabled={!state?.loaded || loading} onClick={() => setCreateOpen(true)}>Создать заявку</Button>
    </Space></div></Card>
    {!state?.loaded ? <Card className="onboarding-card"><div className="onboarding-steps"><div><strong>1. Загрузите данные</strong><span>JSON с заявками и остатками</span></div><div><strong>2. Откройте заявку</strong><span>Посмотрите резерв и дефицит</span></div><div><strong>3. Управляйте доставкой</strong><span>План и приёмка находятся в заявке</span></div></div><Button onClick={() => void loadExample('/demo.json')} disabled={loading}>Попробовать пример с одним складом</Button></Card> : <>
      <Row gutter={[12, 12]} className="stats-row"><Col xs={12} lg={6}><Card><Statistic title="Всего" value={state.requests.length} /></Card></Col><Col xs={12} lg={6}><Card><Statistic title="Ждут материалы" value={count('waiting')} /></Card></Col><Col xs={12} lg={6}><Card><Statistic title="В доставке" value={count('waiting_delivery')} /></Card></Col><Col xs={12} lg={6}><Card><Statistic title="Выполнены" value={count('completed')} /></Card></Col></Row>
      <Card className="data-card" title="Список заявок" extra={<Space wrap>{state.warehouses.length > 1 && <Select value={warehouseId} onChange={setWarehouseId} style={{ width: 170 }} options={[{ value: 'all', label: 'Все склады' }, ...state.warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name }))]} />}<Select value={status} onChange={setStatus} style={{ width: 160 }} options={[{ value: 'all', label: 'Все статусы' }, ...Object.entries(labels).map(([value, label]) => ({ value, label }))]} /><Input placeholder="Код материала" allowClear value={material} onChange={event => setMaterial(event.target.value)} style={{ width: 150 }} /></Space>}>
        <Spin spinning={loading}><div className="desktop-request-table"><Table rowKey="id" columns={columns} dataSource={requests} pagination={{ pageSize: 10, showSizeChanger: false }} scroll={{ x: 900 }} locale={{ emptyText: 'Заявок по фильтрам нет' }} /></div><div className="mobile-request-list">{requests.length ? requests.map(request => <button className="mobile-request" key={request.id} onClick={() => setSelectedId(request.id)}><span><strong>{request.id}</strong><small>{warehouseName(request.warehouseId)}</small></span><Tag color={colors[request.status]}>{labels[request.status]}</Tag><span className="mobile-request-items"><MaterialList items={request.items} /></span></button>) : <Empty description="Заявок по фильтрам нет" />}</div></Spin>
      </Card>
      <Card className="stock-overview" title="Свободные остатки" extra={<Button type="link" onClick={() => download('/api/inventory/requests/export', 'requests.json')} icon={<DownloadOutlined />}>Выгрузить заявки</Button>}><div className="stock-overview-grid">{stock.length ? stock.map(item => <div key={`${item.warehouseId}:${item.sku}`} className="stock-chip"><strong>{item.sku}</strong><span>{warehouseName(item.warehouseId)}</span><b>{item.free} свободно</b></div>) : <Empty description="Остатков пока нет" />}</div></Card>
    </>}
    <RequestDetail request={selected} state={state} api={api} onClose={() => setSelectedId(null)} setState={setState} reload={reload} />
    <Modal title="Новая заявка" open={createOpen} onCancel={() => setCreateOpen(false)} onOk={() => form.submit()} okText="Создать" cancelText="Закрыть" okButtonProps={{ disabled: !state?.loaded, loading }} destroyOnClose>{!state?.loaded && <Alert type="info" showIcon message="Сначала создайте склад или загрузите набор данных" className="notice" />}
      <Form form={form} layout="vertical" onFinish={values => void createRequest(values)} initialValues={{ priority: 2, warehouseId: state?.warehouses[0]?.id, items: [{ sku: '', quantity: 1 }] }}><Form.Item name="id" label="Номер заявки" rules={[{ required: true, message: 'Укажите номер' }]}><Input placeholder="Например, R105" maxLength={128} /></Form.Item><Row gutter={12}><Col xs={24} sm={14}><Form.Item name="warehouseId" label="Склад назначения" rules={[{ required: true, message: 'Выберите склад' }]}><Select options={state?.warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name }))} /></Form.Item></Col><Col xs={24} sm={10}><Form.Item name="priority" label="Приоритет" rules={[{ required: true }]}><InputNumber min={1} max={100} precision={0} style={{ width: '100%' }} /></Form.Item></Col></Row><strong>Материалы</strong><Form.List name="items">{(fields, { add, remove }) => <>{fields.map(field => <Row gutter={8} key={field.key}><Col span={14}><Form.Item name={[field.name, 'sku']} rules={[{ required: true, message: 'Укажите код' }]}><Input placeholder="Код материала" /></Form.Item></Col><Col span={7}><Form.Item name={[field.name, 'quantity']} rules={[{ required: true }]}><InputNumber min={1} precision={0} style={{ width: '100%' }} /></Form.Item></Col><Col span={3}><Button disabled={fields.length === 1} onClick={() => remove(field.name)}>×</Button></Col></Row>)}<Button onClick={() => add({ sku: '', quantity: 1 })}>Добавить материал</Button></>}</Form.List></Form>
    </Modal>
  </div>;
}
