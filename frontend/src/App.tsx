import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, ConfigProvider, Layout, Menu, Spin } from 'antd';
import { AppstoreOutlined, ApartmentOutlined, DatabaseOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import type { StateDto } from './types';
import { api } from './api/http';
import { RequestsPage } from './pages/RequestsPage';
import { MaterialsPage } from './pages/MaterialsPage';
import { WarehousePage } from './pages/WarehousePage';

const { Header, Sider, Content } = Layout;

export default function App() {
  const [state, setState] = useState<StateDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [page, setPage] = useState('requests');
  const [createOpen, setCreateOpen] = useState(false);
  const [navCollapsed, setNavCollapsed] = useState(false);
  const reload = useCallback(async () => {
    setLoading(true); setError('');
    try { setState(await api.getState()); }
    catch (failure) { setError((failure as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void reload(); }, [reload]);

  return <ConfigProvider theme={{ token: { colorPrimary: '#7700ff', colorInfo: '#7700ff', colorText: '#101828', colorBgLayout: '#f5f5f7', borderRadius: 12, fontFamily: '-apple-system, BlinkMacSystemFont, Segoe UI, sans-serif' }, components: { Layout: { siderBg: '#ffffff', headerBg: '#ffffff' }, Menu: { itemBg: '#ffffff', itemSelectedBg: '#f3eaff', itemSelectedColor: '#6600e0', itemColor: '#475467' } } }}>
    <Layout className="app-layout"><Header className="topbar"><div className="topbar-identity"><span className="brand-mark" aria-hidden="true"><i /><i /></span><div className="product-name"><strong>XStack</strong><span>Материалы и заявки</span></div></div><div className="topbar-system"><span className="status-dot" />Складская диспетчерская</div></Header>
      <Layout className="workspace-layout"><Sider className="sidebar" width={244} breakpoint="lg" collapsedWidth="0" theme="light" collapsed={navCollapsed} onBreakpoint={setNavCollapsed} onCollapse={setNavCollapsed}><div className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</div><Menu mode="inline" selectedKeys={[page]} onClick={event => { if (event.key === 'create') { setCreateOpen(true); setPage('requests'); } else setPage(event.key); if (window.innerWidth < 992) setNavCollapsed(true); }} items={[
      { key: 'requests', icon: <AppstoreOutlined />, label: 'Заявки' },
      { key: 'create', icon: <PlusOutlined />, label: 'Создать заявку' },
      { key: 'materials', icon: <DatabaseOutlined />, label: 'Реестр материалов' },
      { key: 'warehouses', icon: <ApartmentOutlined />, label: 'Склады и остатки' },
    ]} /><div className="sidebar-bottom"><span className="sidebar-accent" /><strong>XStack</strong><small>Единое рабочее место</small></div></Sider>
      <Content className="main-content">{error && <div className="startup-error"><Alert type="error" showIcon message="Не удалось получить состояние" description={error} action={<Button icon={<ReloadOutlined />} onClick={() => void reload()}>Повторить</Button>} /></div>}{loading && !state ? <div className="initial-spin"><Spin size="large" aria-label="Подключаемся" /></div> : page === 'materials' ? <MaterialsPage api={api} state={state} setState={setState} /> : page === 'warehouses' ? <WarehousePage api={api} state={state} setState={setState} reload={reload} /> : <RequestsPage api={api} state={state} setState={setState} loading={loading} setLoading={setLoading} reload={reload} createOpen={createOpen} setCreateOpen={setCreateOpen} />}</Content>
      </Layout></Layout>
  </ConfigProvider>;
}
