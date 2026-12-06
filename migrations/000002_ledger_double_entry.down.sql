DROP TRIGGER IF EXISTS trg_ledger_balanced ON ledger_entries;
DROP FUNCTION IF EXISTS check_ledger_balanced();

ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_type_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_type_check
    CHECK (type IN ('pay_in','allocation','payout','reversal'));

DELETE FROM wallets WHERE kind = 'external';
DROP INDEX IF EXISTS uq_one_external_wallet;
ALTER TABLE wallets DROP CONSTRAINT wallets_owner_check;
ALTER TABLE wallets DROP CONSTRAINT wallets_kind_check;
ALTER TABLE wallets ADD CONSTRAINT wallets_kind_check
    CHECK (kind IN ('collection','savings','clearing'));
ALTER TABLE wallets ALTER COLUMN user_id SET NOT NULL;

ALTER TABLE kyc_verifications ADD COLUMN id_encrypted BYTEA NOT NULL DEFAULT ''::bytea;
ALTER TABLE users DROP COLUMN expected_salary_kobo;
