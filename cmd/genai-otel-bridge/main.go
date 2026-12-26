// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	awsddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	corev1client "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/rknightion/genai-otel-bridge/internal/app"
	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	cpcm "github.com/rknightion/genai-otel-bridge/internal/checkpoint/configmap"
	cpddb "github.com/rknightion/genai-otel-bridge/internal/checkpoint/dynamodb"
	cpfile "github.com/rknightion/genai-otel-bridge/internal/checkpoint/file"
	"github.com/rknightion/genai-otel-bridge/internal/cleanup"
	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	ddbcoord "github.com/rknightion/genai-otel-bridge/internal/coordinate/dynamodb"
	leasecoord "github.com/rknightion/genai-otel-bridge/internal/coordinate/lease"
	"github.com/rknightion/genai-otel-bridge/internal/emit/otlp"
	"github.com/rknightion/genai-otel-bridge/internal/logging"
	"github.com/rknightion/genai-otel-bridge/internal/schedule"
	"github.com/rknightion/genai-otel-bridge/internal/selfobs"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
	"github.com/rknightion/genai-otel-bridge/internal/version"
)

// App-created HA state objects. These names are fixed (single-instance chart, see
// deploy/helm/templates/_helpers.tpl) and must match the chart RBAC resourceNames. Defined here as
// the single source of truth shared by buildHA (which creates them) and the -cleanup path (which
// deletes them on uninstall).
const (
	leaseName        = "genai-otel-bridge-leader"
	checkpointCMName = "genai-otel-bridge-checkpoints"
)

// tenantSecretsRoot is the directory each tenant's secret files are read from in the tenant shape:
// <root>/<tenant id>/<file>, the files a tenant's token_file and value_file name (design §2). The chart
// mounts each tenant's Secret there. A constant, not a config key; a legacy install never reads it.
const tenantSecretsRoot = "/var/run/secrets/genai-otel-bridge/tenants" //nolint:gosec // G101: directory mount path, not a credential.

