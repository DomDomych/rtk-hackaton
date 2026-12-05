import { useEffect, useState } from 'react';
import { Alert, Button, Card, Checkbox, Empty, Form, Input, InputNumber, Select, Space, Spin, Table, Tag, Typography, Upload } from 'antd';
import { PaperClipOutlined, SendOutlined } from '@ant-design/icons';
import type { StateDto } from '../types';
import { api } from '../api/http';

type Field = { key: string; label: string; kind: string; required: boolean };
type Action = { id: string; label: string; fields: Field[] | null; write: boolean };
type Item = { sku?: string; name?: string; quantity: number };
type Values = Record<string, string>;
type InputBody = { text?: string; action?: string; values?: Values; items?: Item[]; attachment?: unknown };
type Draft = { action: string; values: Values; items?: Item[] };
type Result = { draft?: Draft; choices?: string[]; data?: Record<string, unknown>; download?: string; logisticsJobId?: string; message?: string };
type Job = { id: string; kind: string; status: 'queued' | 'running' | 'done' | 'failed'; error?: string; result?: Result; text?: string };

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
  addedRequests: 'Новых заявок', addedWarehouses: 'Новых складов', skippedRequestIds: 'Пропущенные заявки', skippedStockRows: 'Пропущенные строки остатков',
};

