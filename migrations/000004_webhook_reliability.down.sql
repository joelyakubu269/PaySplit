-- 000004: roll back pay-in tracking and webhook reliability.
ALTER TABLE webhook_events DROP COLUMN IF EXISTS last_error;
ALTER TABLE webhook_events DROP COLUMN IF EXISTS attempts;
ALTER TABLE webhook_events DROP COLUMN IF EXISTS status;
DROP INDEX IF EXISTS idx_pay_ins_user;
DROP INDEX IF EXISTS idx_pay_ins_reference;
DROP TABLE IF EXISTS pay_ins;
