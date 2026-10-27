package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/vector-metis/metis-sdk-contracts/openapipreview"
)

func newPreviewOpenAPICommand() *cobra.Command {
	var asJSON bool
	var baseURL string
	command := &cobra.Command{
		Use:   "preview-openapi <OpenAPI YAML or JSON>",
		Short: "预览 OpenAPI 转虚拟 MCP 的工具和风险",
		Long:  "离线解析 OpenAPI 3.0/3.1，展示 operationId、方法、路径、读写风险和摘要；不会访问 server URL、执行请求或保存凭据。",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			report, err := runOpenAPIPreview(args[0], baseURL)
			if err != nil {
				return err
			}
			if asJSON {
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			return writeOpenAPIPreview(command.OutOrStdout(), report)
		},
	}
	command.Flags().StringVar(&baseURL, "base-url", "", "覆盖文档中的 servers[0].url；只校验 URL，不会访问")
	command.Flags().BoolVar(&asJSON, "json", false, "输出机器可读 JSON")
	return command
}

func runOpenAPIPreview(filename, baseURL string) (openapipreview.Document, error) {
	file, err := os.Open(filename)
	if err != nil {
		return openapipreview.Document{}, fmt.Errorf("读取 OpenAPI 文档: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, openapipreview.MaxDocumentSize+1))
	if err != nil {
		return openapipreview.Document{}, fmt.Errorf("读取 OpenAPI 文档: %w", err)
	}
	if int64(len(data)) > openapipreview.MaxDocumentSize {
		return openapipreview.Document{}, fmt.Errorf("OpenAPI 文档超过 %d 字节", openapipreview.MaxDocumentSize)
	}
	return openapipreview.Parse(data, openapipreview.Options{BaseURL: strings.TrimSpace(baseURL)})
}

func writeOpenAPIPreview(writer io.Writer, report openapipreview.Document) error {
	if _, err := fmt.Fprintf(writer, "OpenAPI %s：%s\n基础地址：%s\n工具：%d\n原文摘要：%s\n工具摘要：%s\n", report.OpenAPIVersion, report.Title, report.BaseURL, len(report.Operations), report.RawSHA256, report.ToolsSHA256); err != nil {
		return err
	}
	for _, operation := range report.Operations {
		if _, err := fmt.Fprintf(writer, "- %s %s (%s, %s)\n", operation.Method, operation.Path, operation.Name, operation.Risk); err != nil {
			return err
		}
	}
	for _, warning := range report.Warnings {
		if _, err := fmt.Fprintf(writer, "提示：%s\n", warning); err != nil {
			return err
		}
	}
	return nil
}
