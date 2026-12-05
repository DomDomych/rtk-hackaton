import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, ConfigProvider, Layout, Menu, Spin } from 'antd';
import { AppstoreOutlined, ApartmentOutlined, ReloadOutlined } from '@ant-design/icons';
import type { StateDto } from './types';
import { api, mode } from './api';
import { RequestsPage } from './pages/RequestsPage';
import { WarehousePage } from './pages/WarehousePage';

const { Sider, Content } = Layout;
export default function App() {
  const [state, setState] = useState<StateDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [page, setPage] = useState('requests');
  const reload = useCallback(() => {
    setLoading(true); setError('');
    api.getState().then(incoming => setState(current => !current || incoming.revision >= current.revision ? incoming : current))
      .catch(e => setError((e as Error).message)).finally(() => setLoading(false));
  }, []);
  useEffect(reload, [reload]);
  return <ConfigProvider theme={{ token: { colorPrimary: '#6b4eb6', borderRadius: 10, fontFamily: 'Inter, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif', colorBgLayout: '#f5f6fa' }, components: { Layout: { siderBg: '#1e2033' }, Menu: { darkItemBg: '#1e2033', darkItemSelectedBg: '#55428a' } } }}>
    <Layout className="app-layout"><Sider className="sidebar" width={236} breakpoint="lg" collapsedWidth="0"><div className="brand"><div className="brand-mark">R</div><div><strong>Резерв</strong><span>Диспетчерская</span></div></div><div className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</div><Menu theme="dark" mode="inline" selectedKeys={[page]} onClick={e => setPage(e.key)} items={[{ key: 'requests', icon: <AppstoreOutlined />, label: 'Заявки и остатки' }, ...(mode === 'mock' || state?.features.multiWarehouse ? [{ key: 'warehouses', icon: <ApartmentOutlined />, label: 'Несколько складов' }] : [])]} /><div className="sidebar-bottom"><span className="status-dot" />Локальный прототип<br /><small>Hack iN Home 2026</small></div></Sider>
      <Content className="main-content">{error && <div className="startup-error"><Alert type="error" showIcon message="Не удалось получить состояние" description={error} action={<Button icon={<ReloadOutlined />} onClick={reload}>Повторить</Button>} /></div>}{loading && !state ? <div className="initial-spin"><Spin size="large" aria-label="Подключаемся" /></div> : page === 'warehouses' && (mode === 'mock' || state?.features.multiWarehouse) ? <WarehousePage api={api} logisticsEnabled={mode === 'mock' || !!state?.features.logistics} /> : <RequestsPage api={api} state={state} setState={setState} loading={loading} setLoading={setLoading} reload={reload} mode={mode} />}</Content>
    </Layout>
  </ConfigProvider>;
}