func main() {
	if len(os.Args) > 1 && os.Args[1] == "config" {
		os.Exit(runConfig(os.Args[2:], os.Stdout, os.Stderr))
	}
	cfgPath := flag.String("config", defaultConfigPath, "config file (see also: config --help)")
	healthAddr := flag.String("health-addr", ":8080", "health endpoint addr")
	ns := flag.String("namespace", os.Getenv("POD_NAMESPACE"), "k8s namespace for lease/configmap")
	identity := flag.String("identity", os.Getenv("POD_NAME"), "leader-election identity")
	memLimit := flag.Int64("container-mem-bytes", 0, "container memory limit for GOMEMLIMIT")
	cpFile := flag.String("checkpoint-file", "/var/lib/genai-otel-bridge/checkpoints.yaml", "path for the file checkpoint store (only used when ha.checkpoint=file)")
	cleanupMode := flag.Bool("cleanup", false, "delete the app-created lease + checkpoint ConfigMap, then exit (the chart's post-delete uninstall hook)")
	cleanupRetainCheckpoint := flag.Bool("cleanup-retain-checkpoint", false, "with -cleanup: keep the checkpoint ConfigMap and the lease (its transition count is the epoch fence) so a reinstall resumes the watermark")
	validateConfigMode := flag.Bool("validate-config", false, "load, validate and construct (as startup does, no network) the -config file (placeholdering unset ${ENV} refs so secrets aren't needed), print the result, and exit 0/1; does not check the inline GENAI_OTEL_BRIDGE_CONFIG form")
	healthCheckMode := flag.Bool("healthcheck", false, "probe the local /healthz derived from -health-addr (a 0.0.0.0/[::] bind, or a bare port, is dialed via 127.0.0.1) and exit 0/1 (ECS container health check; distroless has no shell for curl)")
	versionMode := flag.Bool("version", false, "print the build version and exit")
	flag.CommandLine.Usage = func() {
		out := flag.CommandLine.Output()
		_, _ = fmt.Fprintln(out, "Usage: genai-otel-bridge [flags]")
		flag.PrintDefaults()
		_, _ = fmt.Fprint(out, "\n", configUsage)
	}
	flag.Parse()
	if flag.NArg() > 0 {
		_, _ = fmt.Fprintf(flag.CommandLine.Output(), "unexpected positional argument %q\n", flag.Arg(0))
		flag.CommandLine.Usage()
		os.Exit(2)
	}

	// [#91] Version path: print the ldflags-stamped build version and exit. Importing internal/version
	// (here + in the self-obs resource wiring below) is also what makes the `-X .../version.Version=…`
	// stamp actually LINK into the binary — without a real import the linker drops it and it stays "dev".
	if *versionMode {
		fmt.Println(version.String()) //nolint:forbidigo // CLI -version writes to stdout.
		return
	}

	// Config-validation path: load + schema/semantic-check the -config file and exit. No wiring, no
	// secrets required (unset ${ENV} refs get placeholders). For pre-deploy / CI overlay validation.
	if *validateConfigMode {
		os.Exit(runValidateConfig(*cfgPath, os.Stdout, os.Stderr))
	}

	// Uninstall cleanup path (chart post-delete hook). Self-contained: build a client and delete the
	// runtime-created HA objects helm can't track, then exit — no config/emit/coordinator wiring.
	if *cleanupMode {
		runCleanup(*ns, *cleanupRetainCheckpoint)
		return
	}

	// Health-check probe path (ECS container health check). Pure HTTP probe of the local /healthz +
	// exit 0/1 — no config/wiring. distroless has no shell, so ECS runs the binary itself.
	if *healthCheckMode {
		// Not an SSRF risk: the probe target derives from the operator's own -health-addr flag and is
		// rewritten to loopback (127.0.0.1) by localHealthURL — no untrusted input, no trust boundary
		// crossed. Real outbound traffic (vendor/OTLP) goes through httpx's SSRF egress guard, not this
		// path. (Snyk tooling/.snyk suppressions were dropped from the fleet 2026-07-03 — this is a
		// design-level rationale, not a scanner suppression.)
		os.Exit(healthCheckCode(localHealthURL(*healthAddr)))
	}

	// ECS identity fallback: with no -identity/$POD_NAME (ECS has no downward API for the task id), read
	// the Task ARN from the task-metadata endpoint. Must run before *identity is consumed below (logger
	// correlation, self-obs instance, buildHA lock identity). An explicit -identity/env still wins.
	if *identity == "" {
		if id := resolveECSIdentity(os.Getenv("ECS_CONTAINER_METADATA_URI_V4")); id != "" {
			*identity = id
		}
	}

	selfobs.SetMemoryLimit(0.9, *memLimit)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Config delivery: a file at -config, OR (ECS/Fargate, no file mount) the GENAI_OTEL_BRIDGE_CONFIG
	// env var, parsed in-memory (no temp file, so a read-only root filesystem is fine). Either path
	// resolves ${ENV}/file: secret refs at load.
	var cfg *config.Config
	var diagnostics app.ConfigDiagnostics
	var err error
	if inline := os.Getenv("GENAI_OTEL_BRIDGE_CONFIG"); inline != "" {
		cfg, diagnostics, err = app.LoadConfigBytes([]byte(inline))
	} else {
		cfg, diagnostics, err = app.LoadConfig(*cfgPath)
	}
	if err != nil {
		fatal("load config", err)
	}

	// [final-review] All-leader double-emit guard (defence-in-depth with the chart-render guard):
	// ha.coordinator=none disables leader election, so with >1 replica EVERY pod polls + emits the same
	// series (3× source load, duplicate-timestamp churn). The replica count isn't config — the chart
	// injects it via GENAI_OTEL_BRIDGE_REPLICAS. Unset/unparseable ⇒ skip (a raw run without the env can't know it).
	if cfg.HA.Coordinator == "none" {
		if n, perr := strconv.Atoi(os.Getenv("GENAI_OTEL_BRIDGE_REPLICAS")); perr == nil && n > 1 {
			fatal("config", fmt.Errorf("ha.coordinator=none with replicas=%d: all replicas would be leaders and double-emit — use ha.coordinator=lease for multi-replica HA, or replicas: 1", n))
		}
	}

	// Use the same redaction and schema names as config validate for startup errors.
	fatalRedacted := func(msg string, err error) { fatal(msg, diagnostics.Report(err)) }

	// Operational logs → STDOUT (logfmt by default), scraped by the k8s-monitoring collector → Loki;
	// NOT pushed via OTLP. Set as the process default so every slog call downstream is structured.
	logHandler, err := logging.NewHandler(cfg.Log.Format, cfg.Log.Level, os.Stdout)
	if err != nil {
		fatalRedacted("log handler", err)
	}
	logger := slog.New(logHandler)
	if *identity != "" {
		logger = logger.With("instance", *identity) // correlate stdout logs with the per-replica metric identity
	}
	slog.SetDefault(logger)

	// Validate, then resolve the config into the plan the summary, the liveness threshold and assembly
	// read (app.Prepare). An invalid config stops here, before the summary and before any exporter
	// exists. newSelfProvider keeps its own ValidateConfig call (a second run is harmless).
	plan, err := app.Prepare(cfg)
	if err != nil {
		fatalRedacted("config", err)
	}

	// Config-loaded summary: a one-line "what am I running" signal at startup (Info, so it shows at the
	// default level). Endpoint HOST only — never the token/instance_id (separate credential fields, not in
	// the URL). Gives operators a positive confirmation the process came up with the expected config.
	telemetryHost := cfg.Emit.Telemetry.OTLP.Endpoint
	if u, perr := url.Parse(cfg.Emit.Telemetry.OTLP.Endpoint); perr == nil && u.Host != "" {
		telemetryHost = u.Host
	}
	enabledLoops := 0
	for _, row := range plan.Rows {
		for _, lp := range row.Source.Loops {
			if lp.Enabled {
				enabledLoops++
			}
		}
	}
	slog.Info("config loaded",
		"version", version.String(), // [#91] which build is this pod running — observable in logs, not just the image tag
		"sources_enabled", len(plan.Rows), "loops_enabled", enabledLoops,
		"telemetry_endpoint", telemetryHost, "self_endpoint", cfg.Emit.Self != nil,
		"profiling", cfg.Selfobs.Profiling.Enabled, "tracing", cfg.Selfobs.Tracing.Enabled,
		"log_level", cfg.Log.Level)

	// Self-observability provider (distinct identity, H4). Falls back to the telemetry endpoint in the
	// legacy shape only (selfOTLP).
	// NOTE [CP-M7]: newSelfProvider runs app.ValidateConfig (the cleartext-credential gate) BEFORE it
	// builds the exporter, because the self instruments hold values at once and a PeriodicReader could
	// export them with credentials before app.Prepare validates. Keep any other emit-bearing wiring behind
	// that gate too.
	selfEP, _, err := selfOTLP(cfg)
	if err != nil {
		fatalRedacted("selfobs", err)
	}
	mp, mpShutdown, err := newSelfProvider(ctx, cfg, *identity)
	if err != nil {
		fatalRedacted("selfobs", err)
	}
	metrics, err := selfobs.NewMetrics(mp)
	if err != nil {
		fatalRedacted("selfobs metrics", err)
	}

	// Opt-in self-profiling (default-off). Started before the coordinator so it runs on leader AND
	// standby — it observes the process, not the data plane. Failure to start is fatal: an operator
	// who enabled profiling must not run silently un-profiled (operationally honest).
	profStop, err := selfobs.StartProfiling(selfobs.ProfilingConfig{
		Enabled:               cfg.Selfobs.Profiling.Enabled,
		Mode:                  cfg.Selfobs.Profiling.Mode,
		PullAddr:              cfg.Selfobs.Profiling.Pull.Addr,
		PushEndpoint:          cfg.Selfobs.Profiling.Push.Endpoint,
		PushInstanceID:        cfg.Selfobs.Profiling.Push.InstanceID,
		PushToken:             cfg.Selfobs.Profiling.Push.Token,
		ServiceNamespace:      cfg.Identity.ServiceNamespace + config.SelfNamespaceSuffix, // [H4] distinct self identity
		DeploymentEnvironment: cfg.Identity.DeploymentEnvironment,
		Instance:              *identity, // POD_NAME — per-replica
	})
	if err != nil {
		fatalRedacted("selfobs profiling", err)
	}

	// Opt-in self-APM tracing (default-off). Like profiling it observes our OWN pipeline, not the data
	// plane; built before the coordinator so spans cover leader work. Traces ride the SAME self endpoint
	// (selfEP) as self-metrics → the same gateway into Tempo (no separate channel). Installed as the OTel
	// GLOBAL provider so schedule's spans light up; disabled ⇒ the global stays the no-op tracer. Start
	// failure is fatal (operationally honest: an operator who enabled tracing must not run silently un-traced).
	tpShutdown := func(context.Context) error { return nil } // no-op unless tracing is enabled
	if cfg.Selfobs.Tracing.Enabled {
		tp, shutdown, err := selfobs.NewTracerProvider(ctx, selfobs.TracingConfig{
			Endpoint: selfEP.Endpoint, InstanceID: selfEP.InstanceID, Token: selfEP.Token,
			ServiceNamespace: cfg.Identity.ServiceNamespace + config.SelfNamespaceSuffix, Environment: cfg.Identity.DeploymentEnvironment,
			Instance: *identity,        // POD_NAME — per-replica
			Version:  version.String(), // [#91] service.version on the self trace resource
		})
		if err != nil {
			fatalRedacted("selfobs tracing", err)
		}
		otel.SetTracerProvider(tp)
		tpShutdown = shutdown
	}

	cp, coord := buildHA(ctx, cfg, *ns, *identity, *cpFile)

	// [CP-C5] /healthz liveness threshold = the worst LEGITIMATE gap between two tick-ATTEMPT beats, so a
	// leader blocked in an intended emit-retry/backpressure, or a degraded loop on its slow backoff, is
	// NOT killed — but a genuinely wedged scheduler (no beat at all) IS. See livenessThreshold.
	health := selfobs.NewHealth(livenessThreshold(plan))
	// Each pipeline's emitter, its request observers and the partial-reject warning (rate-limited per
	// plane, #80), and its source hooks including the upstream-request observer, are built inside
	// app.BuildFromPlan from these two factories, one pipeline per plan row. The telemetry factory's With
	// copies share every instrument with metrics.
	ef := app.OTLPEmitterFactory(cfg.Queue.MaxBatchBytes, otlp.DefaultRetryPolicy(), logging.NewLimiter(time.Minute))
	tf := func(tenant, pipeline string) app.PipelineTelemetry { return metrics.With(tenant, pipeline) }
	// A tenant-shape row's secret files are read under tenantSecretsRoot; a tenant whose secret cannot be
	// read, or that shares an API key with another target, is left unbuilt and reported on tenant_blocked
	// (a legacy plan names no secret file and has no tenant, so neither is ever used for it).
	a, err := app.BuildFromPlan(ctx, cfg, plan, cp, coord, ef, tf, app.Options{
		Diagnostics:     diagnostics,
		Secrets:         tenancy.DirSecretReader(tenantSecretsRoot),
		OnTenantBlocked: metrics.TenantBlocked,
	})
	if err != nil {
		fatalRedacted("build", err)
	}
	if err := a.Run(ctx, health.Handler(), *healthAddr, health.MarkReady, health.Beat, func(leader bool) {
		health.SetLeader(leader)
		metrics.SetLeader(leader)
	}); err != nil && ctx.Err() == nil {
		fatal("run", app.RedactConfigError(cfg, err))
	}
	gracefulShutdown(stop, mpShutdown, tpShutdown, profStop)
	slog.Info("genai-otel-bridge stopped")
}

