// The application shell.
//
// Navigation adapts to the window size class: an expanded window gets a
// persistent left sidebar that collapses to an icon-only rail, while narrower
// sizes show a hamburger button that opens a modal drawer plus a bottom
// navigation bar for the primary destinations. The top app bar carries the
// search box and the theme switch, and a FAB offers the one action worth doing
// from anywhere: creating a transfer.

import { useEffect, useRef, useState } from 'react';
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom';

import { Icon } from '../components/Icon';
import { TextField } from '../components/inputs';
import type { MdMenuElement } from '../components/elements';
import { useI18n } from '../i18n';
import { useTheme } from '../theme';
import { useWindowSizeClass } from '../hooks/useWindowSizeClass';
import { DESTINATIONS, PRIMARY, SECONDARY, type Destination } from './destinations';
import { useSearch } from './search';

const MORE_ANCHOR_ID = 'kura-navbar-more';
const SIDEBAR_KEY = 'kura.sidebarCollapsed';

function readSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_KEY) === '1';
  } catch {
    return false;
  }
}

export function AppShell() {
  const { t } = useI18n();
  const { resolved, toggle } = useTheme();
  const size = useWindowSizeClass();
  const location = useLocation();
  const navigate = useNavigate();
  const { query, setQuery } = useSearch();

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(readSidebarCollapsed);
  const menuRef = useRef<MdMenuElement>(null);

  // Remember the sidebar choice so it survives reloads.
  useEffect(() => {
    try {
      localStorage.setItem(SIDEBAR_KEY, collapsed ? '1' : '0');
    } catch {
      /* storage unavailable; the in-memory choice still applies */
    }
  }, [collapsed]);

  // Any navigation closes whatever was open.
  useEffect(() => {
    setDrawerOpen(false);
    setMoreOpen(false);
  }, [location.pathname]);

  useEffect(() => {
    const menu = menuRef.current;
    if (!menu) return;
    if (moreOpen) menu.show();
    else menu.close();
  }, [moreOpen]);

  // Escape closes the drawer, matching a modal surface.
  useEffect(() => {
    if (!drawerOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setDrawerOpen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [drawerOpen]);

  const closeDrawer = () => setDrawerOpen(false);

  return (
    <div className={`kura-app kura-app--${size}`}>
      <a className="kura-skip" href="#kura-main">
        {t('a11y.skipToContent')}
      </a>

      {size === 'expanded' ? (
        <nav
          className={`kura-sidebar${collapsed ? ' is-collapsed' : ''}`}
          aria-label={t('nav.primary')}
        >
          <div className="kura-sidebar__head">
            <span className="kura-sidebar__brand">
              <Icon name="account_balance" size={24} />
              <span className="kura-sidebar__brandtext md-typescale-title-large">{t('app.name')}</span>
            </span>
          </div>

          <div className="kura-sidebar__nav">
            {DESTINATIONS.map((destination) => (
              <NavLink
                key={destination.to}
                to={destination.to}
                end={destination.end}
                title={collapsed ? t(destination.labelKey) : undefined}
                className={({ isActive }) => `kura-sidebar__item${isActive ? ' is-active' : ''}`}
              >
                <Icon name={destination.icon} size={24} />
                <span className="kura-sidebar__label md-typescale-label-large">{t(destination.labelKey)}</span>
              </NavLink>
            ))}
          </div>

          <button
            type="button"
            className="kura-sidebar__toggle"
            onClick={() => setCollapsed((value) => !value)}
            aria-label={collapsed ? t('nav.expand') : t('nav.collapse')}
            title={collapsed ? t('nav.expand') : t('nav.collapse')}
          >
            <Icon name={collapsed ? 'chevron_right' : 'chevron_left'} size={24} />
            <span className="kura-sidebar__label md-typescale-label-large">
              {collapsed ? t('nav.expand') : t('nav.collapse')}
            </span>
          </button>
        </nav>
      ) : null}

      <div className="kura-app__column">
        <div className="kura-appbar-wrap">
          <header className="kura-appbar">
            {size !== 'expanded' ? (
              <md-icon-button
                aria-label={t('a11y.openNav')}
                type="button"
                onClick={() => setDrawerOpen(true)}
              >
                <Icon name="menu" size={24} />
              </md-icon-button>
            ) : null}

            {size !== 'expanded' ? (
              <div className="kura-appbar__brand">
                <span className="kura-appbar__title md-typescale-title-large">{t('app.name')}</span>
                <span className="kura-appbar__tagline md-typescale-label-medium">{t('app.tagline')}</span>
              </div>
            ) : null}

            <div className="kura-appbar__search">
              <TextField
                label={t('common.search')}
                value={query}
                onValueChange={setQuery}
                placeholder={t('common.searchPlaceholder')}
                leadingIcon={<Icon name="search" size={20} />}
                trailingIcon={
                  query ? (
                    <md-icon-button aria-label={t('common.clear')} type="button" onClick={() => setQuery('')}>
                      <Icon name="close" size={18} />
                    </md-icon-button>
                  ) : undefined
                }
              />
            </div>

            <span className="kura-spacer" />

            <md-icon-button
              aria-label={t('a11y.toggleTheme')}
              type="button"
              onClick={toggle}
              title={t('a11y.toggleTheme')}
            >
              <Icon name={resolved === 'dark' ? 'light_mode' : 'dark_mode'} size={24} />
            </md-icon-button>
          </header>
        </div>

        <main className="kura-main" id="kura-main" tabIndex={-1}>
          <Outlet />
        </main>

        {size !== 'expanded' ? (
          <nav className="kura-navbar" aria-label={t('nav.primary')}>
            {PRIMARY.map((destination) => (
              <NavLink
                key={destination.to}
                to={destination.to}
                end={destination.end}
                className={({ isActive }) => `kura-navbar__item${isActive ? ' is-active' : ''}`}
              >
                <span className="kura-navbar__pill">
                  <Icon name={destination.icon} size={24} />
                </span>
                <span className="kura-navbar__label">{t(destination.labelKey)}</span>
              </NavLink>
            ))}

            <button
              type="button"
              id={MORE_ANCHOR_ID}
              className={`kura-navbar__item${SECONDARY.some((d) => location.pathname.startsWith(d.to)) ? ' is-active' : ''}`}
              aria-haspopup="menu"
              aria-expanded={moreOpen}
              onClick={() => setMoreOpen((open) => !open)}
            >
              <span className="kura-navbar__pill">
                <Icon name="more_horiz" size={24} />
              </span>
              <span className="kura-navbar__label">{t('common.more')}</span>
            </button>
          </nav>
        ) : null}

        <md-menu ref={menuRef} anchor={MORE_ANCHOR_ID} quick>
          {SECONDARY.map((destination) => (
            <md-menu-item key={destination.to} onClick={() => navigate(destination.to)}>
              <Icon slot="start" name={destination.icon} size={20} />
              <span slot="headline">{t(destination.labelKey)}</span>
            </md-menu-item>
          ))}
        </md-menu>
      </div>

      {drawerOpen && size !== 'expanded' ? (
        <>
          <button className="kura-scrim" aria-label={t('common.close')} type="button" onClick={closeDrawer} />
          <nav className="kura-drawer" aria-label={t('nav.primary')}>
            <div className="kura-drawer__head">
              <p className="kura-drawer__title md-typescale-title-large">{t('app.name')}</p>
              <p className="md-typescale-body-medium kura-card__label">{t('app.tagline')}</p>
            </div>
            {DESTINATIONS.map((destination) => (
              <DrawerLink key={destination.to} destination={destination} label={t(destination.labelKey)} />
            ))}
          </nav>
        </>
      ) : null}

      <md-fab
        className="kura-fab"
        variant="primary"
        label={t('transfers.new')}
        onClick={() => navigate('/transfers/new')}
      >
        <Icon slot="icon" name="swap_horiz" size={24} />
      </md-fab>
    </div>
  );
}

function DrawerLink({ destination, label }: { destination: Destination; label: string }) {
  return (
    <NavLink
      to={destination.to}
      end={destination.end}
      className={({ isActive }) => `kura-drawer__item md-typescale-label-large${isActive ? ' is-active' : ''}`}
    >
      <Icon name={destination.icon} size={24} />
      <span>{label}</span>
    </NavLink>
  );
}
