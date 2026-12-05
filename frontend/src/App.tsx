import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, ConfigProvider, Layout, Menu, Spin } from 'antd';
import { AppstoreOutlined, ApartmentOutlined, CarOutlined, ReloadOutlined, SettingOutlined } from '@ant-design/icons';
import type { StateDto } from './types';
import { api } from './api/http';
import { RequestsPage } from './pages/RequestsPage';
import { WarehousePage } from './pages/WarehousePage';
import { LogisticsPage } from './pages/LogisticsPage';
import { ShipmentsPage } from './pages/ShipmentsPage';

const { Sider, Content } = Layout;

export default function App() {
  const [state, setState] = useState<StateDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [page, setPage] = useState('requests');
  const reload = useCallback(async () => {
    setLoading(true); setError('');
    try { setState(await api.getState()); }
    catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void reload(); }, [reload]);

  return <ConfigProvider theme={{ token: { colorPrimary: '#6b4eb6', borderRadius: 10, fontFamily: 'Inter, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif', colorBgLayout: '#f5f6fa' }, components: { Layout: { siderBg: '#1e2033' }, Menu: { darkItemBg: '#1e2033', darkItemSelectedBg: '#55428a' } } }}>
    <Layout className="app-layout"><Sider className="sidebar" width={236} breakpoint="lg" collapsedWidth="0"><div className="brand"><div className="brand-mark">R</div><div><strong>Резерв</strong><span>Диспетчерская</span></div></div><div className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</div><Menu theme="dark" mode="inline" selectedKeys={[page]} onClick={event => setPage(event.key)} items={[
      { key: 'requests', icon: <AppstoreOutlined />, label: 'Заявки и остатки' },
      { key: 'warehouses', icon: <ApartmentOutlined />, label: 'Склады и маршруты' },
      { key: 'logistics', icon: <SettingOutlined />, label: 'Планы перевозок' },
      { key: 'shipments', icon: <CarOutlined />, label: 'Перевозки и приёмка' },
    ]} /><div className="sidebar-bottom"><span className="status-dot" />Диспетчерская<br /><small>Hack iN Home 2026</small></div></Sider>
      <Content className="main-content">{error && <div className="startup-error"><Alert type="error" showIcon message="Не удалось получить состояние" description={error} action={<Button icon={<ReloadOutlined />} onClick={() => void reload()}>Повторить</Button>} /></div>}{loading && !state ? <div className="initial-spin"><Spin size="large" aria-label="Подключаемся" /></div> : page === 'warehouses' ? <WarehousePage api={api} state={state} setState={setState} reload={reload} /> : page === 'logistics' ? <LogisticsPage api={api} state={state} reload={reload} /> : page === 'shipments' ? <ShipmentsPage api={api} state={state} reload={reload} /> : <RequestsPage api={api} state={state} setState={setState} loading={loading} setLoading={setLoading} reload={reload} />}</Content>
    </Layout>
  </ConfigProvider>;
}
