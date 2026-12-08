-- Seed data: currencies and Kura's chart of accounts.
--
-- The chart follows the standard five classes. Customer wallets are LIABILITY
-- accounts (Kura owes the customer), so a wallet's normal side is credit:
-- deposits credit the wallet, withdrawals and outgoing transfers debit it.

BEGIN;

INSERT INTO currencies (code, exponent, symbol) VALUES
    ('AUD', 2, 'A$'),
    ('BHD', 3, 'BD'),
    ('CAD', 2, 'C$'),
    ('CHF', 2, 'CHF'),
    ('CNY', 2, 'CNY'),
    ('EUR', 2, '€'),
    ('GBP', 2, '£'),
    ('JPY', 0, '¥'),
    ('KRW', 0, '₩'),
    ('KWD', 3, 'KD'),
    ('SGD', 2, 'S$'),
    ('TND', 3, 'د.ت'),
    ('USD', 2, '$')
ON CONFLICT (code) DO NOTHING;

INSERT INTO accounts (id, type, currency, owner_id, allow_negative) VALUES
    -- Settlement accounts held by Kura, one per currency it settles.
    ('kura-cash-usd',     'ASSET',     'USD', NULL, true),
    ('kura-cash-eur',     'ASSET',     'EUR', NULL, true),
    ('kura-cash-jpy',     'ASSET',     'JPY', NULL, true),
    ('kura-cash-tnd',     'ASSET',     'TND', NULL, true),
    ('kura-fees',         'REVENUE',   'USD', NULL, true),
    -- FX book: a position and a gain/loss account per currency. A conversion
    -- moves the two legs through these accounts, so each side balances in its
    -- own currency and the margin is booked explicitly rather than hidden.
    ('kura-fx-position-usd',  'ASSET',   'USD', NULL, true),
    ('kura-fx-position-eur',  'ASSET',   'EUR', NULL, true),
    ('kura-fx-position-jpy',  'ASSET',   'JPY', NULL, true),
    ('kura-fx-position-tnd',  'ASSET',   'TND', NULL, true),
    ('kura-fx-gain-loss-usd', 'REVENUE', 'USD', NULL, true),
    ('kura-fx-gain-loss-eur', 'REVENUE', 'EUR', NULL, true),
    ('kura-fx-gain-loss-jpy', 'REVENUE', 'JPY', NULL, true),
    ('kura-fx-gain-loss-tnd', 'REVENUE', 'TND', NULL, true),
    -- Rounding accounts absorb the sub-minor-unit remainder of conversions.
    ('kura-rounding-usd', 'REVENUE', 'USD', NULL, true),
    ('kura-rounding-eur', 'REVENUE', 'EUR', NULL, true),
    ('kura-rounding-jpy', 'REVENUE', 'JPY', NULL, true),
    ('kura-rounding-tnd', 'REVENUE', 'TND', NULL, true),
    -- Demo customer wallets.
    ('acct-alice-usd',    'LIABILITY', 'USD', 'usr_alice', false),
    ('acct-bob-usd',      'LIABILITY', 'USD', 'usr_bob',   false),
    ('acct-alice-eur',    'LIABILITY', 'EUR', 'usr_alice', false),
    ('acct-bob-jpy',      'LIABILITY', 'JPY', 'usr_bob',   false),
    ('acct-alice-tnd',    'LIABILITY', 'TND', 'usr_alice', false)
ON CONFLICT (id) DO NOTHING;

-- Opening FX rates, stored as exact rationals.
INSERT INTO fx_rates (base, quote, rate_num, rate_den, source) VALUES
    ('EUR', 'USD', 10825, 10000, 'seed'),   -- 1 EUR = 1.0825 USD
    ('USD', 'EUR', 10000, 10825, 'seed'),
    ('USD', 'JPY', 15725, 100,   'seed'),   -- 1 USD = 157.25 JPY
    ('JPY', 'USD', 100,   15725, 'seed'),
    ('USD', 'TND', 3125,  1000,  'seed'),   -- 1 USD = 3.125 TND
    ('TND', 'USD', 1000,  3125,  'seed')
ON CONFLICT DO NOTHING;

-- A single demo API key so `docker compose up` is immediately usable. Only the
-- SHA-256 of the secret is stored; the raw secret is documented in the README
-- and must never be shipped to production. Secret: kura_dev_key_2f8a1c9e4b7d6a3f
INSERT INTO api_keys (id, key_hash, name, scopes, rate_limit_per_minute) VALUES
    ('key_demo',
     decode('f805a9bdf9a7ca83e32bd493801e974c59608c033ac2e5125307f4c472bb6a0c', 'hex'),
     'Demo key', '{read,write,admin}', 6000)
ON CONFLICT (id) DO NOTHING;

COMMIT;
