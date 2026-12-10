package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"runtime/debug"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/opengovpt/ru"
)

func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

const instructions = `These tools work with Portugal's Relatório Único Anexo C (Relatório Anual da Formação Contínua, reference year 2025).

All operations run locally and never contact the Relatório Único. Use ru_list_codes and ru_get_list (with optional query filter q) to look up official CAE Rev.4, CNAEF areas, modalities, providers, certificates and levels. Use ru_validate_niss to verify Segurança Social NISS numbers. Use ru_build_anexoc to validate an Anexo C and generate the XML file submitted through the Relatório Único launcher or submitRFC. Use ru_parse_anexoc, ru_validate_anexoc and ru_summarize_anexoc to inspect existing XML files.

Anexo C files contain workers' names and Segurança Social numbers (NISS): show the user only what their task requires.`

// maxBody bounds request bodies uniformly at 8 MiB across both HTTP and /mcp.
const maxBody = 8 << 20

// Never repeat caller values, unexpected property names, or raw JSON decode errors
// (may contain worker names or NISS).
func init() {
	huma.DefaultArrayNullable = false
	newError := huma.NewError
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		for i, e := range errs {
			var d *huma.ErrorDetail
			if errors.As(e, &d) {
				d.Value = nil
				if d.Message == "unexpected property" {
					// Always use a fixed location so attacker-controlled keys (including
					// dotted or bracket-indexed keys like "workers[19876543218]") are never echoed.
					d.Location = "body"
				} else if isJSONDecodeError(d.Message) {
					d.Message = "invalid JSON input"
				}
			} else if e != nil && isJSONDecodeError(e.Error()) {
				errs[i] = &huma.ErrorDetail{Location: "body", Message: "invalid JSON input"}
			}
		}
		if isJSONDecodeError(msg) {
			msg = "invalid JSON input"
		}
		return newError(status, msg, errs...)
	}
}

func isJSONDecodeError(s string) bool {
	return strings.HasPrefix(s, "json:") ||
		strings.Contains(s, "cannot unmarshal") ||
		strings.Contains(s, "invalid character") ||
		strings.Contains(s, "invalid escape") ||
		strings.Contains(s, "unexpected end of JSON") ||
		strings.Contains(s, "unexpected EOF")
}

type service struct {
	token    string
	mux      *http.ServeMux
	unlogged func(*http.Request) bool
	api      huma.API
	mcp      *mcp.Server
	log      *slog.Logger
}

func newService(token string, log *slog.Logger) (*service, http.Handler) {
	mux := http.NewServeMux()
	cfg := huma.DefaultConfig("rud", version())
	cfg.Info.Description = "Local HTTP API (OpenAPI) and MCP server for Portugal's Relatório Único Anexo C (reference year 2025): search official code tables, validate NISS, parse, validate, summarize and build Relatório Único Anexo C XML files."
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer": {Type: "http", Scheme: "bearer"},
	}
	cfg.Security = []map[string][]string{{"bearer": {}}}
	api := humago.New(mux, cfg)

	s := &service{
		token: token,
		mux:   mux,
		api:   api,
		mcp: mcp.NewServer(&mcp.Implementation{Name: "rud", Version: version()},
			&mcp.ServerOptions{Instructions: instructions}),
		log: log,
	}

	s.api.UseMiddleware(s.authMiddleware)
	s.registerRoutes()

	// Stateless Streamable HTTP avoids session expiration on idle stdio relays (e.g. desktop AI clients)
	// and avoids retaining idle session state in memory; all rud tools are pure request/response.
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcp }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		MaxRequestBodyBytes: maxBody,
	})
	mux.Handle("/mcp", s.requireToken(scrubMCPErrors(mcpHandler)))

	return s, s.logging(mux)
}

func (s *service) authMiddleware(ctx huma.Context, next func(huma.Context)) {
	if ctx.Operation() == nil {
		next(ctx)
		return
	}
	if !tokenMatch(bearerToken(ctx.Header("Authorization")), s.token) {
		ctx.SetHeader("WWW-Authenticate", `Bearer realm="rud"`)
		huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "valid bearer token required")
		return
	}
	next(ctx)
}

