package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/job-scheduler/api/v1/controllers"
	batchControllers "github.com/equinor/radix-operator/job-scheduler/api/v1/controllers/batches"
	jobControllers "github.com/equinor/radix-operator/job-scheduler/api/v1/controllers/jobs"
	batchApi "github.com/equinor/radix-operator/job-scheduler/api/v1/handlers/batches"
	jobApi "github.com/equinor/radix-operator/job-scheduler/api/v1/handlers/jobs"
	"github.com/equinor/radix-operator/job-scheduler/internal/cronserver"
	"github.com/equinor/radix-operator/job-scheduler/models"
	"github.com/equinor/radix-operator/job-scheduler/pkg/batch"
	"github.com/equinor/radix-operator/job-scheduler/pkg/notifications"
	"github.com/equinor/radix-operator/job-scheduler/pkg/watcher"
	"github.com/equinor/radix-operator/job-scheduler/router"
	_ "github.com/equinor/radix-operator/job-scheduler/swaggerui"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/pflag"
	"golang.org/x/sync/errgroup"
)

const (
	defaultProfilePort = "7070"
)

func main() {
	parseFlagsFromArgs(initializeFlagSet())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	env := models.NewEnv()
	initLogger(env)

	log.Info().Interface("config", env).Msg("Starting job scheduler")

	kubeUtil := getKubeUtil()

	radixDeployJobComponent, err := getRadixDeployJobComponentByName(ctx, kubeUtil, env)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to get job specification")
	}

	jobHistory := batch.NewHistory(kubeUtil, env, radixDeployJobComponent)
	notifier := notifications.NewWebhookNotifier(radixDeployJobComponent)
	radixBatchWatcher, err := watcher.NewRadixBatchWatcher(ctx, kubeUtil.RadixClient(), env.RadixDeploymentNamespace, jobHistory, notifier)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to initialize job watcher")
	}
	defer radixBatchWatcher.Stop()

	jobHandler := jobApi.New(kubeUtil, env, radixDeployJobComponent)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return runHTTPServer(gctx, "readiness", fmt.Sprintf(":%s", env.ReadyPort), newReadyHandler())
	})
	if env.UseProfiler {
		g.Go(func() error {
			return runHTTPServer(gctx, "profile", fmt.Sprintf(":%s", defaultProfilePort), nil)
		})
	}
	if radixDeployJobComponent.Cron != nil && len(radixDeployJobComponent.Cron.Schedules) > 0 {
		cs := cronserver.New(kubeUtil, env, radixDeployJobComponent, jobHandler)
		g.Go(func() error {
			return cs.Start(gctx)
		})
	}
	if radixDeployJobComponent.SchedulerPort != nil && *radixDeployJobComponent.SchedulerPort > 0 {
		apiHandler := router.NewServer(env, getControllers(jobHandler, kubeUtil, env, radixDeployJobComponent)...)
		g.Go(func() error {
			return runHTTPServer(gctx, "api", fmt.Sprintf(":%d", *radixDeployJobComponent.SchedulerPort), apiHandler)
		})
	}

	if err := g.Wait(); err != nil {
		log.Fatal().Err(err).Msg("server group exited with error")
	}
}

func newReadyHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

func runHTTPServer(ctx context.Context, name, addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:        addr,
		Handler:     handler,
		BaseContext: func(_ net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info().Msgf("Starting %s server on address %s", name, srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("%s server failed on %s: %w", name, srv.Addr, err)
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		log.Info().Msgf("Shutting down %s server on address %s", name, srv.Addr)
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Warn().Err(err).Msgf("shutdown of %s server on address %s returned an error", name, srv.Addr)
		}
		return <-errCh
	}
}

func initLogger(env *models.Env) {
	logLevelStr := env.LogLevel
	if len(logLevelStr) == 0 {
		logLevelStr = zerolog.LevelInfoValue
	}

	logLevel, err := zerolog.ParseLevel(logLevelStr)
	if err != nil {
		logLevel = zerolog.InfoLevel
	}

	zerolog.SetGlobalLevel(logLevel)
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
	zerolog.DefaultContextLogger = &log.Logger
}

func getKubeUtil() *kube.Kube {
	kubeClient, radixClient, kedaClient, secretProviderClient, _, _ := utils.GetKubernetesClient()
	kubeUtil, _ := kube.New(kubeClient, radixClient, kedaClient, secretProviderClient)
	return kubeUtil
}

func getControllers(jobHandler jobApi.JobHandler, kubeUtil *kube.Kube, env *models.Env, radixDeployJobComponent *radixv1.RadixDeployJobComponent) []controllers.Controller {
	return []controllers.Controller{
		jobControllers.New(jobHandler),
		batchControllers.New(batchApi.New(kubeUtil, env, radixDeployJobComponent)),
	}
}

func initializeFlagSet() *pflag.FlagSet {
	// Flag domain.
	fs := pflag.NewFlagSet("default", pflag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, "DESCRIPTION\n")
		fmt.Fprint(os.Stderr, "Radix job scheduler API server.\n")
		fmt.Fprint(os.Stderr, "\n")
		fmt.Fprint(os.Stderr, "FLAGS\n")
		fs.PrintDefaults()
	}
	return fs
}

func parseFlagsFromArgs(fs *pflag.FlagSet) {
	err := fs.Parse(os.Args[1:])
	switch {
	case err == pflag.ErrHelp:
		os.Exit(0)
	case err != nil:
		log.Error().Err(err).Msg("Failed to parse flags")
		fs.Usage()
		os.Exit(2)
	}
}

func getRadixDeployJobComponentByName(ctx context.Context, kube *kube.Kube, env *models.Env) (*radixv1.RadixDeployJobComponent, error) {
	rd, err := kube.GetRadixDeployment(ctx, env.RadixDeploymentNamespace, env.RadixDeploymentName)
	if err != nil {
		return nil, err
	}
	job, ok := slice.FindFirst(rd.Spec.Jobs, func(j radixv1.RadixDeployJobComponent) bool { return j.Name == env.RadixComponentName })
	if !ok {
		return nil, fmt.Errorf("job component %s does not exist in deployment %s", env.RadixComponentName, env.RadixDeploymentName)
	}
	return &job, nil
}
