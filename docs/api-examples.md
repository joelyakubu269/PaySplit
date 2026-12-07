# PaySplit API - cURL Examples

Base URL: `https://paysplit-fslv.onrender.com` (production) or `http://localhost:8080` (local)

Replace `{{BASE_URL}}` with your target URL.

---

## Health Check

```bash
curl -X GET "{{BASE_URL}}/health"
# Response: {"status":"ok"}
```

---

## Authentication

### Register
```bash
curl -X POST "{{BASE_URL}}/v1/auth/register" \
  -H "Content-Type: application/json" \
  -d '{
    "email": "user@example.com",
    "password": "securepassword123",
    "full_name": "John Doe"
  }'

# Response (201):
# {
#   "user": {
#     "id": "550e8400-e29b-41d4-a716-446655440000",
#     "email": "user@example.com",
#     "full_name": "John Doe",
#     "kyc_status": "unverified",
#     "kyc_tier": 0,
#     "expected_salary_kobo": 0
#   },
#   "tokens": {
#     "access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
#     "refresh_token": "dGhpcyBpcyBhIHJlZnJlc2ggdG9rZW4...",
#     "expires_in": 900
#   }
# }
```

### Login
```bash
curl -X POST "{{BASE_URL}}/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{
    "email": "user@example.com",
    "password": "securepassword123"
  }'

# Response (200): Same structure as register
```

### Refresh Tokens
```bash
curl -X POST "{{BASE_URL}}/v1/auth/refresh" \
  -H "Content-Type: application/json" \
  -d '{
    "refresh_token": "dGhpcyBpcyBhIHJlZnJlc2ggdG9rZW4..."
  }'

# Response (200):
# {
#   "access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
#   "refresh_token": "bmV3LXJlZnJlc2ggdG9rZW4...",
#   "expires_in": 900
# }
```

### Logout
```bash
curl -X POST "{{BASE_URL}}/v1/auth/logout" \
  -H "Content-Type: application/json" \
  -d '{
    "refresh_token": "dGhpcyBpcyBhIHJlZnJlc2ggdG9rZW4..."
  }'

# Response (200): {"status":"logged_out"}
```

### Forgot Password
```bash
curl -X POST "{{BASE_URL}}/v1/auth/forgot-password" \
  -H "Content-Type: application/json" \
  -d '{
    "email": "user@example.com"
  }'

# Response (200): {"status":"if_the_email_exists_a_reset_link_was_sent"}
```

### Reset Password
```bash
curl -X POST "{{BASE_URL}}/v1/auth/reset-password" \
  -H "Content-Type: application/json" \
  -d '{
    "token": "reset-token-from-email",
    "password": "newsecurepassword123"
  }'

# Response (200): {"status":"password_reset"}
```

### Get Current User
```bash
curl -X GET "{{BASE_URL}}/v1/auth/me" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# {
#   "id": "550e8400-e29b-41d4-a716-446655440000",
#   "email": "user@example.com",
#   "full_name": "John Doe",
#   "kyc_status": "verified",
#   "kyc_tier": 1,
#   "expected_salary_kobo": 5000000
# }
```

---

## KYC

### Submit BVN Verification
```bash
curl -X POST "{{BASE_URL}}/v1/kyc/submit" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{
    "id_type": "BVN",
    "id_number": "22222222222",
    "selfie_image": "base64-encoded-selfie",
    "liveness_images": ["base64-frame-1", "base64-frame-2"]
  }'

# Response (200):
# {
#   "id": "550e8400-e29b-41d4-a716-446655440001",
#   "status": "verified",
#   "id_type": "BVN",
#   "id_last4": "2222",
#   "provider": "didit",
#   "provider_ref": "didit-ref-123"
# }
```

### Submit NIN Verification
```bash
curl -X POST "{{BASE_URL}}/v1/kyc/submit" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{
    "id_type": "NIN",
    "id_number": "33333333333"
  }'
```

### Get Verification History
```bash
curl -X GET "{{BASE_URL}}/v1/kyc" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {"id":"...","status":"verified","id_type":"BVN","id_last4":"2222","provider":"didit"},
#   {"id":"...","status":"rejected","id_type":"NIN","id_last4":"3333","provider":"didit"}
# ]
```

---

## Wallets

### List Wallets
```bash
curl -X GET "{{BASE_URL}}/v1/wallets" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {"id":"...","name":"collection","kind":"collection","balance_kobo":0},
#   {"id":"...","name":"Savings","kind":"savings","balance_kobo":2500000},
#   {"id":"...","name":"clearing","kind":"clearing","balance_kobo":0}
# ]
```

