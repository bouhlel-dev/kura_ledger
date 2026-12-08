// The dashboard entry point.
//
// The generated theme is imported first so its custom properties are defined
// before the application stylesheet reads them; registering the Material Web
// elements is a side effect needed before any <md-*> tag renders.

import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, RouterProvider } from 'react-router-dom';

import '@kura/ui-theme/theme.css';
import './components/elements';
import './styles/app.css';

import { AppShell } from './app/AppShell';
import { SearchProvider } from './app/search';
import { SnackbarProvider } from './components/Snackbar';
import { I18nProvider } from './i18n';
import { ThemeProvider } from './theme';
import { AccountDetail } from './screens/AccountDetail';
import { Accounts } from './screens/Accounts';
import { Holds } from './screens/Holds';
import { Home } from './screens/Home';
import { NewTransfer } from './screens/NewTransfer';
import { NotFound } from './screens/NotFound';
import { ReconciliationScreen } from './screens/Reconciliation';
import { Settings } from './screens/Settings';
import { TransferDetail } from './screens/TransferDetail';
import { Transfers } from './screens/Transfers';
import { Webhooks } from './screens/Webhooks';

const router = createBrowserRouter([
  {
    path: '/',
    element: <AppShell />,
    children: [
      { index: true, element: <Home /> },
      { path: 'accounts', element: <Accounts /> },
      { path: 'accounts/:accountId', element: <AccountDetail /> },
      { path: 'transfers', element: <Transfers /> },
      { path: 'transfers/new', element: <NewTransfer /> },
      { path: 'transfers/:transferId', element: <TransferDetail /> },
      { path: 'holds', element: <Holds /> },
      { path: 'reconciliation', element: <ReconciliationScreen /> },
      { path: 'webhooks', element: <Webhooks /> },
      { path: 'settings', element: <Settings /> },
      { path: '*', element: <NotFound /> },
    ],
  },
]);

const container = document.getElementById('root');
if (!container) throw new Error('Kura: #root is missing from index.html');

createRoot(container).render(
  <StrictMode>
    <I18nProvider>
      <ThemeProvider>
        <SearchProvider>
          <SnackbarProvider>
            <RouterProvider router={router} />
          </SnackbarProvider>
        </SearchProvider>
      </ThemeProvider>
    </I18nProvider>
  </StrictMode>,
);