// shutdownStepTimeout bounds each deferred-shutdown step. [#129] Budgeted well under the orchestrator
// grace period (terminationGracePeriodSeconds, ~300s) so all steps run even if one hangs. A package var
// so tests can shrink it.
var shutdownStepTimeout = 5 * time.Second

// gracefulShutdown runs the process's shutdown funcs in flush-FIRST order, each under its own deadline.
// [#129] Three fixes to the old LIFO `defer …(context.Background())` scheme:
//  1. Signal disposition is reset FIRST (stop()), so a SECOND SIGTERM/SIGINT arriving during a hung
//     shutdown takes the default kill action instead of being delivered to a channel nobody reads —
//     previously the reset was the last-registered defer, so it ran only after everything else.
//  2. The self-metrics flush (mpShutdown) runs BEFORE the pprof drain (profStop), so a hung pprof
//     server drain (an in-flight /debug/pprof/profile?seconds=N pull) can't block the final flush —
//     previously profStop, registered later, ran first under LIFO.
//  3. Every step is deadline-bounded, so no single stop can block process exit until SIGKILL.
func gracefulShutdown(stop func(), mpShutdown, tpShutdown, profStop func(context.Context) error) {
	stop()
	shutdownStep("selfobs metrics flush", mpShutdown)
	shutdownStep("selfobs tracing", tpShutdown)
	shutdownStep("selfobs profiling", profStop)
}

