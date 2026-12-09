package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/logger"
	"github.com/aldzikra/koala/pkg/middleware"
	"github.com/aldzikra/koala/pkg/response"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "koala-api: %s\n", logger.RedactString(err.Error()))
		os.Exit(1)
	}
}

func run() error {
	opts, err := parseFlags(os.Args[1:])
	if err != nil {
		return err
	}

	cfg, err := loadConfig(opts)
	if err != nil {
		return err
	}
	log := logger.New(cfg.Log.Level, cfg.Log.Format)

	assistantSvc, sessionSvc, db, err := buildServices(cfg, log)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           newRouter(cfg, log, assistantSvc, sessionSvc),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return serve(srv, cfg, log)
}

func loadConfig(opts cliOptions) (*config.Config, error) {
	cfg, err := config.Load(config.Options{ConfigPath: opts.configPath, Flags: opts.overrides})
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if err := cfg.ValidateForChat(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func buildServices(cfg *config.Config, log *slog.Logger) (*assistant.Service, *session.Service, *sql.DB, error) {
	db, err := session.Open(cfg.DB.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	sessionSvc := session.NewService(session.NewRepository(db))

	svc, err := newAssistant(cfg, log, sessionSvc)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	return svc, sessionSvc, db, nil
}

func newAssistant(cfg *config.Config, log *slog.Logger, sessionSvc *session.Service) (*assistant.Service, error) {
	promptSvc, err := prompt.NewService(cfg.Prompts.Dir)
	if err != nil {
		return nil, err
	}

	client, err := provider.New(context.Background(), cfg)
	if err != nil {
		return nil, err
	}

	repoRoot, err := resolveRepoRoot(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	repoSvc := repository.NewService(repository.Options{})
	toolSvc := tool.NewDefaultService(repoRoot, repoSvc, tool.GitOpsPolicy{
		AllowDestructive:  cfg.Git.AllowDestructive,
		ProtectedBranches: cfg.Git.ProtectedBranches,
	})

	return assistant.NewService(
		client,
		sessionSvc,
		promptSvc,
		repoSvc,
		assistant.Options{
			Tools:    toolSvc,
			ToolRoot: repoRoot,
		},
		log,
	), nil
}

func resolveRepoRoot(root string) (string, error) {
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve repo root: %w", err)
	}
	return abs, nil
}

func newRouter(cfg *config.Config, log *slog.Logger, assistantSvc *assistant.Service, sessionSvc *session.Service) *gin.Engine {
	gin.SetMode(cfg.HTTP.Mode)
	router := gin.New()
	router.Use(middleware.RequestID(), middleware.Logger(log), middleware.Recovery(log))
	router.GET("/health", func(c *gin.Context) {
		response.OK(c, gin.H{"status": "ok", "version": version.Version})
	})

	v1 := router.Group("/v1")
	assistant.RegisterRoutes(v1, assistant.NewHandler(assistantSvc, log))
	session.RegisterRoutes(v1, session.NewHandler(sessionSvc, log))
	return router
}

func serve(srv *http.Server, cfg *config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info("koala api listening", "addr", cfg.HTTP.Addr, "model", cfg.Active().Model)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

type cliOptions struct {
	configPath string
	overrides  map[string]string
}

func parseFlags(args []string) (cliOptions, error) {
	fs := flag.NewFlagSet("koala-api", flag.ContinueOnError)
	configPath := fs.String("config", "", "path to config file (default ~/.koala/config.yaml)")
	fs.String("addr", "", "HTTP listen address")
	fs.String("api-key", "", "API key")
	fs.String("model", "", "model")
	fs.String("log-level", "", "log level (debug, info, warn, error)")
	fs.String("repo-root", "", "repository root used as chat context")
	fs.String("prompts-dir", "", "directory containing prompt templates")

	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}

	keys := map[string]string{
		"addr":        "http.addr",
		"api-key":     "api_key",
		"model":       "model",
		"log-level":   "log.level",
		"repo-root":   "repo_root",
		"prompts-dir": "prompts.dir",
	}
	overrides := make(map[string]string)
	fs.Visit(func(f *flag.Flag) {
		if key, ok := keys[f.Name]; ok {
			overrides[key] = f.Value.String()
		}
	})

	return cliOptions{configPath: *configPath, overrides: overrides}, nil
}
