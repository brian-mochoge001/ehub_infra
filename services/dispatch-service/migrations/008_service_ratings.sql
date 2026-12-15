-- Ratings, complaints and compliments for rides and deliveries.
--
-- A finished job had no way for either party to say how it went. This adds a
-- single, dispatch-owned rating table: a 1-5 score, a complaint/neutral/
-- compliment classification and a free-text note, one rating per author per job.
--
-- The author is always a party to the job -- the rider or the driver for a ride,
-- the customer or the courier for a delivery -- and the subject is the other
-- party. Eligibility is checked against the job's own state in
-- services/ratings.go: only a completed ride, or a delivered/completed delivery,
-- can be rated, and only by someone who was there.
--
-- The monolith has generic `reviews` and `complaints` tables, but they are not
-- tied to a job, cannot enforce "one per party per trip", and mix every domain
-- into one target_type string. Dispatch owns its ratings outright (see
-- infra/db/OWNERSHIP.md). A future moderation/escalation queue can read this
-- table; nothing here decides outcomes.
--
-- Idempotent: safe to re-apply.

CREATE TABLE IF NOT EXISTS service_ratings (
    id              TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    -- ride | delivery
    service         TEXT NOT NULL,
    -- taxi_trips.id for a ride, deliveries.id for a delivery. No foreign key:
    -- the target table depends on `service`, and a rating is an independent
    -- record that must survive the job's own retention.
    reference_id    TEXT NOT NULL,
    -- The vendor sub-order behind a delivery rating; empty for rides.
    order_id        TEXT NOT NULL DEFAULT '',
    -- The user who wrote the rating.
    author_user_id  TEXT NOT NULL,
    -- The user being rated.
    subject_user_id TEXT NOT NULL,
    -- driver | customer: the subject's role in the job.
    subject_role    TEXT NOT NULL,
    score           SMALLINT NOT NULL,
    -- complaint | neutral | compliment
    kind            TEXT NOT NULL DEFAULT 'neutral',
    comment         TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT service_ratings_service_check
        CHECK (service IN ('ride', 'delivery')),
    CONSTRAINT service_ratings_subject_role_check
        CHECK (subject_role IN ('driver', 'customer')),
    CONSTRAINT service_ratings_score_check
        CHECK (score BETWEEN 1 AND 5),
    CONSTRAINT service_ratings_kind_check
        CHECK (kind IN ('complaint', 'neutral', 'compliment'))
);

-- One rating per author per job. Re-rating updates the row (services/ratings.go
-- upserts), so a mistyped score is fixable without leaving a duplicate behind.
CREATE UNIQUE INDEX IF NOT EXISTS service_ratings_author_idx
    ON service_ratings (service, reference_id, author_user_id);

-- The reputation aggregate and a person's received ratings read by subject.
CREATE INDEX IF NOT EXISTS service_ratings_subject_idx
    ON service_ratings (subject_role, subject_user_id);

-- The per-job listing reads by reference.
CREATE INDEX IF NOT EXISTS service_ratings_reference_idx
    ON service_ratings (service, reference_id);