func shutdownStep(what string, fn func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownStepTimeout)
	defer cancel()
	if err := fn(ctx); err != nil {
		slog.Warn("shutdown step did not complete cleanly", "step", what, "err", err)
	}
}

// buildHA constructs the checkpoint store + coordinator from cfg.HA. This is the ONLY place that knows
// about a specific HA backend: K8s (lease/configmap, via an in-cluster client) or AWS (dynamodb, via the
// SDK default credential chain → the ECS task role). No DynamoDB API call is made here — construction is
// lazy; cfg.Validate (inside app.Prepare) runs before app.Run, so an empty/invalid table is rejected first.
func buildHA(ctx context.Context, cfg *config.Config, ns, identity, cpFile string) (checkpoint.Checkpointer, coordinate.Coordinator) {
	needK8s := cfg.HA.Coordinator == "lease" || cfg.HA.Checkpoint == "configmap"
	needDynamo := cfg.HA.Coordinator == "dynamodb" || cfg.HA.Checkpoint == "dynamodb"

	var cs corev1client.Interface
	if needK8s {
		rc, err := rest.InClusterConfig()
		if err != nil {
			fatal("in-cluster k8s config", err)
		}
		if cs, err = corev1client.NewForConfig(rc); err != nil {
			fatal("k8s client", err)
		}
	}

	var ddb *awsddb.Client
	if needDynamo {
		var loadOpts []func(*awscfg.LoadOptions) error
		if r := cfg.HA.DynamoDB.Region; r != "" {
			loadOpts = append(loadOpts, awscfg.WithRegion(r))
		}
		acfg, err := awscfg.LoadDefaultConfig(ctx, loadOpts...)
		if err != nil {
			fatal("aws config", err)
		}
		// [#30] Bound every DynamoDB request with an overall HTTP client timeout. aws-sdk-go-v2's default
		// BuildableClient has clientTimeout=0 (no per-request deadline), so a silent/blackholed connection
		// hangs indefinitely — which is exactly what leaves the coordinator's renew stalled past its
		// renew_deadline. The coordinator's out-of-band watchdog (dynamodb.go lead) is the primary defence;
		// this is defence-in-depth that also bounds acquire and the checkpoint Get/Put path. Sized to the
		// renew deadline (default 10s) so a single stalled request fails within one renew cycle.
		clientTimeout := time.Duration(cfg.HA.DynamoDB.RenewDeadline)
		if clientTimeout <= 0 {
			clientTimeout = 10 * time.Second
		}
		ddb = awsddb.NewFromConfig(acfg, func(o *awsddb.Options) {
			o.HTTPClient = awshttp.NewBuildableClient().WithTimeout(clientTimeout)
			if ep := cfg.HA.DynamoDB.Endpoint; ep != "" {
				o.BaseEndpoint = aws.String(ep)
			}
		})
	}

	var cp checkpoint.Checkpointer
	switch cfg.HA.Checkpoint {
	case "configmap":
		cp = cpcm.NewBatched(cs, ns, checkpointCMName, time.Duration(cfg.HA.CheckpointBatchInterval))
	case "dynamodb":
		cp = cpddb.New(ddb, cfg.HA.DynamoDB.Table, cfg.HA.DynamoDB.KeyPrefix+"ckpt#")
	default: // file
		f, err := cpfile.New(cpFile, false)
		if err != nil {
			fatal("file checkpoint", err)
		}
		cp = f
	}

	// [#87] Fail fast when leader election is enabled but the replica identity is empty. An empty
	// identity is silently unsafe (client-go refuses an empty Lock identity → crash-loop; the DynamoDB
	// path collides self-telemetry across replicas). Better a loud startup exit than a blind run.
	if err := coordinate.RequireIdentity(cfg.HA.Coordinator, identity); err != nil {
		fatal("ha identity", err)
	}

	var coord coordinate.Coordinator = coordinate.Noop{}
	switch cfg.HA.Coordinator {
	case "lease":
		coord = leasecoord.New(cs, ns, leaseName, identity, 15*time.Second, 10*time.Second, 2*time.Second)
	case "dynamodb":
		d := cfg.HA.DynamoDB
		coord = ddbcoord.New(ddb, d.Table, d.KeyPrefix+"lock#"+d.LockName, identity,
			time.Duration(d.LeaseDuration), time.Duration(d.RenewDeadline), time.Duration(d.RetryPeriod))
	default: // "none" (or, pre-validation, any other value) → single-replica Noop
		// [#45] The checkpoint keys aren't known here (the source graph is built later), so the stored
		// epoch can't be read. app.BuildFromPlan completes the migration: it reads the max stored epoch across the
		// built loops and re-constructs the Noop via NoopWithEpoch, so an HA→none downgrade stays writable;
		// a fresh single-replica deployment stays at epoch 1. Build warns per key if that Load fails.
		if cfg.HA.Checkpoint == "configmap" || cfg.HA.Checkpoint == "dynamodb" {
			slog.Info("ha.coordinator=none over a durable checkpoint: the stored leader epoch is adopted at startup, so a store previously advanced by an HA deployment stays writable",
				"checkpoint", cfg.HA.Checkpoint)
		}
	}
	return cp, coord
}

