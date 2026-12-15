-- Identity verification records for age-gated mini-services (currently eLiquor).
--
-- Raw ID/selfie images are private evidence, not catalogue data. The service
-- stores only the storage key and metadata here; the bytes live in the evidence
-- store and are deleted when a verification is decided or the account is
-- deleted. The approved record keeps the extracted name, date of birth, masked
-- ID number and a one-way hash of the ID number for duplicate detection.
--
-- The auth service remains the owner of account names. This schema snapshots the
-- account name at submission so a reviewer can compare it with the name read
-- from the ID image. A provider adapter or an admin reviewer is the only source
-- of an approved decision; there is no auto-approval path in the service.
--
-- Idempotent: safe to re-apply.

CREATE SCHEMA IF NOT EXISTS identity;

CREATE TABLE IF NOT EXISTS identity.verifications (
    id                    TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    user_id               TEXT NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    -- pending | processing | approved | rejected | cancelled | expired | superseded
    status                TEXT NOT NULL DEFAULT 'pending',
    -- national_id | passport | alien_id
    document_type         TEXT NOT NULL,
    -- Never store the raw national ID number. The service hashes it with a
    -- server-side pepper and keeps only the last four digits for support.
    document_number_hash  TEXT NOT NULL DEFAULT '',
    document_number_masked TEXT NOT NULL DEFAULT '',
    verified_full_name    TEXT NOT NULL DEFAULT '',
    account_full_name     TEXT NOT NULL DEFAULT '',
    name_match            BOOLEAN NOT NULL DEFAULT FALSE,
    date_of_birth         DATE,
    is_adult              BOOLEAN NOT NULL DEFAULT FALSE,
    id_expiry_date        DATE,
    consent_version       TEXT NOT NULL,
    consent_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    provider              TEXT NOT NULL DEFAULT 'manual',
    provider_reference    TEXT NOT NULL DEFAULT '',
    reviewed_by           TEXT,
    reviewed_at           TIMESTAMPTZ,
    rejection_reason      TEXT NOT NULL DEFAULT '',
    review_note           TEXT NOT NULL DEFAULT '',
    verified_at           TIMESTAMPTZ,
    expires_at            TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT identity_verifications_status_check CHECK (
        status IN ('pending', 'processing', 'approved', 'rejected',
                   'cancelled', 'expired', 'superseded')
    ),
    CONSTRAINT identity_verifications_document_type_check CHECK (
        document_type IN ('national_id', 'passport', 'alien_id')
    )
);

-- One open review per user. A user can retry after a rejection or cancellation.
CREATE UNIQUE INDEX IF NOT EXISTS identity_verifications_open_user_idx
    ON identity.verifications (user_id)
    WHERE status IN ('pending', 'processing');

-- One approved identity per user. Re-verification marks the old row superseded.
CREATE UNIQUE INDEX IF NOT EXISTS identity_verifications_approved_user_idx
    ON identity.verifications (user_id)
    WHERE status = 'approved';

-- The same national ID may not verify two accounts.
CREATE UNIQUE INDEX IF NOT EXISTS identity_verifications_document_hash_idx
    ON identity.verifications (document_number_hash)
    WHERE status = 'approved' AND document_number_hash <> '';

CREATE INDEX IF NOT EXISTS identity_verifications_queue_idx
    ON identity.verifications (created_at ASC)
    WHERE status IN ('pending', 'processing');

CREATE TABLE IF NOT EXISTS identity.evidence (
    id              TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    verification_id TEXT REFERENCES identity.verifications(id) ON DELETE CASCADE,
    -- front | back | selfie
    kind            TEXT NOT NULL,
    storage_key     TEXT NOT NULL UNIQUE,
    content_type    TEXT NOT NULL,
    byte_size       BIGINT NOT NULL,
    sha256          TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at      TIMESTAMPTZ,
    CONSTRAINT identity_evidence_kind_check
        CHECK (kind IN ('front', 'back', 'selfie')),
    CONSTRAINT identity_evidence_size_check
        CHECK (byte_size > 0 AND byte_size <= 5242880)
);

CREATE INDEX IF NOT EXISTS identity_evidence_user_idx
    ON identity.evidence (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS identity_evidence_verification_idx
    ON identity.evidence (verification_id, kind);

CREATE TABLE IF NOT EXISTS identity.verification_events (
    id              TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    verification_id TEXT NOT NULL REFERENCES identity.verifications(id) ON DELETE CASCADE,
    actor_id        TEXT NOT NULL DEFAULT '',
    action          TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS identity_verification_events_idx
    ON identity.verification_events (verification_id, created_at ASC);

COMMENT ON TABLE identity.verifications IS
    'National-ID verification result and consent/audit metadata. Raw ID numbers are hashed, never stored.';
COMMENT ON TABLE identity.evidence IS
    'Private ID/selfie evidence references. Files are deleted after the review decision and when the user is deleted.';
