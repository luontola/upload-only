package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // TZ works also in an image without /usr/share/zoneinfo

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/notify"
	"github.com/luontola/upload-only/internal/store"
	"github.com/luontola/upload-only/web"
)

func main() {
	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	pages, err := config.LoadPages(cfg.ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		log.Fatalf("%v (copy config.example.json to %s, and edit it)", err, cfg.ConfigFile)
	} else if err != nil {
		log.Fatal(err)
	}

	st, err := store.Open(store.Options{
		Dir:                  cfg.DataDir,
		ChunkSize:            cfg.ChunkSize,
		MaxFiles:             cfg.MaxFilesPerSet,
		MinFreeBytes:         cfg.MinFreeBytes,
		SetOpenDuration:      cfg.SetOpenDuration,
		IncompleteSetTimeout: cfg.IncompleteSetTimeout,
	})
	if err != nil {
		log.Fatalf("open the data folder: %v", err)
	}

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           web.NewHandler(web.Options{Pages: pages, Store: st, TrustedProxies: cfg.TrustedProxies}),
		ReadHeaderTimeout: 10 * time.Second,
		// No ReadTimeout or WriteTimeout: a chunk upload can take minutes on a slow network.
		// The handlers set a read deadline for request bodies instead.
		IdleTimeout: 2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	go closeIdleSets(ctx, st)

	if cfg.NotifyEnabled() {
		notifier, err := notify.New(notify.Options{
			Store: st,
			Pages: pages,
			Sender: &notify.Mailgun{
				APIBase: cfg.MailgunAPIBase,
				Domain:  cfg.MailgunDomain,
				APIKey:  cfg.MailgunAPIKey,
			},
			From:        cfg.NotifyFrom,
			To:          cfg.NotifyTo,
			MinInterval: cfg.NotifyMinInterval,
		})
		if err != nil {
			log.Fatalf("email: %v", err)
		}
		go notifier.Run(ctx)
		log.Printf("Email: to %s, at most once in %s", cfg.NotifyTo, cfg.NotifyMinInterval)
	} else {
		log.Printf("WARNING: the notification email is off, because MAILGUN_DOMAIN is not set")
	}

	log.Printf("Listening on %s", cfg.ListenAddr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// closeIdleSets marks the incomplete files of closed sets every minute.
func closeIdleSets(ctx context.Context, st *store.Store) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := st.CloseIdleSets(); err != nil {
				log.Printf("Closing idle upload sets failed: %v", err)
			}
		}
	}
}
