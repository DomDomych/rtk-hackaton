import { useState } from 'react';
import { Alert, AutoComplete, Button, Col, Form, Input, InputNumber, Modal, Row, Select } from 'antd';
import type { RequestInput, StateDto } from '../types';

type Fields = Omit<RequestInput, 'items' | 'newItems'> & { materials: { name: string; quantity: number }[] };

export function RequestForm({ state, onClose, create }: {
  state: StateDto | null; onClose: () => void; create: (input: RequestInput) => Promise<void>;
}) {
  const [form] = Form.useForm<Fields>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const warehouseOptions = state?.warehouses.map(({ id, name }) => ({ value: id, label: name })) ?? [];
  const materials = state?.materials ?? [];
  const options = materials.map(({ name, sku }) => ({ value: name, label: name, sku }));

  async function submit({ id, warehouseId, priority, materials: rows }: Fields) {
    if (busy) return;
    setError('');
    const items: RequestInput['items'] = [];
    const newItems: NonNullable<RequestInput['newItems']> = [];
    const seen = new Set<string>();
    for (const row of rows) {
      const name = row.name.trim();
      const lower = name.toLocaleLowerCase();
      const match = materials.find(item => item.name.toLocaleLowerCase() === lower);
      const key = match?.sku ?? lower;
      if (seen.has(key)) {
        setError(`Материал «${name}» указан несколько раз`);
        return;
      }
      seen.add(key);
      if (match) items.push({ sku: match.sku, quantity: row.quantity });
      else newItems.push({ name, quantity: row.quantity });
    }
    setBusy(true);
    try {
      await create({ id: id.trim(), warehouseId, priority, items, newItems });
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <Modal title="Новая заявка" open onCancel={onClose} onOk={() => form.submit()} okText="Создать"
    cancelText="Закрыть" confirmLoading={busy} closable={!busy} maskClosable={!busy} keyboard={!busy}
    okButtonProps={{ disabled: !warehouseOptions.length }} cancelButtonProps={{ disabled: busy }}>
    {error && <Alert className="notice" type="error" showIcon message={error} />}
    {!warehouseOptions.length && <Alert className="notice" type="info" showIcon message="Сначала создайте склад или загрузите JSON" />}
    <Form form={form} layout="vertical" onFinish={values => void submit(values)}
      initialValues={{ priority: 2, warehouseId: warehouseOptions[0]?.value, materials: [{ name: '', quantity: 1 }] }}>
      <Form.Item name="id" label="Номер заявки" rules={[{ required: true, whitespace: true, message: 'Укажите номер' }, { pattern: /^\S+$/, message: 'Номер заявки должен быть без пробелов' }]}>
        <Input placeholder="Например, R105" maxLength={128} />
      </Form.Item>
      <Row gutter={12}>
        <Col xs={24} sm={14}><Form.Item name="warehouseId" label="Склад назначения" rules={[{ required: true, message: 'Выберите склад' }]}>
          <Select options={warehouseOptions} />
        </Form.Item></Col>
        <Col xs={24} sm={10}><Form.Item name="priority" label="Приоритет" rules={[{ required: true, message: 'Укажите приоритет' }]}>
          <Select options={[1, 2, 3].map(value => ({ value, label: String(value) }))} />
        </Form.Item></Col>
      </Row>
      <strong>Материалы</strong>
      <p className="muted small">Выберите материал из списка или введите новое название для реестра.</p>
      <Form.List name="materials">{(fields, { add, remove }) => <>
        {fields.map(field => <Row gutter={8} key={field.key}>
          <Col span={14}><Form.Item name={[field.name, 'name']} rules={[{ required: true, whitespace: true, message: 'Укажите материал' }]}>
            <AutoComplete aria-label="Материал" options={options} placeholder="Название материала"
              filterOption={(value, option) => !!option && `${option.value} ${option.sku}`.toLocaleLowerCase().includes(value.trim().toLocaleLowerCase())} />
          </Form.Item></Col>
          <Col span={7}><Form.Item name={[field.name, 'quantity']} rules={[{ required: true, message: 'Укажите количество' }]}>
            <InputNumber aria-label="Количество" min={1} max={1_000_000} precision={0} style={{ width: '100%' }} />
          </Form.Item></Col>
          <Col span={3}><Button aria-label="Убрать строку" disabled={fields.length === 1} onClick={() => remove(field.name)}>×</Button></Col>
        </Row>)}
        <Button onClick={() => add({ name: '', quantity: 1 })}>Добавить материал</Button>
      </>}</Form.List>
    </Form>
  </Modal>;
}
