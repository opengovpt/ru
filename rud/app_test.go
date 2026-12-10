package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/opengovpt/ru"
)

func testRudApp(t *testing.T) (*app, string, *bytes.Buffer, context.Context) {
	t.Helper()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s, h := newService(testToken, logger)
	ctx, quit := context.WithCancel(context.Background())
	t.Cleanup(quit)
	a := &app{s: s, log: logger, quit: quit}
	a.routes()
	srv := httptest.NewServer(a.local(h))
	t.Cleanup(srv.Close)
	return a, srv.URL, &logBuf, ctx
}

func TestAppPageHeadersAndStaticAssets(t *testing.T) {
	_, base, _, _ := testRudApp(t)
	for _, tc := range []struct {
		path string
		ct   string
		sub  string
	}{
		{"/", "text/html; charset=utf-8", "Relatório Único"},
		{"/app.css", "text/css; charset=utf-8", ":focus-visible"},
		{"/app.js", "text/javascript; charset=utf-8", "'use strict'"},
	} {
		resp, err := http.Get(base + tc.path)
		if err != nil {
			t.Fatalf("GET %s: %v", tc.path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", tc.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); got != tc.ct {
			t.Errorf("GET %s Content-Type = %q, want %q", tc.path, got, tc.ct)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != pagePolicy {
			t.Errorf("GET %s CSP = %q, want %q", tc.path, got, pagePolicy)
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s nosniff = %q", tc.path, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("GET %s Referrer-Policy = %q", tc.path, got)
		}
		if got := resp.Header.Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
			t.Errorf("GET %s CORP = %q", tc.path, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("GET %s Cache-Control = %q", tc.path, got)
		}
		if !strings.Contains(string(b), tc.sub) {
			t.Errorf("GET %s missing %q", tc.path, tc.sub)
		}
	}
	// app.js must never use innerHTML or outerHTML.
	jsBytes, err := pageFiles.ReadFile("page/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(jsBytes, []byte("innerHTML")) || bytes.Contains(jsBytes, []byte("outerHTML")) {
		t.Error("app.js must use textContent only, never innerHTML/outerHTML")
	}
}

func TestAppLocalCSRFAndHostGuards(t *testing.T) {
	_, base, _, _ := testRudApp(t)

	// 1. DNS rebinding (non-loopback Host header) refused.
	req, _ := http.NewRequest(http.MethodGet, base+"/app/state", nil)
	req.Host = "evil.example:8080"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("non-loopback Host status = %d, want 403", resp.StatusCode)
	}

	// 2. Foreign Origin header refused.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/quit", strings.NewReader("{}"))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Rud-App", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign Origin status = %d, want 403", resp.StatusCode)
	}

	// 3. Cross-site Sec-Fetch-Site refused on /app/*.
	req, _ = http.NewRequest(http.MethodGet, base+"/app/state", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site Sec-Fetch-Site status = %d, want 403", resp.StatusCode)
	}

	// 4. Non-JSON Content-Type refused with 415.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/anexoc/inspect", strings.NewReader(`{"xml":"<x/>"}`))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Rud-App", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain POST status = %d, want 415", resp.StatusCode)
	}

	// 5. Missing X-Rud-App custom header refused with 403.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/anexoc/inspect", strings.NewReader(`{"xml":"<x/>"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("missing X-Rud-App status = %d, want 403", resp.StatusCode)
	}
}

