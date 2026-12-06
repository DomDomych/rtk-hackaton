import { useEffect, useRef, useState } from 'react';
import { Alert, Button, Card, Checkbox, Empty, Form, Input, InputNumber, Popconfirm, Popover, Select, Space, Spin, Table, Tag, Typography, Upload } from 'antd';
import { DeleteOutlined, PaperClipOutlined, SendOutlined } from '@ant-design/icons';
import type { StateDto } from '../types';
import { api } from '../api/http';

type Field = { key: string; label: string; kind: string; required: boolean };
type Action = { id: string; label: string; fields: Field[] | null; write: boolean };
type Item = { sku?: string; name?: string; quantity: number; unresolved?: string; suggestions?: string[]; createAtWarehouse?: boolean; initialStock?: number };
type Values = Record<string, string>;
type InputBody = { text?: string; action?: string; values?: Values; items?: Item[]; attachment?: unknown };
type Draft = { action: string; values: Values; items?: Item[] };
type Result = { draft?: Draft; choices?: string[]; data?: Record<string, unknown>; download?: string; logisticsJobId?: string; message?: string };
type Job = { id: string; kind: string; status: 'queued' | 'running' | 'done' | 'failed'; error?: string; result?: Result; text?: string; parent?: string; threadId: string; rootText?: string };

const states: Record<string, string> = { queued: 'В очереди', running: 'В работе', done: 'Готово', failed: 'Ошибка' };
const statusOptions = [
  { value: 'waiting', label: 'Нужны материалы' },
  { value: 'waiting_delivery', label: 'В доставке' },
  { value: 'reserved', label: 'В резерве' },
  { value: 'cancelled', label: 'Отменена' },
  { value: 'completed', label: 'Выполнена' },
];
const columns: Record<string, string> = {
  id: 'Номер', sku: 'Код', name: 'Название', warehouse: 'Склад', warehouseId: 'Склад', status: 'Статус', priority: 'Приоритет',
  onHand: 'Всего', free: 'Свободно', reserved: 'Резерв', held: 'Удержано', shortages: 'Дефицит', createdAt: 'Создана',
  fromWarehouseId: 'Откуда', toWarehouseId: 'Куда', costPerUnitKopecks: 'Коп. / ед.', durationMinutes: 'Минут',
  requestId: 'Заявка', quantity: 'Количество', items: 'Материалы', expectedArrivalAt: 'Ожидается',
  addedRequests: 'Новых заявок', addedWarehouses: 'Новых складов', skippedStockRows: 'Пропущенные строки остатков',
  recommendedPurchase: 'Закупить', earlyPurchase: 'До сезона', quality: 'Качество прогноза', historySource: 'Источник истории', warnings: 'Предупреждения',
};

async function request<T>(path: string, value?: InputBody, method = value === undefined ? 'GET' : 'POST'): Promise<T> {
  const response = await fetch('/api/assistant/' + path, {
    method, ...(value === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) }),
  });
  const result = await response.json().catch(() => null);
  if (!response.ok) {
    if (result?.error?.code === 'UPSTREAM_UNAVAILABLE') throw new Error('Чат недоступен. Запустите профиль assistant.');
    throw new Error(typeof result?.error === 'string' ? result.error : result?.error?.message || 'Запрос не выполнен');
  }
  return result as T;
}

function printable(value: unknown): string {
  if (value === undefined || value === null || value === '') return '—';
  if (Array.isArray(value)) {
    return value.map(item => typeof item === 'object' && item
      ? [item.sku ?? item.name, item.quantity].filter(part => part !== undefined).join(' × ')
      : printable(item)).filter(Boolean).join(', ') || '—';
  }
  if (typeof value === 'object') return JSON.stringify(value);
  return statusOptions.find(option => option.value === value)?.label ?? String(value);
}

