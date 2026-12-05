import { useEffect, useState } from 'react';
import { Alert, Button, Card, Drawer, Empty, Modal, Space, Tag, Typography, message } from 'antd';
import type { DispatcherApi, Plan, PlanningJob, RequestDto, Shipment, StateDto } from '../types';
import dayjs from 'dayjs';
import { MaterialList } from './MaterialList';

const { Text } = Typography;
const statusNames = { waiting: 'Ожидает материалы', reserved: 'Материалы в резерве', waiting_delivery: 'Материалы в пути', cancelled: 'Отменена', completed: 'Выполнена' };
const planNames = { cheapest: 'Дешевле', fastest: 'Быстрее' };

export function RequestDetail({ request, state, api, onClose, setState, reload }: {
  request: RequestDto | undefined; state: StateDto | null; api: DispatcherApi; onClose: () => void;
  setState: (state: StateDto) => void; reload: () => Promise<void>;
}) {
  const [shipments, setShipments] = useState<Shipment[]>([]);
  const [calculation, setCalculation] = useState<{ version: string; job: PlanningJob } | null>(null);
  const version = state?.version;
  const job = calculation?.version === version ? calculation?.job : undefined;
  const plans = job?.plans?.filter(plan => plan.requestId === request?.id) ?? [];
  const hasValidPlan = plans.some(plan => Date.parse(plan.expiresAt) > Date.now());
  const pending = job?.status === 'queued' || job?.status === 'running';
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [messages, holder] = message.useMessage();
  const [modal, modalHolder] = Modal.useModal();
  const warehouseName = (id: string) => state?.warehouses.find(warehouse => warehouse.id === id)?.name || id;
  const cacheKey = request && state?.datasetId ? `xstack:job:${state.datasetId}:${request.id}` : '';

  useEffect(() => {
    if (!request) return;
    let active = true;
    api.getShipments().then(items => {
      if (active) setShipments(items.filter(item => item.requestId === request.id)
        .sort((a, b) => Number(a.status === 'received') - Number(b.status === 'received')));
    }).catch(failure => {
      if (active) setError((failure as Error).message);
    });
    return () => { active = false; };
  }, [api, request?.id, version]);

  useEffect(() => {
    if (!cacheKey || !version || request?.status !== 'waiting') return;
    let active = true;
    try {
      const saved = JSON.parse(localStorage.getItem(cacheKey) || 'null') as { jobId?: string; version?: string } | null;
      if (saved?.jobId && saved.version === version) {
        api.getJob(saved.jobId).then(result => {
          if (active) setCalculation(current => current?.version === version ? current : { version, job: result });
        }).catch(() => undefined);
      }
    } catch {
      return;
    }
    return () => { active = false; };
  }, [api, cacheKey, request?.status, version]);

  useEffect(() => {
    if (!job || !pending || !version) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    async function poll(jobId: string, snapshotVersion: string) {
      try {
        const result = await api.getJob(jobId);
        if (!active) return;
        setCalculation({ version: snapshotVersion, job: result });
        setError('');
      } catch (failure) {
        if (!active) return;
        setError((failure as Error).message);
        timer = setTimeout(() => void poll(jobId, snapshotVersion), 2000);
      }
    }
    timer = setTimeout(() => void poll(job.jobId, version), 2000);
    return () => { active = false; clearTimeout(timer); };
  }, [api, job, pending, version]);

  function confirmChange(action: 'cancel' | 'complete') {
    if (!request || !state) return;
    const cancel = action === 'cancel';
    const description = cancel
      ? 'Резерв будет освобождён, а ожидающие заявки пересчитаны.'
      : 'Материалы будут списаны из резерва и складского остатка. Действие нельзя отменить.';
    const dialog = modal.confirm({
      title: cancel ? `Отменить заявку ${request.id}?` : `Отметить заявку ${request.id} выполненной?`,
      content: description,
      okText: cancel ? (request.status === 'reserved' ? 'Отменить резерв' : 'Отменить заявку') : 'Завершить',
      cancelText: 'Назад',
      okButtonProps: { danger: cancel },
      onOk: async () => {
        setBusy(action);
        setError('');
        try {
          const updated = cancel
            ? await (request.status === 'reserved'
                ? api.cancelReservation(request.id, state.version)
                : api.cancelRequest(request.id, state.version))
            : await api.completeRequest(request.id, state.version);
          setState(updated);
          messages.success(cancel ? 'Заявка отменена' : 'Заявка выполнена');
        } catch (failure) {
          const detail = (failure as Error).message;
          dialog.update({ content: <><p>{description}</p><Alert showIcon type="error" message={detail} /></> });
          await reload();
          return Promise.reject(failure);
        } finally {
          setBusy('');
        }
      },
    });
  }

  async function startPlan() {
    if (!request || !state) return;
    if (pending || hasValidPlan) {
      messages.info('Показываем уже запущенный расчёт');
      return;
    }
    setBusy('plan'); setError('');
    try {
      const created = await api.createJob(request.id, state.datasetId, state.version);
      setCalculation({ version: state.version, job: created });
      try {
        localStorage.setItem(cacheKey, JSON.stringify({ jobId: created.jobId, version: state.version }));
      } catch {
        return;
      }
    } catch (failure) { setError((failure as Error).message); }
    finally { setBusy(''); }
  }

  async function dispatch(plan: Plan) {
    if (!request || plan.requestId !== request.id || Date.parse(plan.expiresAt) <= Date.now()) return;
    setBusy(plan.planId); setError('');
    try { await api.dispatchPlan(plan.planId, request.id); await reload(); messages.success('План отправлен. Приёмка доступна здесь же.'); }
    catch (failure) { setError((failure as Error).message); await reload(); }
    finally { setBusy(''); }
  }

  async function receive(shipmentId: string) {
    setBusy(shipmentId); setError('');
    try { await api.receiveShipment(shipmentId); await reload(); messages.success('Партия принята'); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(''); }
  }

  const materialNames = new Map(state?.materials.map(({ sku, name }) => [sku, name]));

  return <Drawer title={request ? `Заявка ${request.id}` : ''} open={!!request} onClose={onClose} width="min(760px, 100vw)" destroyOnClose>{holder}{modalHolder}{request && <div className="request-detail">
    <div className="request-detail-intro"><Tag color={request.status === 'completed' ? 'success' : request.status === 'cancelled' ? 'default' : request.status === 'reserved' ? 'cyan' : 'orange'}>{statusNames[request.status]}</Tag><Text type="secondary">Приоритет {request.priority} · {warehouseName(request.warehouseId)}</Text>
      {request.createdAt && <Text type="secondary">Создана <time dateTime={request.createdAt}>{dayjs(request.createdAt).format('DD.MM.YYYY HH:mm')}</time></Text>}
    </div>
    {error && <Alert showIcon type="error" className="notice" message={error} />}
    <Card size="small" title="Материалы заявки"><div className="request-detail-grid"><div><Text type="secondary">Нужно</Text><MaterialList showSKU names={materialNames} items={request.items} /></div><div><Text type="secondary">Не хватает</Text><MaterialList showSKU names={materialNames} items={request.shortages} deficit empty="Всё собрано" /></div></div></Card>
    <Space wrap className="request-actions">
      {request.status === 'reserved' && <Button type="primary" loading={busy === 'complete'} disabled={!!busy} onClick={() => confirmChange('complete')}>Отметить выполненной</Button>}
      {request.status !== 'cancelled' && request.status !== 'completed' && <Button danger loading={busy === 'cancel'} disabled={!!busy} onClick={() => confirmChange('cancel')}>{request.status === 'reserved' ? 'Отменить резерв' : 'Отменить заявку'}</Button>}
    </Space>
    {request.status === 'waiting' && <Card className="section-row" title="Как получить недостающие материалы" size="small"><p className="muted">Расчёт найдёт варианты перевозки с других складов и покажет стоимость и время.</p><Button type="primary" loading={busy === 'plan'} disabled={!!busy || !state?.datasetId || pending || hasValidPlan} onClick={() => void startPlan()}>{pending ? 'Расчёт уже идёт' : hasValidPlan ? 'Готовые планы ниже' : job?.status === 'completed' ? 'Рассчитать заново' : 'Сформировать план перевозки'}</Button>
      {job && <div className="section-row"><Tag color={job.status === 'failed' ? 'error' : job.status === 'completed' ? 'success' : 'processing'}>{job.status === 'queued' ? 'В очереди' : job.status === 'running' ? 'Рассчитывается' : job.status === 'completed' ? 'Планы готовы' : 'Ошибка расчёта'}</Tag>{job.status === 'failed' && <p className="footnote">Расчёт не выполнен. Попробуйте снова.</p>}{job.status === 'completed' && (plans.length ? <div className="request-plan-list">{plans.map(plan => <Card key={plan.planId} size="small" title={planNames[plan.strategy]}><p><strong>{(plan.totalCostKopecks / 100).toFixed(2)} ₽</strong> · {plan.readyInMinutes} мин</p><ul>{plan.transfers.map((transfer, index) => <li key={index}>{transfer.items.map(item => `${materialNames.get(item.sku) ?? item.sku} × ${item.quantity}`).join(', ')}: {transfer.pathWarehouseIds.map(warehouseName).join(' → ')}</li>)}</ul><Button disabled={!!busy || Date.parse(plan.expiresAt) <= Date.now()} loading={busy === plan.planId} onClick={() => void dispatch(plan)}>Отправить по этому плану</Button></Card>)}</div> : <Empty description="Планов нет: не хватает запасов или маршрутов" />)}</div>}
    </Card>}
    {!!shipments.length && <Card className="section-row" size="small" title="Перевозки по заявке"><div className="shipment-list">{shipments.map(shipment => <div className="shipment-item" key={shipment.id}><div><strong>{shipment.items.map(item => `${materialNames.get(item.sku) ?? item.sku} × ${item.quantity}`).join(', ')}</strong><div className="muted small">{shipment.pathWarehouseIds.map(warehouseName).join(' → ')} · {new Date(shipment.expectedArrivalAt).toLocaleString('ru-RU')}</div></div>{shipment.status === 'received' ? <Tag color="success">Принята</Tag> : <Button type="primary" loading={busy === shipment.id} disabled={!!busy} onClick={() => void receive(shipment.id)}>Принять</Button>}</div>)}</div></Card>}
  </div>}</Drawer>;
}
