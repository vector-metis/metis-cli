package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const mcpCheckProtocolVersion = "2026-07-28"

// MCPCheckReport 是 check-mcp 的稳定机器可读结果。它只包含远端公开的协议和工具元数据，
// 不回显 Authorization、响应正文或任何请求头，便于直接上传到 CI 日志。
type MCPCheckReport struct {
	OK              bool     `json:"ok"`
	Endpoint        string   `json:"endpoint"`
	ProtocolVersion string   `json:"protocolVersion,omitempty"`
	Discovered      bool     `json:"discovered"`
	ToolCount       int      `json:"toolCount"`
	Tools           []string `json:"tools,omitempty"`
	Checks          []string `json:"checks"`
	Findings        []string `json:"findings,omitempty"`
}

type mcpCheckResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type mcpCheckTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func newCheckMCPCommand() *cobra.Command {
	var asJSON bool
	var bearer string
	var timeout time.Duration
	var path string
	command := &cobra.Command{
		Use:   "check-mcp <Streamable HTTP URL>",
		Short: "检查 MCP 提供方协议和工具契约",
		Long:  "发送 server/discover 和 tools/list 请求，校验 MCP 2026-07-28、工具名称、描述和输入 Schema；不会执行工具调用。",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			report, err := runMCPCheck(command.Context(), args[0], path, bearer, timeout)
			if asJSON {
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				if encodeErr := encoder.Encode(report); encodeErr != nil {
					return encodeErr
				}
			} else {
				if writeErr := writeMCPCheckReport(command.OutOrStdout(), report); writeErr != nil {
					return writeErr
				}
			}
			if !report.OK {
				return errors.New("MCP 提供方检查失败")
			}
			return err
		},
	}
	command.Flags().StringVar(&path, "path", "/mcp", "URL 未包含路径时使用的 MCP 路径")
	command.Flags().StringVar(&bearer, "bearer", "", "可选 Bearer 凭据；只用于请求，不会写入输出")
	command.Flags().DurationVar(&timeout, "timeout", 15*time.Second, "每个 MCP 请求的超时时间")
	command.Flags().BoolVar(&asJSON, "json", false, "输出机器可读 JSON")
	return command
}

func runMCPCheck(parent context.Context, rawEndpoint, defaultPath, bearer string, timeout time.Duration) (MCPCheckReport, error) {
	target, err := normalizeMCPCheckTarget(rawEndpoint, defaultPath)
	report := MCPCheckReport{Endpoint: target, Checks: []string{
		"POST Streamable HTTP",
		"MCP-Protocol-Version=2026-07-28",
		"server/discover",
		"tools/list",
		"工具名称、描述和 inputSchema",
	}}
	if err != nil {
		report.Findings = []string{err.Error()}
		return report, nil
	}
	if timeout <= 0 {
		report.Findings = []string{"timeout must be greater than zero"}
		return report, nil
	}
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil}}
	ctx, cancel := context.WithTimeout(parent, timeout*2)
	defer cancel()

	discover, err := mcpCheckRequest(ctx, client, target, 1, "server/discover", nil, bearer)
	if err != nil {
		report.Findings = []string{"server/discover: " + err.Error()}
		return report, nil
	}
	var discoverResult struct {
		SupportedVersions []string `json:"supportedVersions"`
		TTLMS             int64    `json:"ttlMs"`
		CacheScope        string   `json:"cacheScope"`
	}
	if err := json.Unmarshal(discover.Result, &discoverResult); err != nil {
		report.Findings = []string{"server/discover result: " + err.Error()}
		return report, nil
	}
	for _, supported := range discoverResult.SupportedVersions {
		if strings.TrimSpace(supported) == mcpCheckProtocolVersion {
			report.ProtocolVersion = mcpCheckProtocolVersion
			break
		}
	}
	report.Discovered = true
	if report.ProtocolVersion != mcpCheckProtocolVersion || discoverResult.TTLMS < 0 || (discoverResult.CacheScope != "public" && discoverResult.CacheScope != "private") {
		report.Findings = append(report.Findings, fmt.Sprintf("server/discover must support %q and return valid ttlMs/cacheScope", mcpCheckProtocolVersion))
	}

	toolsResponse, err := mcpCheckRequest(ctx, client, target, 2, "tools/list", map[string]any{}, bearer)
	if err != nil {
		report.Findings = append(report.Findings, "tools/list: "+err.Error())
		return report, nil
	}
	var toolsResult struct {
		Tools []mcpCheckTool `json:"tools"`
	}
	if err := json.Unmarshal(toolsResponse.Result, &toolsResult); err != nil {
		report.Findings = append(report.Findings, "tools/list result: "+err.Error())
		return report, nil
	}
	report.ToolCount = len(toolsResult.Tools)
	seen := make(map[string]struct{}, len(toolsResult.Tools))
	for _, tool := range toolsResult.Tools {
		name := strings.TrimSpace(tool.Name)
		report.Tools = append(report.Tools, name)
		if name == "" {
			report.Findings = append(report.Findings, "tools/list contains a tool without name")
			continue
		}
		if _, exists := seen[name]; exists {
			report.Findings = append(report.Findings, fmt.Sprintf("duplicate tool name %q", name))
		}
		seen[name] = struct{}{}
		if strings.TrimSpace(tool.Description) == "" {
			report.Findings = append(report.Findings, fmt.Sprintf("tool %q has no description", name))
		}
		if len(tool.InputSchema) == 0 {
			report.Findings = append(report.Findings, fmt.Sprintf("tool %q has no inputSchema", name))
		}
	}
	sort.Strings(report.Tools)
	report.OK = report.Discovered && report.ProtocolVersion == mcpCheckProtocolVersion && len(report.Findings) == 0
	return report, nil
}

