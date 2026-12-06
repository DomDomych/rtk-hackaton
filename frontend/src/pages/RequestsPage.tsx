import { useRef, useState } from 'react';
import { Alert, Button, Card, Checkbox, Col, DatePicker, Input, Popover, Row, Select, Space, Spin, Statistic, Table, Tag, Typography, message } from 'antd';
import { DownloadOutlined, FileAddOutlined, FilterOutlined, PlusOutlined } from '@ant-design/icons';
import dayjs, { type Dayjs } from 'dayjs';
import type { ColumnsType } from 'antd/es/table';
import type { DispatcherApi, ImportReport, RequestDto, RequestInput, RequestStatus, StateDto } from '../types';
import { MaterialList } from '../components/MaterialList';
import { RequestDetail } from '../components/RequestDetail';
import { RequestForm } from '../components/RequestForm';
import { StockOverview } from '../components/StockOverview';

const { Title, Text } = Typography;
const labels: Record<RequestStatus, string> = {
  reserved: 'В резерве', waiting: 'Нужны материалы', waiting_delivery: 'В доставке', cancelled: 'Отменена', completed: 'Выполнена',
};
const colors = { reserved: 'cyan', waiting: 'warning', waiting_delivery: 'processing', cancelled: 'default', completed: 'success' };
const compare = (left: string, right: string) => left.localeCompare(right, 'ru', { numeric: true });
const missing = (request: RequestDto) => Object.values(request.shortages).reduce((sum, quantity) => sum + quantity, 0);

