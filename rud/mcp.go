package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func stdio(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	address := fs.String("url", "http://127.0.0.1:8080/mcp", "the running rud's MCP address")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("mcp takes no positional arguments")}
	}

	token := os.Getenv("RUD_TOKEN")
	_ = os.Unsetenv("RUD_TOKEN")
	if token == "" {
		return errors.New("set RUD_TOKEN to rud's bearer token")
	}
	if err := checkMCPURL(*address); err != nil {
		return fmt.Errorf("rud's address: %w", err)
	}
	if err := relay(ctx, *address, token, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func checkMCPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Host == "" {
		return errors.New("missing host")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		h := u.Hostname()
		if strings.EqualFold(h, "localhost") {
			return nil
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			return nil
		}
		return errors.New("plain HTTP is refused for non-loopback hosts")
	}
	return fmt.Errorf("unsupported scheme %q", u.Scheme)
}

func relay(ctx context.Context, endpoint, token string, t mcp.Transport) error {
	connect := func(cctx context.Context) (*mcp.ClientSession, error) {
		client := mcp.NewClient(&mcp.Implementation{Name: "rud-mcp", Version: version()}, nil)
		return client.Connect(cctx, &mcp.StreamableClientTransport{
			Endpoint: endpoint,
			HTTPClient: &http.Client{
				Transport: bearerTransport{token: token},
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
		}, nil)
	}

	var mu sync.Mutex
	cs, err := connect(ctx)
	if err != nil {
		return err
	}
	defer func() {
		mu.Lock()
		if cs != nil {
			_ = cs.Close()
		}
		mu.Unlock()
	}()

	getSession := func() *mcp.ClientSession {
		mu.Lock()
		defer mu.Unlock()
		return cs
	}
	reconnect := func(cctx context.Context, broken *mcp.ClientSession) (*mcp.ClientSession, error) {
		mu.Lock()
		defer mu.Unlock()
		if cs != broken && cs != nil {
			return cs, nil
		}
		if cs != nil {
			_ = cs.Close()
			cs = nil
		}
		next, err := connect(cctx)
		if err != nil {
			return nil, err
		}
		cs = next
		return cs, nil
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "rud", Version: version()},
		&mcp.ServerOptions{Instructions: cs.InitializeResult().Instructions})
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			cur := getSession()
			if cur == nil {
				var rerr error
				cur, rerr = reconnect(ctx, nil)
				if rerr != nil {
					return nil, rerr
				}
			}
			res, err := cur.CallTool(ctx, &mcp.CallToolParams{Name: req.Params.Name, Arguments: req.Params.Arguments})
			if err != nil && shouldReconnectRelay(err) {
				next, rerr := reconnect(ctx, cur)
				if rerr != nil {
					return nil, err
				}
				return next.CallTool(ctx, &mcp.CallToolParams{Name: req.Params.Name, Arguments: req.Params.Arguments})
			}
			return res, err
		})
	}
	return server.Run(ctx, t)
}

func shouldReconnectRelay(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, mcp.ErrConnectionClosed) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "session not found") || strings.Contains(s, "connection closed")
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}
