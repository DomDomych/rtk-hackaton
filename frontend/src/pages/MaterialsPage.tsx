import { useState } from 'react';
import { Alert, Button, Card, Form, Input, Modal, Space, Table, Typography } from 'antd';
import type { DispatcherApi, Material, StateDto } from '../types';

type Edit = { kind: 'create' } | { kind: 'rename' | 'delete'; material: Material };

export function MaterialsPage({ api, state, setState }: {
  api: DispatcherApi; state: StateDto | null; setState: (state: StateDto) => void;
}) {
  const [search, setSearch] = useState('');
  const [edit, setEdit] = useState<Edit | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [form] = Form.useForm<{ name: string }>();
  const terms = search.trim().toLocaleLowerCase();
  const materials = (state?.materials ?? []).filter(({ sku, name }) =>
    name.toLocaleLowerCase().includes(terms) || sku.toLocaleLowerCase().includes(terms));
  const stockTotals = new Map<string, number>();
  for (const { sku, onHand } of state?.stock ?? []) {
    stockTotals.set(sku, (stockTotals.get(sku) ?? 0) + onHand);
  }

  function open(next: Edit) {
    setError('');
    form.setFieldsValue({ name: next.kind === 'rename' ? next.material.name : '' });
    setEdit(next);
  }

  async function save(name = '') {
    if (!edit || busy) return;
    setError('');
    setBusy(true);
    const version = state?.version || '0';
    try {
      if (edit.kind === 'create') {
        setState(await api.createMaterial(name, version));
      } else if (edit.kind === 'rename') {
        setState(await api.renameMaterial(edit.material.sku, name, version));
      } else {
        setState(await api.deleteMaterial(edit.material.sku, version));
      }
      setEdit(null);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <div className="page-content">
    <div className="page-heading"><div>
      <Typography.Title level={2}>Реестр материалов</Typography.Title>
      <Typography.Text type="secondary">Единый справочник для заявок и всех складов</Typography.Text>
    </div><Button type="primary" onClick={() => open({ kind: 'create' })}>Добавить материал</Button></div>
    <Card title="Материалы">
      <Input className="registry-search" aria-label="Поиск материалов" placeholder="Название или код"
        allowClear value={search} onChange={event => setSearch(event.target.value)} />
      <Table<Material> size="small" rowKey="sku" dataSource={materials} pagination={{ pageSize: 10, showSizeChanger: false }}
        scroll={{ x: 550 }} locale={{ emptyText: 'Материалы не найдены' }} columns={[
          { title: 'Название', dataIndex: 'name', sorter: (a, b) => a.name.localeCompare(b.name) },
          { title: 'Код', dataIndex: 'sku' },
          { title: 'На складах, ед.', render: (_, item) => stockTotals.get(item.sku) ?? 0 },
          { title: 'Действия', render: (_, item) => <Space wrap>
            <Button size="small" onClick={() => open({ kind: 'rename', material: item })}>Изменить</Button>
            <Button size="small" danger onClick={() => open({ kind: 'delete', material: item })}>Удалить</Button>
          </Space> },
        ]} />
    </Card>
    <Modal title={edit?.kind === 'delete' ? 'Удалить материал?' : edit?.kind === 'rename' ? 'Изменить материал' : 'Новый материал'}
      open={!!edit} onCancel={() => setEdit(null)} onOk={() => edit?.kind === 'delete' ? void save() : form.submit()}
      okText={edit?.kind === 'delete' ? 'Удалить' : 'Сохранить'} cancelText="Закрыть"
      confirmLoading={busy} closable={!busy} maskClosable={!busy} keyboard={!busy}
      okButtonProps={{ danger: edit?.kind === 'delete' }} cancelButtonProps={{ disabled: busy }}>
      {error && <Alert className="notice" type="error" showIcon message={error} />}
      {edit?.kind === 'delete' && <p>{edit.material.name}. Удаление доступно для материалов без остатков, заявок и перевозок.</p>}
      <Form hidden={edit?.kind === 'delete'} form={form} layout="vertical" onFinish={({ name }) => void save(name.trim())}>
          <Form.Item label="Название" name="name" rules={[{ required: true, whitespace: true, message: 'Укажите название' }]}>
            <Input maxLength={128} />
          </Form.Item>
        </Form>
    </Modal>
  </div>;
}
