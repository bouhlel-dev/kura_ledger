// Settings: the API key the dashboard authenticates with, and the appearance
// and language choices. Everything here is stored in this browser only; Kura's
// server keeps no user profile.

import { useState } from 'react';

import { DEMO_API_KEY, getApiKey, setApiKey } from '../api/client';
import { Icon } from '../components/Icon';
import { PageHeader } from '../components/PageHeader';
import { Select, TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { LOCALE_NAMES, LOCALES, useI18n, type Locale } from '../i18n';
import { useTheme, type ThemeMode } from '../theme';

const THEMES: Array<{ value: ThemeMode; labelKey: 'settings.themeLight' | 'settings.themeDark' | 'settings.themeSystem'; icon: string }> = [
  { value: 'light', labelKey: 'settings.themeLight', icon: 'light_mode' },
  { value: 'dark', labelKey: 'settings.themeDark', icon: 'dark_mode' },
  { value: 'system', labelKey: 'settings.themeSystem', icon: 'contrast' },
];

export function Settings() {
  const { t, locale, setLocale } = useI18n();
  const { mode, setMode } = useTheme();
  const snackbar = useSnackbar();

  const [apiKey, setApiKeyValue] = useState(getApiKey);
  const isDemo = apiKey === DEMO_API_KEY;

  const saveKey = () => {
    setApiKey(apiKey);
    snackbar.show(t('settings.saved'));
  };

  const useDemo = () => {
    setApiKey(DEMO_API_KEY);
    setApiKeyValue(DEMO_API_KEY);
    snackbar.show(t('settings.saved'));
  };

  return (
    <div className="kura-stack">
      <PageHeader title={t('settings.title')} subtitle={t('settings.subtitle')} />

      <section className="kura-section">
        <h2 className="kura-section__title md-typescale-title-medium">{t('settings.apiKey')}</h2>
        <div className="kura-card kura-card--outlined">
          <div className="kura-form">
            <TextField
              label={t('settings.apiKey')}
              value={apiKey}
              onValueChange={setApiKeyValue}
              type="password"
              supportingText={t('settings.apiKeyHint')}
              onEnter={saveKey}
            />
            <div className="kura-row">
              <md-filled-button type="button" onClick={saveKey} disabled={apiKey.trim() === ''}>
                <Icon slot="icon" name="save" />
                {t('common.save')}
              </md-filled-button>
              <md-outlined-button type="button" onClick={useDemo} disabled={isDemo}>
                {t('settings.demoKey')}
              </md-outlined-button>
              <span className="kura-spacer" />
              {isDemo ? (
                <span className="kura-status kura-status--warning">
                  <Icon name="info" className="kura-status__icon" />
                  {t('settings.demoKey')}
                </span>
              ) : null}
            </div>
          </div>
        </div>
      </section>

      <section className="kura-section">
        <h2 className="kura-section__title md-typescale-title-medium">{t('settings.appearance')}</h2>
        <div className="kura-card kura-card--outlined">
          <div className="kura-chips">
            {THEMES.map((theme) => (
              <md-filter-chip
                key={theme.value}
                label={t(theme.labelKey)}
                selected={mode === theme.value}
                onClick={() => setMode(theme.value)}
              >
                <Icon slot="icon" name={theme.icon} size={18} />
              </md-filter-chip>
            ))}
          </div>
        </div>
      </section>

      <section className="kura-section">
        <h2 className="kura-section__title md-typescale-title-medium">{t('settings.locale')}</h2>
        <div className="kura-card kura-card--outlined">
          <Select
            label={t('settings.locale')}
            value={locale}
            options={LOCALES.map((code) => ({ value: code, label: LOCALE_NAMES[code] }))}
            onValueChange={(value) => setLocale(value as Locale)}
          />
        </div>
      </section>
    </div>
  );
}
