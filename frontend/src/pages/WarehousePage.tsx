import { useEffect, useState } from 'react';
import { Alert, AutoComplete, Button, Card, Col, Form, Input, InputNumber, Modal, Row, Select, Space, Table, Typography } from 'antd';
import type { DispatcherApi, Route, StateDto, StockItem } from '../types';

type Edit =
  | { kind: 'warehouse' }
  | { kind: 'stock'; item?: StockItem }
  | { kind: 'remove-stock'; item: StockItem }
  | { kind: 'route'; route?: Route }
  | { kind: 'remove-route'; route: Route };

type Fields = Route & { name: string; onHand: number };
const required = [{ required: true, message: 'Заполните поле' }];
const routeTitle = (edit: Edit) => {
  switch (edit.kind) {
    case 'warehouse': return 'Новый склад';
    case 'stock': return edit.item ? 'Изменить остаток' : 'Добавить остаток';
    case 'remove-stock': return 'Убрать материал со склада?';
    case 'route': return edit.route ? 'Изменить маршрут' : 'Новый маршрут';
    case 'remove-route': return 'Удалить маршрут?';
  }
};

export function WarehousePage({ api, state, setState, reload }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void; reload: () => Promise<void>;
}) {
  const [routes, setRoutes] = useState<Route[]>([]);
  const [warehouseId, setWarehouseId] = useState('');
  const [edit, setEdit] = useState<Edit | null>(null);
  const [busy, setBusy] = useState(false);
  const [loadError, setLoadError] = useState('');
  const [error, setError] = useState('');
  const [form] = Form.useForm<Fields>();
  const fromWarehouseId = Form.useWatch('fromWarehouseId', { form, preserve: true });
  const toWarehouseId = Form.useWatch('toWarehouseId', { form, preserve: true });
  const warehouses = state?.warehouses ?? [];
  const selected = warehouses.find(warehouse => warehouse.id === warehouseId) ?? warehouses[0];
  const warehouseOptions = warehouses.map(({ id, name }) => ({ value: id, label: name }));
  const materials = state?.materials ?? [];
  const names = new Map(materials.map(({ sku, name }) => [sku, name]));
  const materialName = (sku: string) => names.get(sku) ?? sku;
  const stock = state?.stock.filter(item => item.warehouseId === selected?.id) ?? [];
  const present = new Set(stock.map(item => item.sku));
  const stockOptions = materials.filter(material => !present.has(material.sku))
    .map(({ name }) => ({ value: name }));
  const describeRoute = (route: Route) => [route.fromWarehouseId, route.toWarehouseId]
    .map(id => warehouses.find(item => item.id === id)?.name ?? id).join(' → ');

  useEffect(() => {
    let active = true;
    api.getRoutes()
      .then(items => { if (active) { setRoutes(items); setLoadError(''); } })
      .catch(failure => { if (active) setLoadError((failure as Error).message); });
    return () => { active = false; };
  }, [api, state?.version]);

  function open(next: Edit) {
    setError('');
    form.setFieldsValue({
      name: '',
      onHand: next.kind === 'stock' ? next.item?.onHand ?? 1 : undefined,
      fromWarehouseId: next.kind === 'route' ? next.route?.fromWarehouseId : undefined,
      toWarehouseId: next.kind === 'route' ? next.route?.toWarehouseId : undefined,
      costPerUnitKopecks: next.kind === 'route' ? next.route?.costPerUnitKopecks : undefined,
      durationMinutes: next.kind === 'route' ? next.route?.durationMinutes : undefined,
    });
    setEdit(next);
  }

  async function save(values?: Fields) {
    if (!edit || busy) return;
    setError('');
    setBusy(true);
    const version = state?.version || '0';
    try {
      if (edit.kind === 'warehouse' && values) {
        await api.createWarehouse(values.name.trim(), version);
        await reload();
      } else if (edit.kind === 'stock' && selected && values) {
        const updated = edit.item
          ? await api.setStock(selected.id, edit.item.sku, values.onHand, version)
          : await api.addStockMaterial(selected.id, values.name.trim(), values.onHand, version);
        setState(updated);
      } else if (edit.kind === 'remove-stock' && selected) {
        setState(await api.setStock(selected.id, edit.item.sku, 0, version));
      } else if (edit.kind === 'route' && values) {
        if (values.fromWarehouseId === values.toWarehouseId) throw new Error('Выберите два разных склада');
        if (!edit.route && routes.some(route => route.fromWarehouseId === values.fromWarehouseId && route.toWarehouseId === values.toWarehouseId)) {
          throw new Error('Такой маршрут уже есть. Его можно изменить в списке маршрутов');
        }
        await api.saveRoute(values, version, edit.route);
        await reload();
      } else if (edit.kind === 'remove-route') {
        await api.deleteRoute(edit.route, version);
        await reload();
      }
      setEdit(null);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const removing = edit?.kind === 'remove-stock' || edit?.kind === 'remove-route';

  return <div className="page-content">
    <div className="page-heading"><div>
      <Typography.Title level={2}>Склады и остатки</Typography.Title>
      <Typography.Text type="secondary">Количество на складах, маршруты и тарифы перевозок</Typography.Text>
    </div><Button type="primary" onClick={() => open({ kind: 'warehouse' })}>Добавить склад</Button></div>
    {loadError && <Alert className="notice" type="error" showIcon message="Маршруты не загружены" description={loadError} />}
    <Row gutter={[16, 16]}>
      <Col xs={24} xl={13}>
        <Card title="Остатки" size="small" extra={<Space wrap>
          <Select aria-label="Склад" value={selected?.id} onChange={setWarehouseId} options={warehouseOptions} placeholder="Склад" />
          <Button size="small" disabled={!selected} onClick={() => open({ kind: 'stock' })}>Добавить остаток</Button>
        </Space>}>
          <div className="stock-summary">
            <span>Позиций <strong>{stock.filter(item => item.onHand > 0).length}</strong></span>
            <span>Единиц <strong>{stock.reduce((sum, item) => sum + item.onHand, 0).toLocaleString('ru-RU')}</strong></span>
          </div>
          <Table<StockItem> size="small" rowKey="sku" dataSource={stock} scroll={{ x: 550 }}
            pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
            locale={{ emptyText: 'Материалов на складе пока нет' }} columns={[
              { title: 'Материал', dataIndex: 'sku', render: materialName },
              { title: 'Всего', dataIndex: 'onHand' },
              { title: 'Резерв', dataIndex: 'reserved' },
              { title: 'Удержано', dataIndex: 'held' },
              { title: 'Свободно', dataIndex: 'free' },
              { title: 'Действия', render: (_, item) => <Space wrap>
                <Button size="small" onClick={() => open({ kind: 'stock', item })}>Изменить</Button>
                <Button size="small" danger disabled={item.reserved + item.held > 0}
                  onClick={() => open({ kind: 'remove-stock', item })}>Убрать</Button>
              </Space> },
            ]} />
        </Card>
      </Col>
      <Col xs={24} xl={11}>
        <Card title="Маршруты и тарифы" size="small" extra={<Button size="small" disabled={warehouses.length < 2}
          onClick={() => open({ kind: 'route' })}>Добавить маршрут</Button>}>
          <Table<Route> size="small" rowKey={route => JSON.stringify([route.fromWarehouseId, route.toWarehouseId])}
            dataSource={routes} scroll={{ x: 470 }} pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
            locale={{ emptyText: 'Маршрутов пока нет' }} columns={[
              { title: 'Маршрут', render: (_, route) => describeRoute(route) },
              { title: 'Цена / ед.', render: (_, route) => `${(route.costPerUnitKopecks / 100).toFixed(2)} ₽` },
              { title: 'Время', render: (_, route) => `${route.durationMinutes} мин` },
              { title: 'Действия', render: (_, route) => <Space wrap>
                <Button size="small" onClick={() => open({ kind: 'route', route })}>Изменить</Button>
                <Button size="small" danger onClick={() => open({ kind: 'remove-route', route })}>Удалить</Button>
              </Space> },
            ]} />
        </Card>
      </Col>
    </Row>
    <Modal title={edit && routeTitle(edit)} open={!!edit} onCancel={() => setEdit(null)}
      onOk={() => removing ? void save() : form.submit()} confirmLoading={busy}
      okText={removing ? 'Удалить' : 'Сохранить'} cancelText="Закрыть" okButtonProps={{ danger: removing }}
      closable={!busy} maskClosable={!busy} keyboard={!busy} cancelButtonProps={{ disabled: busy }}>
      {error && <Alert className="notice" type="error" showIcon message={error} />}
      {edit?.kind === 'remove-route' && <p>{describeRoute(edit.route)}. Маршрут исчезнет из новых расчётов.</p>}
      {edit?.kind === 'remove-stock' && <p>{materialName(edit.item.sku)} · {selected?.name}</p>}
      <Form form={form} layout="vertical" onFinish={values => void save(values)}>
        {edit?.kind === 'warehouse' && <Form.Item label="Название склада" name="name"
          rules={[{ required: true, whitespace: true, message: 'Укажите название склада' }]}><Input maxLength={128} /></Form.Item>}
        {edit?.kind === 'stock' && <>
          {edit.item ? <Form.Item label="Материал"><Input value={materialName(edit.item.sku)} readOnly /></Form.Item> :
            <Form.Item label="Материал" name="name" rules={[{ required: true, whitespace: true, message: 'Укажите материал' }]}
              extra="Выберите материал из реестра или введите новое название.">
              <AutoComplete options={stockOptions} placeholder="Название материала"
                filterOption={(value, option) => !!option && option.value.toLocaleLowerCase().includes(value.trim().toLocaleLowerCase())} />
            </Form.Item>}

          <Form.Item label={`Итоговое количество на складе «${selected?.name ?? ''}»`} name="onHand" rules={required}>
            <InputNumber min={edit.item ? edit.item.reserved + edit.item.held : 1} max={1_000_000_000} precision={0} style={{ width: '100%' }} />
          </Form.Item>
        </>}
        {edit?.kind === 'route' && <>
          <Form.Item label="Склад отправления" name="fromWarehouseId" rules={required}>
            <Select allowClear options={warehouseOptions.filter(warehouse => warehouse.value !== toWarehouseId)} />
          </Form.Item>
          <Form.Item label="Склад назначения" name="toWarehouseId" rules={required}>
            <Select allowClear options={warehouseOptions.filter(warehouse => warehouse.value !== fromWarehouseId)} />
          </Form.Item>
          <Form.Item label="Тариф, копеек за единицу" name="costPerUnitKopecks" rules={required}>
            <InputNumber min={0} max={1_000_000_000} precision={0} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item label="Время в пути, минут" name="durationMinutes" rules={required}>
            <InputNumber min={1} max={525_600} precision={0} style={{ width: '100%' }} />
          </Form.Item>
        </>}
      </Form>
    </Modal>
  </div>;
}
