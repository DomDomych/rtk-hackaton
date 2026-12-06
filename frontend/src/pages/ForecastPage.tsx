import { useEffect, useState } from 'react';
import { Alert, Button, Card, DatePicker, Drawer, Empty, Form, InputNumber, Popconfirm, Select, Space, Spin, Table, Tag, Typography, Upload } from 'antd';
import { DownloadOutlined, UploadOutlined } from '@ant-design/icons';
import dayjs, { type Dayjs } from 'dayjs';
import type { HistoryView, ForecastOptions, ForecastRow, MonthlyForecast, PurchasePlan } from '../api/forecast';
import { forecastApi } from '../api/forecast';
import type { ApiError, StateDto } from '../types';

const formatNumber = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 });
const display = (value: number | null) => value === null ? '—' : formatNumber.format(value);
const displayDate = (date: string) => dayjs(date).format('DD.MM.YYYY');
const sources = { synthetic: 'Синтетическая история', actual: 'Загруженная история', none: 'История не загружена' };
const quality = {
  full: 'Полная',
  limited: 'Ограниченная',
  insufficient: 'Недостаточно данных',
};

function DemandChart({ plan, row, history }: { plan: PurchasePlan; row: ForecastRow; history: HistoryView }) {
  const recorded = new Map(history.records.map(record => [record.month, record.demand]));
  const bars = [
    ...Array.from({ length: 12 }, (_, index) => {
      const month = dayjs(plan.asOf).subtract(12 - index, 'month').format('YYYY-MM');
      return { month, value: recorded.get(month) ?? null, type: 'history' };
    }),
    ...row.months.map(month => ({ month: month.month, value: month.forecast, type: 'forecast' })),
  ];
  const scale = Math.max(1, ...bars.map(bar => bar.value ?? 0));
  return <>
    <Space wrap className="forecast-legend">
      <Tag>{sources[history.source]}</Tag><Tag color="purple">Прогноз</Tag>
    </Space>
    <div className="forecast-chart" role="list" aria-label="История и прогноз спроса по месяцам">
      {bars.map(bar => <div key={bar.month} className="forecast-chart-cell" role="listitem"
        title={`${bar.month} · ${bar.value === null ? 'нет данных' : display(bar.value)}`}>
        <div className="forecast-chart-track">
          <div className={`forecast-bar forecast-bar-${bar.type}${bar.value === null ? ' forecast-bar-missing' : ''}`}
            style={{ height: `${Math.max(3, (bar.value ?? 0) * 100 / scale)}%` }} />
        </div>
        <span>{bar.month}</span><strong>{display(bar.value)}</strong>
      </div>)}
    </div>
  </>;
}

function DemandChartBody({ plan, row }: { plan: PurchasePlan; row: ForecastRow }) {
  const [history, setHistory] = useState<HistoryView>();
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    forecastApi.history(plan.period.warehouseId, row.sku, controller.signal).then(result => {
      if (controller.signal.aborted) return;
      if (result.revision !== plan.historyRevision) setError('История изменилась. Рассчитайте план заново.');
      else setHistory(result);
    }).catch((failure: Error) => {
      if (!controller.signal.aborted) setError(failure.message);
    });
    return () => controller.abort();
  }, [plan, row.sku]);

  if (error) return <Alert type="warning" showIcon message={error} />;
  return history ? <DemandChart plan={plan} row={row} history={history} /> : <Spin aria-label="Загружаем график спроса" />;
}

function ForecastDetails({ plan, row }: { plan: PurchasePlan; row: ForecastRow }) {
  return <Card className="forecast-details" title={row.name ? `${row.name} (${row.sku})` : row.sku}>
    <Table<MonthlyForecast> size="small" rowKey="month" pagination={false} scroll={{ x: 780 }} dataSource={row.months}
      columns={[
        { title: 'Месяц', dataIndex: 'month', render: (month: string, value) => <Space wrap>{month}{!value.inPeriod && <Tag>До периода</Tag>}</Space> },
        { title: 'История для расчёта', dataIndex: 'observations', render: (samples: MonthlyForecast['observations']) =>
          samples.length ? samples.map(sample => `${sample.month} · ${display(sample.demand)}`).join(', ') : '—' },
        { title: 'Новый спрос', dataIndex: 'forecast', render: display },
        { title: 'Поступит', dataIndex: 'receipts', render: display },
        { title: 'Закупить', dataIndex: 'purchase', render: display },
        { title: 'Баланс', dataIndex: 'balance', render: display },
        { title: 'Заказать к', dataIndex: 'orderBy', render: (date: string | undefined, month) =>
          date ? <Space wrap>{date}{month.urgent && <Tag color="red">Срочно</Tag>}</Space> : '—' },
      ]} />
    <details className="forecast-notes">
      <summary>Методика расчёта</summary>
      <Typography.Paragraph type="secondary">
        Спрос за тот же месяц прошлых трёх лет взвешивается как 50%, 30% и 20%. Если часть истории отсутствует, веса пересчитываются по доступным данным.
        Страховой запас в {plan.period.safetyPercent}% добавляется к концу периода.
      </Typography.Paragraph>
    </details>
  </Card>;
}

