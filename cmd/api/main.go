package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/audit"
	"github.com/joelyakubu269/paysplit/internal/auth"
	"github.com/joelyakubu269/paysplit/internal/beneficiaries"
	"github.com/joelyakubu269/paysplit/internal/config"
	"github.com/joelyakubu269/paysplit/internal/email"
	"github.com/joelyakubu269/paysplit/internal/kyc"
	"github.com/joelyakubu269/paysplit/internal/ledger"
	"github.com/joelyakubu269/paysplit/internal/middleware"
	"github.com/joelyakubu269/paysplit/internal/notify"
	"github.com/joelyakubu269/paysplit/internal/payments"
	"github.com/joelyakubu269/paysplit/internal/respond"
	"github.com/joelyakubu269/paysplit/internal/splits"
	"github.com/joelyakubu269/paysplit/internal/wallets"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// pgxpool connects lazily, so /health is what proves the database is reachable.
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// ---- services ----
	aud := audit.New()
	notifier := notify.New()
	ledgerSvc := ledger.New()
	walletSvc := wallets.New(pool, ledgerSvc)
	authSvc := auth.New(pool, cfg.JWTSecret, 15*time.Minute, 7*24*time.Hour, aud)
	mailer := email.New(cfg.ResendAPIKey, cfg.ResendFromEmail)

	paystack := payments.NewClient(cfg.PaystackBaseURL, cfg.PaystackSecretKey)
	paySvc := payments.New(pool, paystack)

	var verifier kyc.Verifier
	switch {
	case cfg.KYCProvider == "mock":
		verifier = kyc.NewMockVerifier(kyc.StatusVerified)
	case cfg.KYCProvider == "didit" && cfg.DiditAPIKey != "":
		verifier = kyc.NewDidit(cfg.DiditBaseURL, cfg.DiditAPIKey, cfg.DiditWebhookKey, strings.EqualFold(cfg.DiditEnv, "sandbox"))
	}
	kycSvc := kyc.New(pool, verifier, cfg.KYCWebhookKey, aud, notifier)

	splitSvc := splits.New(pool, ledgerSvc, paySvc, aud, notifier)
	beneficiarySvc := beneficiaries.New(pool, aud)

	// ---- wiring ----
	authSvc.SetOnRegister(walletSvc.EnsureUserWallets)
	authSvc.SetEmailer(mailer.Send)

	paySvc.SetEmailLookup(func(ctx context.Context, userID uuid.UUID) (string, error) {
		u, err := authSvc.GetUser(ctx, userID)
		return u.Email, err
	})
	paySvc.SetOnPayIn(splitSvc.HandlePayIn)
	paySvc.SetOnTransfer(splitSvc.HandleTransfer)
	paySvc.SetProduction(cfg.IsProduction())

	base := cfg.PublicBaseURL
	if base == "" {
		base = "http://localhost:" + cfg.Port
	}
	kycSvc.SetCallbackURL(firstNonEmpty(cfg.DiditCallbackURL, base+"/v1/kyc/callback"))
	paySvc.SetPayInCallbackURL(firstNonEmpty(cfg.PaystackCallbackURL, base+"/v1/payments/callback"))

	// Recovery scheduler (ADR-005).
	scheduler := splits.NewScheduler(splitSvc, log, 2*time.Minute)
	scheduler.Start(ctx)
	defer scheduler.Stop()

	// ---- routes ----
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", healthHandler(pool, log))

	// Public auth.
	mux.HandleFunc("POST /v1/auth/register", authSvc.Register)
	mux.HandleFunc("POST /v1/auth/login", authSvc.Login)
	mux.HandleFunc("POST /v1/auth/refresh", authSvc.Refresh)
	mux.HandleFunc("POST /v1/auth/logout", authSvc.Logout)
	mux.HandleFunc("POST /v1/auth/forgot-password", authSvc.ForgotPassword)
	mux.HandleFunc("POST /v1/auth/reset-password", authSvc.ResetPassword)

	// Provider webhooks (no JWT, signature-verified).
	mux.HandleFunc("POST /v1/webhooks/paystack", paySvc.Webhook)
	mux.HandleFunc("POST /v1/kyc/callback", kycSvc.Callback)

	// Protected routes.
	auth := authSvc.Authenticate
	mux.Handle("GET /v1/auth/me", auth(http.HandlerFunc(authSvc.Me)))
	mux.Handle("GET /v1/notifications", auth(http.HandlerFunc(notify.ListHandler(pool))))
	mux.Handle("POST /v1/notifications/{id}/read", auth(http.HandlerFunc(notify.ReadHandler(pool))))
	mux.Handle("GET /v1/transactions", auth(http.HandlerFunc(ledger.HistoryHandler(pool))))

	mux.Handle("GET /v1/wallets", auth(http.HandlerFunc(walletSvc.ListWallets)))
	mux.Handle("POST /v1/wallets", auth(http.HandlerFunc(walletSvc.CreateSavingsWallet)))
	mux.Handle("PUT /v1/wallets/expected-salary", auth(http.HandlerFunc(walletSvc.SetExpectedSalaryHandler)))

	mux.Handle("GET /v1/beneficiaries", auth(http.HandlerFunc(beneficiarySvc.ListHandler)))
	mux.Handle("POST /v1/beneficiaries", auth(http.HandlerFunc(beneficiarySvc.CreateHandler)))
	mux.Handle("DELETE /v1/beneficiaries/{id}", auth(http.HandlerFunc(beneficiarySvc.DeleteHandler)))

	mux.Handle("GET /v1/rules", auth(http.HandlerFunc(splitSvc.ListRulesHandler)))
	mux.Handle("POST /v1/rules", auth(http.HandlerFunc(splitSvc.CreateRuleHandler)))
	mux.Handle("DELETE /v1/rules/{id}", auth(http.HandlerFunc(splitSvc.DeleteRuleHandler)))
	mux.Handle("PATCH /v1/rules/{id}/active", auth(http.HandlerFunc(splitSvc.SetActiveHandler)))

	mux.Handle("POST /v1/kyc/submit", auth(http.HandlerFunc(kycSvc.Submit)))
	mux.Handle("GET /v1/kyc", auth(http.HandlerFunc(kycSvc.List)))

	mux.Handle("POST /v1/payments/pay-in", auth(http.HandlerFunc(paySvc.PayIn)))
	mux.Handle("POST /v1/sandbox/pay-in", auth(http.HandlerFunc(paySvc.SandboxPayIn)))

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		// Outermost first: the request ID exists before recovery and logging need it.
		Handler:           middleware.Chain(mux, middleware.RequestID, middleware.Recover(log), middleware.Logging(log)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func healthHandler(pool *pgxpool.Pool, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(pingCtx); err != nil {
			log.Error("health check failed",
				"request_id", middleware.RequestIDFrom(r.Context()),
				"error", err,
			)
			respond.Error(w, http.StatusServiceUnavailable, "db_unavailable", "database unreachable")
			return
		}
		respond.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
