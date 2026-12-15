-- Link an Estay host workspace to a merchant-registry store.
--
-- Estay owns the host profile but not merchant verification, so this is a soft
-- cross-service id rather than a foreign key. The merchant service remains the
-- source of truth for ownership, verification and the `estay` capability; the
-- publish path re-checks it live through gRPC.
--
-- Idempotent: safe to re-run.

ALTER TABLE estay.hosts
    ADD COLUMN IF NOT EXISTS merchant_id TEXT;

CREATE INDEX IF NOT EXISTS estay_hosts_merchant_idx
    ON estay.hosts (merchant_id)
    WHERE merchant_id IS NOT NULL;

COMMENT ON COLUMN estay.hosts.merchant_id IS
    'Merchant-registry store id; soft cross-service link, validated live at publish time.';