export function RequestsPage({ api, state, setState, loading, setLoading, reload }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; loading: boolean;
  setLoading: (value: boolean) => void; reload: () => Promise<void>;
}) {
  const [createOpen, setCreateOpen] = useState(false);
  const [importReport, setImportReport] = useState<ImportReport>();
  const [filename, setFilename] = useState('Рабочий набор');
  const [error, setError] = useState('');
  const [status, setStatus] = useState<RequestStatus>();
  const [material, setMaterial] = useState<string>();
  const [warehouseId, setWarehouseId] = useState<string>();
  const [priority, setPriority] = useState<number>();
  const [createdRange, setCreatedRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);
  const [query, setQuery] = useState('');
  const [shortage, setShortage] = useState(false);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const [messages, messageHolder] = message.useMessage();
  const names = new Map(state?.materials.map(({ sku, name }) => [sku, name]));
  const warehouseNames = new Map(state?.warehouses.map(({ id, name }) => [id, name]));
  const warehouseName = (id: string) => warehouseNames.get(id) ?? id;
  const source = state?.requests ?? [];
  const officialWarehouse = state?.warehouses.some(warehouse => warehouse.id === 'default');
  const resultURL = officialWarehouse ? '/api/inventory/export?warehouseId=default' : '/api/inventory/export';
  const selected = source.find(request => request.id === selectedId);
  const count = (value: RequestStatus) => source.filter(request => request.status === value).length;
  const from = createdRange?.[0]?.startOf('day').valueOf() ?? -Infinity;
  const until = createdRange?.[1]?.add(1, 'day').startOf('day').valueOf() ?? Infinity;
  const filterDate = from !== -Infinity || until !== Infinity;
  const activeFilters = [status, material, warehouseId, priority, filterDate ? true : undefined, shortage ? true : undefined]
    .filter(value => value !== undefined).length;
  const requests = source.filter(request =>
    request.id.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()) &&
    (!status || request.status === status) &&
    (!warehouseId || request.warehouseId === warehouseId) &&
    (!material || Object.hasOwn(request.items, material)) &&
    (priority === undefined || request.priority === priority) &&
    (!shortage || missing(request) > 0) &&
    (!filterDate || (request.createdAt && Date.parse(request.createdAt) >= from && Date.parse(request.createdAt) < until)));

  function resetFilters() {
    setStatus(undefined);
    setMaterial(undefined);
    setWarehouseId(undefined);
    setPriority(undefined);
    setCreatedRange(null);
    setQuery('');
    setShortage(false);
  }

  async function importFile(file: File) {
    setError('');
    setImportReport(undefined);
    setLoading(true);
    try {
      let multi = false;
      try {
        multi = Array.isArray(JSON.parse(await file.text())?.warehouses);
      } catch {
        multi = false;
      }
      const updated = await api.importFile(file, multi);
      setState(updated);
      setFilename(file.name);
      setImportReport(updated.importReport);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setLoading(false);
      if (fileInput.current) fileInput.current.value = '';
    }
  }

  async function createRequest(values: RequestInput) {
    if (!state?.warehouses.length) return;
    setState(await api.createRequest(values, state.version));
    setCreateOpen(false);
    setSelectedId(values.id);
    messages.success('Заявка создана');
  }

  const columns: ColumnsType<RequestDto> = [
    { title: 'Заявка', dataIndex: 'id', sorter: (a, b) => compare(a.id, b.id),
      render: (id: string) => <button className="link-button" onClick={() => setSelectedId(id)}>{id}</button> },
    { title: 'Создана', dataIndex: 'createdAt', width: 116,
      sorter: (a, b) => (a.createdAt ? Date.parse(a.createdAt) : -Infinity) - (b.createdAt ? Date.parse(b.createdAt) : -Infinity) || 0,
      render: (value?: string) => value
        ? <time className="request-date" dateTime={value} title={dayjs(value).format('DD.MM.YYYY HH:mm')}>{dayjs(value).format('DD.MM.YYYY')}</time>
        : <span className="muted" title="Дата создания неизвестна">—</span> },
    { title: 'Склад', dataIndex: 'warehouseId', sorter: (a, b) => compare(warehouseName(a.warehouseId), warehouseName(b.warehouseId)), render: warehouseName },
    { title: 'Приоритет', dataIndex: 'priority', sorter: (a, b) => a.priority - b.priority },
    { title: 'Материалы', render: (_, request) => <MaterialList names={names} items={request.items} /> },
    { title: 'Статус', dataIndex: 'status', sorter: (a, b) => compare(labels[a.status], labels[b.status]),
      render: (value: RequestStatus) => <Tag color={colors[value]}>{labels[value]}</Tag> },
    { title: 'Дефицит', sorter: (a, b) => missing(a) - missing(b),
      render: (_, request) => <MaterialList names={names} items={request.shortages} deficit /> },
  ];

  return <div className="page-content requests-page">{messageHolder}
    <div className="page-heading"><div>
      <Title level={2}>Заявки</Title><Text type="secondary">Резервирование, перевозки и приёмка материалов</Text>
    </div>{state?.loaded && <Tag className="mode-tag">Складов {state.warehouses.length}</Tag>}</div>
    {importReport && <Alert className="notice" showIcon closable onClose={() => setImportReport(undefined)}
      type={importReport.skippedRequestIds.length || !importReport.changed ? 'warning' : 'success'}
      message={importReport.changed
        ? `Импорт завершён. Добавлено заявок: ${importReport.addedRequests}, складов: ${importReport.addedWarehouses}`
        : 'Импорт завершён без изменений'}
      description={<>
        {importReport.skippedRequestIds.length > 0 && <div>
          Пропущено заявок с существующим ID: {importReport.skippedRequestIds.length}.
          <div className="import-skipped">{importReport.skippedRequestIds.join(', ')}</div>
        </div>}
        {importReport.skippedStockRows > 0 && <div>Сохранены остатки на существующих складах. Пропущено строк: {importReport.skippedStockRows}.</div>}
      </>} />}
    {error && <Alert className="notice" type="error" showIcon message={error}
      action={<Button size="small" onClick={() => void reload()}>Обновить</Button>} />}
    <Card className="toolbar-card"><div className="toolbar">
      <div><strong>{state?.loaded ? filename : 'Начните с загрузки набора'}</strong>
        <div className="muted small">{state?.loaded ? `Версия ${state.version}` : 'Подходит JSON с одним или несколькими складами'}</div></div>
      <Space wrap>
        <input ref={fileInput} type="file" accept=".json,application/json" className="visually-hidden" aria-label="Файл JSON"
          onChange={event => { const file = event.target.files?.[0]; if (file) void importFile(file); }} />
        <Button icon={<FileAddOutlined />} onClick={() => fileInput.current?.click()} loading={loading}>Импорт JSON</Button>
        <Button type="primary" icon={<PlusOutlined />} disabled={!state?.warehouses.length || loading}
          onClick={() => setCreateOpen(true)}>Создать заявку</Button>
      </Space>
    </div></Card>
    {!state?.loaded ? <Card className="onboarding-card">
      <Text type="secondary">Импортируйте свой JSON или откройте «Тестовые данные» для демонстрации.</Text>
    </Card> : <>
      <Row gutter={[12, 12]} className="stats-row">
        <Col xs={12} lg={6}><Card size="small"><Statistic title="Всего" value={source.length} /></Card></Col>
        <Col xs={12} lg={6}><Card size="small"><Statistic title="Ждут материалы" value={count('waiting')} /></Card></Col>
        <Col xs={12} lg={6}><Card size="small"><Statistic title="В доставке" value={count('waiting_delivery')} /></Card></Col>
        <Col xs={12} lg={6}><Card size="small"><Statistic title="Выполнены" value={count('completed')} /></Card></Col>
      </Row>
      <div className="requests-workspace">
        <Card className="data-card" title="Список заявок" size="small"
          extra={<Space wrap>
            <Button type="link" href="/api/inventory/requests/export" download>Выгрузить заявки</Button>
            <Button type="primary" href={resultURL} download icon={<DownloadOutlined />}>Выгрузить результат</Button>
          </Space>}>
          <div className="filter-bar">
            <Input placeholder="Номер заявки" aria-label="Номер заявки" allowClear value={query} onChange={event => setQuery(event.target.value)} />
            <Popover trigger="click" placement="bottomLeft" title="Фильтры заявок" content={<div className="request-filters">
            <Select aria-label="Статус" placeholder="Все статусы" allowClear value={status} onChange={setStatus}
              options={Object.entries(labels).map(([value, label]) => ({ value, label }))} />
            <Select aria-label="Склад заявки" placeholder="Все склады" allowClear value={warehouseId} onChange={setWarehouseId}
              options={state.warehouses.map(({ id, name }) => ({ value: id, label: name }))} />
            <Select aria-label="Материал заявки" placeholder="Все материалы" allowClear showSearch optionFilterProp="label" value={material}
              onChange={setMaterial} options={state.materials.map(({ sku, name }) => ({ value: sku, label: name }))} />
            <Select aria-label="Приоритет" placeholder="Все приоритеты" allowClear value={priority} onChange={setPriority}
              options={[...new Set(source.map(request => request.priority))].sort((a, b) => a - b).map(value => ({ value, label: String(value) }))} />
            <DatePicker.RangePicker className="request-date-filter" value={createdRange} onChange={setCreatedRange}
              id={{ start: 'request-created-from', end: 'request-created-to' }}
              placeholder={['Создана с', 'Создана по']} format="DD.MM.YYYY" allowEmpty={[true, true]} />
            <Checkbox checked={shortage} onChange={event => setShortage(event.target.checked)}>С дефицитом</Checkbox>
            <Button type="link" size="small" onClick={resetFilters}>Сбросить</Button>
            </div>}>
              <Button icon={<FilterOutlined />} type={activeFilters ? 'primary' : 'default'}>
                Фильтры{activeFilters > 0 && ` (${activeFilters})`}
              </Button>
            </Popover>
          </div>
          <Spin spinning={loading}><Table rowKey="id" size="small" columns={columns} dataSource={requests}
            pagination={{ pageSize: 8, showSizeChanger: false, hideOnSinglePage: true }}
            scroll={{ x: 740 }} locale={{ emptyText: 'Заявок по фильтрам нет' }} /></Spin>
        </Card>
        <StockOverview state={state} names={names} />
      </div>
    </>}
    <RequestDetail key={JSON.stringify([state?.datasetId, selected?.id])} request={selected} state={state} api={api} onClose={() => setSelectedId(null)} setState={setState} reload={reload} />
    {createOpen && <RequestForm state={state} onClose={() => setCreateOpen(false)} create={createRequest} />}
  </div>;
}
