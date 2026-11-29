package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/creeper-crew/codex2api-model-attribution/internal/app"
	"github.com/creeper-crew/codex2api-model-attribution/internal/codexhost"
	"github.com/creeper-crew/codex2api-model-attribution/internal/scoring"
)

func handler(a *app.App, h *codexhost.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.URL.Path == "/healthz" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "codex2api-model-attribution"})
			return
		}
		if strings.HasPrefix(r.URL.Path, app.APIPrefix) {
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "Bearer ") || !h.Authorized(strings.TrimPrefix(auth, "Bearer ")) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"需要当前 codex2api 管理认证"}`))
				return
			}
		}
		a.ServeHTTP(w, r)
	})
}

func main() {
	listen := flag.String("listen", "127.0.0.1:13009", "loopback listener")
	base := flag.String("upstream", "http://127.0.0.1:13007", "existing codex2api tunnel")
	dir := flag.String("data-dir", "/var/lib/codex2api-model-attribution", "independent history directory")
	bank := flag.String("bank-dir", "/opt/codex2api-model-attribution/reference", "offline bank")
	importReference := flag.Bool("import-reference", false, "validate and atomically activate bank-dir without starting the service")
	flag.Parse()
	if *importReference {
		library := scoring.New(filepath.Join(*dir, "library"), nil)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		info, err := library.Import(ctx, *bank)
		if err != nil { log.Fatal(err) }
		_ = json.NewEncoder(os.Stdout).Encode(info)
		return
	}
	addr, _, err := net.SplitHostPort(*listen)
	if err != nil || addr != "127.0.0.1" {
		log.Fatal("listen must bind 127.0.0.1")
	}
	keyID, _ := strconv.ParseInt(os.Getenv("CODEX_DETECTOR_KEY_ID"), 10, 64)
	h, err := codexhost.New(codexhost.Config{BaseURL: *base, AdminKey: os.Getenv("CODEX_ADMIN_KEY"), ExecutionKey: os.Getenv("CODEX_DETECTOR_KEY"), ExecutionKeyID: keyID})
	if err != nil {
		log.Fatal(err)
	}
	a, err := app.NewWithHost(app.Config{DataDir: *dir, BankDir: *bank}, h)
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	root := handler(a, h)
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/codex2api/") {
			http.StripPrefix("/codex2api", root).ServeHTTP(w, r)
			return
		}
		root.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("attribution listener stopped")
		}
	}()
	log.Printf("model attribution ready on %s", *listen)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
