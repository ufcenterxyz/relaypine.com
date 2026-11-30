package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/api"
	"relaypine.com/gateway/internal/objectstore"
	"relaypine.com/gateway/internal/pricing"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func main() {
	if len(os.Args) > 1 && os.Args[1] == "deepseek" {
		os.Exit(deepseekCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	private := os.Getenv("ALLOW_PRIVATE_UPSTREAMS") == "true"
	production := os.Getenv("APP_ENV") == "production"
	appURL, adminAppURL, err := api.ValidateAppURLs(env("APP_URL", "http://localhost:4810"), env("ADMIN_APP_URL", "http://admin.localhost:4810"), production)
	if err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
	if production && private {
		slog.Error("Production requires private upstreams disabled")
		os.Exit(1)
	}
	trustedProxies, err := api.ParseProxyCIDRs(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		slog.Error("TRUSTED_PROXY_CIDRS must contain explicit proxy networks")
		os.Exit(1)
	}
	cloudflareProxies, err := api.ParseProxyCIDRs(os.Getenv("CLOUDFLARE_PROXY_CIDRS"))
	if err != nil {
		slog.Error("CLOUDFLARE_PROXY_CIDRS must contain explicit Cloudflare networks")
		os.Exit(1)
	}
	adminEmail := store.NormalizeEmail(os.Getenv("SUPERADMIN_EMAIL"))
	if !store.ValidEmail(adminEmail) {
		slog.Error("SUPERADMIN_EMAIL must be a valid email address")
		os.Exit(1)
	}
	if os.Getenv("MYSQL_DSN") == "" || os.Getenv("MASTER_KEY") == "" {
		slog.Error("MYSQL_DSN and MASTER_KEY are required")
		os.Exit(1)
	}
	capture := env("REQUEST_BODY_CAPTURE", "true")
	if capture != "true" && capture != "false" {
		slog.Error("REQUEST_BODY_CAPTURE must be true or false")
		os.Exit(1)
	}
	// Unset keeps bodies indefinitely. Earlier releases read 0 as "stop
	// recording and delete stored bodies", so 0 is refused rather than
	// silently changing meaning.
	retentionDays := 0
	if value := os.Getenv("REQUEST_BODY_RETENTION_DAYS"); value != "" {
		if retentionDays, err = strconv.Atoi(value); err != nil || retentionDays < 1 || retentionDays > 3650 {
			slog.Error("REQUEST_BODY_RETENTION_DAYS must be unset to keep bodies indefinitely, or a whole number of days from 1 to 3650; set REQUEST_BODY_CAPTURE=false to stop recording")
			os.Exit(1)
		}
	}
	objects, err := payloadObjects()
	if err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
	db, err := store.Open(ctx, os.Getenv("MYSQL_DSN"), os.Getenv("MASTER_KEY"), store.Config{SuperAdminEmail: adminEmail, PayloadCapture: capture == "true", PayloadRetention: time.Duration(retentionDays) * 24 * time.Hour, PayloadObjects: objects})
	if err != nil {
		slog.Error("Database initialization failed")
		os.Exit(1)
	}
	defer db.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: env("REDIS_ADDR", "127.0.0.1:4813"), Password: os.Getenv("REDIS_PASSWORD")})
	defer redisClient.Close()
	if redisClient.Ping(ctx).Err() != nil {
		slog.Error("Redis unavailable")
		os.Exit(1)
	}
	if _, err = db.EnsureSuperAdmin(ctx, env("BOOTSTRAP_NAME", "RelayPine Administrator")); err != nil {
		slog.Error("Super administrator initialization failed")
		os.Exit(1)
	}
	var sender api.CodeSender
	if os.Getenv("MAILGUN_API_KEY") != "" || os.Getenv("MAILGUN_DOMAIN") != "" || os.Getenv("MAILGUN_FROM") != "" {
		mailer, mailErr := api.NewMailgunSender(os.Getenv("MAILGUN_API_KEY"), os.Getenv("MAILGUN_DOMAIN"), os.Getenv("MAILGUN_FROM"), os.Getenv("MAILGUN_API_BASE"))
		if mailErr != nil {
			slog.Warn("Email delivery configuration is incomplete or invalid")
		} else {
			sender = mailer
		}
	} else {
		slog.Warn("Email delivery is not configured; code requests will be unavailable")
	}
	masterKey, _ := base64.StdEncoding.DecodeString(os.Getenv("MASTER_KEY"))
	emailAuth, err := api.NewEmailAuth(redisClient, sender, masterKey)
	if err != nil {
		slog.Error("Email authentication initialization failed")
		os.Exit(1)
	}
	gateway := relay.New(db, redisClient, private, capture == "true")
	// End-user IDs sent to DeepSeek are keyed from MASTER_KEY, which Open
	// verified to be 32 bytes, so tenants never share DeepSeek's prompt cache.
	gateway.SetIdentityKey(deepseekIdentityKey(masterKey))
	gateway.SetOffPeakState(db.DeepSeekOffPeakState)
	app := &api.Server{EmailAuth: emailAuth, Store: db, Redis: redisClient, Relay: gateway, AppURL: appURL, AdminAppURL: adminAppURL, AllowPrivate: private, TrustedProxyCIDRs: trustedProxies, CloudflareProxyCIDRs: cloudflareProxies}
	server := &http.Server{Addr: env("GATEWAY_ADDR", "127.0.0.1:4811"), Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
	go func() {
		ticker := time.NewTicker(store.RecoverEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				work, cancel := context.WithTimeout(ctx, store.RecoverTimeout)
				if e := db.Recover(work); e != nil {
					slog.Warn("Request recovery will retry")
				}
				cancel()
			}
		}
	}()
	// Body upkeep can take minutes while a backlog moves to object storage, so
	// it never delays request recovery.
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				work, cancel := context.WithTimeout(ctx, 2*time.Minute)
				if e := db.MaintainPayloads(work); e != nil {
					slog.Warn("Request body upkeep will retry", "error", e)
				}
				cancel()
			}
		}
	}()
	// DeepSeek states its off-peak schedule on its price page, which is checked
	// against the stored off-peak prices; a verified difference suspends
	// off-peak pricing (every DeepSeek request then settles at peak) until a
	// matching page lifts it. A page that cannot be read leaves the last
	// verdict in place.
	go deepSeekOffPeakChecks(ctx, func(work context.Context) (bool, error) {
		return pricing.RunDeepSeekOffPeakCheck(work, db, nil)
	}, time.After)
	go func() {
		slog.Info("RelayPine gateway ready", "address", server.Addr, "access", "email-otp")
		if e := server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			slog.Error("HTTP listener failed")
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if server.Shutdown(shutdown) != nil {
		_ = server.Close()
	}
	// Requests the close cut settle and return their concurrency slots.
	settle, cancelSettle := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSettle()
	if gateway.Drain(settle) != nil {
		slog.Warn("Some requests had not settled when the gateway stopped")
	}
	// Finish uploading bodies of the last requests; within the pod's grace period.
	drain, cancelDrain := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelDrain()
	db.DrainPayloads(drain)
}