async function request<T>(path: string, value?: InputBody): Promise<T> {
  const response = await fetch('/api/assistant/' + path, value === undefined ? undefined : {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value),
  });
  const result = await response.json().catch(() => null);
  if (!response.ok) {
    if (response.status === 502) throw new Error('Чат недоступен. Запустите профиль assistant.');
    throw new Error(typeof result?.error === 'string' ? result.error : 'Запрос не выполнен');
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

function DataView({ data }: { data: Record<string, unknown> }) {
  const entry = Object.entries(data).find(([, v]) => Array.isArray(v) && (!v.length || typeof v[0] === 'object'));
  const rows = entry?.[1] as Record<string, unknown>[] | undefined;
  const keys = rows?.length ? Object.keys(rows[0]).filter(key => columns[key]) : [];
  return <>
    <Space wrap>{Object.entries(data).filter(([key]) => key !== entry?.[0] && columns[key]).map(([key, value]) =>
      <Tag key={key}>{columns[key]} {printable(value)}</Tag>)}</Space>
    {rows && (rows.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="Записей нет" /> :
      <Table<Record<string, unknown>> size="small" rowKey={(_, index) => String(index)} dataSource={rows}
        scroll={{ x: 'max-content' }} pagination={{ pageSize: 8, hideOnSinglePage: true }}
        columns={keys.map(key => ({ title: columns[key], dataIndex: key, render: printable,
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

function DraftForm({ action, draft, state, submit }: {
  action: Action; draft: Draft; state: StateDto | null; submit: (value: InputBody) => Promise<void>;
}) {
  type FormValues = Record<string, string | number | Item[] | boolean | undefined>;
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState('');
  const [attachment, setAttachment] = useState<unknown>();
  const [filename, setFilename] = useState('');
  const materialOptions = state?.materials.map(m => ({ value: m.sku, label: m.name })) ?? [];
  const warehouses = state?.warehouses.map(w => ({ value: w.id, label: w.name })) ?? [];
  const requests = state?.requests.map(r => ({ value: r.id, label: r.id })) ?? [];
  const [shipments, setShipments] = useState<{ value: string; label: string }[]>([]);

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
      await submit({ values, items: form.items as Item[] | undefined, attachment });
      setSent(true);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <Form layout="vertical" disabled={sent} initialValues={{
    ...draft.values,
    items: draft.items?.length ? draft.items : [{ quantity: 1 }],
  }} onFinish={values => void save(values)}>
    {error && <Alert type="error" showIcon message={error} />}
    {(action.fields ?? []).map(field => {
      if (field.kind === 'file') return <Form.Item key={field.key} label={field.label}>
        <Attachment name={filename} select={(data, name) => { setAttachment(data); setFilename(name); }} />
      </Form.Item>;
      if (field.kind === 'items') return <Form.List key={field.key} name={field.key}>{(rows, { add, remove }) => <>
        {rows.map(row => <Space key={row.key} className="assistant-item" wrap>
          <Form.Item name={[row.name, 'sku']} label="Материал из реестра">
            <Select showSearch allowClear optionFilterProp="label" options={materialOptions} style={{ width: 185 }} />
          </Form.Item>
          {action.id === 'create_request' && <Form.Item name={[row.name, 'name']} label="Или новый материал"><Input maxLength={128} /></Form.Item>}
          <Form.Item name={[row.name, 'quantity']} label="Количество" rules={[{ required: true, message: 'Укажите количество' }]}>
            <InputNumber min={1} max={1_000_000} precision={0} />
          </Form.Item>
          <Button size="small" onClick={() => remove(row.name)} disabled={rows.length === 1}>Убрать</Button>
        </Space>)}
        <Button onClick={() => add({ quantity: 1 })}>Добавить позицию</Button>
      </>}</Form.List>;
      const options = field.kind === 'material' ? materialOptions : field.kind === 'warehouse' ? warehouses :
        field.kind === 'request' ? requests : field.kind === 'shipment' ? shipments : field.kind === 'status' ? statusOptions :
        field.kind === 'priority' ? [1, 2, 3].map(n => ({ value: String(n), label: String(n) })) : undefined;
      return <Form.Item key={field.key} name={field.key} label={field.label} rules={field.required ? [{ required: true, message: 'Заполните поле' }] : []}>
        {options ? <Select showSearch allowClear optionFilterProp="label" options={options} /> :
          field.kind === 'number' ? <InputNumber precision={0} min={0} /> :
          <Input maxLength={256} type={field.kind === 'date' ? 'date' : 'text'} />}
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

export function AssistantPage({ state, reload }: { state: StateDto | null; reload: () => Promise<void> }) {
  const [actions, setActions] = useState<Action[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [attachment, setAttachment] = useState<unknown>();
  const [filename, setFilename] = useState('');
  const pending = jobs.some(job => job.status === 'queued' || job.status === 'running');

  useEffect(() => {
    let active = true;
    request<Action[]>('actions').then(async definitions => {
      if (!active) return;
      setActions(definitions);
      const recent = await request<Job[]>('jobs');
      if (active) setJobs(current => [...current, ...recent.filter(job => !current.some(other => other.id === job.id))]);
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
      if (results.some(result => result.status === 'rejected')) setError('Не удалось получить статус. Повторяем проверку.');
      if (updated.some(job => job.kind === 'execute' && job.status === 'done')) void reload();
      setJobs(current => current.map(job => {
        const latest = updated.find(item => item.id === job.id);
        return latest ? { ...latest, text: job.text ?? latest.text } : job;
      }));
    }, 1400);
    return () => { active = false; clearTimeout(timer); };
  }, [jobs, pending, reload]);

  async function enqueue(input: InputBody, parent?: string) {
    const job = await request<Job>(parent ? 'jobs/' + parent + '/confirm' : 'messages', input);
    setJobs(current => [{ ...job, text: input.text }, ...current.filter(item => item.id !== job.id)].slice(0, 20));
  }

  async function send(input: InputBody) {
    setBusy(true);
    setError('');
    try {
      await enqueue(input);
      if (input.text || input.attachment) { setText(''); setAttachment(undefined); setFilename(''); }
    } catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }

  return <div className="page-content assistant-page">
    <div className="page-heading"><div>
      <Typography.Title level={2}>Чат диспетчера</Typography.Title>
      <Typography.Text type="secondary">Заявки, материалы, остатки и перевозки</Typography.Text>
    </div></div>
    {error && <Alert className="notice" type="error" showIcon message={error} />}
    <Card size="small" className="assistant-compose">
      <Form onFinish={() => void send({ text: text.trim(), attachment })}>
        <Input.TextArea aria-label="Команда диспетчера" placeholder="Например, покажи свободные ONT или создай заявку R105"
          value={text} onChange={event => setText(event.target.value)} rows={3} maxLength={2000}
          onPressEnter={event => {
            if (event.shiftKey || event.nativeEvent.isComposing || busy || (!text.trim() && !attachment) || !actions.length) return;
            event.preventDefault();
            void send({ text: text.trim(), attachment });
          }} />
        <Space wrap className="section-row">
          <Button type="primary" icon={<SendOutlined />} htmlType="submit" loading={busy} disabled={(!text.trim() && !attachment) || !actions.length}>Отправить</Button>
          <Attachment name={filename} select={(data, name) => { setAttachment(data); setFilename(name); }} />
          <Select aria-label="Выбрать действие" placeholder="Выбрать действие" showSearch optionFilterProp="label"
            value={undefined} options={actions.map(a => ({ value: a.id, label: a.label }))}
            onChange={action => void send({ action })} style={{ minWidth: 210 }} />
        </Space>
      </Form>
    </Card>
    <div className="assistant-results">
      {[...jobs].reverse().map(job => {
        const result = job.result;
        const draft = result?.draft;
        const action = actions.find(item => item.id === draft?.action);
        return <Card key={job.id} size="small" title={job.text || result?.message || (job.kind === 'execute' ? 'Выполнение' : 'Обработка команды')}
          extra={<Tag color={job.status === 'failed' ? 'error' : 'processing'}>{states[job.status]}</Tag>}>
          {job.error && <Alert type="error" showIcon message={job.error} />}
          {draft && action && <DraftForm action={action} draft={draft} state={state} submit={input => enqueue(input, job.id)} />}
          {result?.choices && <Space wrap>{result.choices.map(id =>
            <Button key={id} onClick={() => void send({ action: id, text: job.text })}>{actions.find(item => item.id === id)?.label ?? id}</Button>)}</Space>}
          {result?.data && <DataView data={result.data} />}
          {result?.download && <Button href={result.download} download>Скачать JSON</Button>}
          {result?.logisticsJobId && <DeliveryPlans id={result.logisticsJobId} prepare={send} />}
        </Card>;
      })}
    </div>
  </div>;
}
