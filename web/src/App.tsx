import { GearSixIcon } from "@phosphor-icons/react";
import { lazy, Suspense, useCallback, useRef, useState, type MouseEvent } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Navigate, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { Banner, Button, Loader, Sidebar, Text, Toasty, TooltipProvider, useSidebar } from "@cloudflare/kumo";

import { AdminApiProvider, useAdminApi } from "@/admin/api";
import { adminToastManager } from "@/admin/toast";
import { adminKeys, refreshIntervals } from "@/admin/query";
import { PublishStatusProvider } from "@/publish/publish-status";
import { PublishDiffDialog } from "@/publish/publish-diff-dialog";
import { adminBasename, navGroups, settingsNav } from "./navigation";
import type { NavItem } from "./navigation";
import type { Overview } from "./types";

const loadNetworkEventsPage = () => import("./pages/network-events");
const loadMihomoProfilesPage = () => import("./pages/mihomo-profiles");
const loadNodesPage = () => import("./pages/nodes");
const loadNodeDetailPage = () => import("./pages/node-detail");
const loadOverviewPage = () => import("./pages/overview");
const loadProxiesPage = () => import("./pages/proxies");
const loadPathsPage = () => import("./pages/paths");
const loadSettingsPage = () => import("./pages/settings");
const loadTrafficPage = () => import("./pages/traffic");
const loadUsersPage = () => import("./pages/users");
const loadUserDetailPage = () => import("./pages/user-detail");

const routePreloaders: Partial<Record<string, () => Promise<unknown>>> = {
  "/": loadOverviewPage,
  "/nodes": loadNodesPage,
  "/proxies": loadProxiesPage,
  "/paths": loadPathsPage,
  "/users": loadUsersPage,
  "/mihomo-profiles": loadMihomoProfilesPage,
  "/traffic": loadTrafficPage,
  "/network-events": loadNetworkEventsPage,
  "/settings": loadSettingsPage
};

const NetworkEventsPage = lazy(() =>
  loadNetworkEventsPage().then((module) => ({ default: module.NetworkEventsPage }))
);
const MihomoProfilesPage = lazy(() =>
  loadMihomoProfilesPage().then((module) => ({ default: module.MihomoProfilesPage }))
);
const MihomoConfigurationPage = lazy(() =>
  loadMihomoProfilesPage().then((module) => ({ default: module.MihomoConfigurationPage }))
);
const NodesPage = lazy(() => loadNodesPage().then((module) => ({ default: module.NodesPage })));
const NodeDetailPage = lazy(() => loadNodeDetailPage().then((module) => ({ default: module.NodeDetailPage })));
const OverviewPage = lazy(() => loadOverviewPage().then((module) => ({ default: module.OverviewPage })));
const ProxiesPage = lazy(() => loadProxiesPage().then((module) => ({ default: module.ProxiesPage })));
const PathsPage = lazy(() => loadPathsPage().then((module) => ({ default: module.PathsPage })));
const SettingsPage = lazy(() => loadSettingsPage().then((module) => ({ default: module.SettingsPage })));
const TrafficPage = lazy(() => loadTrafficPage().then((module) => ({ default: module.TrafficPage })));
const UsersPage = lazy(() => loadUsersPage().then((module) => ({ default: module.UsersPage })));
const UserDetailPage = lazy(() => loadUserDetailPage().then((module) => ({ default: module.UserDetailPage })));

