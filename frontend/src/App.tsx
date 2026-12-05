import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, ConfigProvider, Layout, Menu, Spin } from 'antd';
import { AppstoreOutlined, ApartmentOutlined, CarOutlined, ReloadOutlined, SettingOutlined } from '@ant-design/icons';
import type { StateDto } from './types';
import { api } from './api/http';
import { RequestsPage } from './pages/RequestsPage';
import { WarehousePage } from './pages/WarehousePage';
import { LogisticsPage } from './pages/LogisticsPage';
import { ShipmentsPage } from './pages/ShipmentsPage';

const { Header, Sider, Content } = Layout;

export default function App() {
  const [state, setState] = useState<StateDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [page, setPage] = useState('requests');
  const [navCollapsed, setNavCollapsed] = useState(false);
  const reload = useCallback(async () => {
    setLoading(true); setError('');
    try { setState(await api.getState()); }
    catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void reload(); }, [reload]);

  return <ConfigProvider theme={{ token: { colorPrimary: '#7700ff', colorInfo: '#7700ff', colorText: '#101828', colorBgLayout: '#f5f5f7', borderRadius: 12, fontFamily: '-apple-system, BlinkMacSystemFont, Segoe UI, sans-serif' }, components: { Layout: { siderBg: '#ffffff', headerBg: '#ffffff' }, Menu: { itemBg: '#ffffff', itemSelectedBg: '#f3eaff', itemSelectedColor: '#6600e0', itemColor: '#475467' } } }}>
    <Layout className="app-layout"><Header className="topbar"><div className="topbar-identity"><img src="/rostelecom-logo.png" alt="Ростелеком" className="rt-logo" /><span className="topbar-divider" /><div className="product-name"><strong>Резерв материалов</strong><span>Диспетчерская</span></div></div><div className="topbar-system"><span className="status-dot" />Система учёта материалов</div></Header>
      <Layout className="workspace-layout"><Sider className="sidebar" width={244} breakpoint="lg" collapsedWidth="0" theme="light" collapsed={navCollapsed} onBreakpoint={setNavCollapsed} onCollapse={setNavCollapsed}><div className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</div><Menu mode="inline" selectedKeys={[page]} onClick={event => { setPage(event.key); if (window.innerWidth < 992) setNavCollapsed(true); }} items={[
      { key: 'requests', icon: <AppstoreOutlined />, label: 'Заявки и остатки' },
      { key: 'warehouses', icon: <ApartmentOutlined />, label: 'Склады и маршруты' },
      { key: 'logistics', icon: <SettingOutlined />, label: 'Планы перевозок' },
      { key: 'shipments', icon: <CarOutlined />, label: 'Перевозки и приёмка' },
    ]} /><div className="sidebar-bottom"><span className="sidebar-accent" /><strong>Резерв материалов</strong><small>Hack iN Home 2026</small></div></Sider>
      <Content className="main-content">{error && <div className="startup-error"><Alert type="error" showIcon message="Не удалось получить состояние" description={error} action={<Button icon={<ReloadOutlined />} onClick={() => void reload()}>Повторить</Button>} /></div>}{loading && !state ? <div className="initial-spin"><Spin size="large" aria-label="Подключаемся" /></div> : page === 'warehouses' ? <WarehousePage api={api} state={state} setState={setState} reload={reload} /> : page === 'logistics' ? <LogisticsPage api={api} state={state} reload={reload} /> : page === 'shipments' ? <ShipmentsPage api={api} state={state} reload={reload} /> : <RequestsPage api={api} state={state} setState={setState} loading={loading} setLoading={setLoading} reload={reload} />}</Content>
      </Layout></Layout>
  </ConfigProvider>;
}
