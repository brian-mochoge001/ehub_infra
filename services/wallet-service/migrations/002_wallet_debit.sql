-- Direct wallet debits use a caller-owned reference (for example an eLiquor
-- order id) in addition to the wallet idempotency key. Provider callbacks keep
-- using provider_reference; this column is for internal service-to-service
-- payments and is deliberately provider-neutral. Additive and safe to re-apply.

ALTER TABLE wallet.wallet_transactions
    ADD COLUMN IF NOT EXISTS reference_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS wallet_transactions_reference_idx
    ON wallet.wallet_transactions(reference_id)
    WHERE reference_id <> '';

COMMENT ON COLUMN wallet.wallet_transactions.reference_id IS
    'Provider-neutral reference supplied by the calling service, e.g. liquor order id.';