// runCleanup deletes the runtime-created HA objects (lease + checkpoint ConfigMap) and exits. Invoked
// by the chart's post-delete hook so `helm uninstall` leaves no orphans. Self-contained: it needs
// only an in-cluster client and the namespace (no config load, no emit/coordinator wiring).
func runCleanup(ns string, retainCheckpoint bool) {
	if ns == "" {
		fatal("cleanup", fmt.Errorf("namespace is required (-namespace or POD_NAMESPACE)"))
	}
	rc, err := rest.InClusterConfig()
	if err != nil {
		fatal("cleanup: in-cluster k8s config", err)
	}
	cs, err := corev1client.NewForConfig(rc)
	if err != nil {
		fatal("cleanup: k8s client", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cleanup.Run(ctx, cs, ns, leaseName, checkpointCMName, retainCheckpoint); err != nil {
		fatal("cleanup", err)
	}
	slog.Info("cleanup complete", "namespace", ns, "lease", leaseName, "checkpoint_retained", retainCheckpoint)
}

// livenessThreshold derives the /healthz staleness threshold EXPLICITLY from the real scheduler
// components (not a coincidental constant): max(schedule.DegradedBackoff, slowest ENABLED loop
// cadence) + emit-retry budget + margin. [CP-C5] A leader blocked in an intended emit-retry /
// backpressure window, or a degraded loop on its slow backoff, must not be killed — but a genuinely
// wedged scheduler (no tick-attempt beat) must be. (bucket_settle drives the window_lag staleness
// ALERT, not this heartbeat — beats fire on tick attempts regardless of settle, so it is absent here.)
//
// [#88] Only ENABLED sources/loops contribute — mirroring the config-summary loop and app.BuildFromPlan. A
// disabled/parked slow loop (e.g. a 6h eval loop left in config) must NOT inflate the threshold, or a
// wedged leader would pass liveness for hours instead of minutes before the orchestrator restarts it.
// The plan holds a row only for an enabled source, so a disabled source is already absent here.
func livenessThreshold(plan tenancy.Plan) time.Duration {
	const (
		// Slack for a tick that is mid-emit. The default emit retry policy allows up to MaxElapsed (5m), but
		// beats come from tick attempts, not emits, so this need not cover the whole retry budget.
		emitRetryBudget = 2 * time.Minute
		livenessMargin  = 4 * time.Minute // headroom for scheduling jitter / clock skew
	)
	base := schedule.DegradedBackoff
	for _, row := range plan.Rows {
		for _, lp := range row.Source.Loops {
			if !lp.Enabled {
				continue
			}
			if c := time.Duration(lp.Cadence); c > base {
				base = c
			}
		}
	}
	return base + emitRetryBudget + livenessMargin
}

func fatal(msg string, err error) { slog.Error(msg, "err", err); os.Exit(1) }

// runValidateConfig is the -validate-config mode: on success it prints the plan table, then
// "validate-config: OK (<path>) plan <hash>", and returns exit code 0; on failure it prints
// "validate-config: FAIL: <err>" to stderr and returns 1.
func runValidateConfig(path string, stdout, stderr io.Writer) int {
	table, hash, err := app.ValidateConfigFile(path)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "validate-config: FAIL: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprint(stdout, table)
	_, _ = fmt.Fprintf(stdout, "validate-config: OK (%s) plan %s\n", path, hash)
	return 0
}

// newSelfProvider builds the self-metrics provider from cfg. Its PeriodicReader can export as soon as
// an instrument has a value (NewMetrics records leader=0 and observes runtime memory at once), so the
// full config validation, which holds the cleartext-credential gate for every OTLP endpoint, runs
// first: a rejected config must never see a request, or an http:// endpoint would receive the Basic
// Authorization header before startup failed.
func newSelfProvider(ctx context.Context, cfg *config.Config, identity string) (*sdkmetric.MeterProvider, func(context.Context) error, error) {
	if err := app.ValidateConfig(cfg); err != nil {
		return nil, nil, err
	}
	selfEP, selfInterval, err := selfOTLP(cfg) // a 0 interval => provider default (60s, 1DPM)
	if err != nil {
		return nil, nil, err
	}
	return selfobs.NewProvider(ctx, selfobs.ProviderConfig{
		Endpoint: selfEP.Endpoint, InstanceID: selfEP.InstanceID, Token: selfEP.Token,
		ServiceNamespace: cfg.Identity.ServiceNamespace + config.SelfNamespaceSuffix, Environment: cfg.Identity.DeploymentEnvironment,
		Instance: identity,         // [CP-H8] POD_NAME -> per-replica self-metric identity
		Version:  version.String(), // [#91] not stamped on the metrics resource (#314); traces carry it
		Interval: selfInterval,
		MaxDPM:   cfg.Governance.MaxDPM,
	})
}

// selfOTLP is where self-telemetry (metrics and traces) goes, with emit.self's metric interval (0 when
// unset): emit.self, else, in the legacy shape only, emit.telemetry. In the tenant shape (a config with
// tenants) self-telemetry never falls back (design §2): emit.self is required there and no tenant's
// destination is ever used, so a missing emit.self is an error.
func selfOTLP(cfg *config.Config) (config.OTLPConn, time.Duration, error) {
	if cfg.Emit.Self != nil {
		return cfg.Emit.Self.OTLP, time.Duration(cfg.Emit.Self.MetricInterval), nil
	}
	if len(cfg.Tenants) > 0 {
		return config.OTLPConn{}, 0, errors.New("emit.self is required in the tenant shape: self-telemetry goes to emit.self only, never to a tenant's destination")
	}
	return cfg.Emit.Telemetry.OTLP, 0, nil
}