function App() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [activeToken, setActiveToken] = useState(() => localStorage.getItem("boxfleet.adminToken") ?? "");
  const [tokenInput, setTokenInput] = useState(activeToken);
  const [authVersion, setAuthVersion] = useState(0);
  const [authRequired, setAuthRequired] = useState(false);
  const authRequiredRef = useRef(false);
  const handleUnauthorized = useCallback(() => {
    if (authRequiredRef.current) return;
    authRequiredRef.current = true;
    setAuthRequired(true);
    navigate("/settings", { replace: true });
  }, [navigate]);

  async function refresh() {
    await queryClient.invalidateQueries({ queryKey: adminKeys.root });
  }

  function applyToken() {
    const next = tokenInput.trim();
    setActiveToken(next);
    if (next) {
      localStorage.setItem("boxfleet.adminToken", next);
    } else {
      localStorage.removeItem("boxfleet.adminToken");
    }
    queryClient.clear();
    authRequiredRef.current = false;
    setAuthRequired(false);
    setAuthVersion((value) => value + 1);
  }

  function logout() {
    setTokenInput("");
    setActiveToken("");
    localStorage.removeItem("boxfleet.adminToken");
    queryClient.clear();
    authRequiredRef.current = true;
    setAuthRequired(true);
    setAuthVersion((value) => value + 1);
  }

  return (
    <AdminApiProvider token={activeToken} onUnauthorized={handleUnauthorized}>
      <AdminApp
        tokenInput={tokenInput}
        setTokenInput={setTokenInput}
        activeToken={activeToken}
        authVersion={authVersion}
        applyToken={applyToken}
        logout={logout}
        refresh={() => void refresh()}
        authRequired={authRequired}
      />
    </AdminApiProvider>
  );
}

function AdminApp({
  tokenInput,
  setTokenInput,
  activeToken,
  authVersion,
  applyToken,
  logout,
  refresh,
  authRequired
}: {
  tokenInput: string;
  setTokenInput: (value: string) => void;
  activeToken: string;
  authVersion: number;
  applyToken: () => void;
  logout: () => void;
  refresh: () => void;
  authRequired: boolean;
}) {
  const navigate = useNavigate();
  const location = useLocation();
  return (
    <TooltipProvider>
      <Sidebar.Provider mobileBreakpoint={1024} collapsible="icon" defaultOpen className="h-svh bg-kumo-canvas">
      <a href="#main-content" className="bf-skip-link">
        Skip to main content
      </a>
      <AppSidebar />

      <main id="main-content" tabIndex={-1} className="min-w-0 flex-1 overflow-y-auto focus:outline-none">
        <PublishStatusProvider>
          {authRequired ? (
            <div className="px-6 pt-6 md:px-8 lg:px-10">
              <Banner
                variant="error"
                title="Admin authentication required"
                description="The saved token was rejected. Enter a valid admin token in Settings to reconnect."
                action={
                  <Button
                    variant="secondary"
                    onClick={() => {
                      navigate("/settings");
                      requestAnimationFrame(() => document.getElementById("admin-token-input")?.focus());
                    }}
                  >
                    Enter token
                  </Button>
                }
              />
            </div>
          ) : null}
          <Suspense fallback={<PageLoader />}>
            {/* Keyed by pathname so route changes replay the entrance animation;
                search-param (filter) changes deliberately do not. Grid makes the
                page stretch to the scroll container like it did unwrapped. */}
            {/* grid-cols-[minmax(0,1fr)] gives the route a zero minimum. Without
                it the grid item defaults to min-width:auto, so a wide table's
                min-width escapes its own overflow-x container and scrolls the
                page sideways instead — which also unpins every sticky column,
                because the element actually scrolling is then not the one
                sticky positions resolve against. */}
            <div key={location.pathname} className="grid min-h-full grid-cols-[minmax(0,1fr)] animate-page-enter">
              <Routes>
                <Route path="/" element={<OverviewRoute authVersion={authVersion} />} />
                <Route path="/nodes" element={<NodesPage />} />
                <Route path="/nodes/:nodeId" element={<NodeDetailPage />} />
                <Route path="/proxies" element={<ProxiesPage />} />
                <Route path="/paths" element={<PathsPage />} />
                <Route path="/users" element={<UsersPage />} />
                <Route path="/users/:userId" element={<UserDetailPage />} />
                <Route path="/mihomo-profiles" element={<MihomoProfilesPage />} />
                <Route path="/mihomo-profiles/new" element={<MihomoConfigurationPage />} />
                <Route path="/mihomo-profiles/:profile/edit" element={<MihomoConfigurationPage />} />
                <Route path="/traffic" element={<TrafficPage />} />
                <Route path="/network-events" element={<NetworkEventsPage />} />
                <Route
                  path="/settings"
                  element={
                    <SettingsPage
                      tokenInput={tokenInput}
                      setTokenInput={setTokenInput}
                      activeToken={activeToken}
                      applyToken={applyToken}
                      logout={logout}
                      refresh={refresh}
                    />
                  }
                />
                <Route path="*" element={<Navigate to="/" replace />} />
              </Routes>
            </div>
          </Suspense>

          <PublishDiffDialog />
          <Toasty toastManager={adminToastManager}>{null}</Toasty>
        </PublishStatusProvider>
      </main>
      </Sidebar.Provider>
    </TooltipProvider>
  );
}

