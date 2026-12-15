-- Capability approval audit fields.
--
-- A mini-service enrollment is not usable until an admin activates it. These
-- columns keep the reviewer and note with the capability row, so the approval
-- gate is auditable without a second join table.
--
-- Idempotent: safe to re-run.

ALTER TABLE merchant_capabilities
    ADD COLUMN IF NOT EXISTS reviewed_by TEXT NOT NULL DEFAULT '';

ALTER TABLE merchant_capabilities
    ADD COLUMN IF NOT EXISTS reviewed_at TIMESTAMP WITH TIME ZONE;

ALTER TABLE merchant_capabilities
    ADD COLUMN IF NOT EXISTS review_note TEXT NOT NULL DEFAULT '';

COMMENT ON COLUMN merchant_capabilities.reviewed_by IS
    'Admin user id that last changed capability status.';
COMMENT ON COLUMN merchant_capabilities.review_note IS
    'Reason supplied by the reviewer for the last capability status change.';
