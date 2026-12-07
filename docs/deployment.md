# PaySplit Deployment Documentation

## Live Deployment

| Property | Value |
|----------|-------|
| **Public API URL** | https://paysplit-fslv.onrender.com |
| **Health Endpoint** | https://paysplit-fslv.onrender.com/health |
| **OpenAPI Spec** | https://paysplit-fslv.onrender.com/openapi.yaml (if served) or `docs/openapi.yaml` |
| **Repository** | https://github.com/joelyakubu269/paysplit |
| **Branch** | `main` |
| **Platform** | Render (Web Service, Docker) |
| **Database** | Neon PostgreSQL |

## Health Check Verification

```bash
curl https://paysplit-fslv.onrender.com/health
# Expected response:
# {"status":"ok"}
# HTTP 200
```

The health endpoint:
- Returns HTTP 200 with `{"status":"ok"}` when database is reachable
- Returns HTTP 503 with `{"error":{"code":"db_unavailable","message":"database unreachable"}}` when database is down
- No authentication required
- Used by Render for liveness/readiness probes

## Render Deployment Configuration

### Service Settings
- **Type**: Web Service
- **Runtime**: Docker
- **Dockerfile Path**: `./Dockerfile`
- **Build Command**: (handled by Dockerfile)
- **Start Command**: (handled by Dockerfile `ENTRYPOINT ["/api"]`)
- **Port**: 8080 (configured via `PORT` environment variable)
- **Health Check Path**: `/health`

### Dockerfile (Multi-stage Build)

```dockerfile
# ---- build ----
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/api ./cmd/api

# ---- runtime ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8080
ENTRYPOINT ["/api"]
```

### Required Environment Variables (Set in Render Dashboard)

| Variable | Required | Example Value |
|----------|----------|---------------|
| `DATABASE_URL` | ✅ Yes | `postgres://user:pass@ep-xxx.us-east-1.aws.neon.tech/db?sslmode=require` |
| `JWT_SECRET` | ✅ Yes | `your-32-char-min-random-string` |
| `PORT` | No (default 8080) | `8080` |
| `PAYSPLIT_ENV` | Yes (production) | `production` |
| `PUBLIC_BASE_URL` | Yes | `https://paysplit-fslv.onrender.com` |
| `KYC_PROVIDER` | No (default didit) | `didit` |
| `KYC_HASH_KEY` | Yes if KYC enabled | `your-32-byte-hmac-key` |
| `DIDIT_API_KEY` | Yes if KYC=didit | `your-didit-key` |
| `DIDIT_BASE_URL` | No | `https://verification.didit.me` |
| `DIDIT_ENV` | No | `sandbox` |
| `DIDIT_WEBHOOK_SECRET` | No | `your-webhook-secret` |
| `DIDIT_CALLBACK_URL` | No | `https://paysplit-fslv.onrender.com/v1/kyc/callback` |
| `PAYSTACK_SECRET_KEY` | Yes | `sk_test_xxx` |
| `PAYSTACK_BASE_URL` | No | `https://api.paystack.co` |
| `PAYSTACK_CALLBACK_URL` | No | `https://paysplit-fslv.onrender.com/v1/payments/callback` |
| `RESEND_API_KEY` | No | `re_xxx` |
| `RESEND_FROM_EMAIL` | No | `PaySplit <no-reply@paysplit.app>` |

**Note**: Never commit actual secrets. Use Render's environment variable dashboard.

### Database Connectivity
- **Provider**: Neon (serverless PostgreSQL)
- **Connection**: `DATABASE_URL` with `sslmode=require`
- **Pool**: `pgxpool` (configured at startup, lazy connection)
- **Migrations**: Run manually via `migrate` CLI before first deploy:
  ```bash
  migrate -path migrations -database "$DATABASE_URL" up
  ```

### Application Startup Flow
1. Docker container starts → runs `/api` binary
2. `config.Load()` validates required env vars
3. `pgxpool.New()` creates connection pool (lazy)
4. Services initialized (auth, wallets, payments, KYC, splits, etc.)
5. HTTP server starts on `:$PORT`
6. Render health checks `/health` → 200 = ready

## Verification Checklist

After deployment, verify:

- [ ] `GET /health` returns `{"status":"ok"}` (HTTP 200)
- [ ] `POST /v1/auth/register` works (returns 201 with tokens)
- [ ] `POST /v1/auth/login` works (returns 200 with tokens)
- [ ] `GET /v1/auth/me` works with Bearer token (returns 200 with user)
- [ ] `GET /v1/wallets` returns collection, savings, clearing wallets
- [ ] `POST /v1/payments/pay-in` returns Paystack authorization_url
- [ ] Paystack webhook URL configured in Paystack dashboard: `https://paysplit-fslv.onrender.com/v1/webhooks/paystack`
- [ ] Didit callback URL configured: `https://paysplit-fslv.onrender.com/v1/kyc/callback`

## Troubleshooting

| Issue | Check |
|-------|-------|
| Health returns 503 | `DATABASE_URL` correct? Neon allows Render IPs? SSL mode? |
| Auth fails | `JWT_SECRET` >= 32 chars? Not a default value? |
| Paystack webhook fails | `PAYSTACK_SECRET_KEY` correct? Webhook URL in Paystack dashboard matches? |
| KYC fails | `DIDIT_API_KEY` valid? `DIDIT_ENV=sandbox`? `KYC_HASH_KEY` set? |
| Email not sent | `RESEND_API_KEY` set? Domain verified in Resend? |

## Rollback Procedure

If a deployment breaks:
1. Render Dashboard → Deploys → Click previous successful deploy → "Rollback"
2. Or: `git revert` bad commit → push → auto-deploy
3. Database migrations are forward-only; ensure down migrations tested before applying up

## Security Notes

- All secrets stored in Render environment variables (not in repo)
- Database uses SSL (`sslmode=require`)
- JWT tokens: HS256, 15min access, 7d refresh (rotated on use)
- Refresh tokens stored as SHA-256 hash only
- Passwords: bcrypt (default cost)
- KYC: BVN/NIN hashed with HMAC-SHA256 (`KYC_HASH_KEY`), never logged
- Webhooks: HMAC-SHA512 (Paystack), X-Signature-V2 (Didit)