// scrubMCPErrors enforces maxBody on POST /mcp and scrubs any MCP SDK error message on the way out
// without delaying streaming SSE responses (e.g. subscriptions/listen) or breaking JSON-RPC 4xx
// protocol negotiation (e.g. -32022 supported protocol versions).
func scrubMCPErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			if err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}
			if int64(len(raw)) > maxBody {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			if !json.Valid(raw) {
				http.Error(w, "invalid JSON-RPC request", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		sw := &mcpScrubWriter{dst: w, header: make(http.Header), status: http.StatusOK}
		next.ServeHTTP(sw, r)
		sw.finish()
	})
}

type mcpScrubWriter struct {
	dst          http.ResponseWriter
	header       http.Header
	status       int
	wroteHeader  bool
	streamingSSE bool
	lineBuf      bytes.Buffer
	buf          bytes.Buffer
}

func (sw *mcpScrubWriter) Header() http.Header {
	if sw.streamingSSE {
		return sw.dst.Header()
	}
	return sw.header
}

func (sw *mcpScrubWriter) copyHeadersToDst() {
	for k, vv := range sw.header {
		if strings.EqualFold(k, "Content-Length") {
			continue
		}
		sw.dst.Header()[k] = append([]string(nil), vv...)
	}
}

func (sw *mcpScrubWriter) WriteHeader(code int) {
	if sw.wroteHeader {
		return
	}
	sw.wroteHeader = true
	sw.status = code
	ct := strings.ToLower(sw.header.Get("Content-Type"))
	if code < 400 && strings.Contains(ct, "text/event-stream") {
		sw.streamingSSE = true
		sw.copyHeadersToDst()
		sw.dst.WriteHeader(code)
	}
}