type FormFields = Omit<ForecastOptions, 'from'> & { month: Dayjs };
type Operation = 'import' | 'calculate' | 'export';

export function ForecastPage({ state }: { state: StateDto | null }) {
  const [meta, setMeta] = useState<HistoryView>();
  const [plan, setPlan] = useState<PurchasePlan>();
  const [selected, setSelected] = useState('');
  const [chartSku, setChartSku] = useState('');
  const [file, setFile] = useState<File>();
  const [error, setError] = useState('');
  const [operation, setOperation] = useState<Operation>();
  const busy = operation !== undefined;
  const [refresh, setRefresh] = useState(0);
  const warehouseOptions = state?.warehouses.map(warehouse => ({ value: warehouse.id, label: warehouse.name })) ?? [];
  const row = plan?.rows.find(item => item.sku === selected);
  const rows = [...(plan?.rows ?? [])].sort((a, b) => (b.recommendedPurchase ?? -1) - (a.recommendedPurchase ?? -1));
  const chartRow = rows.find(item => item.sku === chartSku) ?? rows[0];
  const purchases = rows.filter(item => (item.recommendedPurchase ?? 0) > 0).length;
  const unknown = rows.filter(item => item.recommendedPurchase === null).length;
  const currentMonth = dayjs(meta?.currentMonth);

  useEffect(() => {
    const controller = new AbortController();
    forecastApi.history(undefined, undefined, controller.signal).then(result => {
      if (!controller.signal.aborted) setMeta(result);
    }).catch((failure: ApiError) => {
      if (!controller.signal.aborted) {
        setError(failure.code === 'UPSTREAM_UNAVAILABLE' ? 'Планирование недоступно. Запустите профиль forecast.' : failure.message);
      }
    });
    return () => controller.abort();
  }, [refresh]);

  async function perform(kind: Operation, action: () => Promise<void>) {
    setOperation(kind);
    setError('');
    try { await action(); }
    catch (failure) { setError((failure as Error).message); }
    finally { setOperation(undefined); }
  }

  function invalidate() {
    setPlan(undefined);
    setSelected('');
    setChartSku('');
  }

  async function loadHistory() {
    if (!file) return;
    await perform('import', async () => {
      const result = await forecastApi.importHistory(file);
      setMeta(result);
      setFile(undefined);
      invalidate();
    });
  }

  function calculate({ month, ...fields }: FormFields) {
    void perform('calculate', async () => {
      const result = await forecastApi.calculate({ ...fields, from: month.format('YYYY-MM') });
      setPlan(result);
      setSelected('');
      setChartSku('');
    });
  }

  function download() {
    if (!plan) return;
    void perform('export', async () => {
      const blob = await forecastApi.export(plan);
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = `purchase-plan-${plan.period.from}.json`;
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
  }

  return <div className="page-content forecast-page">
    <div className="page-heading"><div>
      <Typography.Title level={2}>Планировщик закупок</Typography.Title>
    </div></div>
    {error && <Alert className="notice" type="error" showIcon message={error}
      action={!meta && <Button onClick={() => { setError(''); setRefresh(value => value + 1); }}>Повторить</Button>} />}
    {!meta ? (!error && <Spin aria-label="Загружаем историю" />) : <>
      <Card className="forecast-controls">
        <details className="forecast-history-actions">
          <summary>История спроса</summary>
          <Space wrap>
          <Tag color={meta.source === 'synthetic' ? 'purple' : undefined}>
            {sources[meta.source]}{meta.source !== 'none' && ` · ${display(meta.count)} записей`}
          </Tag>
          <Upload accept=".json,application/json" showUploadList={false} disabled={busy}
            beforeUpload={selectedFile => { setFile(selectedFile); return Upload.LIST_IGNORE; }}>
            <Button icon={<UploadOutlined />}>Выбрать JSON истории</Button>
          </Upload>
          {file && <Popconfirm title="Заменить историю?" description={file.name}
            okText="Импортировать" cancelText="Отмена" onConfirm={loadHistory} disabled={busy}>
            <Button type="primary" loading={operation === 'import'} disabled={busy}>Импортировать историю</Button>
          </Popconfirm>}
          </Space>
        </details>
        {warehouseOptions.length > 0 ? <Form<FormFields> layout="vertical" disabled={busy}
          initialValues={{ warehouseId: warehouseOptions[0].value, month: currentMonth, months: 1, safetyPercent: 15 }}
          onValuesChange={invalidate} onFinish={calculate}>
          <div className="forecast-filters">
            <Form.Item label="Склад" name="warehouseId" rules={[{ required: true }]}>
              <Select options={warehouseOptions} showSearch optionFilterProp="label" />
            </Form.Item>
            <Form.Item label="Начало периода" name="month" rules={[{ required: true }]}>
              <DatePicker picker="month" format="MMMM YYYY" allowClear={false}
                disabledDate={date => date.isBefore(currentMonth, 'month') || date.isAfter(currentMonth.add(12, 'month'), 'month')} />
            </Form.Item>
            <Form.Item label="Горизонт" name="months">
              <Select options={[{ value: 1, label: 'Месяц' }, { value: 3, label: 'Сезон · 3 месяца' }]} />
            </Form.Item>
            <Form.Item label="Страховой запас, %" name="safetyPercent" rules={[{ required: true }]}>
              <InputNumber min={0} max={40} precision={0} />
            </Form.Item>
            <Form.Item label="Доставка, дней" name="leadTimeDays" tooltip="Укажите срок доставки, чтобы узнать дату оформления заказа">
              <InputNumber min={0} max={365} precision={0} placeholder="Необязательно" />
            </Form.Item>
          </div>
          <Space wrap>
            <Button type="primary" htmlType="submit" loading={operation === 'calculate'} disabled={busy}>Рассчитать</Button>
            <Button icon={<DownloadOutlined />} onClick={download} loading={operation === 'export'} disabled={!plan || busy}>
              Скачать план
            </Button>
          </Space>
        </Form> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="Добавьте склад, чтобы рассчитать закупки" />}
      </Card>
      {plan && <>
        <Card className="forecast-results" title="Что докупить"
          extra={<Typography.Text type="secondary">К закупке {purchases} · не хватает данных {unknown}</Typography.Text>}>
          {plan.warnings.length > 0 && <details className="forecast-notes">
            <summary>Что учтено в расчёте</summary>
            <ul>{plan.warnings.map(warning => <li key={warning}>{warning}</li>)}</ul>
          </details>}
          <Table<ForecastRow> size="small" rowKey="sku" dataSource={rows} scroll={{ x: 670 }}
            pagination={{ pageSize: 10, hideOnSinglePage: true }}
            locale={{ emptyText: 'На выбранном складе пока нет материалов для прогноза' }}
            columns={[
              { title: 'Материал', dataIndex: 'sku', width: 190, render: (sku: string, item) =>
                <Button type="link" className="forecast-sku" onClick={() => setSelected(sku)} aria-pressed={selected === sku}>
                  {item.name && item.name !== sku ? `${item.name} (${sku})` : sku}
                </Button> },
              { title: 'Докупить', width: 140, dataIndex: 'recommendedPurchase', render: (value: number | null) =>
                value === null ? 'Нет рекомендации' : value > 0 ? <Tag color="orange">{display(value)} шт.</Tag> : 'Запаса хватает' },
              { title: 'Ближайший срок', width: 180, render: (_, item) => {
                const next = item.months.find(month => (month.purchase ?? 0) > 0);
                if (!next) return '—';
                const availableBy = next.month === plan.asOf.slice(0, 7) ? plan.asOf : `${next.month}-01`;
                return <Space direction="vertical" size={2}>
                  <span>{next.orderBy ? `Заказать до ${displayDate(next.orderBy)}` : `Нужно к ${displayDate(availableBy)}`}</span>
                  {next.urgent && <Tag color="red">Срочно</Tag>}
                </Space>;
              } },
              { title: 'Свободно', dataIndex: 'freeStock', render: display },
              { title: 'История', dataIndex: 'quality', render: (value: ForecastRow['quality']) => quality[value] },
            ]} />
        </Card>
        {chartRow && <Card className="forecast-details" title="Спрос по месяцам">
          <Space direction="vertical" size="middle" style={{ width: '100%', minWidth: 0 }}>
            <Select aria-label="Материал на графике" value={chartRow.sku} onChange={setChartSku}
              style={{ width: 'min(100%, 360px)' }} showSearch optionFilterProp="label"
              options={rows.map(item => ({ value: item.sku, label: item.name && item.name !== item.sku ? `${item.name} (${item.sku})` : item.sku }))} />
            <DemandChartBody key={plan.calculatedAt + chartRow.sku} plan={plan} row={chartRow} />
          </Space>
        </Card>}
        <Drawer open={!!row} title="Детали закупки" width="min(900px, 100vw)" onClose={() => setSelected('')}>
          {row && <>
            <Typography.Paragraph>
              Спрос {display(row.forecast)} · Текущие заявки {display(row.backlog)} · Страховой запас {display(row.safetyStock)} · До периода {display(row.earlyPurchase)}
            </Typography.Paragraph>
            <ForecastDetails key={plan.calculatedAt + row.sku} plan={plan} row={row} />
          </>}
        </Drawer>
      </>}
    </>}
  </div>;
}
