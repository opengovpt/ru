package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/opengovpt/ru"
)

const testToken = "rud-test-token-0123456789abcdef"

func doJSON(t *testing.T, method, url, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func validAnexoC() AnexoCDTO {
	return AnexoCDTO{
		Application: ApplicationDTO{Name: "rud-test", Version: "1.0", Company: "Exemplo, Lda."},
		Year:        ru.ReferenceYear,
		Entity:      100001,
		Name:        "Exemplo, Lda.",
		HadWorkers:  true,
		CAE:         "62100",
		Trainings: []TrainingDTO{{
			Area: "481", Modality: "08", Hours: 35, Provider: "07", Level: "04",
		}},
		Workers: []WorkerDTO{{
			Scheme: "1", NISS: "11234567892", Name: "Ana Exemplo Teste", Situation: "01",
			Records: []RecordDTO{{
				Training: 1, Initiative: "01", Schedule: "01", Certificate: "03", Periods: []string{"01"},
			}},
		}},
	}
}

func TestHTTPAndMCPEndToEnd(t *testing.T) {
	_, h := newService(testToken, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Unauthenticated gets 401 with WWW-Authenticate: Bearer.
	resp, _ := doJSON(t, http.MethodGet, srv.URL+"/v1/lists", "", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("unauth = %d hdr=%q, want 401 + WWW-Authenticate Bearer", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// Lowercase bearer scheme accepted per RFC 7235 / 9110.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/lists", nil)
	req.Header.Set("Authorization", "bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("lowercase bearer = %d, want 200", resp.StatusCode)
	}

	// Search CAE code table.
	resp, raw := doJSON(t, http.MethodGet, srv.URL+"/v1/lists/cae?q=62100", testToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "62100") {
		t.Fatalf("get-list cae = %d: %s", resp.StatusCode, raw)
	}

	// Validate NISS (worker and legal_person).
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/tools/niss/validate", testToken, map[string]string{"niss": "11234567892"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"kind":"worker"`) {
		t.Fatalf("validate-niss worker = %d: %s", resp.StatusCode, raw)
	}
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/tools/niss/validate", testToken, map[string]string{"niss": "20000000001"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"kind":"legal_person"`) {
		t.Fatalf("validate-niss legal_person = %d: %s", resp.StatusCode, raw)
	}

	// Invalid Anexo C returns 422 on build, uses lowerCamel JSON paths, and NEVER echoes worker NISS.
	bad := validAnexoC()
	const badNISS = "11234567899"
	bad.Workers[0].NISS = badNISS
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/build", testToken, bad)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad build = %d, want 422: %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), badNISS) {
		t.Fatalf("422 leaked worker NISS: %s", raw)
	}
	if !strings.Contains(string(raw), `"location":"body.workers[0].niss"`) {
		t.Fatalf("expected lowerCamel location body.workers[0].niss, got %s", raw)
	}

	// Unexpected JSON property name must not be echoed.
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/tools/niss/validate", testToken, map[string]string{
		"niss": "11234567892", "NISS_11234567892_SECRET": "x",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || strings.Contains(string(raw), "NISS_11234567892_SECRET") {
		t.Fatalf("unexpected key echoed: %d %s", resp.StatusCode, raw)
	}

	// Build -> Parse -> Summarize round-trip.
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/build", testToken, validAnexoC())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("build = %d: %s", resp.StatusCode, raw)
	}
	var built struct {
		XML string `json:"xml"`
	}
	if err := json.Unmarshal(raw, &built); err != nil || !strings.Contains(built.XML, "anexo_rfc") {
		t.Fatalf("unexpected built XML: %s", raw)
	}

	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/parse", testToken, map[string]string{"xml": built.XML})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "Ana Exemplo Teste") {
		t.Fatalf("parse = %d: %s", resp.StatusCode, raw)
	}

	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/summarize", testToken, map[string]string{"xml": built.XML})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"totalParticipantHours":35`) || !strings.Contains(string(raw), `"totalActionHours":35`) || !strings.Contains(string(raw), `"valid":true`) {
		t.Fatalf("summarize = %d: %s", resp.StatusCode, raw)
	}

	// Live MCP end-to-end + relay test.
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: toRud{find: at(srv.URL+"/mcp", testToken)}},
	}, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	defer cs.Close()

	tools := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools[tool.Name] = tool
	}
	for _, want := range []string{"ru_list_codes", "ru_get_list", "ru_validate_niss", "ru_validate_anexoc", "ru_build_anexoc", "ru_parse_anexoc", "ru_summarize_anexoc"} {
		if tools[want] == nil {
			t.Errorf("missing MCP tool %q", want)
		}
	}
	// Read-only $schema must not appear in MCP input schemas.
	if rawSchema, err := json.Marshal(tools["ru_build_anexoc"].InputSchema); err != nil || strings.Contains(string(rawSchema), `"$schema"`) {
		t.Fatalf("MCP inputSchema should not include $schema: %s", rawSchema)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ru_summarize_anexoc",
		Arguments: map[string]any{"xml": built.XML},
	})
	if err != nil || res.IsError {
		t.Fatalf("MCP ru_summarize_anexoc failed: err=%v res=%+v", err, res)
	}

	// B2: 400 parse/summarize errors must NEVER echo worker names or NISS (HTTP and MCP).
	leakCases := []struct {
		name   string
		xml    string
		secret string
	}{
		{"bare-amp-name", strings.Replace(built.XML, "Ana Exemplo Teste", "Ana &ZacariasQuintela", 1), "ZacariasQuintela"},
		{"bad-int-hours", strings.Replace(built.XML, "<duracao_accao>35</duracao_accao>", "<duracao_accao>NISS 11234567892</duracao_accao>", 1), "11234567892"},
		{"bad-entity-attr", strings.Replace(built.XML, `entidade="100001"`, `entidade="Zacarias Quintela"`, 1), "Zacarias"},
		{"bad-exist-trab", strings.Replace(built.XML, `<exist_trabalhadores>S</exist_trabalhadores>`, `<exist_trabalhadores>Zacarias Quintela</exist_trabalhadores>`, 1), "Zacarias"},
	}
	for _, lc := range leakCases {
		for _, ep := range []string{"/v1/anexoc/parse", "/v1/anexoc/summarize"} {
			r, b := doJSON(t, http.MethodPost, srv.URL+ep, testToken, map[string]string{"xml": lc.xml})
			if r.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s %s = %d, want 400: %s", lc.name, ep, r.StatusCode, b)
			}
			if strings.Contains(string(b), lc.secret) {
				t.Fatalf("%s %s leaked %q in 400: %s", lc.name, ep, lc.secret, b)
			}
		}
		for _, toolName := range []string{"ru_parse_anexoc", "ru_summarize_anexoc"} {
			mr, err := cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      toolName,
				Arguments: map[string]any{"xml": lc.xml},
			})
			if err != nil || !mr.IsError {
				t.Fatalf("MCP %s %s expected IsError=true: err=%v res=%+v", lc.name, toolName, err, mr)
			}
			b, _ := json.Marshal(mr)
			if strings.Contains(string(b), lc.secret) {
				t.Fatalf("MCP %s %s leaked %q: %s", lc.name, toolName, lc.secret, b)
			}
		}
	}

	// S1: registo without periodos_ref parses to "periods": [] (never null), and validates cleanly to domain error.
	pStart := strings.Index(built.XML, "<periodos_ref>")
	pEnd := strings.Index(built.XML, "</periodos_ref>")
	if pStart < 0 || pEnd < 0 {
		t.Fatalf("expected <periodos_ref> in built XML: %s", built.XML)
	}
	noPeriods := built.XML[:pStart] + built.XML[pEnd+len("</periodos_ref>"):]
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/parse", testToken, map[string]string{"xml": noPeriods})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse no periods = %d: %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), `"periods":null`) || !strings.Contains(string(raw), `"periods":[]`) {
		t.Fatalf("expected non-null empty periods array, got %s", raw)
	}
	var parsed AnexoCDTO
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/anexoc/validate", testToken, parsed)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"field":"workers[0].records[0].periods"`) {
		t.Fatalf("validate parsed no-periods = %d: %s", resp.StatusCode, raw)
	}
}

