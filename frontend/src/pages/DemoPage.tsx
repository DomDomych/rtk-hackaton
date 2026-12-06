import { useState } from 'react';
import { Alert, Button, Card, Modal, Space, Typography } from 'antd';
import { DeleteOutlined } from '@ant-design/icons';
import { api, call } from '../api/http';
import { forecastApi } from '../api/forecast';
import type { StateDto } from '../types';

const examples = {
  single: { title: 'Один склад', description: 'Четыре монтажные заявки. Проверьте резерв, дефицит и отмену резерва R101.', file: '/demo.json', multi: false },
  multi: { title: 'Несколько складов', description: 'Склады-доноры, транзитный склад и заявка для сравнения планов перевозки.', file: '/multi-demo.json', multi: true },
  forecast: { title: 'Планирование закупок', description: 'Два склада и синтетическая история спроса для расчёта закупок.', file: '/forecast-stock-demo.json', multi: true },
} as const;
type Example = keyof typeof examples;

async function exampleFile(path: string) {
  const response = await fetch(path);
  if (!response.ok) throw new Error('Не удалось получить файл примера');
  return new File([await response.blob()], path.split('/').pop() ?? 'demo.json', { type: 'application/json' });
}

export function DemoPage({ state, setState, reload }: {
  state: StateDto | null; setState: (value: StateDto) => void; reload: () => Promise<void>;
}) {
  const [dialog, setDialog] = useState<Example | 'reset'>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ type: 'success' | 'error'; text: string }>();

  async function run(action: Example | 'reset') {
    setBusy(true);
    setNotice(undefined);
    try {
      if (action === 'reset') {
        await call('/api/inventory/demo/reset', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirmation: 'reset-demo-data', expectedVersion: state?.version }),
        });
        await reload();
        setNotice({ type: 'success', text: 'Рабочая база очищена' });
      } else {
        const definition = examples[action];
        const file = await exampleFile(definition.file);
        const history = action === 'forecast' ? await exampleFile('/forecast-history-demo.json') : undefined;
        if (history) await forecastApi.history();
        const updated = await api.importFile(file, definition.multi);
        setState(updated);
        const report = updated.importReport;
        if (history) await forecastApi.importHistory(history);
        setNotice({
          type: 'success',
          text: report ? `Добавлено заявок ${report.addedRequests}, складов ${report.addedWarehouses}. Пропущено заявок ${report.skippedRequestIds.length}.${history ? ' История спроса загружена.' : ''}` : 'Пример загружен',
        });
      }
      setDialog(undefined);
    } catch (failure) {
      setNotice({ type: 'error', text: (failure as Error).message });
    } finally {
      setBusy(false);
    }
  }

  return <div className="page-content demo-page">
    <div className="page-heading"><div><Typography.Title level={2}>Тестовые данные</Typography.Title>
      <Typography.Text type="secondary">Примеры для демонстрации XStack на хакатоне</Typography.Text></div></div>
    {!dialog && notice && <Alert className="notice" type={notice.type} showIcon message={notice.text} />}
    <div className="demo-examples">
      {(Object.keys(examples) as Example[]).map(key => <Card key={key} title={examples[key].title}>
        <Typography.Paragraph>{examples[key].description}</Typography.Paragraph>
        <Button type="primary" onClick={() => { setNotice(undefined); setDialog(key); }}>Загрузить пример</Button>
      </Card>)}
    </div>
    <Card title="Рабочая база">
      <Space wrap>
        <Button danger icon={<DeleteOutlined />} disabled={!state} onClick={() => { setNotice(undefined); setDialog('reset'); }}>Очистить БД</Button>
      </Space>
    </Card>
    <Modal open={!!dialog} title={dialog === 'reset' ? 'Очистить рабочую базу?' : 'Загрузить тестовый пример?'}
      onCancel={() => { if (!busy) { setDialog(undefined); setNotice(undefined); } }}
      onOk={() => { if (dialog) void run(dialog); }} confirmLoading={busy}
      okText={dialog === 'reset' ? 'Очистить БД' : 'Загрузить'} cancelText="Отмена"
      okButtonProps={{ danger: dialog === 'reset' }} closable={!busy} maskClosable={!busy} cancelButtonProps={{ disabled: busy }}>
      {dialog && notice?.type === 'error' && <Alert className="notice" type="error" showIcon message={notice.text} />}
      {dialog === 'reset' ? <p>Инструмент для хакатона. Склады, материалы, остатки, заявки, маршруты, перевозки и история чата будут удалены из PostgreSQL. Отменить очистку нельзя.</p>
        : <p>{dialog === 'forecast' ? 'Складские данные будут добавлены, а история прогноза заменена синтетической.' : 'Пример дополнит рабочий набор. Существующие заявки и остатки сохранятся.'}</p>}
    </Modal>
  </div>;
}
