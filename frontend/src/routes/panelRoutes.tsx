import { lazy } from 'react';
import type { ComponentType } from 'react';
import {
  ApiOutlined,
  BgColorsOutlined,
  AppstoreOutlined,
  ClusterOutlined,
  MedicineBoxOutlined,
  NodeIndexOutlined,
  PartitionOutlined,
  DashboardOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  ExportOutlined,
  GlobalOutlined,
  HistoryOutlined,
  MenuOutlined,
  ImportOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ToolOutlined,
} from '@ant-design/icons';

const IndexPage = lazy(() => import('@/pages/index/IndexPage'));
const InboundsPage = lazy(() => import('@/pages/inbounds/InboundsPage'));
const ClientsPage = lazy(() => import('@/pages/clients/ClientsPage'));
const GroupsPage = lazy(() => import('@/pages/groups/GroupsPage'));
const NodesPage = lazy(() => import('@/pages/nodes/NodesPage'));
const TunnelsPage = lazy(() => import('@/pages/tunnels/TunnelsPage'));
const ServicesPage = lazy(() => import('@/pages/services/ServicesPage'));
const DnsPage = lazy(() => import('@/pages/dns/DnsPage'));
const MasterDnsPage = lazy(() => import('@/pages/master-dns/MasterDnsPage'));
const FilesPage = lazy(() => import('@/pages/files/FilesPage'));
const HostsPage = lazy(() => import('@/pages/hosts/HostsPage'));
const ThemesPage = lazy(() => import('@/pages/themes/ThemesPage'));
const CertificatesPage = lazy(() => import('@/pages/certificates/CertificatesPage'));
const SettingsPage = lazy(() => import('@/pages/settings/SettingsPage'));
const XrayPage = lazy(() => import('@/pages/xray/XrayPage'));
const ApiDocsPage = lazy(() => import('@/pages/api-docs/ApiDocsPage'));
const MorePage = lazy(() => import('@/pages/more/MorePage'));
const ActivityPage = lazy(() => import('@/pages/activity/ActivityPage'));
const LogsPage = lazy(() => import('@/pages/logs/LogsPage'));
const HealthPage = lazy(() => import('@/pages/health/HealthPage'));

export interface PanelRoute {
  path: string;
  titleKey: string;
  icon: ComponentType;
  component: ComponentType;
}

// The router, the sidebar, the page titles and the command palette all read this list, so a
// page cannot go missing from one of them.
export const PANEL_ROUTES: PanelRoute[] = [
  { path: '/', titleKey: 'menu.dashboard', icon: DashboardOutlined, component: IndexPage },
  { path: '/activity', titleKey: 'menu.activity', icon: HistoryOutlined, component: ActivityPage },
  { path: '/inbounds', titleKey: 'menu.inbounds', icon: ImportOutlined, component: InboundsPage },
  { path: '/clients', titleKey: 'menu.clients', icon: TeamOutlined, component: ClientsPage },
  { path: '/groups', titleKey: 'menu.groups', icon: TagsOutlined, component: GroupsPage },
  { path: '/nodes', titleKey: 'menu.nodes', icon: ClusterOutlined, component: NodesPage },
  { path: '/tunnels', titleKey: 'menu.tunnels', icon: NodeIndexOutlined, component: TunnelsPage },
  {
    path: '/master-dns',
    titleKey: 'menu.masterDns',
    icon: PartitionOutlined,
    component: MasterDnsPage,
  },
  { path: '/services', titleKey: 'menu.services', icon: AppstoreOutlined, component: ServicesPage },
  { path: '/dns', titleKey: 'menu.dns', icon: GlobalOutlined, component: DnsPage },
  { path: '/hosts', titleKey: 'menu.hosts', icon: GlobalOutlined, component: HostsPage },
  { path: '/outbound', titleKey: 'menu.outbounds', icon: ExportOutlined, component: XrayPage },
  { path: '/routing', titleKey: 'menu.routing', icon: SwapOutlined, component: XrayPage },
  {
    path: '/certificates',
    titleKey: 'menu.certificates',
    icon: SafetyCertificateOutlined,
    component: CertificatesPage,
  },
  { path: '/themes', titleKey: 'menu.themes', icon: BgColorsOutlined, component: ThemesPage },
  { path: '/settings', titleKey: 'menu.settings', icon: SettingOutlined, component: SettingsPage },
  { path: '/xray', titleKey: 'menu.xray', icon: ToolOutlined, component: XrayPage },
  { path: '/logs', titleKey: 'menu.logs', icon: FileTextOutlined, component: LogsPage },
  { path: '/health', titleKey: 'menu.health', icon: MedicineBoxOutlined, component: HealthPage },
  { path: '/files', titleKey: 'menu.files', icon: FolderOpenOutlined, component: FilesPage },
  { path: '/api-docs', titleKey: 'menu.apiDocs', icon: ApiOutlined, component: ApiDocsPage },
  { path: '/more', titleKey: 'shell.nav.more', icon: MenuOutlined, component: MorePage },
];

// Pages that moved: the old address still opens, on the page that took over.
export const MOVED_PANEL_PATHS: Record<string, string> = { '/tor': '/outbound' };

export const PANEL_ROUTE_PATHS = PANEL_ROUTES.map((route) => route.path);

export const XRAY_ROUTE_PATHS = new Set(
  PANEL_ROUTES.filter((route) => route.component === XrayPage).map((route) => route.path),
);

export const PANEL_TITLE_KEYS: Record<string, string> = Object.fromEntries(
  PANEL_ROUTES.map((route) => [route.path, route.titleKey]),
);
