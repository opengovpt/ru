package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/opengovpt/ru"
)

//go:embed page/index.html page/app.css page/app.js
var pageFiles embed.FS

// app is rud on a person's own computer: the loopback HTTP/MCP API plus an embedded browser page
// where Anexo C XML files are validated and summarized locally without leaving the machine.
type app struct {
	s    *service
	log  *slog.Logger
	quit context.CancelFunc
}

// appAddr is where rud app listens unless --addr is given.
var appAddr = "127.0.0.1:8080"

// runApp runs rud app until ctx ends and writes the local page's address to out.
func runApp(ctx context.Context, log *slog.Logger, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	addr := fs.String("addr", appAddr, "where to listen, on this computer only; when omitted and busy, picks a free port")
	noBrowser := fs.Bool("no-browser", false, "do not open the page: print its address only")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("app takes no positional arguments")}
	}
	if host, _, err := net.SplitHostPort(*addr); err != nil || !loopback(host) {
		return &exitError{code: 2, err: errors.New("rud app listens only on this computer, such as 127.0.0.1:8080; to serve a network, use rud serve behind TLS")}
	}
	// rud app generates its own per-run bearer token; the browser it opens inherits nothing.
	_ = os.Unsetenv("RUD_TOKEN")

	show := func(said, page string) {
		if *noBrowser {
			fmt.Fprintf(out, "\nrud: %s em %s, só neste computador. Abra esse endereço no seu navegador.\n", said, page)
			return
		}
		fmt.Fprintf(out, "\nrud: %s em %s, só neste computador. A página abre no seu navegador; se não abrir, abra esse endereço.\n", said, page)
		if err := openBrowser(page); err != nil {
			log.Warn("could not open the browser", "err", err.Error())
		}
	}

	// One rud app per user: if another instance proves it still owns the note, reopen its page and exit.
	if n, err := readNote(); err == nil {
		if page, ok := running(ctx, n); ok {
			show("já estava aberto", page)
			return nil
		}
	}

	ctx, quit := context.WithCancel(ctx)
	defer quit()
	s, h := newService(secret(), log)
	a := &app{s: s, log: log, quit: quit}
	a.routes()

	ln, err := net.Listen("tcp", *addr)
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "addr" })
	if err != nil && !given {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	at := ln.Addr().String()
	if err := writeNote(note{URL: "http://" + at + "/mcp", Token: s.token}); err != nil {
		log.Warn("AIs on this computer will not find rud", "err", err.Error())
	}
	defer removeNote(s.token)

	show("está aberto", "http://"+at+"/")
	fmt.Fprint(out, "Para terminar, feche esta janela ou escolha «Terminar o rud» na página.\n\n")
	return serveOn(ctx, log, ln, a.local(h))
}

func secret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// local refuses cross-site browser requests and DNS rebinding: Host must be loopback, any Origin
// must match http://<Host>, and non-navigation /app/ or state-changing requests refuse cross-site Fetch metadata.
func (a *app) local(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		foreign := !loopback(host)
		for _, origin := range r.Header.Values("Origin") {
			foreign = foreign || origin != "http://"+r.Host
		}
		if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
			if strings.HasPrefix(r.URL.Path, "/app/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				foreign = true
			}
		}
		if foreign {
			a.log.Warn("refused a request that was not this computer's own", "method", r.Method, "path", r.URL.Path)
			http.Error(w, "rud app answers only this computer", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func openBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

const pagePolicy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type (
	openState struct {
		Rud     string `json:"rud"`
		Program string `json:"program"`
		Proof   string `json:"proof,omitempty"`
	}
	appError struct {
		Detail string `json:"detail"`
	}
)

func (a *app) routes() {
	file := func(pattern, name, contentType string) {
		b, err := pageFiles.ReadFile("page/" + name)
		if err != nil {
			panic(err)
		}
		a.s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", contentType)
			h.Set("Content-Security-Policy", pagePolicy)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			h.Set("Cache-Control", "no-store")
			_, _ = w.Write(b)
		})
	}
	file("GET /{$}", "index.html", "text/html; charset=utf-8")
	file("GET /app.css", "app.css", "text/css; charset=utf-8")
	file("GET /app.js", "app.js", "text/javascript; charset=utf-8")

	a.s.mux.HandleFunc("GET /app/state", func(w http.ResponseWriter, r *http.Request) {
		st := openState{Rud: version(), Program: program()}
		if n := r.URL.Query().Get("n"); n != "" && len(n) <= 64 {
			st.Proof = proof(a.s.token, n)
		}
		answer(w, http.StatusOK, st)
	})
	a.s.mux.HandleFunc("POST /app/anexoc/inspect", a.inspectAnexoC)
	a.s.mux.HandleFunc("POST /app/niss", a.checkNISS)
	a.s.mux.HandleFunc("POST /app/quit", a.handleQuit)

	a.s.unlogged = func(r *http.Request) bool {
		return r.Method == http.MethodGet && r.URL.Path == "/app/state"
	}
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// requireAppJSON ensures POST requests to /app/* use application/json and the custom X-Rud-App header,
// neither of which a cross-site browser page can send without CORS preflight (which rud app refuses).
func (a *app) requireAppJSON(w http.ResponseWriter, r *http.Request) bool {
	if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/json" {
		answer(w, http.StatusUnsupportedMediaType, appError{Detail: "JSON request body required"})
		return false
	}
	if r.Header.Get("X-Rud-App") != "1" {
		answer(w, http.StatusForbidden, appError{Detail: "missing app header"})
		return false
	}
	return true
}

func decodeAppJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			answer(w, http.StatusRequestEntityTooLarge, appError{Detail: "request body too large"})
			return false
		}
		answer(w, http.StatusBadRequest, appError{Detail: "invalid JSON input"})
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		answer(w, http.StatusBadRequest, appError{Detail: "invalid JSON input"})
		return false
	}
	return true
}

const appInspectMaxBody = 12 << 20

func (a *app) inspectAnexoC(w http.ResponseWriter, r *http.Request) {
	if !a.requireAppJSON(w, r) {
		return
	}
	var in struct {
		XML string `json:"xml"`
	}
	if !decodeAppJSON(w, r, appInspectMaxBody, &in) {
		return
	}
	if len(in.XML) > maxBody {
		answer(w, http.StatusRequestEntityTooLarge, appError{Detail: "Anexo C XML exceeds 8 MiB limit"})
		return
	}
	if strings.TrimSpace(in.XML) == "" {
		answer(w, http.StatusBadRequest, appError{Detail: "XML document is required"})
		return
	}
	anexo, err := ru.Read(strings.NewReader(in.XML))
	if err != nil {
		// Never echo raw XML values (may contain worker names or NISS).
		var syn *xml.SyntaxError
		if errors.As(err, &syn) {
			answer(w, http.StatusBadRequest, appError{Detail: fmt.Sprintf("invalid Anexo C XML syntax at line %d", syn.Line)})
			return
		}
		answer(w, http.StatusBadRequest, appError{Detail: "invalid Anexo C XML"})
		return
	}
	probs := problemsToDTO(anexo.Check())
	answer(w, http.StatusOK, struct {
		Valid    bool          `json:"valid"`
		Problems []ProblemDTO  `json:"problems"`
		Summary  AnexoCSummary `json:"summary"`
	}{
		Valid:    len(probs) == 0,
		Problems: probs,
		Summary:  summarizeAnexoC(anexo),
	})
}

func (a *app) checkNISS(w http.ResponseWriter, r *http.Request) {
	if !a.requireAppJSON(w, r) {
		return
	}
	var in struct {
		NISS string `json:"niss"`
	}
	if !decodeAppJSON(w, r, 4<<10, &in) {
		return
	}
	out := struct {
		Valid bool   `json:"valid"`
		Kind  string `json:"kind,omitempty"`
	}{}
	if ru.ValidNISS(in.NISS) {
		out.Valid = true
		if in.NISS[0] == '1' {
			out.Kind = "worker"
		} else {
			out.Kind = "legal_person"
		}
	}
	answer(w, http.StatusOK, out)
}

func (a *app) handleQuit(w http.ResponseWriter, r *http.Request) {
	if !a.requireAppJSON(w, r) {
		return
	}
	var empty struct{}
	if !decodeAppJSON(w, r, 1<<10, &empty) {
		return
	}
	a.quit()
	answer(w, http.StatusOK, struct{}{})
}

func program() string {
	p, err := os.Executable()
	if err != nil {
		return "rud"
	}
	if q, err := filepath.EvalSymlinks(p); err == nil {
		p = q
	}
	return p
}

// note is what rud app leaves in the user's config directory (mode 0600) so rud mcp
// finds it without tokens or flags, and so a second launch reopens the existing page.
type note struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

var noteDir = os.UserConfigDir

func notePath() (string, error) {
	dir, err := noteDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rud", "app.json"), nil
}

func writeNote(n note) error {
	p, err := notePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	_ = os.Remove(p) // recreate so an older file's permissions do not persist
	return os.WriteFile(p, b, 0o600)
}

func readNote() (note, error) {
	var n note
	p, err := notePath()
	if err != nil {
		return n, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return n, err
	}
	if json.Unmarshal(b, &n) == nil && n.Token != "" {
		if u, err := url.Parse(n.URL); err == nil &&
			u.Scheme == "http" &&
			u.User == nil &&
			u.RawQuery == "" &&
			u.Fragment == "" &&
			loopback(u.Hostname()) &&
			u.Path == "/mcp" {
			return n, nil
		}
	}
	return note{}, errors.New("rud app's note is not readable")
}

func removeNote(token string) {
	if n, err := readNote(); err != nil || n.Token != token {
		return
	}
	if p, err := notePath(); err == nil {
		_ = os.Remove(p)
	}
}

var noteHTTPClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func running(ctx context.Context, n note) (page string, ok bool) {
	base := strings.TrimSuffix(n.URL, "/mcp")
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	number := secret()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/app/state?n="+number, nil)
	if err != nil {
		return "", false
	}
	resp, err := noteHTTPClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var st openState
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&st) != nil ||
		!hmac.Equal([]byte(st.Proof), []byte(proof(n.Token, number))) {
		return "", false
	}
	return base + "/", true
}

func proof(token, number string) string {
	m := hmac.New(sha256.New, []byte(token))
	_, _ = m.Write([]byte("rud app\n" + number))
	return hex.EncodeToString(m.Sum(nil))
}
