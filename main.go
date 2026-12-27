// HomeTranslate translates apps in place: a fast editor beside the real, running
// interface, kept in step with a git repository.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/server"
	"hometranslate/internal/store"
	projects "hometranslate/internal/sync"
	"hometranslate/web"
)

func main() {
	code := flag.Bool("setup-code", false, "print a new setup code, to become an admin when nobody can sign in, and exit")
	worker := flag.String("build-worker", "", "run as the build worker for this folder instead of the server")
	tools := flag.String("tools", ".", "with -build-worker: the folder holding bridge/ and preview/")
	flag.Parse()
	if *worker != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := projects.Work(ctx, *worker, *tools); err != nil {
			slog.Error("stopped", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*code); err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(setupCode bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	env, err := config.FromEnv()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, env.Database)
	if err != nil {
		return err
	}
	defer st.Close()
	if setupCode {
		code, err := st.NewSetupCode(ctx)
		if err == nil {
			fmt.Println(code)
		}
		return err
	}
	vault, err := store.OpenVault(env.DataDir)
	if err != nil {
		return err
	}
	srv, err := server.New(ctx, env, st, vault, web.Files())
	if err != nil {
		return err
	}
	if err := srv.OfferSetup(ctx); err != nil {
		return err
	}

	s := &http.Server{Addr: env.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	errs := make(chan error, 1)
	go func() { errs <- s.ListenAndServe() }()
	slog.Info("listening", "addr", s.Addr)
	select {
	case err = <-errs:
	case <-ctx.Done():
		err = nil
	}
	stop()
	done, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.Shutdown(done) != nil {
		_ = s.Close() // open event streams never finish by themselves
	}
	srv.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