### Create Savings Wallet
```bash
curl -X POST "{{BASE_URL}}/v1/wallets" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{"name": "Emergency Fund"}'

# Response (201):
# {"id":"...","name":"Emergency Fund","kind":"savings","balance_kobo":0}
```

### Set Expected Salary
```bash
curl -X PUT "{{BASE_URL}}/v1/wallets/expected-salary" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{"expected_salary_kobo": 5000000}'

# Response (200): {"expected_salary_kobo":5000000}
```

---

## Beneficiaries

### List Beneficiaries
```bash
curl -X GET "{{BASE_URL}}/v1/beneficiaries" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {"id":"...","name":"Mother","bank_code":"058","account_number":"0123456789","account_name":"Jane Doe"}
# ]
```

### Add Beneficiary
```bash
curl -X POST "{{BASE_URL}}/v1/beneficiaries" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{
    "name": "Mother",
    "bank_code": "058",
    "account_number": "0123456789",
    "account_name": "Jane Doe"
  }'

# Response (201):
# {"id":"...","name":"Mother","bank_code":"058","account_number":"0123456789","account_name":"Jane Doe"}
```

### Delete Beneficiary
```bash
curl -X DELETE "{{BASE_URL}}/v1/beneficiaries/{{BENEFICIARY_ID}}" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200): {"status":"deleted"}
```

---

## Split Rules

### List Rules
```bash
curl -X GET "{{BASE_URL}}/v1/rules" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {"id":"...","label":"Monthly savings","rule_type":"percent","amount_kobo":0,"basis_points":2000,"priority":1,"destination_wallet_id":"...","beneficiary_id":null,"active":true},
#   {"id":"...","label":"Rent to landlord","rule_type":"fixed","amount_kobo":1000000,"basis_points":0,"priority":2,"destination_wallet_id":null,"beneficiary_id":"...","active":true}
# ]
```

### Create Percent Rule (to Savings Wallet)
```bash
curl -X POST "{{BASE_URL}}/v1/rules" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{
    "label": "Monthly savings",
    "rule_type": "percent",
    "basis_points": 2000,
    "priority": 1,
    "destination_wallet_id": "{{SAVINGS_WALLET_ID}}"
  }'

# Response (201): Full rule object
```

### Create Fixed Rule (to Beneficiary)
```bash
curl -X POST "{{BASE_URL}}/v1/rules" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{
    "label": "Rent to landlord",
    "rule_type": "fixed",
    "amount_kobo": 1000000,
    "priority": 2,
    "beneficiary_id": "{{BENEFICIARY_ID}}"
  }'
```

### Toggle Rule Active
```bash
curl -X PATCH "{{BASE_URL}}/v1/rules/{{RULE_ID}}/active" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{"active": false}'

# Response (200): {"id":"...","active":false}
```

### Delete Rule
```bash
curl -X DELETE "{{BASE_URL}}/v1/rules/{{RULE_ID}}" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200): {"status":"deleted"}
```

---

## Payments

### Initialize Paystack Payment Link
```bash
curl -X POST "{{BASE_URL}}/v1/payments/pay-in" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{"amount_kobo": 5000000}'

# Response (200):
# {
#   "authorization_url": "https://checkout.paystack.com/abc123",
#   "access_code": "AC_xyz789",
#   "reference": "payin:550e8400-e29b-41d4-a716-446655440000:abc123"
# }
```

### Simulate Pay-in (Sandbox - Dev Only)
```bash
curl -X POST "{{BASE_URL}}/v1/sandbox/pay-in" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}" \
  -d '{"amount_kobo": 5000000}'

# Response (202): {"status":"accepted"}
```

---

## Transactions

### Get Transaction History
```bash
curl -X GET "{{BASE_URL}}/v1/transactions" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {
#     "id": "...",
#     "type": "pay_in",
#     "reference": "payin:...",
#     "note": "salary pay-in",
#     "created_at": "2026-12-07T10:00:00Z",
#     "entries": [
#       {"wallet_id":"00000000-0000-0000-0000-0000000000e1","direction":"debit","amount_kobo":5000000},
#       {"wallet_id":"...","direction":"credit","amount_kobo":5000000}
#     ]
#   }
# ]
```

---

## Notifications

