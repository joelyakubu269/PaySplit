-- 000003: deferred constraint triggers for double-entry balance and overdraft protection.
-- Non-destructive: adds triggers only; no data changes.

CREATE OR REPLACE FUNCTION ledger_tx_balanced() RETURNS trigger AS $$
DECLARE d bigint; c bigint;
BEGIN
  SELECT COALESCE(SUM(CASE WHEN direction='debit' THEN amount_kobo ELSE 0 END),0),
         COALESCE(SUM(CASE WHEN direction='credit' THEN amount_kobo ELSE 0 END),0)
  INTO d, c FROM ledger_entries WHERE transaction_id = NEW.transaction_id;
  IF d <> c THEN
    RAISE EXCEPTION 'ledger transaction % not balanced: debits=% credits=%', NEW.transaction_id, d, c;
  END IF;
  RETURN NEW;
END; $$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_ledger_tx_balanced
AFTER INSERT OR UPDATE ON ledger_entries
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION ledger_tx_balanced();

CREATE OR REPLACE FUNCTION wallet_nonnegative() RETURNS trigger AS $$
DECLARE bal bigint; k text;
BEGIN
  SELECT w.kind INTO k FROM wallets w WHERE w.id = NEW.wallet_id;
  IF k IN ('collection','savings','clearing') THEN
    SELECT COALESCE(SUM(CASE WHEN direction='credit' THEN amount_kobo ELSE -amount_kobo END),0)
    INTO bal FROM ledger_entries WHERE wallet_id = NEW.wallet_id;
    IF bal < 0 THEN
      RAISE EXCEPTION 'wallet % would go negative: balance=%', NEW.wallet_id, bal;
    END IF;
  END IF;
  RETURN NEW;
END; $$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_wallet_nonnegative
AFTER INSERT OR UPDATE ON ledger_entries
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION wallet_nonnegative();
