-- 000003 down: remove deferred balance/overdraft triggers and functions.
DROP TRIGGER IF EXISTS trg_ledger_tx_balanced ON ledger_entries;
DROP TRIGGER IF EXISTS trg_wallet_nonnegative ON ledger_entries;
DROP FUNCTION IF EXISTS ledger_tx_balanced();
DROP FUNCTION IF EXISTS wallet_nonnegative();
