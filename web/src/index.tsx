import { ROUTES, WORKSPACE_DESTINATIONS, canAccessRoute, type WorkspaceRoute } from './routes';

import { ColorModeProvider, ColorModeScript, createLocalStorageManager } from '@kobalte/core';
import { Navigate, Route, Router } from '@solidjs/router';
import { ErrorBoundary, Show, lazy, type Component } from 'solid-js';
import { render } from 'solid-js/web';
import './app.css';
import { captureException } from './posthog';

import { App } from './App';
import { AuthProvider, useAuth, type AuthContextValue } from './auth';
import { WorkspaceAccess } from './components/WorkspaceAccess';
import { I18nProvider } from './i18n';
import { Areas } from './pages/Areas';
import { Barcode } from './pages/Barcode';
import { CustomerAliases } from './pages/CustomerAliases';
import { CustomerDetail } from './pages/CustomerDetail';
import { Customers } from './pages/Customers';
import { Dashboard } from './pages/Dashboard';
import { DeliveryFlow } from './pages/DeliveryFlow';
import { Items } from './pages/Items';
import { OrderDetail } from './pages/OrderDetail';
import { Orders } from './pages/Orders';
import { Privacy } from './pages/Privacy';
import { PurchaseOrders } from './pages/PurchaseOrders';
import { Search } from './pages/Search';
import { Settings } from './pages/Settings';
import { RoleManagement } from './pages/RoleManagement';
import { ShippingLabels } from './pages/ShippingLabels';
import { SyncManager } from './pages/SyncManager';
import { Terms } from './pages/Terms';
import { UserManagement } from './pages/UserManagement';
const Datalogger = lazy(() => import('./pages/datalogger'));
const DataloggerRecords = lazy(() => import('./pages/DataloggerRecords'));
const storageManager = createLocalStorageManager('warehouse-ui-theme');

function guardedPage(route: WorkspaceRoute, Page: Component, key = (auth: AuthContextValue) => auth.accessKey()): Component {
  return () => {
    const auth = useAuth();
    return (
      <Show when={canAccessRoute(auth, route) && key(auth)} keyed fallback={<WorkspaceAccess kind="denied" />}>
        {(_key) => <Page />}
      </Show>
    );
  };
}

const DashboardPage = guardedPage(ROUTES.dashboard, Dashboard);
const Home: Component = () => {
  const auth = useAuth();
  const first = () => WORKSPACE_DESTINATIONS.find((route) => canAccessRoute(auth, route)) ?? (
    canAccessRoute(auth, ROUTES.settings) && auth.canAny(
      'system:read', 'sheets_connection:configure', 'workday:read', 'workday:update', 'accurate:read', 'accurate:create',
      'accurate:update', 'accurate:delete', 'sync:trigger', 'database:clear',
    ) ? ROUTES.settings : undefined
  );
  return (
    <Show when={first()} keyed fallback={<WorkspaceAccess kind="unprovisioned" />}>
      {(route) => route === ROUTES.dashboard ? <DashboardPage /> : <Navigate href={route} />}
    </Show>
  );
};

const root = document.getElementById('root');
if (root) {
  render(
    () => (
      <ErrorBoundary
        fallback={(err, reset) => {
          captureException(err, {
            boundary: 'root',
            route: typeof window !== 'undefined' ? window.location.pathname : undefined,
          });
          return (
            <div class="min-h-screen w-full flex items-center justify-center bg-background p-6">
              <div class="max-w-md w-full rounded-lg border bg-card p-6 text-card-foreground shadow-sm space-y-4">
                <h1 class="text-lg font-semibold">Something went wrong</h1>
                <p class="text-sm text-muted-foreground break-words">
                  {err instanceof Error ? err.message : 'An unexpected error occurred.'}
                </p>
                <div class="flex items-center gap-2">
                  <button
                    type="button"
                    class="inline-flex items-center justify-center rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90"
                    onClick={() => reset()}
                  >
                    Try again
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center justify-center rounded-md border px-4 py-2 text-sm font-medium hover:bg-accent"
                    onClick={() => window.location.reload()}
                  >
                    Reload page
                  </button>
                </div>
              </div>
            </div>
          );
        }}
      >
        <ColorModeScript storageType={storageManager.type} storageKey="warehouse-ui-theme" />
        <ColorModeProvider storageManager={storageManager}>
          <AuthProvider>
            <I18nProvider>
              <Router root={App}>
                <Route path={ROUTES.root} component={Home} />
                <Route path={ROUTES.dashboard} component={DashboardPage} />
                <Route path={ROUTES.orders} component={guardedPage(ROUTES.orders, Orders)} />
                <Route path={ROUTES.orderDetailPattern} component={guardedPage(ROUTES.orderDetailPattern, OrderDetail)} />
                <Route path={ROUTES.items} component={guardedPage(ROUTES.items, Items)} />
                <Route path={ROUTES.customers} component={guardedPage(ROUTES.customers, Customers)} />
                <Route path={ROUTES.customerDetailPattern} component={guardedPage(ROUTES.customerDetailPattern, CustomerDetail)} />
                <Route path={ROUTES.customerAliases} component={guardedPage(ROUTES.customerAliases, CustomerAliases)} />
                <Route path={ROUTES.areas} component={guardedPage(ROUTES.areas, Areas)} />
                <Route path={ROUTES.deliveryFlow} component={guardedPage(ROUTES.deliveryFlow, DeliveryFlow)} />
                <Route path={ROUTES.purchaseOrders} component={guardedPage(ROUTES.purchaseOrders, PurchaseOrders)} />
                <Route path={ROUTES.barcode} component={guardedPage(ROUTES.barcode, Barcode)} />
                <Route path={ROUTES.shippingLabels} component={guardedPage(ROUTES.shippingLabels, ShippingLabels)} />
                <Route path={ROUTES.sync} component={guardedPage(ROUTES.sync, SyncManager)} />
                <Route path={ROUTES.settings} component={guardedPage(ROUTES.settings, Settings)} />
                <Route path={ROUTES.users} component={guardedPage(ROUTES.users, UserManagement)} />
                <Route path={`${ROUTES.roles}/*rest`} component={guardedPage(ROUTES.roles, RoleManagement)} />
                <Route path={ROUTES.privacy} component={Privacy} />
                <Route path={ROUTES.terms} component={Terms} />
                <Route path={ROUTES.datalogger} component={guardedPage(ROUTES.datalogger, Datalogger, (auth) => JSON.stringify([
                  auth.authConfig()?.auth_enabled, auth.user()?.email,
                  auth.can('logger_device:read'), auth.can('logger_device:write'),
                ]))} />
                <Route path={ROUTES.dataloggerRecordsPattern} component={guardedPage(ROUTES.dataloggerRecordsPattern, DataloggerRecords)} />
              </Router>
            </I18nProvider>
          </AuthProvider>
        </ColorModeProvider>
      </ErrorBoundary>
    ),
    root
  );
}
