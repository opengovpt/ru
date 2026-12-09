// Command rud exposes Portugal's Relatório Único Anexo C (github.com/opengovpt/ru) as an HTTP API
// (OpenAPI 3.1/3.0.3), an MCP server, and a local CLI validator.
//
//	rud serve    serve the HTTP API and MCP endpoint (/mcp)
//	rud openapi  print the OpenAPI document (3.1, or 3.0.3 with --3.0)
//	rud mcp      relay a running rud's MCP tools over stdin/stdout
//	rud check    parse, validate and summarize a Relatório Único Anexo C XML file
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ru"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if len(os.Args) < 2 {
		log.Error("usage: rud serve | openapi | mcp | check")
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "serve":
		err = serve(ctx, log, args)
	case "openapi":
		err = openapi(args)
	case "mcp":
		err = stdio(ctx, args)
	case "check":
		err = runCheck(args)
	default:
		err = fmt.Errorf("unknown command %q: rud serve | openapi | mcp | check", cmd)
	}
	if err != nil {
		log.Error(err.Error())
		os.Exit(1)
	}
}

func serve(ctx context.Context, log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on")
	_ = fs.Parse(args)

	token := os.Getenv("RUD_TOKEN")
	_ = os.Unsetenv("RUD_TOKEN")
	if len(token) < 24 {
		return errors.New("set RUD_TOKEN to at least 24 characters (openssl rand -hex 24)")
	}
	_, h := newService(token, log)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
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
		return errors.New("usage: rud check <file.xml>")
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()

	a, err := ru.Read(f)
	if err != nil {
		return err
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
		return err
	}
	if !report.Valid {
		return errors.New("Anexo C validation failed")
	}
	return nil
}