func TestAppInspectNISSAndQuit(t *testing.T) {
	_, base, logBuf, ctx := testRudApp(t)

	// Build a valid XML using library directly.
	var xmlBuf bytes.Buffer
	if err := ru.Write(&xmlBuf, validAnexoC().toRU()); err != nil {
		t.Fatalf("ru.Write: %v", err)
	}
	postApp := func(path string, payload any) (*http.Response, []byte) {
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Rud-App", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, body
	}

	// Valid Anexo C XML inspection.
	resp, body := postApp("/app/anexoc/inspect", map[string]string{"xml": xmlBuf.String()})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("inspect valid XML: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("inspect missing security headers: cc=%q corp=%q", resp.Header.Get("Cache-Control"), resp.Header.Get("Cross-Origin-Resource-Policy"))
	}
	var report struct {
		Valid    bool          `json:"valid"`
		Problems []ProblemDTO  `json:"problems"`
		Summary  AnexoCSummary `json:"summary"`
	}
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatal(err)
	}
	if !report.Valid || len(report.Problems) != 0 || report.Summary.TrainingActions != 1 || report.Summary.DistinctWorkers != 1 {
		t.Errorf("unexpected inspect report: %+v", report)
	}

	// Broken XML must never echo worker PII in response or logs.
	resp, body = postApp("/app/anexoc/inspect", map[string]string{"xml": "<AnexoC><Trabalhador>Beatriz Secreta 11234567892"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("broken XML status = %d, want 400", resp.StatusCode)
	}
	for _, secret := range []string{"Beatriz", "Secreta", "11234567892"} {
		if strings.Contains(string(body), secret) || strings.Contains(logBuf.String(), secret) {
			t.Errorf("broken XML leaked %q", secret)
		}
	}

	// Quick NISS validation.
	resp, body = postApp("/app/niss", map[string]string{"niss": "11234567892"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) || !strings.Contains(string(body), `"kind":"worker"`) {
		t.Errorf("valid NISS check: %d %s", resp.StatusCode, body)
	}
	resp, body = postApp("/app/niss", map[string]string{"niss": "11234567899"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":false`) {
		t.Errorf("invalid NISS check: %d %s", resp.StatusCode, body)
	}

	// /app/state must never disclose the bearer token.
	stResp, err := http.Get(base + "/app/state?n=abc123")
	if err != nil {
		t.Fatal(err)
	}
	stBody, _ := io.ReadAll(stResp.Body)
	stResp.Body.Close()
	if strings.Contains(string(stBody), testToken) {
		t.Fatal("/app/state leaked bearer token")
	}

	// Quit cancels context cleanly.
	resp, _ = postApp("/app/quit", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("POST /app/quit status = %d, want 200", resp.StatusCode)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("POST /app/quit did not cancel context")
	}
}

func TestAppNoteLifecycleProofOfLifeAndMCPDiscovery(t *testing.T) {
	tmp := t.TempDir()
	origDir := noteDir
	noteDir = func() (string, error) { return tmp, nil }
	t.Cleanup(func() { noteDir = origDir })

	// Start real runApp on a free port with --no-browser.
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	var out1 bytes.Buffer
	errCh1 := make(chan error, 1)
	go func() {
		errCh1 <- runApp(ctx1, slog.New(slog.DiscardHandler), []string{"--addr", "127.0.0.1:0", "--no-browser"}, &out1)
	}()

	// Wait for app.json note to appear and prove liveness.
	var n1 note
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		n1, err = readNote()
		if err == nil {
			if _, ok := running(context.Background(), n1); ok {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if n1.Token == "" {
		t.Fatalf("app.json note never became live; out=%s", out1.String())
	}

	// Check 0600 permissions on Unix.
	if runtime.GOOS != "windows" {
		p, _ := notePath()
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("app.json perms = %04o, want 0600", perm)
		}
	}

	// Starting a second rud app detects the first one via HMAC proof-of-life and exits immediately.
	var out2 bytes.Buffer
	if err := runApp(context.Background(), slog.New(slog.DiscardHandler), []string{"--addr", "127.0.0.1:0", "--no-browser"}, &out2); err != nil {
		t.Fatalf("second runApp: %v", err)
	}
	if !strings.Contains(out2.String(), "já estava aberto") {
		t.Errorf("second runApp output = %q, want 'já estava aberto'", out2.String())
	}

	// Connect MCP relay using fromNote (zero token / zero flags!).
	rctx, rcancel := context.WithCancel(context.Background())
	defer rcancel()
	cTrans, sTrans := mcp.NewInMemoryTransports()
	relayDone := make(chan error, 1)
	go func() { relayDone <- relay(rctx, fromNote, sTrans) }()
	c := mcp.NewClient(&mcp.Implementation{Name: "app-discovery-test", Version: "0"}, nil)
	cs, err := c.Connect(rctx, cTrans, nil)
	if err != nil {
		t.Fatalf("relay fromNote connect: %v", err)
	}
	res, err := cs.CallTool(rctx, &mcp.CallToolParams{Name: "ru_list_codes"})
	if err != nil || res.IsError {
		t.Fatalf("relay fromNote call 1: err=%v res=%+v", err, res)
	}

	// Stop first rud app -> note is removed.
	cancel1()
	if err := <-errCh1; err != nil {
		t.Fatalf("runApp 1 exit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "rud", "app.json")); !os.IsNotExist(err) {
		t.Errorf("expected app.json to be removed after stop, stat err=%v", err)
	}

	// Start a new rud app (new port, new token) -> existing MCP relay picks it up automatically!
	ctx3, cancel3 := context.WithCancel(context.Background())
	defer cancel3()
	var out3 bytes.Buffer
	errCh3 := make(chan error, 1)
	go func() {
		errCh3 <- runApp(ctx3, slog.New(slog.DiscardHandler), []string{"--addr", "127.0.0.1:0", "--no-browser"}, &out3)
	}()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if n3, err := readNote(); err == nil && n3.Token != n1.Token {
			if _, ok := running(context.Background(), n3); ok {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	res2, err := cs.CallTool(rctx, &mcp.CallToolParams{Name: "ru_list_codes"})
	if err != nil || res2.IsError {
		t.Fatalf("relay fromNote after app restart: err=%v res=%+v", err, res2)
	}
	cs.Close()
	rcancel()
	<-relayDone
	cancel3()
	<-errCh3

	// A hijacked port that does not know the note's token MUST fail proof-of-life and NEVER receive the token.
	var sawToken bool
	impostor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "secret-note-token") || strings.Contains(r.URL.RawQuery, "secret-note-token") {
			sawToken = true
		}
		answer(w, http.StatusOK, openState{Rud: "fake", Proof: "wrong"})
	}))
	defer impostor.Close()
	if err := writeNote(note{URL: impostor.URL + "/mcp", Token: "secret-note-token"}); err != nil {
		t.Fatal(err)
	}
	if _, err := fromNote(context.Background()); err == nil {
		t.Fatal("fromNote accepted impostor without valid HMAC proof")
	}
	if sawToken {
		t.Fatal("impostor received bearer token during liveness probe")
	}

	// Non-loopback --addr is refused by runApp.
	if err := runApp(context.Background(), slog.New(slog.DiscardHandler), []string{"--addr", "0.0.0.0:8080", "--no-browser"}, io.Discard); err == nil {
		t.Fatal("runApp accepted non-loopback 0.0.0.0:8080")
	}

	// Busy default port falls back cleanly when --addr is omitted.
	busyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busyLn.Close()
	origAddr := appAddr
	appAddr = busyLn.Addr().String()
	t.Cleanup(func() { appAddr = origAddr })
	// Clear impostor note so fallback instance starts fresh.
	_ = os.Remove(filepath.Join(tmp, "rud", "app.json"))
	ctx4, cancel4 := context.WithCancel(context.Background())
	defer cancel4()
	errCh4 := make(chan error, 1)
	go func() {
		errCh4 <- runApp(ctx4, slog.New(slog.DiscardHandler), []string{"--no-browser"}, io.Discard)
	}()
	deadline = time.Now().Add(5 * time.Second)
	var fellBack bool
	for time.Now().Before(deadline) {
		if n4, err := readNote(); err == nil && n4.URL != "http://"+busyLn.Addr().String()+"/mcp" {
			if _, ok := running(context.Background(), n4); ok {
				fellBack = true
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel4()
	<-errCh4
	if !fellBack {
		t.Fatal("runApp did not fall back to a free port when default appAddr was busy")
	}
}
