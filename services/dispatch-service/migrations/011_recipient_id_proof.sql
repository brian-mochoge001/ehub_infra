-- Door-step recipient identity evidence for alcohol deliveries.
--
-- A liquor order may only be handed to the KYC-verified account holder. The
-- liquor service already snapshots that verified name onto its order and refuses
-- a different recipient at checkout. This migration carries the name into the
-- dispatch-owned delivery snapshot and lets the courier attach a photo of the
-- recipient's national ID at completion.
--
-- The service compares the name the courier types against the snapshot using the
-- same token normalization as checkout. This is a name/document match, not a
-- biometric or OCR verification; no face-match approval is claimed.
--
-- Idempotent: safe to re-apply.

ALTER TABLE deliveries
    ADD COLUMN IF NOT EXISTS recipient_name TEXT NOT NULL DEFAULT '';

COMMENT ON COLUMN deliveries.recipient_name IS
    'KYC-verified recipient name for a liquor order; empty for non-liquor deliveries.';

ALTER TABLE delivery_proofs DROP CONSTRAINT IF EXISTS delivery_proofs_kind_check;
ALTER TABLE delivery_proofs ADD CONSTRAINT delivery_proofs_kind_check
    CHECK (kind IN ('pickup', 'dropoff', 'recipient_id'));

COMMENT ON COLUMN delivery_proofs.kind IS
    'pickup | dropoff | recipient_id (national-ID photo for a liquor handover)';