### List Notifications
```bash
curl -X GET "{{BASE_URL}}/v1/notifications" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200):
# [
#   {"id":"...","type":"payout_success","title":"Transfer successful","body":"A beneficiary transfer completed.","read":false,"created_at":"2026-12-07T10:05:00Z"}
# ]
```

### Mark Notification Read
```bash
curl -X POST "{{BASE_URL}}/v1/notifications/{{NOTIFICATION_ID}}/read" \
  -H "Authorization: Bearer {{ACCESS_TOKEN}}"

# Response (200): {"status":"read"}
```

---

## Webhooks (Provider Callbacks)

### Paystack Webhook
```bash
# This is called by Paystack, not manually.
# Requires x-paystack-signature header (HMAC-SHA512 of raw body with PAYSTACK_SECRET_KEY)
curl -X POST "{{BASE_URL}}/v1/webhooks/paystack" \
  -H "Content-Type: application/json" \
  -H "x-paystack-signature: {{HMAC_SHA512_SIGNATURE}}" \
  -d '{
    "event": "charge.success",
    "data": {
      "reference": "{{PAYIN_REFERENCE}}",
      "amount": 5000000
    }
  }'

# Response (200): {"status":"ok"}
```

### Didit KYC Callback
```bash
# Called by Didit with X-Signature-V2 header
curl -X POST "{{BASE_URL}}/v1/kyc/callback" \
  -H "Content-Type: application/json" \
  -H "X-Signature-V2: {{SIGNATURE}}" \
  -d '{
    "provider_ref": "didit-ref-123",
    "verified": true,
    "status": "full_match"
  }'

# Response (200): {"status":"ok"}
```

---

## Complete Flow Example

```bash
#!/bin/bash
# Complete flow: register -> login -> KYC -> wallet -> beneficiary -> rules -> pay-in

BASE_URL="https://paysplit-fslv.onrender.com"
EMAIL="test$(date +%s)@example.com"
PASSWORD="securepassword123"

echo "1. Register..."
REGISTER=$(curl -s -X POST "$BASE_URL/v1/auth/register" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\",\"full_name\":\"Test User\"}")
ACCESS_TOKEN=$(echo "$REGISTER" | jq -r '.tokens.access_token')
REFRESH_TOKEN=$(echo "$REGISTER" | jq -r '.tokens.refresh_token')
echo "Access token: ${ACCESS_TOKEN:0:20}..."

echo "2. Submit KYC (mock provider)..."
# Requires KYC_PROVIDER=mock in server config
curl -s -X POST "$BASE_URL/v1/kyc/submit" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"id_type":"BVN","id_number":"22222222222","selfie_image":"dGVzdA=="}'

echo "3. List wallets..."
curl -s -X GET "$BASE_URL/v1/wallets" \
  -H "Authorization: Bearer $ACCESS_TOKEN" | jq

echo "4. Create savings wallet..."
SAVINGS=$(curl -s -X POST "$BASE_URL/v1/wallets" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"My Savings"}')
SAVINGS_ID=$(echo "$SAVINGS" | jq -r '.id')
echo "Savings wallet: $SAVINGS_ID"

echo "5. Add beneficiary..."
BEN=$(curl -s -X POST "$BASE_URL/v1/beneficiaries" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Test Beneficiary","bank_code":"058","account_number":"0123456789","account_name":"Test User"}')
BEN_ID=$(echo "$BEN" | jq -r '.id')
echo "Beneficiary: $BEN_ID"

echo "6. Create rules..."
curl -s -X POST "$BASE_URL/v1/rules" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d "{\"label\":\"Savings 20%\",\"rule_type\":\"percent\",\"basis_points\":2000,\"priority\":1,\"destination_wallet_id\":\"$SAVINGS_ID\"}"

curl -s -X POST "$BASE_URL/v1/rules" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d "{\"label\":\"Rent 1M\",\"rule_type\":\"fixed\",\"amount_kobo\":1000000,\"priority\":2,\"beneficiary_id\":\"$BEN_ID\"}"

echo "7. Initialize pay-in (5M kobo = ₦50,000)..."
PAYIN=$(curl -s -X POST "$BASE_URL/v1/payments/pay-in" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"amount_kobo":5000000}')
echo "$PAYIN" | jq
AUTH_URL=$(echo "$PAYIN" | jq -r '.authorization_url')
echo "Pay at: $AUTH_URL"

echo "8. After payment, webhook triggers split automatically."
echo "   Check transactions: curl -H \"Authorization: Bearer $ACCESS_TOKEN\" $BASE_URL/v1/transactions"
```