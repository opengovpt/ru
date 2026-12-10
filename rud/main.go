// Command rud exposes Portugal's Relatório Único Anexo C (github.com/opengovpt/ru) as a local browser app,
// an HTTP API (OpenAPI 3.1/3.0.3), an MCP server, and a local CLI validator.
//
//	rud app      on your own computer: serve the API and open rud's page in your browser to validate
//	             and summarize Anexo C XML files locally; running rud with no arguments does the same
//	rud serve    serve the HTTP API and MCP endpoint (/mcp)
//	rud openapi  print the OpenAPI document (3.1, or 3.0.3 with --3.0)
//	rud mcp      relay a running rud's MCP tools over stdin/stdout (finds rud app automatically)
//	rud check    parse, validate and summarize a Relatório Único Anexo C XML file (or '-' for stdin)
//	rud version  print rud's version
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ru"
)

// exitError carries an explicit exit code (1 = Anexo C validation failed, 2 = usage/operational error).
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// With no command (e.g. double-clicking the downloaded binary), rud runs as rud app.
	cmd, args := "app", []string(nil)
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	ctx, stop := untilAskedToEnd(context.Background())
	defer stop()

	var err error
	switch cmd {
	case "app":
		err = runApp(ctx, log, args, os.Stderr)
	case "serve":
		err = serve(ctx, log, args)
	case "openapi":
		err = openapi(args)
	case "mcp":
		err = stdio(ctx, args)
	case "check":
		err = runCheck(args)
	case "version", "--version":
		fmt.Printf("rud %s\n", version())
	default:
		err = &exitError{code: 2, err: fmt.Errorf("unknown command %q: rud app | serve | openapi | mcp | check | version", cmd)}
	}
	if err != nil {
		code := 2
		var ee *exitError
		if errors.As(err, &ee) {
			code = ee.code
		}
		log.Error(err.Error())
		os.Exit(code)
	}
}

// untilAskedToEnd returns a context cancelled on Ctrl-C, SIGTERM, or closing the terminal window (SIGHUP).
// Started under nohup, SIGHUP remains ignored as usual.
func untilAskedToEnd(ctx context.Context) (context.Context, context.CancelFunc) {
	asks := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		asks = append(asks, syscall.SIGHUP)
	}
	return signal.NotifyContext(ctx, asks...)
}

func validateToken(token string) error {
	if len(token) < 24 {
		return errors.New("set RUD_TOKEN to at least 24 characters (openssl rand -hex 24)")
	}
	if strings.TrimSpace(token) != token {
		return errors.New("RUD_TOKEN must not start or end with whitespace")
	}
	distinct := map[rune]struct{}{}
	for _, r := range token {
		if r < 0x20 || r == 0x7f {
			return errors.New("RUD_TOKEN must not contain control characters")
		}
		distinct[r] = struct{}{}
	}
	if len(distinct) < 8 || isPeriodicToken(token) {
		return errors.New("RUD_TOKEN is too weak (use openssl rand -hex 24)")
	}
	return nil
}

func isPeriodicToken(s string) bool {
	for p := 1; p <= len(s)/2 && p <= 8; p++ {
		if len(s)%p != 0 {
			continue
		}
		if strings.Repeat(s[:p], len(s)/p) == s {
			return true
		}
	}
	return false
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return loopback(host)
}

func serve(ctx context.Context, log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on (use TLS proxy for non-loopback)")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("serve takes no positional arguments")}
	}

	token := os.Getenv("RUD_TOKEN")
	_ = os.Unsetenv("RUD_TOKEN")
	if err := validateToken(token); err != nil {
		return &exitError{code: 2, err: err}
	}
	if !isLoopbackAddr(*addr) {
		log.Warn("binding non-loopback address over plain HTTP; place TLS in front for remote callers", "addr", *addr)
	}
	_, h := newService(token, log)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	return serveOn(ctx, log, ln, h)
}

func serveOn(ctx context.Context, log *slog.Logger, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	log.Info("listening", "addr", ln.Addr().String())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func openapi(args []string) error {
	fs := flag.NewFlagSet("openapi", flag.ExitOnError)
	v30 := fs.Bool("3.0", false, "write OpenAPI 3.0.3 instead of 3.1")
	server := fs.String("server", "", "rud's public URL for the OpenAPI servers block")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("openapi takes no positional arguments")}
	}

	s, _ := newService("token", slog.New(slog.DiscardHandler))
	if *server != "" {
		s.api.OpenAPI().Servers = []*huma.Server{{URL: *server}}
	}
	var b []byte
	var err error
	if *v30 {
		b, err = s.api.OpenAPI().Downgrade()
	} else {
		b, err = json.Marshal(s.api.OpenAPI())
	}
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return &exitError{code: 2, err: errors.New("usage: rud check <file.xml | ->")}
	}
	var r io.Reader
	if fs.Arg(0) == "-" {
		r = os.Stdin
	} else {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return &exitError{code: 2, err: err}
		}
		defer f.Close()
		r = f
	}

	a, err := ru.Read(r)
	if err != nil {
		return &exitError{code: 2, err: err}
	}
	probs := problemsToDTO(a.Check())
	report := struct {
		Valid    bool          `json:"valid"`
		Problems []ProblemDTO  `json:"problems"`
		Summary  AnexoCSummary `json:"summary"`
	}{
		Valid:    len(probs) == 0,
		Problems: probs,
		Summary:  summarizeAnexoC(a),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return &exitError{code: 2, err: err}
	}
	if !report.Valid {
		return &exitError{code: 1, err: errors.New("Anexo C validation failed")}
	}
	return nil
}
