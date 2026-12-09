package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

	// Unauthenticated gets 401.
	resp, _ := doJSON(t, http.MethodGet, srv.URL+"/v1/lists", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth = %d, want 401", resp.StatusCode)
	}

	// Search CAE code table.
	resp, raw := doJSON(t, http.MethodGet, srv.URL+"/v1/lists/cae?q=62100", testToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "62100") {
		t.Fatalf("get-list cae = %d: %s", resp.StatusCode, raw)
	}

	// Validate NISS.
	resp, raw = doJSON(t, http.MethodPost, srv.URL+"/v1/tools/niss/validate", testToken, map[string]string{"niss": "11234567892"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"kind":"worker"`) {
		t.Fatalf("validate-niss = %d: %s", resp.StatusCode, raw)
	}

	// Invalid Anexo C returns 422 on build and NEVER echoes worker NISS.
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
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"totalTrainingHours":35`) {
		t.Fatalf("summarize = %d: %s", resp.StatusCode, raw)
	}

	// Live MCP end-to-end.
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token: testToken}},
	}, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	defer cs.Close()

	tools := map[string]bool{}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools[tool.Name] = true
	}
	for _, want := range []string{"ru_list_codes", "ru_get_list", "ru_validate_niss", "ru_validate_anexoc", "ru_build_anexoc", "ru_parse_anexoc", "ru_summarize_anexoc"} {
		if !tools[want] {
			t.Errorf("missing MCP tool %q", want)
		}
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ru_summarize_anexoc",
		Arguments: map[string]any{"xml": built.XML},
	})
	if err != nil || res.IsError {
		t.Fatalf("MCP ru_summarize_anexoc failed: err=%v res=%+v", err, res)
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