// payloadObjects configures optional object storage for request bodies. All
// OBJECT_STORAGE_* settings are required together; none keeps bodies in MySQL.
func payloadObjects() (store.ObjectStore, error) {
	cfg := objectstore.Config{Endpoint: os.Getenv("OBJECT_STORAGE_ENDPOINT"), Region: os.Getenv("OBJECT_STORAGE_REGION"), Bucket: os.Getenv("OBJECT_STORAGE_BUCKET"), AccessKeyID: os.Getenv("OBJECT_STORAGE_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("OBJECT_STORAGE_SECRET_ACCESS_KEY")}
	style := env("OBJECT_STORAGE_PATH_STYLE", "false")
	if cfg.Endpoint == "" && cfg.Region == "" && cfg.Bucket == "" && cfg.AccessKeyID == "" && cfg.SecretAccessKey == "" {
		slog.Info("Request bodies are stored in MySQL")
		return nil, nil
	}
	if style != "true" && style != "false" {
		return nil, errors.New("OBJECT_STORAGE_PATH_STYLE must be true or false")
	}
	cfg.PathStyle = style == "true"
	client, err := objectstore.New(cfg)
	if err != nil {
		return nil, errors.New("OBJECT_STORAGE_* settings are incomplete or invalid: " + err.Error())
	}
	slog.Info("Request bodies are stored in object storage", "bucket", client.Bucket())
	return client, nil
}

// DeepSeek's off-peak check runs offPeakFirst after the gateway starts and
// offPeakEvery after each verdict it stores. After a page it could not read or
// a verdict it could not store, it runs again after offPeakRetry, then after
// twice as long each time, up to offPeakEvery.
const (
	offPeakFirst = 2 * time.Minute
	offPeakEvery = 6 * time.Hour
	offPeakRetry = 10 * time.Minute
)

// deepSeekOffPeakChecks runs DeepSeek's off-peak check, each run within a
// minute, until ctx ends. check reports whether it stored a verdict; wait
// returns a channel that fires after a delay (time.After).
func deepSeekOffPeakChecks(ctx context.Context, check func(context.Context) (bool, error), wait func(time.Duration) <-chan time.Time) {
	delay, retry := offPeakFirst, offPeakRetry
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait(delay):
		}
		work, cancel := context.WithTimeout(ctx, time.Minute)
		stored, err := check(work)
		cancel()
		if stored {
			delay, retry = offPeakEvery, offPeakRetry
		} else {
			delay, retry = retry, min(2*retry, offPeakEvery)
		}
		if err != nil {
			slog.Warn("DeepSeek off-peak check will retry", "error", err, "retry_in", delay)
		}
	}
}

