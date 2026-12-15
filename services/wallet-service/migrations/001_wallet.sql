-- wallet-service owns this schema outright: no other service (including the
-- monolith) references any of these tables. See infra/db/OWNERSHIP.md.
CREATE SCHEMA IF NOT EXISTS wallet;

CREATE TABLE IF NOT EXISTS wallet.wallet_accounts (
    id UUID PRIMARY KEY,
    user_id TEXT NOT NULL UNIQUE,
    wallet_type TEXT NOT NULL DEFAULT 'customer',
    currency CHAR(3) NOT NULL DEFAULT 'KES',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen', 'closed')),
    available_balance_minor BIGINT NOT NULL DEFAULT 0 CHECK (available_balance_minor >= 0),
    reserved_balance_minor BIGINT NOT NULL DEFAULT 0 CHECK (reserved_balance_minor >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS wallet.wallet_transactions (
    id UUID PRIMARY KEY,
    wallet_id UUID NOT NULL REFERENCES wallet.wallet_accounts(id),
    idempotency_key TEXT NOT NULL,
    operation TEXT NOT NULL CHECK (operation IN ('topup', 'payout', 'credit', 'debit', 'transfer', 'refund', 'fee')),
    amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
    currency CHAR(3) NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'completed', 'failed', 'reversed', 'refunded', 'disputed', 'cancelled')),
    source TEXT NOT NULL,
    provider TEXT,
    provider_reference TEXT,
    provider_receipt TEXT,
    provider_conversation_id TEXT,
    provider_originator_id TEXT,
    phone_number TEXT,
    failure_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    UNIQUE (wallet_id, idempotency_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS wallet_transactions_provider_reference_uq
    ON wallet.wallet_transactions(provider, provider_reference)
    WHERE provider IS NOT NULL AND provider_reference IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS wallet_transactions_provider_receipt_uq
    ON wallet.wallet_transactions(provider, provider_receipt)
    WHERE provider IS NOT NULL AND provider_receipt IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS wallet_transactions_provider_conversation_uq
    ON wallet.wallet_transactions(provider, provider_conversation_id)
    WHERE provider IS NOT NULL AND provider_conversation_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS wallet_transactions_wallet_created_idx
    ON wallet.wallet_transactions(wallet_id, created_at DESC);

CREATE TABLE IF NOT EXISTS wallet.wallet_ledger_entries (
    id UUID PRIMARY KEY,
    transaction_id UUID NOT NULL REFERENCES wallet.wallet_transactions(id),
    wallet_id UUID NOT NULL REFERENCES wallet.wallet_accounts(id),
    entry_type TEXT NOT NULL CHECK (entry_type IN ('credit', 'debit', 'hold', 'release', 'fee', 'refund', 'reversal')),
    amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
    available_delta_minor BIGINT NOT NULL,
    reserved_delta_minor BIGINT NOT NULL,
    available_after_minor BIGINT NOT NULL CHECK (available_after_minor >= 0),
    reserved_after_minor BIGINT NOT NULL CHECK (reserved_after_minor >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (transaction_id, entry_type)
);

CREATE TABLE IF NOT EXISTS wallet.wallet_journal_lines (
    id UUID PRIMARY KEY,
    transaction_id UUID NOT NULL REFERENCES wallet.wallet_transactions(id),
    wallet_id UUID REFERENCES wallet.wallet_accounts(id),
    account_code TEXT NOT NULL,
    side TEXT NOT NULL CHECK (side IN ('debit', 'credit')),
    amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS wallet_journal_transaction_idx ON wallet.wallet_journal_lines(transaction_id);

CREATE OR REPLACE FUNCTION enforce_wallet_journal_balance() RETURNS trigger AS $$
DECLARE
    debit_total BIGINT;
    credit_total BIGINT;
BEGIN
    SELECT COALESCE(SUM(amount_minor) FILTER (WHERE side = 'debit'), 0),
           COALESCE(SUM(amount_minor) FILTER (WHERE side = 'credit'), 0)
      INTO debit_total, credit_total
      FROM wallet.wallet_journal_lines
     WHERE transaction_id = NEW.transaction_id;
    IF debit_total <> credit_total THEN
        RAISE EXCEPTION 'wallet journal transaction % is unbalanced', NEW.transaction_id;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS wallet_journal_balance_check ON wallet.wallet_journal_lines;
CREATE CONSTRAINT TRIGGER wallet_journal_balance_check
AFTER INSERT ON wallet.wallet_journal_lines
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION enforce_wallet_journal_balance();

CREATE TABLE IF NOT EXISTS wallet.wallet_provider_events (
    id UUID PRIMARY KEY,
    provider TEXT NOT NULL,
    provider_event_id TEXT NOT NULL,
    transaction_id UUID REFERENCES wallet.wallet_transactions(id),
    payload JSONB NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_event_id)
);
