-- Expected salary lives on the user (ADR-007).
ALTER TABLE users
    ADD COLUMN expected_salary_kobo BIGINT NOT NULL DEFAULT 0 CHECK (expected_salary_kobo >= 0);

-- Do not keep a recoverable copy of the ID number (ADR-008).
ALTER TABLE kyc_verifications DROP COLUMN id_encrypted;

-- A system-owned 'external' wallet represents the outside world (ADR-002).
ALTER TABLE wallets ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE wallets DROP CONSTRAINT wallets_kind_check;
ALTER TABLE wallets ADD CONSTRAINT wallets_kind_check
    CHECK (kind IN ('collection','savings','clearing','external'));
ALTER TABLE wallets ADD CONSTRAINT wallets_owner_check
    CHECK ((kind = 'external' AND user_id IS NULL) OR (kind <> 'external' AND user_id IS NOT NULL));
CREATE UNIQUE INDEX uq_one_external_wallet ON wallets(kind) WHERE kind = 'external';
INSERT INTO wallets (name, kind) VALUES ('External', 'external');

-- Settlement moves money out of clearing when a transfer succeeds.
ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_type_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_type_check
    CHECK (type IN ('pay_in','allocation','payout','reversal','settlement'));

-- Every ledger transaction must balance. Checked at commit, so all entries of
-- a transaction can be inserted first.
CREATE FUNCTION check_ledger_balanced() RETURNS trigger AS $$
DECLARE
    d BIGINT;
    c BIGINT;
BEGIN
    SELECT COALESCE(SUM(amount_kobo) FILTER (WHERE direction = 'debit'), 0),
           COALESCE(SUM(amount_kobo) FILTER (WHERE direction = 'credit'), 0)
      INTO d, c
      FROM ledger_entries
     WHERE transaction_id = NEW.transaction_id;
    IF d <> c THEN
        RAISE EXCEPTION 'ledger transaction % is not balanced (debits %, credits %)',
            NEW.transaction_id, d, c;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_ledger_balanced
    AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_ledger_balanced();
