// Package observerweb serves the embedded need map and its read-only API.
package observerweb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"hv.local/hv/internal/harness"
)

//go:embed web/index.html web/map.js web/map.css
var web embed.FS

// Queries is intentionally narrower than the workflow engine. An HTTP route
// cannot launch an agent, accept a report, or answer a decision through it.
type Queries interface {
	Overview(context.Context) (harness.Observation[harness.MapOverview], error)
	Need(context.Context, string) (harness.Observation[harness.NeedGraph], error)
	Node(context.Context, string, string) (harness.Observation[harness.NodeDetail], error)
	Evidence(context.Context, string, string, string) (harness.Observation[harness.MapEvidence], error)
	Decision(context.Context, string, string) (harness.Observation[harness.MapDecisionDetail], error)
}

func LocalAddress(value string) (string, error) {
	addr, port, err := net.SplitHostPort(value)
	if err != nil {
		return "", errors.New("--listen must be IP:port, for example 127.0.0.1:8787")
	}
	ip, ipErr := netip.ParseAddr(addr)
	p, portErr := strconv.ParseUint(port, 10, 16)
	if ipErr != nil || !ip.IsLoopback() || ip.Zone() != "" || portErr != nil {
		return "", errors.New("--listen accepts only a loopback IP and numeric port, for example 127.0.0.1:8787")
	}
	return net.JoinHostPort(ip.String(), strconv.FormatUint(p, 10)), nil
}

func Serve(ctx context.Context, q Queries, address, token string, out io.Writer) error {
	return serve(ctx, q, nil, address, token, out)
}

func ServeDirectory(ctx context.Context, directory *Directory, address, token string, out io.Writer) error {
	return serve(ctx, nil, directory, address, token, out)
}

func serve(ctx context.Context, q Queries, directory *Directory, address, token string, out io.Writer) error {
	address, err := LocalAddress(address)
	if err != nil {
		return err
	}
	generated := token == ""
	if generated {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		token = base64.RawURLEncoding.EncodeToString(key[:])
	} else if len(token) < 24 || len(token) > 512 || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return errors.New("HV_SERVE_TOKEN must be 24 to 512 non-whitespace ASCII characters; use a random value")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	host := listener.Addr().String()
	srv := &http.Server{
		Handler: handler(q, directory, host, token), ReadHeaderTimeout: 4 * time.Second,
		ReadTimeout: 12 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	if _, err := fmt.Fprintf(out, "Work map: http://%s/\n", host); err != nil {
		return err
	}
	if generated {
		if _, err := fmt.Fprintf(out, "Access token (shown only at startup): %s\n", token); err != nil {
			return err
		}
	}
	finished := make(chan error, 1)
	go func() { finished <- srv.Serve(listener) }()
	select {
	case <-ctx.Done():
		stopping, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := srv.Shutdown(stopping); err != nil {
			_ = srv.Close()
			return err
		}
		return nil
	case err := <-finished:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func Handler(q Queries, host, token string) http.Handler {
	return handler(q, nil, host, token)
}

func handler(q Queries, directory *Directory, host, token string) http.Handler {
	mux := http.NewServeMux()
	assets := []struct{ route, file, mime string }{
		{"/{$}", "web/index.html", "text/html; charset=utf-8"},
		{"/assets/map.js", "web/map.js", "text/javascript; charset=utf-8"},
		{"/assets/map.css", "web/map.css", "text/css; charset=utf-8"},
	}
	for _, asset := range assets {
		data, err := web.ReadFile(asset.file)
		if err != nil {
			panic(err) // All files are checked by go:embed at build time.
		}
		mux.HandleFunc("GET "+asset.route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", asset.mime)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
		})
	}
	key := sha256.Sum256([]byte(token))
	api := func(pattern string, f http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			provided, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			digest := sha256.Sum256([]byte(provided))
			if !ok || token == "" || subtle.ConstantTimeCompare(digest[:], key[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="hv"`)
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
				return
			}
			f(w, r)
		})
	}
	api("/api/v1/session", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Global bool `json:"global"`
		}{directory != nil})
	})
	prefix := "/api/v1"
	resolve := func(*http.Request) (Queries, error) { return q, nil }
	if directory == nil {
		api(prefix+"/overview", func(w http.ResponseWriter, r *http.Request) {
			data, err := q.Overview(r.Context())
			respond(w, data, err)
		})
	} else {
		api(prefix+"/projects", func(w http.ResponseWriter, r *http.Request) {
			data, err := directory.summaries(r.Context())
			respond(w, data, err)
		})
		prefix += "/projects/{project}"
		api(prefix, func(w http.ResponseWriter, r *http.Request) {
			p, err := directory.project(r.PathValue("project"))
			respond(w, label(p), err)
		})
		resolve = func(r *http.Request) (Queries, error) {
			p, err := directory.project(r.PathValue("project"))
			if err != nil {
				return nil, err
			}
			return directory.observer(p)
		}
	}
	route := func(pattern string, fn func(Queries, http.ResponseWriter, *http.Request)) {
		api(prefix+pattern, func(w http.ResponseWriter, r *http.Request) {
			q, err := resolve(r)
			if err != nil {
				respond(w, nil, err)
				return
			}
			fn(q, w, r)
		})
	}
	route("/needs/{need}", func(q Queries, w http.ResponseWriter, r *http.Request) {
		data, err := q.Need(r.Context(), r.PathValue("need"))
		respond(w, data, err)
	})
	route("/needs/{need}/nodes/{node}", func(q Queries, w http.ResponseWriter, r *http.Request) {
		data, err := q.Node(r.Context(), r.PathValue("need"), r.PathValue("node"))
		respond(w, data, err)
	})
	route("/needs/{need}/nodes/{node}/evidence/{key}", func(q Queries, w http.ResponseWriter, r *http.Request) {
		data, err := q.Evidence(r.Context(), r.PathValue("need"), r.PathValue("node"), r.PathValue("key"))
		respond(w, data, err)
	})
	route("/needs/{need}/decisions/{decision}", func(q Queries, w http.ResponseWriter, r *http.Request) {
		data, err := q.Decision(r.Context(), r.PathValue("need"), r.PathValue("decision"))
		respond(w, data, err)
	})
	api("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if r.Host != host || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			writeError(w, http.StatusForbidden, "origin_not_allowed")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func respond(w http.ResponseWriter, data any, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, data)
	case errors.Is(err, harness.ErrMapInvalid):
		writeError(w, http.StatusBadRequest, "invalid_resource")
	case errors.Is(err, harness.ErrMapNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	default:
		writeError(w, http.StatusServiceUnavailable, "source_unavailable")
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
