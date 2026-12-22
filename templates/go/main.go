//purity:shell

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/go-chi/chi/v5"
	"github.com/inngest/inngestgo"
)

func main() {
	switch mode := command(os.Args); mode {
	case "migrate":
		if err := migrate(); err != nil {
			logger.Error("migrate failed", "err", err)
			os.Exit(1)
		}
		logger.Info("migrations applied")
	default:
		if err := run(); err != nil {
			logger.Error("exit", "err", err)
			os.Exit(1)
		}
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	flushReports, err := startReporting()
	if err != nil {
		return err
	}
	defer flushReports()
	stopTracing, err := startTracing(ctx)
	if err != nil {
		return err
	}
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	client, err := newInngest()
	if err != nil {
		return err
	}
	if err := registerFunctions(client, db); err != nil {
		return err
	}

	r := newRouter(db, client)
	return serve(ctx, stop, r, stopTracing)
}

func startReporting() (flush func(), err error) {
	dsn := ptrIfSet("SENTRY_DSN")
	if dsn == nil {
		return func() {}, nil
	}
	if err := sentry.Init(sentry.ClientOptions{Dsn: *dsn, Environment: os.Getenv("WHISK_ENV")}); err != nil {
		return nil, err
	}
	return func() { sentry.Flush(2 * time.Second) }, nil
}

func newRouter(db *DB, client inngestgo.Client) http.Handler {
	r := chi.NewRouter()
	r.Use(traceRequests, logRequests, recoverer)

	r.Get("/", home(env("WHISK_APP_NAME", "whisk-go")))
	r.Get("/health", health(db))
	r.Get("/notes", listNotes(db))
	r.Post("/notes", addNote(db))
	r.Delete("/notes/{id}", deleteNote(db))

	r.Handle("/.whisk/inngest", client.Serve())
	return r
}

func serve(ctx context.Context, stop context.CancelFunc, r http.Handler, stopTracing func(context.Context) error) error {
	srv := newServer(r)
	go func() {
		logger.Info("listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	return shutDown(srv, stopTracing)
}

func newServer(r http.Handler) *http.Server {
	return &http.Server{Addr: "0.0.0.0:" + env("PORT", "8080"), Handler: r, ReadHeaderTimeout: 10 * time.Second}
}

func shutDown(srv *http.Server, stopTracing func(context.Context) error) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownWait(env("WHISK_STOP_GRACE", "28")))
	defer cancel()
	logger.Info("shutting down")
	err := srv.Shutdown(shutdownCtx)
	flushCtx, cancelFlush := context.WithTimeout(shutdownCtx, spanFlush)
	defer cancelFlush()
	if ferr := stopTracing(flushCtx); ferr != nil {
		logger.Warn("spans not sent before the stop", "err", ferr)
	}
	return err
}

func home(appName string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, homePage(appName, identityFrom(req.Header)))
	}
}

func health(db *DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if err := db.Ping(req.Context()); err != nil {
			writeJSON(w, 503, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}
}

func listNotes(db *DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		who := identityFrom(req.Header)
		notes, err := db.ListNotes(req.Context(), callerOf(who), ScopeFor(who))
		respond(w, notes, err)
	}
}

func addNote(db *DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		id := identityFrom(req.Header)
		if no := posterRefusal(id); no != nil {
			refuse(w, no)
			return
		}
		var body struct {
			Body string `json:"body"`
		}
		dec := json.NewDecoder(req.Body)
		_ = dec.Decode(&body)
		text := strings.TrimSpace(body.Body)
		if no := textRefusal(text); no != nil {
			refuse(w, no)
			return
		}
		note, err := db.InsertNote(req.Context(), callerOf(id), id.UserID, id.Email, text)
		if err != nil {
			respond(w, nil, err)
			return
		}
		queued := queuesEvents(os.Getenv("WHISK_QUEUE_URL"), os.Getenv("WHISK_ENV"))
		if queued {
			announceNote(req.Context(), id.RequestID, note.ID)
		}
		writeJSON(w, 201, note)
	}
}

func announceNote(ctx context.Context, requestID string, noteID int64) {
	key := "note-" + strconv.FormatInt(noteID, 10)
	if _, err := enqueue(ctx, "note.added", map[string]any{"note_id": noteID}, key); err != nil {
		logger.Warn("note.added not sent", "request_id", requestID, "note_id", noteID, "err", err)
	}
}

func deleteNote(db *DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		who := identityFrom(req.Header)
		id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
		if err != nil {
			refuse(w, deleteRefusal(who, Note{}, false))
			return
		}
		note, found, err := db.GetNote(req.Context(), callerOf(who), id)
		if err != nil {
			respond(w, nil, err)
			return
		}
		if no := deleteRefusal(who, note, found); no != nil {
			refuse(w, no)
			return
		}
		if err := db.DeleteNote(req.Context(), callerOf(who), id); err != nil {
			respond(w, nil, err)
			return
		}
		w.WriteHeader(204)
	}
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		started := time.Now()
		rec := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, req)
		id := identityFrom(req.Header)
		logger.Info("request", "request_id", id.RequestID, "method", req.Method, "path", req.URL.Path, "status", rec.status, "user", id.Email, "ms", time.Since(started).Milliseconds())
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				err := fmt.Errorf("%v", p)
				hub := sentry.CurrentHub().Clone()
				hub.Scope().SetTag("request_id", req.Header.Get("X-Whisk-Request-Id"))
				hub.CaptureException(err)
				logger.Error("unhandled error", "request_id", req.Header.Get("X-Whisk-Request-Id"), "err", err)
				writeJSON(w, 500, map[string]string{"error": "internal error", "request_id": req.Header.Get("X-Whisk-Request-Id")})
			}
		}()
		next.ServeHTTP(w, req)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, v)
}

func refuse(w http.ResponseWriter, no *refusal) {
	writeJSON(w, no.status, map[string]string{"error": no.message})
}