func TestNoWorkersSummaryAndEdgeCases(t *testing.T) {
	// Valid annex with HadWorkers=false.
	noWorkers := AnexoCDTO{
		Application: ApplicationDTO{Name: "rud-test", Version: "1.0", Company: "Exemplo, Lda."},
		Year:        ru.ReferenceYear,
		Entity:      100001,
		Name:        "Exemplo, Lda.",
		HadWorkers:  false,
	}
	var buf bytes.Buffer
	if err := ru.Write(&buf, noWorkers.toRU()); err != nil {
		t.Fatalf("Write no-workers: %v", err)
	}
	a, err := ru.Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	s := summarizeAnexoC(a)
	if !s.Valid || s.HadWorkers || s.DistinctWorkers != 0 || s.TrainingActions != 0 || s.TotalActionHours != 0 || s.TotalParticipantHours != 0 {
		t.Fatalf("unexpected no-workers summary: %+v", s)
	}

	// One worker attending two actions in same area 481: distinctWorkers=1, attendanceRecords=2, actionHours=50, participantHours=50.
	twoActions := ru.AnexoC{
		Application: ru.Application{Name: "rud-test", Version: "1.0", Company: "Exemplo, Lda."},
		Year:        ru.ReferenceYear,
		Entity:      100001,
		Name:        "Exemplo, Lda.",
		HadWorkers:  true,
		CAE:         "62100",
		Trainings: []ru.Training{
			{Area: "481", Modality: "08", Hours: 30, Provider: "07", Level: "04"},
			{Area: "481", Modality: "08", Hours: 20, Provider: "07", Level: "04"},
		},
		Workers: []ru.Worker{{
			Scheme: "1", NISS: "11234567892", Name: "Ana Exemplo Teste", Situation: "01",
			Records: []ru.Record{
				{Training: 1, Initiative: "01", Schedule: "01", Certificate: "03", Periods: []string{"01"}},
				{Training: 2, Initiative: "01", Schedule: "01", Certificate: "03", Periods: []string{"02"}},
			},
		}},
	}
	s2 := summarizeAnexoC(twoActions)
	if !s2.Valid || s2.DistinctWorkers != 1 || s2.AttendanceRecords != 2 || s2.TotalActionHours != 50 || s2.TotalParticipantHours != 50 {
		t.Fatalf("unexpected two-action summary: %+v", s2)
	}
	if len(s2.ByArea) != 1 || s2.ByArea[0].DistinctWorkers != 1 || s2.ByArea[0].AttendanceRecords != 2 || s2.ByArea[0].ActionHours != 50 || s2.ByArea[0].ParticipantHours != 50 {
		t.Fatalf("unexpected area summary: %+v", s2.ByArea)
	}

	// Invalid annex (HadWorkers=false with workers) reports Valid=false in summary.
	invalid := twoActions
	invalid.HadWorkers = false
	if summarizeAnexoC(invalid).Valid {
		t.Fatal("expected Valid=false in summary for inconsistent HadWorkers=false annex")
	}
}