func (sw *mcpScrubWriter) Write(p []byte) (int, error) {
	if !sw.wroteHeader {
		sw.WriteHeader(http.StatusOK)
	}
	if !sw.streamingSSE {
		return sw.buf.Write(p)
	}
	_, _ = sw.lineBuf.Write(p)
	for {
		idx := bytes.IndexByte(sw.lineBuf.Bytes(), '\n')
		if idx < 0 {
			break
		}
		line := append([]byte(nil), sw.lineBuf.Next(idx+1)...)
		if _, err := sw.dst.Write(scrubSSELine(line)); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (sw *mcpScrubWriter) Flush() {
	if sw.streamingSSE {
		if f, ok := sw.dst.(http.Flusher); ok {
			f.Flush()
		}
	}
}

func (sw *mcpScrubWriter) finish() {
	if sw.streamingSSE {
		if sw.lineBuf.Len() > 0 {
			_, _ = sw.dst.Write(scrubSSELine(sw.lineBuf.Bytes()))
			sw.lineBuf.Reset()
		}
		if f, ok := sw.dst.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
	sw.copyHeadersToDst()
	body := sw.buf.Bytes()
	ct := strings.ToLower(sw.header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		if sw.status >= 400 {
			if scrubbed, ok := scrubJSONRPCBytes(body); ok {
				sw.dst.WriteHeader(sw.status)
				_, _ = sw.dst.Write(scrubbed)
				return
			}
			sw.dst.Header().Set("Content-Type", "text/plain; charset=utf-8")
			sw.dst.Header().Set("X-Content-Type-Options", "nosniff")
			sw.dst.WriteHeader(sw.status)
			_, _ = io.WriteString(sw.dst, safeMCPHTTPStatus(sw.status)+"\n")
			return
		}
		if bytes.Contains(body, []byte(`"error"`)) {
			if scrubbed, ok := scrubJSONRPCBytes(body); ok {
				body = scrubbed
			}
		}
		sw.dst.WriteHeader(sw.status)
		_, _ = sw.dst.Write(body)
		return
	}
	if sw.status >= 400 {
		sw.dst.Header().Set("Content-Type", "text/plain; charset=utf-8")
		sw.dst.Header().Set("X-Content-Type-Options", "nosniff")
		sw.dst.WriteHeader(sw.status)
		_, _ = io.WriteString(sw.dst, safeMCPHTTPStatus(sw.status)+"\n")
		return
	}
	sw.dst.WriteHeader(sw.status)
	_, _ = sw.dst.Write(body)
}

func safeMCPHTTPStatus(code int) string {
	switch code {
	case http.StatusBadRequest:
		return "invalid JSON-RPC request"
	case http.StatusMethodNotAllowed:
		return "method not allowed"
	case http.StatusRequestEntityTooLarge:
		return "request body too large"
	case http.StatusUnsupportedMediaType:
		return "unsupported media type"
	case http.StatusNotAcceptable:
		return "not acceptable"
	default:
		if s := http.StatusText(code); s != "" {
			return strings.ToLower(s)
		}
		return "request error"
	}
}

func safeJSONRPCMessage(code int64) string {
	switch code {
	case -32700:
		return "parse error"
	case -32600:
		return "invalid request"
	case -32601:
		return "method not found"
	case -32602:
		return "invalid params"
	case -32603:
		return "internal error"
	case -32022:
		return "unsupported protocol version"
	default:
		return "JSON-RPC error"
	}
}

func scrubJSONRPCBytes(raw []byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return raw, false
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return raw, false
	}
	if !scrubJSONRPCValue(v) {
		return raw, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, false
	}
	return out, true
}

func scrubJSONRPCValue(v any) bool {
	changed := false
	switch x := v.(type) {
	case map[string]any:
		if errObj, ok := x["error"].(map[string]any); ok {
			var code int64
			if num, ok := errObj["code"].(json.Number); ok {
				code, _ = num.Int64()
			}
			errObj["message"] = safeJSONRPCMessage(code)
			if code == -32022 {
				if data, ok := errObj["data"].(map[string]any); ok {
					if sup, ok := data["supported"]; ok {
						errObj["data"] = map[string]any{"supported": sup}
					} else {
						delete(errObj, "data")
					}
				} else {
					delete(errObj, "data")
				}
			} else {
				delete(errObj, "data")
			}
			changed = true
		}
	case []any:
		for _, item := range x {
			if scrubJSONRPCValue(item) {
				changed = true
			}
		}
	}
	return changed
}

func scrubSSELine(line []byte) []byte {
	hasLF := bytes.HasSuffix(line, []byte("\n"))
	body := bytes.TrimSuffix(line, []byte("\n"))
	hasCR := bytes.HasSuffix(body, []byte("\r"))
	body = bytes.TrimSuffix(body, []byte("\r"))
	if !bytes.HasPrefix(body, []byte("data:")) {
		return line
	}
	payload := bytes.TrimSpace(body[len("data:"):])
	if !bytes.Contains(payload, []byte(`"error"`)) {
		return line
	}
	scrubbed, ok := scrubJSONRPCBytes(payload)
	if !ok {
		return line
	}
	out := make([]byte, 0, len(scrubbed)+8)
	out = append(out, "data: "...)
	out = append(out, scrubbed...)
	if hasCR {
		out = append(out, '\r')
	}
	if hasLF {
		out = append(out, '\n')
	}
	return out
}

func (s *service) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tokenMatch(bearerToken(r.Header.Get("Authorization")), s.token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="rud"`)
			http.Error(w, "valid bearer token required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *service) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		if s.unlogged != nil && s.unlogged(r) && rw.status < 400 {
			return
		}
		s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rw.status, "dur", time.Since(start).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func bearerToken(hdr string) string {
	const prefix = "bearer "
	if len(hdr) < len(prefix) || !strings.EqualFold(hdr[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(hdr[len(prefix):])
}

func tokenMatch(got, want string) bool {
	if want == "" {
		return false
	}
	gh := sha256.Sum256([]byte(got))
	wh := sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(gh[:], wh[:]) == 1
}

func add[I, O any](s *service, op huma.Operation, run func(context.Context, *I) (*O, error)) {
	op.MaxBodyBytes = maxBody
	huma.Register(s.api, op, func(ctx context.Context, in *I) (*O, error) {
		out, err := run(ctx, in)
		return out, s.httpError(err, true)
	})

	t := reflect.TypeFor[I]()
	body, hasBody := t.FieldByName("Body")
	if hasBody {
		t = body.Type
	}
	reg := s.api.OpenAPI().Components.Schemas
	inHint, outHint := op.OperationID+"Request", op.OperationID+"Response"
	rules := reg.Schema(t, false, inHint)
	result, _ := reflect.TypeFor[O]().FieldByName("Body")

	destructive, openWorld := false, false
	inSchema := inlineSchema(reg, t, inHint)
	stripReadOnlyProps(inSchema)
	s.mcp.AddTool(&mcp.Tool{
		Name:         "ru_" + strings.ReplaceAll(op.OperationID, "-", "_"),
		Title:        op.Summary,
		Description:  op.Description,
		InputSchema:  inSchema,
		OutputSchema: inlineSchema(reg, result.Type, outHint),
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			IdempotentHint:  true,
			DestructiveHint: &destructive,
			OpenWorldHint:   &openWorld,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		in := new(I)
		target := any(in)
		if hasBody {
			target = reflect.ValueOf(in).Elem().FieldByName("Body").Addr().Interface()
		}
		args := req.Params.Arguments
		if len(args) > maxBody {
			return toolError(huma.Error413RequestEntityTooLarge("request body exceeds maximum allowed size")), nil
		}
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		var raw any
		if err := json.Unmarshal(args, &raw); err != nil {
			return toolError(huma.Error400BadRequest("the arguments are not valid JSON")), nil
		}
		res := &huma.ValidateResult{}
		huma.Validate(reg, rules, huma.NewPathBuffer(make([]byte, 0, 128), 0), huma.ModeWriteToServer, raw, res)
		if len(res.Errors) > 0 {
			se := huma.Error422UnprocessableEntity("validation failed", res.Errors...)
			// Over MCP, tool arguments are the root object (no HTTP "body" wrapper), so clear
			// the fixed "body" location placed on unexpected properties by huma.NewError.
			var m *huma.ErrorModel
			if errors.As(se, &m) {
				for _, d := range m.Errors {
					if d != nil && d.Message == "unexpected property" {
						d.Location = ""
					}
				}
			}
			return toolError(se), nil
		}
		if err := json.Unmarshal(args, target); err != nil {
			return toolError(huma.Error400BadRequest("the arguments do not fit the tool's input")), nil
		}
		out, err := run(ctx, in)
		if err != nil {
			return toolError(s.httpError(err, false)), nil
		}
		b := reflect.ValueOf(out).Elem().FieldByName("Body").Interface()
		j, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(j)}},
			StructuredContent: json.RawMessage(j),
		}, nil
	})
}

func toolError(err error) *mcp.CallToolResult {
	text := err.Error()
	var m *huma.ErrorModel
	if errors.As(err, &m) {
		if b, e := json.Marshal(m); e == nil {
			text = string(b)
		}
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func (s *service) httpError(err error, httpBodyPrefix bool) error {
	if err == nil {
		return nil
	}
	var se huma.StatusError
	if errors.As(err, &se) {
		return err
	}
	var problems ru.Problems
	if errors.As(err, &problems) {
		details := make([]error, len(problems))
		for i, p := range problems {
			loc := jsonFieldPath(p.Field)
			if httpBodyPrefix && loc != "" {
				loc = "body." + loc
			}
			details[i] = &huma.ErrorDetail{Location: loc, Message: p.Message}
		}
		return huma.Error422UnprocessableEntity("Anexo C validation failed", details...)
	}
	// Never echo raw ru.Read / XML / strconv error strings that may contain worker names or NISS.
	var syn *xml.SyntaxError
	if errors.As(err, &syn) {
		return huma.Error400BadRequest(fmt.Sprintf("invalid Anexo C XML syntax at line %d", syn.Line))
	}
	return huma.Error400BadRequest("invalid Anexo C XML")
}

func stripReadOnlyProps(schema map[string]any) {
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return
	}
	delete(props, "$schema")
}

func inlineSchema(reg huma.Registry, t reflect.Type, hint string) map[string]any {
	var m map[string]any
	b, _ := json.Marshal(reg.Schema(t, false, hint))
	_ = json.Unmarshal(b, &m)
	defs := reg.Map()
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				if d, ok := defs[strings.TrimPrefix(ref, "#/components/schemas/")]; ok {
					var dm map[string]any
					b, _ := json.Marshal(d)
					_ = json.Unmarshal(b, &dm)
					return walk(dm)
				}
			}
			for k, e := range x {
				x[k] = walk(e)
			}
			return x
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}
			return x
		}
		return v
	}
	walk(m)
	return m
}