function OverviewRoute({ authVersion }: { authVersion: number }) {
  const { request } = useAdminApi();
  const overviewQuery = useQuery({
    queryKey: adminKeys.overview(authVersion),
    queryFn: () => request<Overview>("/api/admin/overview"),
    refetchInterval: refreshIntervals.live
  });

  if (overviewQuery.error) {
    return (
      <div className="px-6 pt-6 md:px-8 lg:px-10">
        <Banner
          variant="error"
          title={overviewQuery.error instanceof Error ? overviewQuery.error.message : "Request failed"}
        />
      </div>
    );
  }
  if (overviewQuery.isLoading && !overviewQuery.data) {
    return <PageLoader />;
  }
  return <OverviewPage overview={overviewQuery.data ?? null} />;
}

function PageLoader() {
  return (
    <div className="flex items-center justify-center py-16 animate-loader-in">
      <Loader size={20} />
    </div>
  );
}

function AppSidebar() {
  const { isMobile, setOpenMobile } = useSidebar();
  const location = useLocation();
  const navigate = useNavigate();

  const renderItem = (item: NavItem) => {
    const preload = () => {
      void routePreloaders[item.path]?.();
    };
    const href = item.path === "/" ? `${adminBasename()}/` : `${adminBasename()}${item.path}`;
    const handleClick = (event: MouseEvent<HTMLElement>) => {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      navigate(item.path);
      if (isMobile) setOpenMobile(false);
    };
    return (
      <Sidebar.MenuButton
        key={item.id}
        icon={item.icon}
        tooltip={item.label}
        href={href}
        active={item.path === "/" ? location.pathname === "/" : location.pathname.startsWith(item.path)}
        onPointerEnter={preload}
        onPointerDown={preload}
        onFocus={preload}
        onClick={handleClick}
      >
        {item.label}
      </Sidebar.MenuButton>
    );
  };

  return (
    <Sidebar>
      <Sidebar.Header>
        <div className="flex min-w-0 translate-x-[11px] items-center gap-2.5 py-1 transition-transform duration-(--sidebar-animation-duration) ease-(--sidebar-easing) motion-reduce:transition-none group-data-[state=collapsed]/sidebar:translate-x-[5.5px]">
          <GearSixIcon size={22} weight="duotone" className="shrink-0 text-kumo-default" />
          <div className="flex min-w-0 transition-[opacity,transform] duration-(--sidebar-animation-duration) ease-(--sidebar-easing) motion-reduce:transition-none group-data-[state=collapsed]/sidebar:translate-x-2 group-data-[state=collapsed]/sidebar:opacity-0">
            <Text bold as="span" truncate>
              BoxFleet Admin
            </Text>
          </div>
        </div>
      </Sidebar.Header>

      <Sidebar.Content>
        {navGroups.map((group, index) => (
          <Sidebar.Group key={group.label ?? `group-${index}`}>
            {group.label ? <Sidebar.GroupLabel>{group.label}</Sidebar.GroupLabel> : null}
            <Sidebar.Menu>{group.items.map(renderItem)}</Sidebar.Menu>
          </Sidebar.Group>
        ))}

        <Sidebar.Separator />

        <Sidebar.Group>
          <Sidebar.Menu>{renderItem(settingsNav)}</Sidebar.Menu>
        </Sidebar.Group>
      </Sidebar.Content>

      <Sidebar.Footer>
        <Sidebar.Trigger />
      </Sidebar.Footer>
    </Sidebar>
  );
}

export default App;