function RequestMaterials({ value }: { value: unknown }) {
  if (!Array.isArray(value) || value.length <= 3) return printable(value);
  return <div className="assistant-table-materials">
    <span>{printable(value.slice(0, 3))}</span>
    <Popover trigger="click" title="Материалы заявки" content={
      <ul className="assistant-popover-list">
        {value.map((item, index) => <li key={index}>{printable([item])}</li>)}
      </ul>
    }>
      <Button type="link" size="small">Ещё {value.length - 3}</Button>
    </Popover>
  </div>;
}

function DataView({ data }: { data: Record<string, unknown> }) {
  const entry = Object.entries(data).find(([key, value]) => key !== 'skippedRequestIds' &&
    Array.isArray(value) && (!value.length || typeof value[0] === 'object'));
  const rows = entry?.[1] as Record<string, unknown>[] | undefined;
  const keys = rows?.length ? Object.keys(rows[0]).filter(key => columns[key]) : [];
  const isMaterialList = (key: string) => key === 'items' || key === 'shortages';
  const skipped = Array.isArray(data.skippedRequestIds) ? data.skippedRequestIds : [];
  return <>
    <Space wrap>{Object.entries(data).filter(([key]) => key !== entry?.[0] && columns[key]).map(([key, value]) =>
      <Tag key={key}>{columns[key]} {printable(value)}</Tag>)}
      {skipped.length > 0 && <Popover trigger="click" title="Пропущенные заявки" content={
        <ul className="assistant-popover-list">{skipped.map(id => <li key={id}>{id}</li>)}</ul>
      }>
        <Button size="small">Пропущенные заявки ({skipped.length})</Button>
      </Popover>}
    </Space>
    {rows && (rows.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="Записей нет" /> :
      <Table<Record<string, unknown>> className="assistant-table" size="small" rowKey={(_, index) => String(index)} dataSource={rows}
        tableLayout="fixed" scroll={{ x: keys.reduce((width, key) => width + (isMaterialList(key) ? 200 : 108), 0) }}
        pagination={{ pageSize: 8, hideOnSinglePage: true }}
        columns={keys.map(key => ({ title: columns[key], dataIndex: key,
          width: keys.some(isMaterialList) && !isMaterialList(key) ? (key === 'id' || key === 'priority' ? 96 : 132) : undefined,
          render: isMaterialList(key) ? value => <RequestMaterials value={value} /> : printable,
          sorter: (a, b) => printable(a[key]).localeCompare(printable(b[key]), "ru", { numeric: true }) }))} />)}
  </>;
}

function Attachment({ name, select }: { name: string; select: (data: unknown, name: string) => void }) {
  const [error, setError] = useState('');
  return <Space wrap>
    <Upload accept=".json,application/json" showUploadList={false} beforeUpload={async file => {
      try {
        if (file.size > 8 * 1024 * 1024) throw new Error('Файл больше 8 МБ');
        const text = await file.text();
        JSON.parse(text);
        select(text, file.name);
        setError('');
      } catch {
        setError(file.size > 8 * 1024 * 1024 ? 'Файл больше 8 МБ' : 'Файл содержит некорректный JSON');
      }
      return Upload.LIST_IGNORE;
    }}>
      <Button icon={<PaperClipOutlined />}>{name || 'Приложить JSON'}</Button>
    </Upload>
    {error && <Typography.Text type="danger">{error}</Typography.Text>}
  </Space>;
}

