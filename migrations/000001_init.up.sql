-- PaySplit initial schema. All money is BIGINT kobo (never floats).

-- ============ USERS & AUTH ============
CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    full_name     TEXT NOT NULL,
    kyc_status    TEXT NOT NULL DEFAULT 'unverified'
                  CHECK (kyc_status IN ('unverified','pending','verified','rejected')),
    kyc_tier      SMALLINT NOT NULL DEFAULT 0 CHECK (kyc_tier IN (0,1,2)),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE refresh_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,          -- store only a hash, never the raw token
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE password_reset_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,                   -- single use
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ KYC ============
CREATE TABLE kyc_verifications (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id_type         TEXT NOT NULL CHECK (id_type IN ('BVN','NIN')),
    id_hash         TEXT NOT NULL,            -- HMAC of the number, for duplicate detection
    id_encrypted    BYTEA NOT NULL,           -- encrypted with ENCRYPTION_KEY; never log
    id_last4        TEXT NOT NULL,            -- the only part ever shown
    provider        TEXT NOT NULL DEFAULT 'dojah',
    provider_ref    TEXT,
    liveness_passed BOOLEAN,
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','verified','rejected')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_kyc_user ON kyc_verifications(user_id);
CREATE UNIQUE INDEX uq_kyc_verified_id ON kyc_verifications(id_hash) WHERE status = 'verified';

-- ============ WALLETS & VIRTUAL ACCOUNT ============
-- kind: collection = receives salary, savings = user savings,
--       clearing = money in flight to beneficiaries (debited on payout, credited back on reversal)
CREATE TABLE wallets (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('collection','savings','clearing')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
CREATE INDEX idx_wallets_user ON wallets(user_id);
CREATE UNIQUE INDEX uq_one_collection_per_user ON wallets(user_id) WHERE kind = 'collection';

CREATE TABLE virtual_accounts (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    wallet_id      UUID NOT NULL REFERENCES wallets(id),
    account_number TEXT NOT NULL UNIQUE,
    bank_name      TEXT NOT NULL,
    provider       TEXT NOT NULL DEFAULT 'paystack',
    provider_ref   TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ BENEFICIARIES ============
CREATE TABLE beneficiaries (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    bank_code        TEXT NOT NULL,
    account_number   TEXT NOT NULL,
    account_name     TEXT,                    -- as resolved by Paystack
    recipient_code   TEXT,                    -- Paystack transfer recipient
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    UNIQUE (user_id, bank_code, account_number)
);

-- ============ SPLIT RULES ============
-- Percent is stored as basis points (1000 = 10.00%). Fixed is stored in kobo.
-- priority = order of application (lowest first).
CREATE TABLE split_rules (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id               UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label                 TEXT NOT NULL,
    rule_type             TEXT NOT NULL CHECK (rule_type IN ('fixed','percent')),
    amount_kobo           BIGINT CHECK (amount_kobo > 0),
    basis_points          INTEGER CHECK (basis_points > 0 AND basis_points <= 10000),
    priority              INTEGER NOT NULL,
    destination_wallet_id UUID REFERENCES wallets(id),
    beneficiary_id        UUID REFERENCES beneficiaries(id),
    active                BOOLEAN NOT NULL DEFAULT TRUE,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at            TIMESTAMPTZ,
    CHECK ((rule_type = 'fixed'   AND amount_kobo IS NOT NULL AND basis_points IS NULL) OR
           (rule_type = 'percent' AND basis_points IS NOT NULL AND amount_kobo IS NULL)),
    CHECK ((destination_wallet_id IS NOT NULL)::int + (beneficiary_id IS NOT NULL)::int = 1)
);
CREATE INDEX idx_rules_user ON split_rules(user_id);

-- ============ LEDGER (append-only) ============
CREATE TABLE ledger_transactions (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id),
    type       TEXT NOT NULL CHECK (type IN ('pay_in','allocation','payout','reversal')),
    reference  TEXT NOT NULL UNIQUE,          -- deterministic key, makes posting idempotent
    note       TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ledger_tx_user ON ledger_transactions(user_id, created_at DESC);

CREATE TABLE ledger_entries (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id UUID NOT NULL REFERENCES ledger_transactions(id),
    wallet_id      UUID NOT NULL REFERENCES wallets(id),
    direction      TEXT NOT NULL CHECK (direction IN ('credit','debit')),
    amount_kobo    BIGINT NOT NULL CHECK (amount_kobo > 0),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_entries_wallet ON ledger_entries(wallet_id, created_at DESC);
CREATE INDEX idx_entries_tx ON ledger_entries(transaction_id);

-- Block UPDATE and DELETE on the ledger at the database level.
CREATE FUNCTION forbid_ledger_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'ledger is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_entries_immutable
    BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

CREATE TRIGGER trg_transactions_immutable
    BEFORE UPDATE OR DELETE ON ledger_transactions
    FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

-- ============ PAY CYCLE JOBS & TRANSFERS ============
CREATE TABLE pay_cycle_jobs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id),
    cycle_period  TEXT NOT NULL,              -- e.g. '2026-12'
    income_kobo   BIGINT NOT NULL CHECK (income_kobo > 0),
    trigger       TEXT NOT NULL CHECK (trigger IN ('webhook','scheduled','manual')),
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending','running','completed','partial','failed')),
    source_ref    TEXT,                       -- pay-in event / reference that caused it
    attempts      INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at    TIMESTAMPTZ,
    completed_at  TIMESTAMPTZ,
    UNIQUE (user_id, cycle_period)            -- a cycle can never double-run
);
CREATE INDEX idx_jobs_pending ON pay_cycle_jobs(status, created_at);

CREATE TABLE transfers (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id),
    job_id            UUID NOT NULL REFERENCES pay_cycle_jobs(id),
    rule_id           UUID REFERENCES split_rules(id),
    beneficiary_id    UUID NOT NULL REFERENCES beneficiaries(id),
    amount_kobo       BIGINT NOT NULL CHECK (amount_kobo > 0),
    idempotency_key   TEXT NOT NULL UNIQUE,   -- also sent to Paystack as the transfer reference
    status            TEXT NOT NULL DEFAULT 'pending'
                      CHECK (status IN ('pending','success','failed','reversed')),
    provider_code     TEXT,
    failure_reason    TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (job_id, rule_id)                  -- one transfer per rule per cycle
);
CREATE INDEX idx_transfers_user ON transfers(user_id, created_at DESC);

-- ============ WEBHOOKS, NOTIFICATIONS, AUDIT ============
CREATE TABLE webhook_events (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider     TEXT NOT NULL,
    event_id     TEXT NOT NULL,               -- provider's event or reference id
    event_type   TEXT NOT NULL,
    payload      JSONB NOT NULL,
    processed_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, event_id)               -- dedupe repeated deliveries
);

CREATE TABLE notifications (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type       TEXT NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL,
    read_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_notifications_user ON notifications(user_id, created_at DESC);

CREATE TABLE audit_log (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     UUID,
    action      TEXT NOT NULL,                -- e.g. 'login', 'kyc.submit', 'rule.update', 'split.trigger'
    entity_type TEXT,
    entity_id   TEXT,
    ip_address  TEXT,
    request_id  TEXT,
    metadata    JSONB,                        -- never put secrets or raw BVN/NIN here
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_user ON audit_log(user_id, created_at DESC);
