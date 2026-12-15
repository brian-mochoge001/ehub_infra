-- Verification document review metadata.
--
-- Documents are URL-backed evidence rows. The reviewer who verified or
-- rejected a document, and the time of the last review, stay on the row so the
-- admin queue can explain its decision without a second join table.
--
-- Idempotent: safe to re-run.

ALTER TABLE merchant_documents
    ADD COLUMN IF NOT EXISTS reviewed_by TEXT NOT NULL DEFAULT '';

ALTER TABLE merchant_documents
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP;

CREATE INDEX IF NOT EXISTS merchant_documents_merchant_created_idx
    ON merchant_documents (merchant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS merchant_documents_status_idx
    ON merchant_documents (status);

COMMENT ON COLUMN merchant_documents.reviewed_by IS
    'Admin user id that last reviewed the document.';
COMMENT ON COLUMN merchant_documents.updated_at IS
    'Last document or review update; verified_at is set only on verification.';
