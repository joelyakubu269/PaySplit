-- 000002 down: reverse reconcile_adrs. Recreates id_encrypted (always NULL) so
-- the column set matches 000001; data in it is unrecoverable by design (ADR-008).
ALTER TABLE kyc_verifications ADD COLUMN id_encrypted BYTEA NOT NULL DEFAULT '\x';

DELETE FROM wallets WHERE id = '00000000-0000-0000-0000-0000000000e1';

ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_type_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_type_check
    CHECK (type IN ('pay_in','allocation','payout','reversal'));

ALTER TABLE wallets DROP CONSTRAINT wallets_kind_check;
ALTER TABLE wallets ADD CONSTRAINT wallets_kind_check
    CHECK (kind IN ('collection','savings','clearing'));

ALTER TABLE wallets ALTER COLUMN user_id SET NOT NULL;

ALTER TABLE users DROP COLUMN expected_salary_kobo;