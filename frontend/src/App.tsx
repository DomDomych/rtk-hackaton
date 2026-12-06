import { useCallback, useEffect, useLayoutEffect, useState } from 'react';
import { Alert, Button, ConfigProvider, Layout, Menu, Spin, theme } from 'antd';
import { AppstoreOutlined, ApartmentOutlined, CommentOutlined, DatabaseOutlined, ExperimentOutlined, LineChartOutlined, MoonOutlined, ReloadOutlined, SunOutlined } from '@ant-design/icons';
import ruRU from 'antd/locale/ru_RU';
import dayjs from 'dayjs';
import 'dayjs/locale/ru';
import type { StateDto } from './types';
import { api } from './api/http';
import { RequestsPage } from './pages/RequestsPage';
import { MaterialsPage } from './pages/MaterialsPage';
import { AssistantPage } from './pages/AssistantPage';
import { WarehousePage } from './pages/WarehousePage';
import { ForecastPage } from './pages/ForecastPage';
import { DemoPage } from './pages/DemoPage';

const { Header, Sider, Content } = Layout;
const themeKey = 'xstack:theme';
dayjs.locale('ru');

function preferredTheme(): boolean {
  const systemDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
  try {
    const saved = localStorage.getItem(themeKey);
    return saved === 'dark' || (saved !== 'light' && systemDark);
  } catch {
    return systemDark;
  }
}

export default function App() {
  const [dark, setDark] = useState(preferredTheme);
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  }, [dark]);

  function toggleTheme() {
    setDark(!dark);
    try {
      localStorage.setItem(themeKey, dark ? 'light' : 'dark');
    } catch {
      return;
    }
  }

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

  const accent = dark ? '#9c6df1' : '#7700ff';
  return <ConfigProvider locale={ruRU} theme={{
    algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
    token: {
      colorPrimary: dark ? '#834be0' : accent,
      colorInfo: accent,
      colorLink: dark ? '#bd9bff' : '#6600e0',
      colorText: dark ? '#f0edf7' : '#101828',
      ...(dark ? { colorTextSecondary: '#c1b9cc', colorTextPlaceholder: '#a69cb6' } : {}),
      colorBgLayout: dark ? '#15131b' : '#f5f5f7',
      colorBgContainer: dark ? '#201c28' : '#ffffff',
      colorBgElevated: dark ? '#282333' : '#ffffff',
      borderRadius: 12,
      fontFamily: '-apple-system, BlinkMacSystemFont, Segoe UI, sans-serif',
    },
    components: {
      Layout: { siderBg: dark ? '#1b1822' : '#ffffff', headerBg: dark ? '#1b1822' : '#ffffff' },
      Menu: {
        itemBg: dark ? '#1b1822' : '#ffffff',
        itemSelectedBg: dark ? '#35254e' : '#f3eaff',
        itemSelectedColor: dark ? '#d9c1ff' : '#6600e0',
        itemColor: dark ? '#c1b9cc' : '#475467',
      },
    },
  }}>
    <Layout className="app-layout"><Header className="topbar"><div className="topbar-identity"><span className="brand-mark" aria-hidden="true"><i /><i /></span><div className="product-name"><strong>XStack</strong><span>Материалы и заявки</span></div></div><div className="topbar-actions"><div className="topbar-system"><span className="status-dot" />Складская диспетчерская</div>
      <Button type="text" shape="circle" aria-pressed={dark} aria-label="Тёмная тема"
        title={dark ? 'Включить светлую тему' : 'Включить тёмную тему'}
        icon={dark ? <SunOutlined /> : <MoonOutlined />} onClick={toggleTheme} />
      </div></Header>
      <Layout className="workspace-layout"><Sider className="sidebar" width={244} breakpoint="lg" collapsedWidth="0" theme="light" collapsed={navCollapsed} onBreakpoint={setNavCollapsed} onCollapse={setNavCollapsed}><div className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</div><Menu mode="inline" selectedKeys={[page]} onClick={event => { setPage(event.key); if (window.innerWidth < 992) setNavCollapsed(true); }} items={[
      { key: 'requests', icon: <AppstoreOutlined />, label: 'Заявки' },
      { key: 'materials', icon: <DatabaseOutlined />, label: 'Реестр материалов' },
      { key: 'warehouses', icon: <ApartmentOutlined />, label: 'Склады и остатки' },
      { key: 'forecast', icon: <LineChartOutlined />, label: 'Планировщик закупок' },
      { key: 'assistant', icon: <CommentOutlined />, label: 'Чат диспетчера' },
      { type: 'divider' },
      { key: 'demo', icon: <ExperimentOutlined />, label: 'Тестовые данные' },
    ]} /><div className="sidebar-bottom"><span className="sidebar-accent" /><strong>XStack</strong><small>Единое рабочее место</small></div></Sider>
      <Content className="main-content">
        {error && <div className="startup-error"><Alert type="error" showIcon message="Не удалось получить состояние" description={error} action={<Button icon={<ReloadOutlined />} onClick={() => void reload()}>Повторить</Button>} /></div>}
        {loading && !state ? <div className="initial-spin"><Spin size="large" aria-label="Подключаемся" /></div> : <>
          {page === 'requests' && <RequestsPage api={api} state={state} setState={setState} loading={loading} setLoading={setLoading} reload={reload} />}
          {page === 'materials' && <MaterialsPage api={api} state={state} setState={setState} />}
          {page === 'warehouses' && <WarehousePage api={api} state={state} setState={setState} reload={reload} />}
          {page === 'forecast' && <ForecastPage state={state} />}
          {page === 'assistant' && <AssistantPage state={state} reload={reload} />}
          {page === 'demo' && <DemoPage state={state} setState={setState} reload={reload} />}
        </>}
      </Content>
      </Layout></Layout>
  </ConfigProvider>;
}