function DraftForm({ id, action, draft, state, submit, draftInputs }: {
  id: string; action: Action; draft: Draft; state: StateDto | null; submit: (value: InputBody) => Promise<void>;
  draftInputs: Map<string, () => InputBody>;
}) {
  type FormValues = Record<string, string | number | Item[] | boolean | undefined>;
  const [form] = Form.useForm<FormValues>();
  const currentItems = Form.useWatch('items', form) as Item[] | undefined;
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState('');
  const [attachment, setAttachment] = useState<unknown>();
  const [filename, setFilename] = useState('');
  const materialOptions = state?.materials.map(m => ({ value: m.sku, label: m.name === m.sku ? m.name : `${m.name} (${m.sku})` })) ?? [];
  const warehouses = state?.warehouses.map(w => ({ value: w.id, label: w.name })) ?? [];
  const requests = state?.requests.map(r => ({ value: r.id, label: r.id })) ?? [];
  const [shipments, setShipments] = useState<{ value: string; label: string }[]>([]);

  useEffect(() => {
    draftInputs.set(id, () => {
      const current = form.getFieldsValue(true);
      const values = Object.fromEntries((action.fields ?? []).filter(field => field.kind !== 'items' && field.kind !== 'file')
        .map(field => [field.key, String(current[field.key] ?? '')]));
      const items = (current.items as Item[] | undefined)?.filter(item => item.sku || item.name?.trim() || item.unresolved)
        .map(item => ({ ...item, unresolved: item.sku || item.name?.trim() ? undefined : item.unresolved }));
      return { values, items };
    });
    return () => { draftInputs.delete(id); };
  }, [action, draftInputs, form, id]);

  useEffect(() => {
    if (!action.fields?.some(field => field.kind === 'shipment')) return;
    let active = true;
    api.getShipments().then(items => {
      if (active) setShipments(items.map(s => ({ value: s.id, label: `${s.requestId} · ${s.id}` })));
    }).catch(failure => { if (active) setError((failure as Error).message); });
    return () => { active = false; };
  }, [action]);

  async function save(form: FormValues) {
    setBusy(true);
    setError('');
    try {
      const values = Object.fromEntries((action.fields ?? []).filter(f => f.kind !== 'items' && f.kind !== 'file')
        .map(f => [f.key, String(form[f.key] ?? '')]));
      const items = (form.items as Item[] | undefined)?.map(item => {
        if (item.unresolved && !item.sku?.trim() && !item.name?.trim()) {
          throw new Error(`Уточните материал «${item.unresolved}»`);
        }
        return {
          sku: item.sku,
          name: item.sku ? undefined : item.name?.trim(),
          quantity: item.quantity,
          initialStock: item.createAtWarehouse ? item.initialStock : undefined,
        };
      });
      await submit({ values, items, attachment });
      setSent(true);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <Form form={form} layout="vertical" disabled={sent} initialValues={{
    ...draft.values,
    items: draft.items?.length ? draft.items.map(item => ({ ...item, quantity: item.quantity || undefined })) : [{ quantity: 1 }],
  }} onFinish={values => void save(values)}>
    {error && <Alert type="error" showIcon message={error} />}
    {(action.fields ?? []).map(field => {
      if (field.kind === 'file') return <Form.Item key={field.key} label={field.label}>
        <Attachment name={filename} select={(data, name) => { setAttachment(data); setFilename(name); }} />
      </Form.Item>;
      if (field.kind === 'items') return <Form.List key={field.key} name={field.key}>{(rows, { add, remove }) => <>
        {rows.map(row => {
          const item = currentItems?.[row.name] ?? draft.items?.[row.name];
          const unresolved = item?.unresolved && !item.sku && !item.name ? item.unresolved : undefined;
          const suggestions = unresolved
            ? draft.items?.find(position => position.unresolved === unresolved)?.suggestions ?? []
            : [];
          const allowNew = action.id === 'create_request';
          const position: ['items', number] = ['items', row.name];
          const setField = (field: keyof Item, value: unknown) => {
            form.setFieldValue(position, { ...form.getFieldValue(position), [field]: value });
          };
          function chooseMaterial(sku?: string) {
            setField('sku', sku);
            if (sku) {
              setField('name', undefined);
              setField('createAtWarehouse', false);
              setField('initialStock', undefined);
            }
          }
          function createOnWarehouse() {
            setField('sku', undefined);
            setField('name', item?.name || unresolved);
            setField('createAtWarehouse', true);
          }
          return <div key={row.key} className="assistant-position">
            {unresolved && <div className="assistant-material-options">
              <Typography.Text type="secondary">Уточните материал «{unresolved}».</Typography.Text>
              <Space wrap>
                {suggestions.map(sku => <Button key={sku} size="small" onClick={() => chooseMaterial(sku)}>
                  Выбрать {materialOptions.find(option => option.value === sku)?.label ?? sku}
                </Button>)}
                {allowNew && <Button size="small" onClick={createOnWarehouse}>Создать на складе</Button>}
              </Space>
            </div>}
            <Space className="assistant-item" align="start" wrap>
              <Form.Item name={[row.name, 'unresolved']} hidden><Input /></Form.Item>
              <Form.Item name={[row.name, 'createAtWarehouse']} hidden valuePropName="checked"><Checkbox /></Form.Item>
              {item?.createAtWarehouse
                ? <Form.Item name={[row.name, 'name']} label="Новый материал на складе"
                    rules={[{ required: true, whitespace: true, message: 'Укажите название' }]}>
                    <Input maxLength={128} />
                  </Form.Item>
                : <>
                  <Form.Item name={[row.name, 'sku']} label="Материал из реестра">
                    <Select showSearch allowClear optionFilterProp="label" options={materialOptions}
                      onChange={chooseMaterial} style={{ width: 185 }} />
                  </Form.Item>
                  {allowNew && <Form.Item name={[row.name, 'name']} label="Или новый материал"><Input maxLength={128} disabled={!!item?.sku} /></Form.Item>}
                </>}
              <Form.Item name={[row.name, 'quantity']} label="Нужно по заявке"
                rules={[{ required: true, message: 'Укажите количество' }]}>
                <InputNumber min={1} max={1_000_000} precision={0} />
              </Form.Item>
              {item?.createAtWarehouse && <Form.Item name={[row.name, 'initialStock']} label="Начальный остаток"
                rules={[{ type: 'number', required: true, min: 1, max: 1_000_000_000, message: 'Укажите остаток от 1' }]}>
                <InputNumber min={1} max={1_000_000_000} precision={0} />
              </Form.Item>}
              <Space className="assistant-item-actions" wrap>
                {item?.createAtWarehouse
                  ? <Button size="small" onClick={() => {
                      setField('createAtWarehouse', false);
                      setField('initialStock', undefined);
                      setField('name', undefined);
                    }}>Выбрать из реестра</Button>
                  : allowNew && item?.name && !item.sku
                    ? <Button size="small" onClick={createOnWarehouse}>Создать на складе</Button>
                    : null}
                <Button size="small" onClick={() => remove(row.name)} disabled={rows.length === 1}>Убрать</Button>
              </Space>
            </Space>
          </div>;
        })}
        <Button onClick={() => add({ quantity: 1 })}>Добавить позицию</Button>
      </>}</Form.List>;
      const options = field.kind === 'material' ? materialOptions : field.kind === 'warehouse' ? warehouses :
        field.kind === 'request' ? requests : field.kind === 'shipment' ? shipments : field.kind === 'status' ? statusOptions :
        field.kind === 'priority' ? [1, 2, 3].map(n => ({ value: String(n), label: String(n) })) : undefined;
      return <Form.Item key={field.key} name={field.key} label={field.label} rules={field.required ? [{ required: true, message: 'Заполните поле' }] : []}>
        {options ? <Select showSearch allowClear optionFilterProp="label" options={options} /> :
          field.kind === 'number' ? <InputNumber precision={0} min={0} /> :
          <Input maxLength={256} type={field.kind === 'date' ? 'date' : field.kind === 'month' ? 'month' : 'text'} />}
      </Form.Item>;
    })}
    {action.write && <Form.Item name="confirmed" valuePropName="checked" rules={[{
      validator: (_, checked: boolean) => checked ? Promise.resolve() : Promise.reject(new Error('Подтвердите изменение')),
    }]}>
      <Checkbox>Подтверждаю изменение данных</Checkbox>
    </Form.Item>}
    <Button type="primary" htmlType="submit" loading={busy} disabled={sent}>
      {sent ? 'Передано на выполнение' : action.write ? 'Подтвердить' : 'Выполнить'}
    </Button>
  </Form>;
}

function DeliveryPlans({ id, prepare }: { id: string; prepare: (input: InputBody) => Promise<void> }) {
  const [job, setJob] = useState<Awaited<ReturnType<typeof api.getJob>>>();
  const [error, setError] = useState('');
  useEffect(() => {
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const data = await api.getJob(id);
        if (!active) return;
        setJob(data);
        if (data.status === 'queued' || data.status === 'running') timer = setTimeout(() => void poll(), 2000);
      } catch (failure) { if (active) setError((failure as Error).message); }
    }
    void poll();
    return () => { active = false; clearTimeout(timer); };
  }, [id]);
  if (error || job?.status === 'failed') return <Alert type="error" message={error || 'Расчёт перевозки завершился ошибкой'} />;
  if (!job || job.status !== 'completed') return <Space><Spin size="small" />Логистика рассчитывает варианты</Space>;
  if (!job.plans?.length) return <Alert type="warning" message="Подходящих планов нет" description={printable(job.shortages)} />;
  return <Space direction="vertical">{job.plans.map(plan => <Card key={plan.planId} size="small"
    title={plan.strategy === 'cheapest' ? 'Дешевле' : 'Быстрее'}>
    <p>{(plan.totalCostKopecks / 100).toLocaleString('ru-RU')} ₽ · {plan.readyInMinutes} мин</p>
    {plan.transfers.map((transfer, index) => <p key={index}>{transfer.pathWarehouseIds.join(' → ')} · {printable(transfer.items)}</p>)}
    <Button disabled={Date.parse(plan.expiresAt) <= Date.now()} onClick={() => void prepare({
      action: 'dispatch_plan', values: { plan: plan.planId, request: plan.requestId },
    })}>Подготовить отправку</Button>
  </Card>)}</Space>;
}

