package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunMCPCheckValidatesDiscoverAndTools(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.Header.Get("MCP-Protocol-Version") != mcpCheckProtocolVersion {
			http.Error(writer, "invalid MCP headers", http.StatusBadRequest)
			return
		}
		var message struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(request.Body).Decode(&message); err != nil {
			http.Error(writer, "invalid JSON", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		switch message.Method {
		case "server/discover":
			_, _ = writer.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"supportedVersions":["2026-07-28"],"ttlMs":300000,"cacheScope":"public"}}`))
		case "tools/list":
			_, _ = writer.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"lookup","description":"Look up a record","inputSchema":{"type":"object"}}],"ttlMs":300000,"cacheScope":"public"}}`))
		default:
			http.Error(writer, "unknown method", http.StatusNotFound)
		}
	}))
	defer server.Close()

	report, err := runMCPCheck(context.Background(), server.URL, "/mcp", "secret-token", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.ProtocolVersion != mcpCheckProtocolVersion || report.ToolCount != 1 || len(report.Findings) != 0 {
		t.Fatalf("report = %#v", report)
	}
}

func TestRunMCPCheckRejectsMissingToolDescription(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var message struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(request.Body).Decode(&message)
		writer.Header().Set("Content-Type", "application/json")
		if message.Method == "server/discover" {
			_, _ = writer.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"supportedVersions":["2026-07-28"],"ttlMs":300000,"cacheScope":"public"}}`))
			return
		}
		_, _ = writer.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"lookup","inputSchema":{"type":"object"}}],"ttlMs":300000,"cacheScope":"public"}}`))
	}))
	defer server.Close()

	report, err := runMCPCheck(context.Background(), server.URL, "/mcp", "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || !strings.Contains(strings.Join(report.Findings, "\n"), "no description") {
		t.Fatalf("report = %#v", report)
	}
}
