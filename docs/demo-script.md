# PaySplit Demo Script (3–5 minutes)

## Overview
This script demonstrates PaySplit working end-to-end: from user registration through salary allocation to beneficiary payout.

**Target audience**: Technical reviewers, stakeholders
**Duration**: 3–5 minutes
**Environment**: Production (https://paysplit-fslv.onrender.com) or local

---

## Prerequisites

- PaySplit API running (production or local)
- Terminal with `curl` and `jq` (for JSON parsing)
- Paystack test card (for live payment) or use sandbox endpoint
- KYC provider configured (`KYC_PROVIDER=mock` for demo without Didit keys)

---

## Demo Flow (Narrated)

### 1. Health Check (10s)
> "First, let's verify the API is healthy."

```bash
curl -s https://paysplit-fslv.onrender.com/health | jq
# {"status":"ok"}
```

### 2. User Registration (20s)
> "Register a new user. This creates the user and their three default wallets: collection, savings, and clearing."

```bash
EMAIL="demo$(date +%s)@example.com"
PASSWORD="demo123456"

REGISTER=$(curl -s -X POST https://paysplit-fslv.onrender.com/v1/auth/register \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\",\"full_name\":\"Demo User\"}")

ACCESS_TOKEN=$(echo "$REGISTER" | jq -r '.tokens.access_token')
echo "$REGISTER" | jq
```

### 3. KYC Verification (15s)
> "Submit BVN for KYC. With `KYC_PROVIDER=mock`, this returns `verified` instantly. In production, this calls Didit's sandbox."

```bash
curl -s -X POST https://paysplit-fslv.onrender.com/v1/kyc/submit \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"id_type":"BVN","id_number":"22222222222","selfie_image":"dGVzdA=="}' | jq
```

### 4. Wallet Setup (15s)
> "List wallets — note the collection wallet (receives pay-in), default savings, and clearing. Create an additional named savings wallet."

```bash
curl -s -X GET https://paysplit-fslv.onrender.com/v1/wallets \
  -H "Authorization: Bearer $ACCESS_TOKEN" | jq

SAVINGS_ID=$(curl -s -X POST https://paysplit-fslv.onrender.com/v1/wallets \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Emergency Fund"}' | jq -r '.id')

echo "New savings wallet: $SAVINGS_ID"
```

### 5. Expected Salary Gate (10s)
> "Set expected salary to ₦50,000 (5,000,000 kobo). Pay-ins below this are held in collection."

```bash
curl -s -X PUT https://paysplit-fslv.onrender.com/v1/wallets/expected-salary \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"expected_salary_kobo":5000000}' | jq
```

### 6. Add Beneficiary (15s)
> "Add a beneficiary for rent payments. In production, this creates a Paystack transfer recipient."

```bash
BEN=$(curl -s -X POST https://paysplit-fslv.onrender.com/v1/beneficiaries \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Landlord","bank_code":"058","account_number":"0123456789","account_name":"John Landlord"}')

BEN_ID=$(echo "$BEN" | jq -r '.id')
echo "$BEN" | jq
```

### 7. Create Split Rules (20s)
> "Create two rules: 20% to savings (priority 1), fixed ₦1M to landlord (priority 2). Rules run in priority order."

```bash
curl -s -X POST https://paysplit-fslv.onrender.com/v1/rules \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d "{\"label\":\"Savings 20%\",\"rule_type\":\"percent\",\"basis_points\":2000,\"priority\":1,\"destination_wallet_id\":\"$SAVINGS_ID\"}" | jq

curl -s -X POST https://paysplit-fslv.onrender.com/v1/rules \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d "{\"label\":\"Rent ₦1M\",\"rule_type\":\"fixed\",\"amount_kobo\":1000000,\"priority\":2,\"beneficiary_id\":\"$BEN_ID\"}" | jq
```

### 8. Initialize Pay-in (15s)
> "Start a ₦100,000 salary payment. Returns a Paystack payment link."

```bash
PAYIN=$(curl -s -X POST https://paysplit-fslv.onrender.com/v1/payments/pay-in \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"amount_kobo":10000000}')

AUTH_URL=$(echo "$PAYIN" | jq -r '.authorization_url')
REFERENCE=$(echo "$PAYIN" | jq -r '.reference')

echo "$PAYIN" | jq
echo "Payment link: $AUTH_URL"
```

### 9. Simulate Payment (Sandbox) (20s)
> "In production, user pays on Paystack checkout. For demo, use sandbox endpoint to simulate the webhook instantly."

```bash
curl -s -X POST https://paysplit-fslv.onrender.com/v1/sandbox/pay-in \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"amount_kobo":10000000}' | jq
```

### 10. Verify Allocation (15s)
> "Check transaction history — you'll see pay_in, allocation (split), and pending transfers."

```bash
curl -s -X GET https://paysplit-fslv.onrender.com/v1/transactions \
  -H "Authorization: Bearer $ACCESS_TOKEN" | jq

curl -s -X GET https://paysplit-fslv.onrender.com/v1/wallets \
  -H "Authorization: Bearer $ACCESS_TOKEN" | jq
```

### 11. Check Notifications (10s)
> "Notifications confirm the payout was queued."

```bash
curl -s -X GET https://paysplit-fslv.onrender.com/v1/notifications \
  -H "Authorization: Bearer $ACCESS_TOKEN" | jq
```

---

## Expected Results (₦100,000 salary)

| Wallet | Before | After | Change |
|--------|--------|-------|--------|
| Collection | 0 | 0 | -₦100,000 (credited then debited) |
| Savings (default) | 0 | 0 | — |
| Emergency Fund | 0 | ₦2,000,000 | +20% (₦20,000) |
| Clearing | 0 | 0 | +₦80,000 then -₦80,000 (transfer queued) |
| External | 0 | +₦1,000,000 | Settlement after transfer |

**Allocation breakdown:**
- 20% (₦20,000) → Emergency Fund savings
- ₦1,000,000 → Landlord (fixed)
- Remainder (₦78,000) → Landlord (if any left after fixed rules)
- Wait: 20% of 10,000,000 = 2,000,000 kobo (₦20,000)
- Fixed: 1,000,000 kobo (₦10,000)
- Total allocated: 3,000,000 kobo
- Remainder: 7,000,000 kobo → stays in collection (no rule claims it)

**Correction**: With these rules, the remainder stays in collection. To allocate fully, add a catch-all percent rule or adjust.

---

## Key Talking Points

1. **Idempotency**: Same pay-in reference won't double-process
2. **Double-entry ledger**: Every transaction balances (debits = credits)
3. **Non-negative wallets**: Database triggers prevent overdrafts
4. **KYC gate**: Beneficiary payouts held until `kyc_status=verified`
5. **Recovery**: Pending transfers auto-retried every 2 minutes
5. **Webhook reliability**: Deduplicated, retried 3x, then exhausted

---

## Demo Variations

### Quick Demo (2 min) - Sandbox Only
```bash
# Skip Paystack; use sandbox endpoint throughout
curl -X POST .../v1/sandbox/pay-in -d '{"amount_kobo":5000000}'
```

### Full Production Demo (5 min) - Real Paystack
1. Use `/v1/payments/pay-in` to get `authorization_url`
2. Open URL in browser → pay with Paystack test card (4084 0840 8408 4081)
3. Wait for webhook → check transactions

### KYC Demo
- With `KYC_PROVIDER=didit` + sandbox key: shows real Didit flow
- With `KYC_PROVIDER=mock`: instant verification for speed

---

## Troubleshooting During Demo

| Issue | Fix |
|-------|-----|
| `401 Unauthorized` | Token expired → run refresh or re-login |
| `503 kyc_unavailable` | Set `KYC_PROVIDER=mock` or configure Didit keys |
| `404 sandbox disabled` | Only works when `PAYSPLIT_ENV!=production` |
| Paystack webhook not firing | Check ngrok tunnel / Render URL in Paystack dashboard |
| Transfer stuck "pending" | Recovery scheduler runs every 2 min; check logs |

---

## Cleanup (Optional)
```bash
# Delete demo user data (soft deletes)
curl -X DELETE .../v1/rules/{{RULE_ID}} -H "Authorization: Bearer $TOKEN"
curl -X DELETE .../v1/beneficiaries/{{BEN_ID}} -H "Authorization: Bearer $TOKEN"
# User account remains; wallets persist
```

---

## Recording Tips

- Use `script` or terminal recorder for clean output
- Pre-set environment variables to avoid typing
- Have test card ready: 4084 0840 8408 4081 (any future date, any CVV)
- Show OpenAPI docs at `/docs/openapi.yaml` or Swagger UI if deployed