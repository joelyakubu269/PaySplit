-- 000002: reconcile the initial schema with the accepted ADRs.
--
-- ADR-007: store the expected salary on the user, not on each rule.
-- ADR-002: a pay-in has an external side; add a system-owned `external` wallet
--          (wallets.user_id becomes nullable) and a `settlement` transaction
--          type so money leaving to a beneficiary balances the books.
-- ADR-008: do not keep a recoverable copy of the BVN/NIN; drop id_encrypted.

-- ADR-007: expected salary gate, in kobo. 0 disables the check.
ALTER TABLE users
    ADD COLUMN expected_salary_kobo BIGINT NOT NULL DEFAULT 0
        CHECK (expected_salary_kobo >= 0);

-- ADR-002: system wallets (the external settlement account) have no user.
ALTER TABLE wallets ALTER COLUMN user_id DROP NOT NULL;

-- ADR-002: allow the external wallet kind and the settlement transaction type.
ALTER TABLE wallets DROP CONSTRAINT wallets_kind_check;
ALTER TABLE wallets ADD CONSTRAINT wallets_kind_check
    CHECK (kind IN ('collection','savings','clearing','external'));

ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_type_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_type_check
    CHECK (type IN ('pay_in','allocation','payout','settlement','reversal'));

-- ADR-008: the full ID number is never stored in a recoverable form.
ALTER TABLE kyc_verifications DROP COLUMN id_encrypted;

-- ADR-002: the single system-owned external account every pay-in and settlement
-- balances against. Fixed UUID so it is identical in every environment.
INSERT INTO wallets (id, user_id, name, kind)
VALUES ('00000000-0000-0000-0000-0000000000e1', NULL, 'External', 'external');