func TestRelayAndTokenAndCheckExitCodes(t *testing.T) {
	// Token validation refuses short, whitespace-padded, or repeated-char tokens.
	for _, badTok := range []string{"short", strings.Repeat(" ", 24), strings.Repeat("a", 24), " " + testToken} {
		if err := validateToken(badTok); err == nil {
			t.Errorf("validateToken(%q) = nil, want error", badTok)
		}
	}
	if err := validateToken(testToken); err != nil {
		t.Fatalf("validateToken(testToken) failed: %v", err)
	}

	// Relay end-to-end via in-memory transport pair.
	_, h := newService(testToken, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Wrong token fails relay connect.
	if err := relay(context.Background(), at(srv.URL+"/mcp", "wrong-token-0123456789abcdef"), nil); err == nil {
		t.Fatal("expected relay with wrong token to fail")
	}

	// Right token forwards tools cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientT, serverT := mcp.NewInMemoryTransports()
	relayDone := make(chan error, 1)
	go func() {
		relayDone <- relay(ctx, at(srv.URL+"/mcp", testToken), serverT)
	}()
	c := mcp.NewClient(&mcp.Implementation{Name: "relay-test", Version: "0.0.1"}, nil)
	cs, err := c.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect through relay: %v", err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ru_validate_niss",
		Arguments: map[string]any{"niss": "11234567892"},
	})
	if err != nil || res.IsError {
		t.Fatalf("relay tool call failed: err=%v res=%+v", err, res)
	}
	_ = cs.Close()
	cancel()
	<-relayDone

	// rud check exit codes: 0 valid, 1 invalid annex, 2 operational/parse/missing error.
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := ru.Write(&buf, validAnexoC().toRU()); err != nil {
		t.Fatal(err)
	}
	validPath := filepath.Join(dir, "valid.xml")
	if err := os.WriteFile(validPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidPath := filepath.Join(dir, "invalid.xml")
	badXML := strings.Replace(buf.String(), "11234567892", "11234567899", 1)
	if err := os.WriteFile(invalidPath, []byte(badXML), 0o600); err != nil {
		t.Fatal(err)
	}
	malformedPath := filepath.Join(dir, "malformed.xml")
	if err := os.WriteFile(malformedPath, []byte("<not-closed"), 0o600); err != nil {
		t.Fatal(err)
	}

	checkCode := func(args ...string) int {
		err := runCheck(args)
		if err == nil {
			return 0
		}
		var ee *exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		return -1
	}
	if got := checkCode(validPath); got != 0 {
		t.Errorf("runCheck(valid) code = %d, want 0", got)
	}
	if got := checkCode(invalidPath); got != 1 {
		t.Errorf("runCheck(invalid) code = %d, want 1", got)
	}
	if got := checkCode(malformedPath); got != 2 {
		t.Errorf("runCheck(malformed) code = %d, want 2", got)
	}
	if got := checkCode(filepath.Join(dir, "missing.xml")); got != 2 {
		t.Errorf("runCheck(missing) code = %d, want 2", got)
	}
	if got := checkCode(); got != 2 {
		t.Errorf("runCheck(no args) code = %d, want 2", got)
	}
}

