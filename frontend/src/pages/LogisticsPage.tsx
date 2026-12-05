import { useEffect, useState } from 'react';
import { Alert, Button, Card, Empty, Select, Space, Tag, Typography, message } from 'antd';
import type { DispatcherApi, Plan, PlanningJob, StateDto } from '../types';

const { Title, Text } = Typography;
const strategy = { cheapest: 'Минимальная стоимость', fastest: 'Минимальное время' };
const jobStatus = { queued: 'В очереди', running: 'Рассчитывается', completed: 'Готово', failed: 'Ошибка расчёта' };

export function LogisticsPage({ api, state, reload }: { api: DispatcherApi; state: StateDto | null; reload: () => Promise<void> }) {
  const [requestId, setRequestId] = useState('');
  const [job, setJob] = useState<PlanningJob | null>(null);
  const [dispatchedPlanId, setDispatchedPlanId] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [pollingPaused, setPollingPaused] = useState(false);
  const [messages, holder] = message.useMessage();
  const waiting = state?.requests.filter(request => request.status === 'waiting') || [];

  useEffect(() => { setJob(null); setRequestId(''); setPollingPaused(false); setDispatchedPlanId(''); }, [state?.datasetId]);

  useEffect(() => {
    if (!job || pollingPaused || (job.status !== 'queued' && job.status !== 'running')) return;
    let active = true;
    const timer = setInterval(() => {
      api.getJob(job.jobId).then(next => { if (active) setJob(next); }).catch(failure => { if (active) { setError((failure as Error).message); setPollingPaused(true); } });
    }, 2000);
    return () => { active = false; clearInterval(timer); };
  }, [api, job?.jobId, job?.status, pollingPaused]);

  async function createJob() {
    if (!state?.datasetId || !requestId) return;
    setBusy(true); setError(''); setJob(null); setPollingPaused(false); setDispatchedPlanId('');
    try { setJob(await api.createJob(requestId, state.datasetId)); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }
  async function dispatch(plan: Plan) {
    setBusy(true); setError('');
    try { await api.dispatchPlan(plan.planId); setDispatchedPlanId(plan.planId); await reload(); messages.success('План отправлен. Перевозки доступны в разделе приёмки.'); }
    catch (failure) { setError((failure as Error).message); await reload(); }
    finally { setBusy(false); }
  }
  async function refreshJob() {
    if (!job) return;
    setBusy(true); setError('');
    try { setJob(await api.getJob(job.jobId)); setPollingPaused(false); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }

  return <div className="page-content">{holder}
    <div className="page-heading"><div><div className="eyebrow">ПЛАНИРОВАНИЕ</div><Title level={2}>Планы перевозок</Title><Text type="secondary">Выберите ожидающую заявку, сравните стоимость и срок, затем отправьте план</Text></div></div>
    {(!state?.loaded || state.mode !== 'multi') && <Alert className="notice" showIcon type="info" message="Нужен многоскладской набор" description="Загрузите его в разделе «Склады и маршруты»." />}
    {error && <Alert className="notice" showIcon type="error" message="Операция не выполнена" description={error} />}
    <Card title="Рассчитать варианты"><Space wrap><Select value={requestId || undefined} placeholder="Ожидающая заявка" style={{ width: 240 }} onChange={value => { setRequestId(value); setJob(null); }} options={waiting.map(request => ({ value: request.id, label: `${request.id} · склад ${request.warehouseId}` }))} /><Button type="primary" disabled={state?.mode !== 'multi' || !requestId || busy} loading={busy} onClick={() => void createJob()}>Рассчитать планы</Button></Space>{!waiting.length && state?.mode === 'multi' && <p className="footnote">Ожидающих заявок нет.</p>}</Card>
    {job && <Card className="section-row" title={`Задача ${job.jobId}`} extra={<Space><Tag color={job.status === 'failed' ? 'error' : job.status === 'completed' ? 'success' : 'processing'}>{jobStatus[job.status]}</Tag><Button size="small" onClick={() => void refreshJob()} disabled={busy}>Обновить статус</Button></Space>}>
      {job.status === 'failed' && <Alert type="error" message={typeof job.error === 'string' ? job.error : job.error?.message || 'Расчёт не выполнен'} />}
      {job.status === 'completed' && (!job.plans?.length ? <Empty description="Исполнимых планов нет" /> : <div className="plan-grid">{job.plans.map(plan => <Card key={plan.planId} size="small" title={strategy[plan.strategy] || plan.strategy} extra={<Tag>{plan.planId}</Tag>}>
        <div className="plan-summary"><span>Стоимость: <strong>{(plan.totalCostKopecks / 100).toFixed(2)} ₽</strong></span><span>Готовность: <strong>{plan.readyInMinutes} мин</strong></span></div>
        <p>Перемещения: {plan.transfers.length || 'нет'}</p><ul>{plan.transfers.map((transfer, index) => <li key={index}>{transfer.fromWarehouseId} → {transfer.toWarehouseId} через {transfer.pathWarehouseIds.join(' → ')}: {transfer.items.map(item => `${item.sku} × ${item.quantity}`).join(', ')} · {(transfer.costKopecks / 100).toFixed(2)} ₽ · {transfer.durationMinutes} мин</li>)}</ul>
        <p>Удержать на складе: {plan.localHolds.map(item => `${item.sku} × ${item.quantity}`).join(', ') || 'ничего'}</p><p>Появится резерв: {plan.projectedReservedRequestIds.join(', ') || 'после приёмки'}</p><p className="muted small">План действителен до {new Date(plan.expiresAt).toLocaleString('ru-RU')}</p>
        <Button type="primary" disabled={busy || !!dispatchedPlanId || Date.parse(plan.expiresAt) <= Date.now()} onClick={() => void dispatch(plan)}>{dispatchedPlanId === plan.planId ? 'План отправлен' : dispatchedPlanId ? 'Набор изменён' : Date.parse(plan.expiresAt) <= Date.now() ? 'План истёк' : 'Отправить по плану'}</Button>
      </Card>)}</div>)}
      {!!job.shortages?.length && <p className="footnote">Остаточный дефицит: {job.shortages.map(item => `${item.sku} × ${item.quantity}`).join(', ')}</p>}
    </Card>}
  </div>;
}