// deepseekIdentityKey derives the key of the end-user IDs sent to DeepSeek.
func deepseekIdentityKey(masterKey []byte) []byte {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("relaypine/deepseek-user-id/v1"))
	return mac.Sum(nil)
}

const deepseekUsage = `usage: gateway deepseek status
       gateway deepseek disable [--apply] [--include-legacy]
       gateway deepseek enable --ids ID[,ID...] [--apply]`

// deepseekCommand runs an operator command on DeepSeek's routing with only
// MYSQL_DSN: a read-only status report, or the kill switch, which disables
// DeepSeek endpoints and their keys (legacy endpoints at DeepSeek's host too
// with --include-legacy) and re-enables exactly the listed ones. Without
// --apply, disable and enable change nothing and report what they would
// change. It prints one JSON document and returns the exit code: 0, 1 on a
// failure, 2 on a usage error.
func deepseekCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, deepseekUsage)
		return 2
	}
	flags := flag.NewFlagSet("gateway deepseek "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	apply := flags.Bool("apply", false, "change the routes instead of reporting what would change")
	legacy := flags.Bool("include-legacy", false, "also disable OpenAI- and Anthropic-provider endpoints at DeepSeek's host")
	ids := flags.String("ids", "", "comma-separated endpoint and credential IDs to enable")
	known := map[string][]string{"status": {}, "disable": {"apply", "include-legacy"}, "enable": {"ids", "apply"}}
	allowed, ok := known[args[0]]
	if !ok {
		fmt.Fprintln(stderr, deepseekUsage)
		return 2
	}
	if err := flags.Parse(args[1:]); err != nil {
		fmt.Fprintln(stderr, deepseekUsage)
		return 2
	}
	misused := flags.NArg() > 0
	flags.Visit(func(f *flag.Flag) {
		misused = misused || !slices.Contains(allowed, f.Name)
	})
	if args[0] == "enable" && strings.TrimSpace(*ids) == "" {
		misused = true
	}
	if misused {
		fmt.Fprintln(stderr, deepseekUsage)
		return 2
	}
	report := func(v any, err error) int {
		if err != nil {
			_ = json.NewEncoder(stdout).Encode(map[string]string{"error": err.Error()})
			return 1
		}
		out := json.NewEncoder(stdout)
		out.SetIndent("", "  ")
		if err = out.Encode(v); err != nil {
			return 1
		}
		return 0
	}
	dsn := os.Getenv("MYSQL_DSN")
	if dsn == "" {
		return report(nil, errors.New("MYSQL_DSN is required"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := store.OpenOps(ctx, dsn)
	if err != nil {
		// The driver's error may name the database address; it is not printed.
		return report(nil, errors.New("the database could not be reached"))
	}
	defer db.Close()
	switch args[0] {
	case "status":
		return report(db.DeepSeekStatus(ctx))
	case "disable":
		return report(db.DisableDeepSeekEndpoints(ctx, *apply, *legacy))
	default:
		return report(db.EnableDeepSeekRoutes(ctx, strings.Split(*ids, ","), *apply))
	}
}