type HistoryEntry = { id: string; text?: string; message?: string; kind: string; status: Job['status']; error?: string; created: string };

function DraftHistory({ threadId, revision }: { threadId: string; revision: string }) {
  const [open, setOpen] = useState(false);
  const [entries, setEntries] = useState<HistoryEntry[]>();
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    let active = true;
    setError('');
    request<HistoryEntry[]>(`drafts/${threadId}/history`).then(history => {
      if (active) setEntries(history);
    }).catch(failure => {
      if (active) setError((failure as Error).message);
    });
    return () => { active = false; };
  }, [open, threadId, revision]);

  return <details className="assistant-history" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>История черновика</summary>
    {error ? <Alert type="error" message={error} /> : entries
      ? <ol>{entries.map(entry => <li key={entry.id}>
          <div>{entry.text || (entry.kind === 'execute' ? 'Подтверждение формы' : 'Выбор действия в меню')}</div>
          {entry.message && <div>{entry.message}</div>}
          <Typography.Text type="secondary">{new Date(entry.created).toLocaleString('ru-RU')} · {states[entry.status]}</Typography.Text>
          {entry.error && <div><Typography.Text type="danger">{entry.error}</Typography.Text></div>}
        </li>)}</ol>
      : <Spin size="small" />}
  </details>;
}