func normalizeMCPCheckTarget(rawEndpoint, defaultPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawEndpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("MCP URL must be an absolute HTTP URL without credentials, query, or fragment")
	}
	path := parsed.Path
	if path == "" {
		path = strings.TrimSpace(defaultPath)
		if path == "" {
			path = "/mcp"
		}
	}
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") || strings.Contains(path, "..") {
		return "", errors.New("MCP URL path is invalid")
	}
	parsed.Path = path
	parsed.RawQuery, parsed.Fragment = "", ""
	return parsed.String(), nil
}

func mcpCheckRequest(ctx context.Context, client *http.Client, target string, id int, method string, params map[string]any, bearer string) (mcpCheckResponse, error) {
	if params == nil {
		params = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": method,
		"_meta":  map[string]any{"protocolVersion": mcpCheckProtocolVersion, "clientCapabilities": map[string]any{}, "clientInfo": map[string]any{"name": "metis-cli", "version": "dev"}},
		"params": params,
	})
	if err != nil {
		return mcpCheckResponse{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return mcpCheckResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", mcpCheckProtocolVersion)
	request.Header.Set("Mcp-Method", method)
	if strings.TrimSpace(bearer) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearer))
	}
	response, err := client.Do(request)
	if err != nil {
		return mcpCheckResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return mcpCheckResponse{}, fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return mcpCheckResponse{}, err
	}
	if strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		raw = lastSSEData(raw)
	}
	var decoded mcpCheckResponse
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return mcpCheckResponse{}, fmt.Errorf("invalid MCP JSON response: %w", err)
	}
	if decoded.Error != nil {
		return mcpCheckResponse{}, fmt.Errorf("JSON-RPC %d: %s", decoded.Error.Code, decoded.Error.Message)
	}
	if decoded.JSONRPC != "2.0" || len(decoded.Result) == 0 || string(decoded.Result) == "null" {
		return mcpCheckResponse{}, errors.New("MCP response has no JSON-RPC result")
	}
	return decoded, nil
}

func lastSSEData(raw []byte) []byte {
	var last []byte
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			last = append(last[:0], strings.TrimSpace(strings.TrimPrefix(line, "data:"))...)
		}
	}
	return last
}

func writeMCPCheckReport(output io.Writer, report MCPCheckReport) error {
	status := "失败"
	if report.OK {
		status = "通过"
	}
	if _, err := fmt.Fprintf(output, "MCP 检查%s：%s\n协议：%s\n工具：%d\n", status, report.Endpoint, report.ProtocolVersion, report.ToolCount); err != nil {
		return err
	}
	for _, finding := range report.Findings {
		if _, err := fmt.Fprintf(output, "  问题：%s\n", finding); err != nil {
			return err
		}
	}
	return nil
}
