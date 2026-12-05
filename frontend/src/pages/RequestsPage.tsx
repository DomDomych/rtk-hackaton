import { useMemo, useRef, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Input, Modal, Row, Select, Space, Spin, Statistic, Table, Tag, Typography, message } from 'antd';
import { DownloadOutlined, FileAddOutlined } from '@ant-design/icons';
import type { ColumnsType } from 'antd/es/table';
import type { DispatcherApi, RequestDto, StateDto } from '../types';
import { MaterialList } from '../components/MaterialList';

const { Title, Text } = Typography;
const labels = { reserved: 'Резерв', waiting: 'Ожидает', waiting_delivery: 'Ожидает доставку', cancelled: 'Отменена' };
const colors = { reserved: 'success', waiting: 'warning', waiting_delivery: 'processing', cancelled: 'default' } as const;

export function RequestsPage({ api, state, setState, loading, setLoading, reload }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; loading: boolean; setLoading: (value: boolean) => void; reload: () => Promise<void>;
}) {
  const [filename, setFilename] = useState('Набор сервера');
  const [error, setError] = useState('');
  const [status, setStatus] = useState('all');
  const [material, setMaterial] = useState('');
  const [warehouseId, setWarehouseId] = useState('all');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const [messages, messageHolder] = message.useMessage();
  const [modal, modalHolder] = Modal.useModal();
  const selected = state?.requests.find(request => request.id === selectedId);
  const requests = useMemo(() => (state?.requests || []).filter(request => (status === 'all' || request.status === status) && (warehouseId === 'all' || request.warehouseId === warehouseId) && (!material || Object.keys(request.items).some(sku => sku.toLowerCase().includes(material.toLowerCase())))), [state, status, warehouseId, material]);
  const stock = (state?.stock || []).filter(item => warehouseId === 'all' || item.warehouseId === warehouseId);

  async function importFile(file: File) {
    setError(''); setLoading(true);
    try { setState(await api.importFile(file)); setFilename(file.name); setSelectedId(null); messages.success('Набор загружен и распределён'); }
    catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); if (fileInput.current) fileInput.current.value = ''; }
  }
  async function loadDemo() {
    try {
      const response = await fetch('/demo.json');
      if (!response.ok) throw new Error('Не удалось загрузить демонстрационный файл');
      await importFile(new File([await response.blob()], 'demo.json', { type: 'application/json' }));
    } catch (failure) { setError((failure as Error).message); }
  }
  async function cancel(request: RequestDto) {
    if (!state?.version) return;
    setError(''); setLoading(true);
    try {
      setState(state.mode === 'multi' ? await api.cancelRequest(request.id, state.version) : await api.cancelReservation(request.id, state.version));
      setSelectedId(null); messages.success(`Заявка ${request.id} обновлена`);
    } catch (failure) { setError((failure as Error).message); await reload(); }
    finally { setLoading(false); }
  }
  function confirmCancel(request: RequestDto) {
    modal.confirm({ title: `Отменить ${request.status === 'reserved' ? 'резерв' : 'заявку'} ${request.id}?`, content: 'Сервер пересчитает остатки и ожидающие заявки.', okText: 'Отменить', cancelText: 'Назад', okButtonProps: { danger: true }, onOk: () => cancel(request) });
  }
  async function download() {
    setError(''); setLoading(true);
    try {
      const url = URL.createObjectURL(await api.exportResult());
      const anchor = document.createElement('a'); anchor.href = url; anchor.download = 'reservation-result.json'; document.body.appendChild(anchor); anchor.click(); anchor.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60_000); messages.success('JSON скачан');
    } catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); }
  }
  const canCancel = (request: RequestDto) => state?.mode === 'multi' ? request.status !== 'cancelled' : request.status === 'reserved';
  const columns: ColumnsType<RequestDto> = [
    { title: 'Заявка', dataIndex: 'id', render: (id: string) => <button className="link-button" onClick={() => setSelectedId(id)}>{id}</button> },
    { title: 'Склад', dataIndex: 'warehouseId', render: (id: string) => state?.warehouses.find(warehouse => warehouse.id === id)?.name || id },
    { title: 'Приоритет', dataIndex: 'priority', render: (value: number) => <span className={`priority priority-${value}`}>P{value}</span> },
    { title: 'Потребность', render: (_, request) => <MaterialList items={request.items} /> },
    { title: 'Статус', dataIndex: 'status', render: (value: RequestDto['status']) => <Tag color={colors[value]}>{labels[value]}</Tag> },
    { title: 'Дефицит', render: (_, request) => <MaterialList items={request.shortages} deficit /> },
    { title: '', render: (_, request) => canCancel(request) && <Button size="small" danger disabled={loading} onClick={() => confirmCancel(request)}>Отменить</Button> },
  ];
  const count = (value: RequestDto['status']) => state?.requests.filter(request => request.status === value).length || 0;
  return <div className="page-content">{messageHolder}{modalHolder}
    <div className="page-heading"><div><div className="eyebrow">РАБОЧЕЕ МЕСТО ДИСПЕТЧЕРА</div><Title level={2}>Монтажные заявки</Title><Text type="secondary">Распределение материалов и контроль свободных остатков</Text></div><Tag className="mode-tag" color="blue">{state?.mode === 'multi' ? 'НЕСКОЛЬКО СКЛАДОВ' : 'ОДИН СКЛАД'}</Tag></div>
    {error && <Alert className="notice" type="error" showIcon message="Операция не выполнена" description={error} action={<Button size="small" onClick={() => void reload()}>Обновить</Button>} />}
    <Card className="toolbar-card"><div className="toolbar"><div><div className="eyebrow">ТЕКУЩИЙ НАБОР</div><strong>{state?.loaded ? filename : 'Набор не загружен'}</strong><div className="muted small">{state?.loaded ? `Версия ${state.version}` : 'Загрузите JSON, чтобы распределить материалы'}</div></div><Space wrap>
      <input ref={fileInput} type="file" accept=".json,application/json" className="visually-hidden" onChange={event => { const file = event.target.files?.[0]; if (file) void importFile(file); }} />
      <Button icon={<FileAddOutlined />} onClick={() => fileInput.current?.click()} loading={loading}>Загрузить JSON</Button><Button onClick={loadDemo} disabled={loading}>Загрузить демо</Button><Button type="primary" icon={<DownloadOutlined />} onClick={download} disabled={!state?.loaded || loading}>Скачать результат</Button>
    </Space></div></Card>
    <Row gutter={[16, 16]} className="stats-row"><Col xs={12} md={6}><Card><Statistic title="Всего заявок" value={state?.requests.length || 0} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="Зарезервировано" value={count('reserved')} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="Ожидают" value={count('waiting')} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="В доставке" value={count('waiting_delivery')} /></Card></Col></Row>
    <Row gutter={[18, 18]} align="top"><Col xs={24} xl={16}><Card className="data-card" title="Заявки" extra={state?.loaded && <Space wrap>{state.warehouses.length > 1 && <Select value={warehouseId} onChange={setWarehouseId} style={{ width: 160 }} options={[{ value: 'all', label: 'Все склады' }, ...state.warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name }))]} />}<Select value={status} onChange={setStatus} style={{ width: 165 }} options={[{ value: 'all', label: 'Все статусы' }, ...Object.entries(labels).map(([value, label]) => ({ value, label }))]} /><Input placeholder="Материал" allowClear value={material} onChange={event => setMaterial(event.target.value)} style={{ width: 145 }} /></Space>}><Spin spinning={loading}>{state?.loaded ? <Table rowKey="id" columns={columns} dataSource={requests} pagination={{ pageSize: 10, showSizeChanger: false }} scroll={{ x: 900 }} locale={{ emptyText: 'Нет заявок по выбранным фильтрам' }} /> : <Empty description="После загрузки набора здесь появятся заявки и дефициты" />}</Spin></Card></Col><Col xs={24} xl={8}><Card className="data-card" title="Свободные остатки" extra={state?.loaded && <Tag>{stock.length} позиций</Tag>}>{state?.loaded ? <div className="stock-list">{stock.map(item => <div className="stock-line" key={`${item.warehouseId}:${item.sku}`}><div><strong>{item.sku}</strong><span>{state.warehouses.find(warehouse => warehouse.id === item.warehouseId)?.name || item.warehouseId} · всего {item.onHand} · резерв {item.reserved} · удержано {item.held}</span></div><strong className={item.free === 0 ? 'stock-zero' : 'stock-number'}>{item.free}</strong></div>)}</div> : <Empty description="Остатки появятся после импорта" />}{state?.loaded && <p className="footnote">Свободно для новых заявок. Сумма дефицитов не является планом закупки.</p>}</Card></Col></Row>
    <Modal title={selected ? `Заявка ${selected.id}` : ''} open={!!selected} onCancel={() => setSelectedId(null)} footer={selected && canCancel(selected) ? <Button danger disabled={loading} onClick={() => { setSelectedId(null); confirmCancel(selected); }}>Отменить</Button> : null}>{selected && <div className="details"><p><Tag color={colors[selected.status]}>{labels[selected.status]}</Tag><span className="muted">Приоритет {selected.priority} · склад {selected.warehouseId}</span></p><h4>Потребность</h4><MaterialList items={selected.items} /><h4>Недостаёт</h4><MaterialList items={selected.shortages} deficit empty="Нет дефицита" /></div>}</Modal>
  </div>;
}