export function AssistantPage({ state, reload }: { state: StateDto | null; reload: () => Promise<void> }) {
  const [actions, setActions] = useState<Action[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [historyLoaded, setHistoryLoaded] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [attachment, setAttachment] = useState<unknown>();
  const [filename, setFilename] = useState('');
  const [replyThread, setReplyThread] = useState<string>();
  const [expandedThread, setExpandedThread] = useState<string>();
  const draftInputs = useRef(new Map<string, () => InputBody>()).current;
  const composer = useRef<React.ComponentRef<typeof Input.TextArea>>(null);
  const closed = new Set(jobs.flatMap(job => job.parent ? [job.parent] : []));
  const openDrafts = jobs.filter(job => job.result?.draft && !closed.has(job.id));
  const activeDraft = openDrafts.find(job => replyThread === job.threadId);
  const activeAction = actions.find(action => action.id === activeDraft?.result?.draft?.action);
  const pending = jobs.some(job => job.status === 'queued' || job.status === 'running');

  useEffect(() => {
    let active = true;
    request<Action[]>('actions').then(async definitions => {
      if (!active) return;
      setActions(definitions);
      const recent = await request<Job[]>('jobs');
      if (active) {
        setJobs(current => [...current, ...recent.filter(job => !current.some(other => other.id === job.id))]);
        setHistoryLoaded(true);
      }
    }).catch(failure => { if (active) setError((failure as Error).message); });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!pending) return;
    let active = true;
    const timer = setTimeout(async () => {
      const waiting = jobs.filter(job => job.status === 'queued' || job.status === 'running');
      const results = await Promise.allSettled(waiting.map(job => request<Job>('jobs/' + job.id)));
      if (!active) return;
      const updated = results.flatMap(result => result.status === 'fulfilled' ? [result.value] : []);
      for (const job of updated) {
        const previous = waiting.find(item => item.id === job.id);
        if (previous && previous.threadId !== job.threadId) {
          setReplyThread(current => current === previous.threadId ? undefined : current);
          setExpandedThread(current => current === previous.threadId ? job.threadId : current);
        }
      }
      if (results.some(result => result.status === 'rejected')) setError('Не удалось получить статус. Повторяем проверку.');
      if (updated.some(job => job.kind === 'execute' && job.status === 'done')) void reload();
      setJobs(current => current.map(job => {
        const latest = updated.find(item => item.id === job.id);
        return latest ? { ...latest, text: job.text ?? latest.text } : job;
      }));
    }, 1400);
    return () => { active = false; clearTimeout(timer); };
  }, [jobs, pending, reload]);

  async function enqueue(input: InputBody, parent?: string, continuation = false) {
    const path = parent ? `jobs/${parent}/${continuation ? 'continue' : 'confirm'}` : 'messages';
    const job = await request<Job>(path, input);
    setJobs(current => [{ ...job, text: input.text }, ...current.filter(item => item.id !== job.id)].slice(0, 50));
    return job;
  }

  async function send(input: InputBody, continuation?: string) {
    if (clearing) return;
    setBusy(true);
    setError('');
    try {
      const snapshot = continuation ? draftInputs.get(continuation)?.() : undefined;
      const job = await enqueue({ ...snapshot, ...input }, continuation, !!continuation);
      setReplyThread(job.parent ? job.threadId : undefined);
      setExpandedThread(job.threadId);
      if (input.text || input.attachment) { setText(''); setAttachment(undefined); setFilename(''); }
    } catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }

  async function clearHistory() {
    setClearing(true);
    setError('');
    try {
      await request<void>('history', undefined, 'DELETE');
      setJobs([]);
      setReplyThread(undefined);
      setExpandedThread(undefined);
    } catch (failure) { setError((failure as Error).message); }
    finally { setClearing(false); }
  }

  return <div className="page-content assistant-page">
    <div className="page-heading"><div>
      <Typography.Title level={2}>Чат диспетчера</Typography.Title>
    </div>
      <Popconfirm title="Очистить историю чата?"
        description="Все сообщения, результаты и черновики этого чата будут удалены."
        okText="Очистить" cancelText="Отмена" okButtonProps={{ danger: true }}
        onConfirm={clearHistory} disabled={!historyLoaded || !jobs.length || busy || clearing}>
        <Button danger icon={<DeleteOutlined />} loading={clearing} disabled={!historyLoaded || !jobs.length || busy}>
          Очистить историю
        </Button>
      </Popconfirm>
    </div>
    {error && <Alert className="notice" type="error" showIcon message={error} />}
    <Card size="small" className="assistant-compose">
      {activeDraft && <div className="assistant-reply">
        <Typography.Text>Ответ в черновик «{activeAction?.label ?? 'Уточнение'}»</Typography.Text>
        <Button size="small" onClick={() => setReplyThread(undefined)}>Новая команда</Button>
      </div>}
      <Form disabled={clearing} onFinish={() => void send({ text: text.trim(), attachment }, activeDraft?.id)}>
        <Input.TextArea ref={composer} aria-label="Команда диспетчера"
          placeholder={activeDraft ? 'Напишите уточнение' : 'Например, покажи заявку R101'}
          value={text} onChange={event => setText(event.target.value)} autoSize={{ minRows: 2, maxRows: 5 }} maxLength={2000}
          onPressEnter={event => {
            if (event.shiftKey || event.nativeEvent.isComposing || busy || (!text.trim() && !attachment) || !actions.length) return;
            event.preventDefault();
            void send({ text: text.trim(), attachment }, activeDraft?.id);
          }} />
        <Space wrap className="section-row">
          <Button type="primary" icon={<SendOutlined />} htmlType="submit" loading={busy} disabled={(!text.trim() && !attachment) || !actions.length}>Отправить</Button>
          <details className="assistant-options">
            <summary>{filename || 'Действия и вложения'}</summary>
            <Space wrap>
              <Attachment name={filename} select={(data, name) => { setAttachment(data); setFilename(name); }} />
              <Select aria-label="Выбрать действие" placeholder="Выбрать действие" showSearch optionFilterProp="label"
                value={undefined} options={actions.map(a => ({ value: a.id, label: a.label }))}
                onChange={action => void send({ action })} style={{ minWidth: 210 }} />
            </Space>
          </details>
        </Space>
      </Form>
    </Card>
    <div className="assistant-results">
      {Array.from(new Set(jobs.map(job => job.threadId))).map(threadId => {
        const revisions = jobs.filter(job => job.threadId === threadId);
        const latest = revisions[0];
        const editable = revisions.find(job => job.result?.draft && !closed.has(job.id));
        const result = latest.result;
        const draft = editable?.result?.draft;
        const action = actions.find(item => item.id === draft?.action);
        const title = latest.rootText || revisions[revisions.length - 1].text || action?.label || result?.message || 'Обработка команды';
        return <Card key={threadId} size="small" title={title}
          extra={<Tag color={latest.status === 'failed' ? 'error' : 'processing'}>{states[latest.status]}</Tag>}>
          {latest.error && <Alert type="error" showIcon message={latest.error} />}
          {latest.status === 'failed' && latest.kind === 'interpret' && latest.text &&
            <Button onClick={() => void send({ text: latest.text }, editable?.id)}>Повторить команду</Button>}
          {result?.message && title !== result.message && !result.data && !result.download && !result.logisticsJobId &&
            <Typography.Paragraph className="assistant-result-message">{result.message}</Typography.Paragraph>}
          {editable && draft && <>
              <Button type="link" onClick={() => { setReplyThread(threadId); setExpandedThread(threadId); composer.current?.focus(); }}>
                Дополнить сообщением
              </Button>
              {action && <details className="assistant-draft-form" open={expandedThread === threadId}>
                <summary>Форма черновика</summary>
                <DraftForm key={editable.id} id={editable.id} action={action} draft={draft} state={state}
                  draftInputs={draftInputs} submit={async input => {
                    await enqueue(input, editable.id);
                    setReplyThread(current => current === threadId ? undefined : current);
                  }} />
              </details>}
            </>}
          {result?.choices && <Space wrap>{result.choices.map(id =>
            <Button key={id} onClick={() => void send({ action: id, text: latest.text })}>{actions.find(item => item.id === id)?.label ?? id}</Button>)}</Space>}
          {result?.data && <DataView data={result.data} />}
          {result?.download && <Button href={result.download} download>Скачать JSON</Button>}
          {result?.logisticsJobId && <DeliveryPlans id={result.logisticsJobId} prepare={send} />}
          <DraftHistory threadId={threadId} revision={latest.id + latest.status} />
        </Card>;
      })}
    </div>
  </div>;
}