func TestOpenAPIGeneration(t *testing.T) {
	s, _ := newService(testToken, slog.New(slog.DiscardHandler))
	if b, err := json.Marshal(s.api.OpenAPI()); err != nil || !strings.Contains(string(b), `"3.1.0"`) {
		t.Fatalf("OpenAPI 3.1 failed: %v", err)
	}
	if b, err := s.api.OpenAPI().Downgrade(); err != nil || !strings.Contains(string(b), `"3.0.3"`) {
		t.Fatalf("OpenAPI 3.0.3 failed: %v", err)
	}
}

func TestRound2AdversarialFixes(t *testing.T) {
	_, h := newService(testToken, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(h)
	defer srv.Close()

	// 1. Dotted unknown JSON property names must NEVER echo worker names or NISS over HTTP or MCP.
	httpProbes := []struct {
		name string
		path string
		body string
	}{
		{"top-level-dotted", "/v1/anexoc/parse", `{"xml":"<x/>","Zacarias.Quintela.19876543218":1}`},
		{"top-level-bracket-niss", "/v1/anexoc/parse", `{"xml":"<x/>","workers[19876543218]":1}`},
		{"top-level-body-prefix", "/v1/anexoc/parse", `{"xml":"<x/>","body.Zacarias.19876543218":1}`},
		{"nested-worker-dotted", "/v1/anexoc/build", `{"application":{"name":"x","version":"1","company":"501442600"},"year":2025,"entity":501442600,"name":"Co","hadWorkers":true,"cae":"62010","trainings":[],"workers":[{"scheme":1,"niss":"11234567892","name":"A","situation":"01","Quintela.19876543218.x":1}]}`},
		{"nested-records-bracket-niss", "/v1/anexoc/validate", `{"application":{"name":"x","version":"1","company":"501442600"},"year":2025,"entity":501442600,"name":"Co","hadWorkers":true,"cae":"62010","trainings":[],"workers":[{"scheme":1,"niss":"11234567892","name":"A","situation":"01","records[19876543218]":1}]}`},
		{"nested-trainings-bracket-niss", "/v1/anexoc/validate", `{"application":{"name":"x","version":"1","company":"501442600","trainings[19876543218]":1},"year":2025,"entity":501442600,"name":"Co","hadWorkers":false,"cae":"62010","trainings":[],"workers":[]}`},
		{"validate-worker-dotted", "/v1/anexoc/validate", `{"application":{"name":"x","version":"1","company":"501442600"},"year":2025,"entity":501442600,"name":"Co","hadWorkers":true,"cae":"62010","trainings":[],"workers":[{"scheme":1,"niss":"11234567892","name":"A","situation":"01","Zacarias.19876543218":1}]}`},
		{"float-entity-overflow", "/v1/anexoc/validate", `{"application":{"name":"x","version":"1","company":"501442600"},"year":2025,"entity":19876543218.0,"name":"Co","hadWorkers":false,"cae":"62010","trainings":[],"workers":[]}`},
		{"exp-entity-overflow", "/v1/anexoc/build", `{"application":{"name":"x","version":"1","company":"501442600"},"year":2025,"entity":1e30,"name":"Co","hadWorkers":false,"cae":"62010","trainings":[],"workers":[]}`},
		{"bad-json-syntax-byte", "/v1/anexoc/parse", `Zacarias`},
	}
	for _, tc := range httpProbes {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		s := string(raw)
		for _, secret := range []string{"Zacarias", "Quintela", "19876543218", "AnexoCDTO", "1e30", "'Z'"} {
			if strings.Contains(s, secret) {
				t.Errorf("%s leaked %q in HTTP %d response: %s", tc.name, secret, resp.StatusCode, s)
			}
		}
	}

	// Same dotted-key probes over MCP + relay.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cTrans, sTrans := mcp.NewInMemoryTransports()
	relayDone := make(chan error, 1)
	go func() { relayDone <- relay(ctx, at(srv.URL+"/mcp", testToken), sTrans) }()
	c := mcp.NewClient(&mcp.Implementation{Name: "r2-test", Version: "0"}, nil)
	cs, err := c.Connect(ctx, cTrans, nil)
	if err != nil {
		t.Fatalf("connect relay: %v", err)
	}
	for _, mcpArgs := range []map[string]any{
		{"xml": "<x/>", "Zacarias.Quintela.19876543218": 1},
		{"xml": "<x/>", "workers[19876543218]": 1},
		{"xml": "<x/>", "body.Zacarias.19876543218": 1},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{
			Name:      "ru_parse_anexoc",
			Arguments: mcpArgs,
		})
		if err != nil || !res.IsError {
			t.Fatalf("expected MCP error for %v, got err=%v res=%+v", mcpArgs, err, res)
		}
		outText := res.Content[0].(*mcp.TextContent).Text
		for _, secret := range []string{"Zacarias", "Quintela", "19876543218", `"location":"body"`} {
			if strings.Contains(outText, secret) {
				t.Errorf("MCP unexpected prop %v leaked %q: %s", mcpArgs, secret, outText)
			}
		}
	}

	// Malformed JSON, duplicate case-folded keys, bad _meta, bad initialize params, and invalid
	// tools/call shapes sent straight to /mcp must NEVER echo caller PII (worker names or NISS).
	for _, tc := range []struct {
		name string
		body string
	}{
		{"malformed JSON", `{"jsonrpc":"2.0", Zacarias 19876543218`},
		{"non-string tools/call name", `{"jsonrpc":"2.0","id":9007199254740993,"method":"tools/call","params":{"name":123,"arguments":{"workers":[{"name":"Zacarias","niss":"19876543218"}]}}}`},
		{"duplicate case-folded Method key", `{"jsonrpc":"2.0","id":1,"method":"tools/call","Method":"ping","params":{"name":5,"arguments":{"workers":[{"name":"Zacarias","niss":"19876543218"}]}}}`},
		{"malformed _meta inside params", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ru_parse_anexoc","_meta":5,"arguments":{"workers":[{"name":"Zacarias","niss":"19876543218"}]}}}`},
		{"string initialize params", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":"Zacarias 19876543218"}`},
		{"non-object tools/call params", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":"Zacarias 19876543218"}`},
		{"non-object tools/call arguments", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ru_parse_anexoc","arguments":"Zacarias 19876543218"}}`},
	} {
		badMCPReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(tc.body))
		badMCPReq.Header.Set("Content-Type", "application/json")
		badMCPReq.Header.Set("Accept", "application/json, text/event-stream")
		badMCPReq.Header.Set("Authorization", "Bearer "+testToken)
		badMCPResp, err := http.DefaultClient.Do(badMCPReq)
		if err != nil {
			t.Fatalf("%s POST: %v", tc.name, err)
		}
		badMCPBody, _ := io.ReadAll(badMCPResp.Body)
		badMCPResp.Body.Close()
		if badMCPResp.StatusCode < 400 && !bytes.Contains(badMCPBody, []byte(`"error"`)) && !bytes.Contains(badMCPBody, []byte(`"isError":true`)) {
			t.Errorf("%s expected HTTP 4xx, JSON-RPC error, or MCP isError, got HTTP %d: %s", tc.name, badMCPResp.StatusCode, badMCPBody)
		}
		if tc.name == "non-string tools/call name" && !bytes.Contains(badMCPBody, []byte(`9007199254740993`)) {
			t.Errorf("64-bit JSON-RPC id was rounded: %s", badMCPBody)
		}
		for _, secret := range []string{"Zacarias", "19876543218"} {
			if strings.Contains(string(badMCPBody), secret) {
				t.Errorf("%s leaked %q (HTTP %d): %s", tc.name, secret, badMCPResp.StatusCode, badMCPBody)
			}
		}
	}

	cs.Close()
	cancel()
	<-relayDone

	// Verify real SEP-2575 (2026-07-28) SSE streaming (subscriptions/listen) commits headers and
	// flushes notifications/subscriptions/acknowledged immediately without hanging.
	const sepMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	listenCtx, listenCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer listenCancel()
	listenReq, _ := http.NewRequestWithContext(listenCtx, http.MethodPost, srv.URL+"/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":7,"method":"subscriptions/listen","params":{`+sepMeta+`,"notifications":{"toolsListChanged":true}}}`))
	listenReq.Header.Set("Content-Type", "application/json")
	listenReq.Header.Set("Accept", "application/json, text/event-stream")
	listenReq.Header.Set("Authorization", "Bearer "+testToken)
	listenReq.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	listenReq.Header.Set("Mcp-Method", "subscriptions/listen")
	listenResp, err := http.DefaultClient.Do(listenReq)
	if err != nil {
		t.Fatalf("subscriptions/listen hung or failed: %v", err)
	}
	if listenResp.StatusCode != http.StatusOK || !strings.HasPrefix(listenResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("listen: want 200 text/event-stream, got %d %q", listenResp.StatusCode, listenResp.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(listenResp.Body)
	acked := false
	for sc.Scan() {
		if strings.Contains(sc.Text(), "notifications/subscriptions/acknowledged") {
			acked = true
			break
		}
	}
	if !acked {
		t.Fatalf("listen: acknowledged event not flushed before deadline: %v", sc.Err())
	}
	listenCancel()
	listenResp.Body.Close()

	// Verify 4xx JSON-RPC protocol negotiation (-32022) stays 400 application/json with 64-bit id
	// and data.supported intact while dropping caller-controlled data.requested and PII.
	badVer := "2099-Zacarias-19876543218"
	discReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":9007199254740993,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"`+badVer+`"}}}`))
	discReq.Header.Set("Content-Type", "application/json")
	discReq.Header.Set("Accept", "application/json, text/event-stream")
	discReq.Header.Set("Mcp-Protocol-Version", badVer)
	discReq.Header.Set("Mcp-Method", "tools/list")
	discReq.Header.Set("Authorization", "Bearer "+testToken)
	discResp, err := http.DefaultClient.Do(discReq)
	if err != nil {
		t.Fatalf("-32022 request: %v", err)
	}
	discBody, _ := io.ReadAll(discResp.Body)
	discResp.Body.Close()
	if discResp.StatusCode != http.StatusBadRequest || !strings.HasPrefix(discResp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("-32022: want 400 application/json, got %d %q: %s", discResp.StatusCode, discResp.Header.Get("Content-Type"), discBody)
	}
	if strings.Contains(string(discBody), "Zacarias") || strings.Contains(string(discBody), "19876543218") {
		t.Fatalf("-32022 leaked requested version: %s", discBody)
	}
	if !strings.Contains(string(discBody), `"id":9007199254740993`) {
		t.Fatalf("-32022 lost 64-bit id: %s", discBody)
	}
	var negMsg struct {
		Error struct {
			Code int                        `json:"code"`
			Data map[string]json.RawMessage `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(discBody, &negMsg); err != nil || negMsg.Error.Code != -32022 {
		t.Fatalf("-32022 bad JSON-RPC error: err=%v body=%s", err, discBody)
	}
	if _, ok := negMsg.Error.Data["supported"]; !ok {
		t.Fatalf("-32022 dropped data.supported: %s", discBody)
	}
	if _, ok := negMsg.Error.Data["requested"]; ok {
		t.Fatalf("-32022 kept data.requested: %s", discBody)
	}

	// 2. Relay transparently reconnects after session expiry AND survives failed reconnects that
	//    leave cs == nil, then recovers once upstream accepts initialize again (no nil-pointer panic).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	var rejectInit atomic.Bool
	sTmp, _ := newService(testToken, slog.New(slog.DiscardHandler))
	shortMCP := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return sTmp.mcp }, &mcp.StreamableHTTPOptions{
		MaxRequestBodyBytes: maxBody,
		SessionTimeout:      150 * time.Millisecond,
	})
	gated := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectInit.Load() && r.Header.Get("Mcp-Session-Id") == "" {
			http.Error(w, "upstream temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		shortMCP.ServeHTTP(w, r)
	})
	hs1 := &http.Server{Handler: sTmp.requireToken(gated)}
	go func() { _ = hs1.Serve(ln) }()
	defer hs1.Close()

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	cTrans2, sTrans2 := mcp.NewInMemoryTransports()
	relayDone2 := make(chan error, 1)
	go func() { relayDone2 <- relay(ctx2, at("http://"+addr, testToken), sTrans2) }()
	c2 := mcp.NewClient(&mcp.Implementation{Name: "r2-reconnect", Version: "0"}, nil)
	cs2, err := c2.Connect(ctx2, cTrans2, nil)
	if err != nil {
		t.Fatalf("connect expiring relay: %v", err)
	}
	if r1, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err != nil || r1.IsError {
		t.Fatalf("initial call failed: err=%v res=%+v", err, r1)
	}
	// Let the 150ms upstream session expire completely -> reconnect succeeds.
	time.Sleep(300 * time.Millisecond)
	if r2, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err != nil || r2.IsError {
		t.Fatalf("post-expiry relay call did not recover: err=%v res=%+v", err, r2)
	}
	// Let the new session expire AND reject fresh initialize requests:
	// Call 1 sees "session not found" -> reconnect sets cs = nil and fails connect -> cs stays nil.
	// Call 2 exercises the cur == nil guard without panicking.
	time.Sleep(300 * time.Millisecond)
	rejectInit.Store(true)
	if _, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err == nil {
		t.Fatal("expected error when reconnect fails after session expiry (call 1)")
	}
	if _, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err == nil {
		t.Fatal("expected error while cs == nil and initialize still fails (call 2)")
	}
	// Re-enable initialize -> Call 3 reconnects cleanly from cs == nil and succeeds.
	rejectInit.Store(false)
	if r3, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err != nil || r3.IsError {
		t.Fatalf("post-outage recovery from nil session failed: err=%v res=%+v", err, r3)
	}
	// Full server close & restart on the same address also recovers cleanly.
	_ = hs1.Close()
	if _, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err == nil {
		t.Fatal("expected error while upstream is closed")
	}
	ln2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("re-listen %s: %v", addr, err)
	}
	hs2 := &http.Server{Handler: sTmp.requireToken(shortMCP)}
	go func() { _ = hs2.Serve(ln2) }()
	defer hs2.Close()
	if r4, err := cs2.CallTool(ctx2, &mcp.CallToolParams{Name: "ru_list_codes"}); err != nil || r4.IsError {
		t.Fatalf("post-restart recovery failed: err=%v res=%+v", err, r4)
	}
	cs2.Close()
	cancel2()
	<-relayDone2

	// 3. Token validation rejects repeating patterns and embedded control chars.
	for _, weak := range []string{
		strings.Repeat("abcdef", 4),
		strings.Repeat("123456", 4),
		"valid-token-0123456789\nabc",
		"valid-token-0123456789\rabc",
	} {
		if err := validateToken(weak); err == nil {
			t.Errorf("validateToken unexpectedly accepted %q", weak)
		}
	}

	// 4. Summary distinctWorkers matches Check (no silent trimming of NISS).
	a := validAnexoC().toRU()
	a.Workers = append(a.Workers, ru.Worker{Scheme: "8", NISS: " " + a.Workers[0].NISS + " ", Name: "X", Situation: "08"})
	sum := summarizeAnexoC(a)
	if sum.DistinctWorkers != 2 {
		t.Errorf("expected DistinctWorkers=2 matching Check's raw NISS keys, got %d", sum.DistinctWorkers)
	}
}
