-- Merchant staff invitations and role access.
--
-- `merchant_staff` existed from the first merchant migration but had no
-- invite/accept lifecycle. The status column separates an outstanding invite
-- from a deactivated member, while `accepted_at` records when the invitee took
-- the membership. `is_active` is retained as the fast dispatch/read check.
--
-- Idempotent: safe to re-run.

ALTER TABLE merchant_staff
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active';

ALTER TABLE merchant_staff
    ADD COLUMN IF NOT EXISTS accepted_at TIMESTAMP WITH TIME ZONE;

-- Rows created before this migration have no invite lifecycle. Keep existing
-- active members active and treat inactive rows as suspended.
UPDATE merchant_staff
   SET status = CASE WHEN is_active THEN 'active' ELSE 'suspended' END
 WHERE status = 'active'
   AND NOT is_active
   AND invitation_token IS NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'merchant_staff_status_check'
    ) THEN
        ALTER TABLE merchant_staff
            ADD CONSTRAINT merchant_staff_status_check
            CHECK (status IN ('invited', 'active', 'suspended'));
    END IF;
END;
$$;

CREATE INDEX IF NOT EXISTS merchant_staff_merchant_status_idx
    ON merchant_staff (merchant_id, status);

CREATE INDEX IF NOT EXISTS merchant_staff_user_status_idx
    ON merchant_staff (user_id, status);

COMMENT ON COLUMN merchant_staff.status IS
    'Invite lifecycle: invited (awaiting acceptance), active, or suspended.';
COMMENT ON COLUMN merchant_staff.accepted_at IS
    'Set when the invitee accepts, or when an owner activates a suspended member.';
COMMENT ON COLUMN merchant_staff.invitation_token IS
    'One-time raw token for an outstanding invite; cleared on acceptance.';
