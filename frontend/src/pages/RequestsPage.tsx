import { useMemo, useRef, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Input, Modal, Row, Select, Space, Spin, Statistic, Table, Tag, Typography, message } from 'antd';
import { DownloadOutlined, FileAddOutlined, InboxOutlined } from '@ant-design/icons';
import type { ColumnsType } from 'antd/es/table';
import type { DispatcherApi, RequestDto, StateDto } from '../types';
import { MaterialList } from '../components/MaterialList';

const { Title, Text } = Typography;
const statusText = { reserved: 'Резерв', waiting: 'Ожидает', cancelled: 'Отменена' };
const statusColor = { reserved: 'success', waiting: 'warning', cancelled: 'default' } as const;

export function RequestsPage({ api, state, setState, loading, setLoading, reload, mode }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; loading: boolean; setLoading: (value: boolean) => void; reload: () => void; mode: 'mock' | 'http';
}) {
  const [fileName, setFileName] = useState('Набор не загружен');
  const [error, setError] = useState('');
  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [materialFilter, setMaterialFilter] = useState('');
  const [selected, setSelected] = useState<RequestDto | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const [messageApi, contextHolder] = message.useMessage();
  const [modal, modalContextHolder] = Modal.useModal();

  const requests = useMemo(() => (state?.requests || []).filter(r =>
    (statusFilter === 'all' || r.status === statusFilter) && (!materialFilter || Object.keys(r.items).some(sku => sku.toLowerCase().includes(materialFilter.toLowerCase())))
  ), [state, statusFilter, materialFilter]);

  async function importFile(file: File) {
    setError(''); setLoading(true);
    try { setState(await api.importFile(file)); setFileName(file.name); setSelected(null); messageApi.success('Набор загружен и распределён'); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); if (inputRef.current) inputRef.current.value = ''; }
  }

  async function loadDemo() {
    try {
      const response = await fetch('/demo.json');
      if (!response.ok) throw new Error('Не удалось загрузить демонстрационный файл');
      await importFile(new File([await response.blob()], 'demo.json', { type: 'application/json' }));
    } catch (e) { setError((e as Error).message); }
  }

  async function cancel(id: string) {
    setError(''); setLoading(true);
    try { setState(await api.cancelReservation(id)); setSelected(null); messageApi.success(`Резерв ${id} отменён, ожидающие заявки проверены`); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }

  function confirmCancel(id: string) {
    modal.confirm({ title: `Отменить резерв ${id}?`, content: 'Материалы вернутся на склад и будут предложены ожидающим заявкам. Другие резервы сохранятся.', okText: 'Отменить резерв', cancelText: 'Назад', okButtonProps: { danger: true }, onOk: () => cancel(id) });
  }

  async function download() {
    setError(''); setLoading(true);
    try {
      const blob = await api.exportResult();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a'); a.href = url; a.download = mode === 'mock' ? 'mock-result.json' : 'result.json'; document.body.appendChild(a); a.click(); a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
      messageApi.success('JSON скачан');
    } catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }

  const columns: ColumnsType<RequestDto> = [
    { title: 'Заявка', dataIndex: 'id', key: 'id', render: (id: string) => <button className="link-button" onClick={() => setSelected(state?.requests.find(r => r.id === id) || null)}>{id}</button> },
    { title: 'Приоритет', dataIndex: 'priority', key: 'priority', width: 110, render: (value: number) => <span className={`priority priority-${value}`}>P{value}</span> },
    { title: 'Позиций', key: 'positions', width: 100, render: (_, r) => Object.keys(r.items).length },
    { title: 'Статус', dataIndex: 'status', key: 'status', width: 130, render: (value: RequestDto['status']) => <Tag color={statusColor[value]}>{statusText[value]}</Tag> },
    { title: 'Дефицит', key: 'shortages', render: (_, r) => <MaterialList items={r.shortages} deficit empty={r.status === 'waiting' ? 'Нет дефицита' : '—'} /> },
    { title: '', key: 'actions', width: 135, render: (_, r) => r.status === 'reserved' && <Button size="small" danger disabled={loading} onClick={() => confirmCancel(r.id)}>Отменить</Button> },
  ];

  const counts = { reserved: state?.requests.filter(r => r.status === 'reserved').length || 0, waiting: state?.requests.filter(r => r.status === 'waiting').length || 0, cancelled: state?.requests.filter(r => r.status === 'cancelled').length || 0 };
  return <div className="page-content">
    {contextHolder}
    {modalContextHolder}
    <div className="page-heading"><div><div className="eyebrow">РАБОЧЕЕ МЕСТО ДИСПЕТЧЕРА</div><Title level={2}>Монтажные заявки</Title><Text type="secondary">Распределение материалов и контроль свободных остатков</Text></div><Tag className="mode-tag" color={mode === 'mock' ? 'purple' : 'blue'}>{mode === 'mock' ? 'СИМУЛЯЦИЯ · MOCK' : 'СЕРВЕР · HTTP'}</Tag></div>
    {mode === 'mock' && <Alert className="notice" type="info" showIcon message="Демонстрационный режим" description="Расчёт выполняется локально. Формат скачиваемого JSON предварительный и не является эталоном организаторов." />}
    {error && <Alert className="notice" type="error" showIcon message="Операция не выполнена" description={error} action={<Button size="small" onClick={() => { setError(''); reload(); }}>Обновить</Button>} />}
    <Card className="toolbar-card"><div className="toolbar"><div><div className="eyebrow">ТЕКУЩИЙ НАБОР</div><strong>{state?.loaded ? (fileName === 'Набор не загружен' ? 'Набор сервера' : fileName) : 'Набор не загружен'}</strong><div className="muted small">{state?.loaded ? `Версия ${state.revision} · данные текущего сеанса` : 'Загрузите JSON, чтобы распределить материалы'}</div></div><Space wrap>
      <input ref={inputRef} type="file" accept=".json,application/json" className="visually-hidden" onChange={e => { const f = e.target.files?.[0]; if (f) void importFile(f); }} />
      <Button icon={<FileAddOutlined />} onClick={() => inputRef.current?.click()} loading={loading}>Загрузить JSON</Button>
      {mode === 'mock' && <Button onClick={loadDemo} disabled={loading}>Загрузить демо</Button>}
      <Button type="primary" icon={<DownloadOutlined />} onClick={download} disabled={!state?.loaded || loading}>Скачать результат</Button>
    </Space></div></Card>
    <Row gutter={[16, 16]} className="stats-row"><Col xs={12} md={6}><Card><Statistic title="Всего заявок" value={state?.requests.length || 0} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="Зарезервировано" value={counts.reserved} valueStyle={{ color: '#237650' }} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="Ожидают" value={counts.waiting} valueStyle={{ color: '#b76a22' }} /></Card></Col><Col xs={12} md={6}><Card><Statistic title="Отменено" value={counts.cancelled} /></Card></Col></Row>
    <Row gutter={[18, 18]} align="top"><Col xs={24} xl={16}><Card className="data-card" title="Заявки" extra={state?.loaded && <Space><Select value={statusFilter} onChange={setStatusFilter} style={{ width: 145 }} options={[{ value: 'all', label: 'Все статусы' }, { value: 'reserved', label: 'Резерв' }, { value: 'waiting', label: 'Ожидает' }, { value: 'cancelled', label: 'Отменена' }]} /><Input placeholder="Материал" allowClear value={materialFilter} onChange={e => setMaterialFilter(e.target.value)} style={{ width: 145 }} /></Space>}>
      <Spin spinning={loading}>{state?.loaded ? <Table rowKey="id" columns={columns} dataSource={requests} pagination={{ pageSize: 10, showSizeChanger: false }} scroll={{ x: 700 }} locale={{ emptyText: 'Нет заявок по выбранным фильтрам' }} /> : <Empty image={<InboxOutlined className="empty-icon" />} description="После загрузки набора здесь появятся заявки и дефициты" />}</Spin>
    </Card></Col><Col xs={24} xl={8}><Card className="data-card" title="Свободные остатки" extra={state?.loaded && <Tag>{Object.keys(state.free).length} SKU</Tag>}>
      {state?.loaded ? <div className="stock-list">{Object.entries(state.free).sort(([a], [b]) => a.localeCompare(b)).map(([sku, free]) => <div className="stock-line" key={sku}><div><strong>{sku}</strong><span>Всего: {state.stock[sku] ?? '—'}</span></div><strong className={free === 0 ? 'stock-zero' : 'stock-number'}>{free}</strong></div>)}</div> : <Empty description="Остатки появятся после импорта" />}
      {state?.loaded && <p className="footnote">Свободно для новых заявок. Сумма дефицитов не является планом закупки.</p>}
    </Card></Col></Row>
    <Modal title={selected ? `Заявка ${selected.id}` : ''} open={!!selected} onCancel={() => setSelected(null)} footer={selected?.status === 'reserved' ? <Button danger disabled={loading} onClick={() => { const id = selected.id; setSelected(null); confirmCancel(id); }}>Отменить резерв</Button> : null}>
      {selected && <div className="details"><p><Tag color={statusColor[selected.status]}>{statusText[selected.status]}</Tag><span className="muted">Приоритет {selected.priority}</span></p><h4>Потребность</h4><MaterialList items={selected.items} /><h4>Недостаёт</h4><MaterialList items={selected.shortages} deficit empty="Нет дефицита" /></div>}
    </Modal>
  </div>;
}
