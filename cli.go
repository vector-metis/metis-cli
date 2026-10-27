// Package cli 提供 metis 开发者命令行工具的可测试命令树。
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	contract "github.com/vector-metis/metis-sdk-contracts"
)

// ManifestMountFact 是 inspect 输出的 manifest 挂载投影，便于开发者核对最终 scope 相对路径。
type ManifestMountFact struct {
	Service  string `json:"service"`
	Source   string `json:"source"`
	Subpath  string `json:"subpath,omitempty"`
	Rendered string `json:"rendered"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
}

// ImageVolumeMatch 是 inspect 输出的镜像声明 volume 与 manifest target 的匹配事实。
type ImageVolumeMatch struct {
	Architecture string `json:"architecture"`
	Service      string `json:"service"`
	Image        string `json:"image"`
	Volume       string `json:"volume"`
	Source       string `json:"source,omitempty"`
	Subpath      string `json:"subpath,omitempty"`
	Matched      bool   `json:"matched"`
}

// PreflightSetting 是本地预检报告中的 setting 投影；secret 只报告是否存在默认值，绝不输出默认内容。
type PreflightSetting struct {
	Key          string `json:"key"`
	Type         string `json:"type"`
	Required     bool   `json:"required"`
	DefaultSet   bool   `json:"defaultSet"`
	DefaultValue string `json:"defaultValue,omitempty"`
}

// PreflightReport 是开发者在上传前可保存或交给 CI 消费的机器可读报告。
type PreflightReport struct {
	OK                   bool               `json:"ok"`
	ID                   string             `json:"id"`
	Version              string             `json:"version"`
	SHA256               string             `json:"sha256"`
	Size                 int64              `json:"size"`
	Architectures        []string           `json:"architectures"`
	Capabilities         []string           `json:"capabilities"`
	ModelSlots           []string           `json:"modelSlots"`
	ReleaseNotesProvided bool               `json:"releaseNotesProvided"`
	Settings             []PreflightSetting `json:"settings"`
	Checks               []string           `json:"checks"`
}

// SimulationSelection 是安装/升级模拟中一个平台资源的选择方式。
// local CLI 只展示契约层面的自动选择或人工覆盖，不声称本地拥有平台资源事实。
type SimulationSelection struct {
	Mode  string `json:"mode"`
	Value string `json:"value,omitempty"`
}

// SimulationSetting 是模拟计划中的安全设置投影；secret 永远只显示是否采用默认值或覆盖值。
type SimulationSetting struct {
	Key    string `json:"key"`
	Source string `json:"source"`
	Value  string `json:"value,omitempty"`
}

// SimulationDependency 是本地依赖预检的稳定投影；PackagePath 只用于定位开发者
// 提供的候选 MPK，不会把包正文读入计划输出。
type SimulationDependency struct {
	AppID            string   `json:"appId"`
	Alias            string   `json:"alias"`
	Required         bool     `json:"required"`
	RequestedVersion string   `json:"requestedVersion"`
	ResolvedVersion  string   `json:"resolvedVersion,omitempty"`
	Action           string   `json:"action"`
	PackageSHA256    string   `json:"packageSha256,omitempty"`
	PackagePath      string   `json:"packagePath,omitempty"`
	Direct           bool     `json:"direct"`
	ParentAppIDs     []string `json:"parentAppIds,omitempty"`
	ResolutionError  string   `json:"resolutionError,omitempty"`
}

// SimulationReport 是开发者在提交平台安装/升级前可审阅的本地计划。
type SimulationReport struct {
	Operation        string                         `json:"operation"`
	AppID            string                         `json:"appId"`
	Version          string                         `json:"version"`
	Architecture     SimulationSelection            `json:"architecture"`
	Node             SimulationSelection            `json:"node"`
	Models           map[string]SimulationSelection `json:"models"`
	SharedBuckets    []SimulationSelection          `json:"sharedBuckets"`
	Settings         []SimulationSetting            `json:"settings"`
	Dependencies     []SimulationDependency         `json:"dependencies"`
	ExecutionOrder   [][]string                     `json:"executionOrder,omitempty"`
	PreserveExisting bool                           `json:"preserveExistingSettings"`
	PreflightChecks  []string                       `json:"preflightChecks"`
}

// NewCommand 创建新的命令树；每次测试都应调用本函数，避免 Cobra flag 状态串扰。
func NewCommand(version string) *cobra.Command {
	root := &cobra.Command{
		Use:           "metis",
		Short:         "构建和校验 Metis 应用安装包",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	root.AddCommand(newInitCommand(), newPackCommand(), newValidateCommand(), newPreflightCommand(), newInspectCommand(), newSimulateCommand(), newCheckMCPCommand(), newCheckSkillCommand(), newPreviewOpenAPICommand())
	return root
}

func newInitCommand() *cobra.Command {
	var appID string
	var architectures []string
	command := &cobra.Command{
		Use:   "init [目录]",
		Short: "初始化应用工作目录",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			target := "."
			if len(args) == 1 {
				target = args[0]
			}
			if appID == "" {
				absolute, err := filepath.Abs(target)
				if err != nil {
					return fmt.Errorf("解析目标目录: %w", err)
				}
				appID = filepath.Base(absolute)
			}
			return initWorkspace(target, appID, architectures, command.OutOrStdout())
		},
	}
	command.Flags().StringVar(&appID, "id", "", "应用标识；默认使用目标目录名")
	command.Flags().StringSliceVar(&architectures, "arch", []string{contract.ArchAMD64}, "目标架构：amd64,arm64")
	return command
}

func newPackCommand() *cobra.Command {
	var output string
	var noValidate bool
	command := &cobra.Command{
		Use:   "pack <工作目录>",
		Short: "打包成不可变 .mpk",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			if output == "" {
				return errors.New("必须使用 --output 指定 .mpk 输出路径")
			}
			return packWorkspace(args[0], output, !noValidate, command.OutOrStdout())
		},
	}
	command.Flags().StringVarP(&output, "output", "o", "", "输出 .mpk 文件")
	command.Flags().BoolVar(&noValidate, "no-validate", false, "跳过打包后的本地校验")
	return command
}

func newValidateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "validate <工作目录或 .mpk>",
		Short: "执行完整本地包校验",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			summary, cleanup, err := validatePath(args[0])
			if cleanup != nil {
				defer cleanup()
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "校验通过\t%s\t%s/%s\t%d bytes\n", summary.SHA256, summary.Manifest.ID, summary.Manifest.Version, summary.Size)
			return err
		},
	}
	return command
}

func newPreflightCommand() *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use:   "preflight <工作目录或 .mpk>",
		Short: "在上传或安装前执行本地 manifest 预检",
		Long:  "复用平台 MPK 门禁校验 settings 默认值、模型声明、Compose 和镜像事实；--json 输出可供 CI 使用的报告。平台资源可用性仍需由平台安装预检确认。",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			summary, cleanup, err := validatePath(args[0])
			if cleanup != nil {
				defer cleanup()
			}
			if err != nil {
				return err
			}
			report := makePreflightReport(*summary)
			if asJSON {
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "预检通过\t%s/%s\t%s\t%d bytes\n", report.ID, report.Version, report.SHA256, report.Size)
			for _, setting := range report.Settings {
				defaultState := "已声明"
				if !setting.DefaultSet {
					defaultState = "缺失"
				}
				_, _ = fmt.Fprintf(command.OutOrStdout(), "  setting %-24s default=%s required=%t\n", setting.Key, defaultState, setting.Required)
			}
			return err
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "输出机器可读 JSON 报告")
	return command
}

func makePreflightReport(summary contract.PackageSummary) PreflightReport {
	settings := make([]PreflightSetting, 0, len(summary.Manifest.Settings))
	for _, setting := range summary.Manifest.Settings {
		item := PreflightSetting{Key: setting.Key, Type: setting.Type, Required: setting.Required, DefaultSet: setting.DefaultSet}
		if setting.Type != "secret" {
			item.DefaultValue = setting.Default
		}
		settings = append(settings, item)
	}
	return PreflightReport{
		OK: true, ID: summary.Manifest.ID, Version: summary.Manifest.Version,
		SHA256: summary.SHA256, Size: summary.Size,
		Architectures:        append([]string(nil), summary.Manifest.Architectures...),
		Capabilities:         append([]string(nil), summary.Manifest.Capabilities...),
		ModelSlots:           contract.ModelSlotsFromManifest(summary.Manifest),
		ReleaseNotesProvided: strings.TrimSpace(summary.ReleaseNotesMD) != "",
		Settings:             settings,
		Checks:               []string{"manifest schema 与身份", "settings default/type/options/range", "service、模型 slot、挂载和 Compose", "镜像归档与声明一致性"},
	}
}

// newSimulateCommand 创建本地安装/升级计划模拟命令。
// 两个子命令共享 validatePath 和 ValidateSettings，保证工具不会自行复制平台门禁。
func newSimulateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "simulate",
		Short: "模拟应用安装或升级计划",
		Long:  "读取工作目录或 MPK 并生成本地计划；节点、模型和共享存储默认标记为平台自动选择，资源可用性仍需由平台预检确认。",
	}
	command.AddCommand(newSimulationOperationCommand("install"), newSimulationOperationCommand("upgrade"))
	return command
}

func newSimulationOperationCommand(operation string) *cobra.Command {
	var architecture string
	var nodeID int64
	var modelOverrides []string
	var settingOverrides []string
	var sharedBuckets []string
	var dependencyPaths []string
	var asJSON bool
	command := &cobra.Command{
		Use:   operation + " <工作目录或 .mpk>",
		Short: "模拟" + operationLabel(operation) + "计划",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			report, err := buildSimulationReport(args[0], operation, architecture, nodeID, modelOverrides, settingOverrides, sharedBuckets, dependencyPaths)
			if err != nil {
				return err
			}
			if asJSON {
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			return writeSimulationReport(command.OutOrStdout(), report)
		},
	}
	command.Flags().StringVar(&architecture, "arch", "", "目标架构；省略时使用 manifest 的第一个架构")
	command.Flags().Int64Var(&nodeID, "node-id", 0, "覆盖节点 ID；省略时由平台自动选择")
	command.Flags().StringArrayVar(&modelOverrides, "model", nil, "覆盖模型 slot，格式为 slot=model，可重复")
	command.Flags().StringArrayVar(&settingOverrides, "setting", nil, "覆盖 setting，格式为 key=value，可重复")
	command.Flags().StringArrayVar(&sharedBuckets, "shared-bucket", nil, "覆盖共享桶标识，可重复；省略时由平台自动选择")
	command.Flags().StringArrayVar(&dependencyPaths, "dependency", nil, "提供依赖候选，格式为 app-id=路径（可重复；只读取 manifest 元数据）")
	command.Flags().BoolVar(&asJSON, "json", false, "输出机器可读 JSON")
	return command
}

func operationLabel(operation string) string {
	if operation == "upgrade" {
		return "升级"
	}
	return "安装"
}

func buildSimulationReport(input, operation, architecture string, nodeID int64, modelOverrides, settingOverrides, sharedBuckets, dependencyPaths []string) (SimulationReport, error) {
	if operation != "install" && operation != "upgrade" {
		return SimulationReport{}, fmt.Errorf("不支持的模拟操作 %q", operation)
	}
	summary, cleanup, err := validatePath(input)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return SimulationReport{}, err
	}
	if architecture == "" {
		architecture = summary.Manifest.Architectures[0]
	}
	if !contains(summary.Manifest.Architectures, architecture) {
		return SimulationReport{}, fmt.Errorf("架构 %q 不在 manifest.arch 中", architecture)
	}
	settings, err := parseSimulationSettings(summary.Manifest.Settings, settingOverrides)
	if err != nil {
		return SimulationReport{}, err
	}
	models, err := parseSimulationModels(summary.Manifest.Models, modelOverrides)
	if err != nil {
		return SimulationReport{}, err
	}
	buckets := make([]SimulationSelection, 0, len(sharedBuckets))
	for _, value := range sharedBuckets {
		value = strings.TrimSpace(value)
		if value == "" {
			return SimulationReport{}, errors.New("--shared-bucket 不能是空值")
		}
		buckets = append(buckets, SimulationSelection{Mode: "override", Value: value})
	}
	if len(buckets) == 0 {
		buckets = []SimulationSelection{{Mode: "auto"}}
	}
	dependencies, executionOrder, dependencyErr := resolveSimulationDependencies(summary.Manifest, architecture, dependencyPaths)
	if dependencyErr != nil {
		return SimulationReport{}, dependencyErr
	}
	nodeSelection := SimulationSelection{Mode: "auto"}
	if nodeID != 0 {
		if nodeID < 0 {
			return SimulationReport{}, errors.New("--node-id 必须大于 0")
		}
		nodeSelection = SimulationSelection{Mode: "override", Value: strconv.FormatInt(nodeID, 10)}
	}
	return SimulationReport{
		Operation: operation, AppID: summary.Manifest.ID, Version: summary.Manifest.Version,
		Architecture: SimulationSelection{Mode: "selected", Value: architecture}, Node: nodeSelection,
		Models: models, SharedBuckets: buckets, Settings: settings,
		Dependencies: dependencies, ExecutionOrder: executionOrder,
		PreserveExisting: operation == "upgrade", PreflightChecks: []string{
			"manifest schema、settings default/type/options/range 已通过",
			"service、模型 slot、挂载、Compose 和镜像事实已通过",
		},
	}, nil
}

func parseSimulationSettings(definitions []contract.Setting, overrides []string) ([]SimulationSetting, error) {
	values := make(map[string]string, len(overrides))
	for _, item := range overrides {
		key, value, ok := strings.Cut(item, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return nil, fmt.Errorf("--setting 必须使用 key=value 格式：%q", item)
		}
		values[key] = value
	}
	if err := contract.ValidateSettings(definitions, values); err != nil {
		return nil, err
	}
	result := make([]SimulationSetting, 0, len(definitions))
	for _, definition := range definitions {
		value, overridden := values[definition.Key]
		source := "default"
		if overridden {
			source = "override"
		} else {
			value = definition.Default
		}
		if definition.Type == "secret" {
			value = "[redacted]"
		}
		result = append(result, SimulationSetting{Key: definition.Key, Source: source, Value: value})
	}
	return result, nil
}

func parseSimulationModels(definitions map[string]contract.ModelSlot, overrides []string) (map[string]SimulationSelection, error) {
	result := make(map[string]SimulationSelection, len(definitions))
	for _, slot := range contract.ModelSlotsFromManifest(contract.Manifest{Models: definitions}) {
		result[slot] = SimulationSelection{Mode: "auto"}
	}
	for _, item := range overrides {
		slot, value, ok := strings.Cut(item, "=")
		slot, value = strings.TrimSpace(slot), strings.TrimSpace(value)
		if !ok || slot == "" || value == "" {
			return nil, fmt.Errorf("--model 必须使用 slot=model 格式：%q", item)
		}
		if _, exists := definitions[slot]; !exists {
			return nil, fmt.Errorf("模型 slot %q 未在 manifest.models 中声明", slot)
		}
		result[slot] = SimulationSelection{Mode: "override", Value: value}
	}
	return result, nil
}

type simulationDependencyCandidate struct {
	path    string
	summary *contract.PackageSummary
}

type simulationDependencyEdge struct {
	from     string
	dep      contract.Dependency
	direct   bool
	blocking bool
}

// resolveSimulationDependencies 只读取候选包的 manifest 元数据，复用契约包的版本
// 约束解析器；它不会下载包，也不会把依赖正文复制到模拟结果。
func resolveSimulationDependencies(root contract.Manifest, architecture string, paths []string) ([]SimulationDependency, [][]string, error) {
	candidates := make(map[string][]simulationDependencyCandidate)
	for _, declaration := range paths {
		appID, path, ok := strings.Cut(declaration, "=")
		appID, path = strings.TrimSpace(appID), strings.TrimSpace(path)
		if !ok || appID == "" || path == "" {
			return nil, nil, fmt.Errorf("--dependency 必须使用 app-id=路径格式：%q", declaration)
		}
		summary, cleanup, err := validatePath(path)
		if cleanup != nil {
			cleanup()
		}
		if err != nil {
			return nil, nil, fmt.Errorf("依赖候选 %s: %w", appID, err)
		}
		if summary.Manifest.ID != appID {
			return nil, nil, fmt.Errorf("依赖候选 %s 的 manifest.id 为 %s", appID, summary.Manifest.ID)
		}
		if !contains(summary.Manifest.Architectures, architecture) {
			continue
		}
		candidates[appID] = append(candidates[appID], simulationDependencyCandidate{path: path, summary: summary})
	}
	for appID := range candidates {
		sort.SliceStable(candidates[appID], func(left, right int) bool {
			return candidates[appID][left].summary.Manifest.Version < candidates[appID][right].summary.Manifest.Version
		})
	}

	edges := make(map[string][]simulationDependencyEdge)
	order := make([]string, 0, len(root.Dependencies))
	seen := make(map[string]bool)
	queue := make([]string, 0, len(root.Dependencies))
	queued := make(map[string]bool)
	add := func(from string, dep contract.Dependency, direct, blocking bool) {
		edges[dep.ID] = append(edges[dep.ID], simulationDependencyEdge{from: from, dep: dep, direct: direct, blocking: blocking})
		if !seen[dep.ID] {
			seen[dep.ID] = true
			order = append(order, dep.ID)
		}
		if !queued[dep.ID] {
			queued[dep.ID] = true
			queue = append(queue, dep.ID)
		}
	}
	for _, dep := range root.Dependencies {
		add(root.ID, dep, true, dep.Required)
	}

	selected := make(map[string]simulationDependencyCandidate)
	resolutionErr := make(map[string]error)
	expanded := make(map[string]string)
	for len(queue) > 0 {
		appID := queue[0]
		queue = queue[1:]
		queued[appID] = false
		incoming := edges[appID]
		constraints := make([]string, 0, len(incoming))
		for _, item := range incoming {
			constraints = append(constraints, item.dep.Version)
		}
		versions := make([]contract.DependencyVersionCandidate, 0, len(candidates[appID]))
		for _, candidate := range candidates[appID] {
			versions = append(versions, contract.DependencyVersionCandidate{Version: candidate.summary.Manifest.Version, PackageSHA256: candidate.summary.SHA256})
		}
		resolved, err := contract.ResolveDependencyVersionForConstraints(constraints, versions)
		if err != nil {
			resolutionErr[appID] = err
			continue
		}
		var candidate simulationDependencyCandidate
		for _, item := range candidates[appID] {
			if item.summary.Manifest.Version == resolved.Version {
				candidate = item
				break
			}
		}
		if candidate.summary == nil {
			resolutionErr[appID] = fmt.Errorf("没有提供 %s@%s 的候选 MPK", appID, resolved.Version)
			continue
		}
		if expanded[appID] == candidate.summary.Manifest.Version {
			continue
		}
		expanded[appID] = candidate.summary.Manifest.Version
		selected[appID] = candidate
		// 可选依赖默认跳过整个子树；它不能把一个必需的传递依赖变成主应用门禁。
		blocking := anyBlockingSimulation(incoming)
		if !blocking {
			continue
		}
		for _, child := range candidate.summary.Manifest.Dependencies {
			add(appID, child, false, blocking && child.Required)
		}
	}

	result := make([]SimulationDependency, 0, len(order))
	parents := make(map[string][]string)
	for _, appID := range order {
		incoming := edges[appID]
		declaration := incoming[0]
		for _, item := range incoming {
			if item.direct {
				declaration = item
				break
			}
			parents[appID] = append(parents[appID], item.from)
		}
		for _, item := range incoming {
			parents[appID] = append(parents[appID], item.from)
		}
		parents[appID] = uniqueSorted(parents[appID])
		dependency := SimulationDependency{AppID: appID, Alias: declaration.dep.Alias, Required: anyRequiredSimulation(incoming), RequestedVersion: declaration.dep.Version, Direct: anyDirectSimulation(incoming), ParentAppIDs: parents[appID]}
		if err := resolutionErr[appID]; err != nil {
			if dependency.Required {
				return nil, nil, fmt.Errorf("依赖 %s 解析失败：%w", appID, err)
			}
			dependency.Action, dependency.ResolutionError = "skip_optional", err.Error()
		} else if candidate, ok := selected[appID]; ok {
			dependency.ResolvedVersion, dependency.PackageSHA256, dependency.PackagePath = candidate.summary.Manifest.Version, candidate.summary.SHA256, candidate.path
			if dependency.Required {
				dependency.Action = "install"
			} else {
				dependency.Action = "skip_optional"
			}
		}
		result = append(result, dependency)
	}
	if err := detectSimulationCycle(root.ID, edges, selected); err != nil {
		return nil, nil, err
	}
	orderLayers := simulationExecutionOrder(root.ID, result)
	return result, orderLayers, nil
}

func anyRequiredSimulation(edges []simulationDependencyEdge) bool {
	for _, item := range edges {
		if item.blocking {
			return true
		}
	}
	return false
}

func anyBlockingSimulation(edges []simulationDependencyEdge) bool {
	for _, item := range edges {
		if item.blocking {
			return true
		}
	}
	return false
}

func anyDirectSimulation(edges []simulationDependencyEdge) bool {
	for _, item := range edges {
		if item.direct {
			return true
		}
	}
	return false
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func detectSimulationCycle(root string, edges map[string][]simulationDependencyEdge, selected map[string]simulationDependencyCandidate) error {
	state := make(map[string]uint8)
	path := make([]string, 0)
	var visit func(string) error
	visit = func(appID string) error {
		if state[appID] == 1 {
			start := 0
			for index, value := range path {
				if value == appID {
					start = index
					break
				}
			}
			return fmt.Errorf("依赖循环：%s", strings.Join(append(path[start:], appID), " -> "))
		}
		if state[appID] == 2 {
			return nil
		}
		state[appID] = 1
		path = append(path, appID)
		candidate, ok := selected[appID]
		if ok {
			for _, dependency := range candidate.summary.Manifest.Dependencies {
				if _, exists := selected[dependency.ID]; exists {
					if err := visit(dependency.ID); err != nil {
						return err
					}
				}
			}
		}
		path = path[:len(path)-1]
		state[appID] = 2
		return nil
	}
	for _, dependency := range rootDependencies(edges, root) {
		if _, exists := selected[dependency]; exists {
			if err := visit(dependency); err != nil {
				return err
			}
		}
	}
	return nil
}

func rootDependencies(edges map[string][]simulationDependencyEdge, root string) []string {
	result := make([]string, 0)
	for appID, incoming := range edges {
		for _, edge := range incoming {
			if edge.from == root {
				result = append(result, appID)
				break
			}
		}
	}
	return uniqueSorted(result)
}

func simulationExecutionOrder(root string, dependencies []SimulationDependency) [][]string {
	depth := make(map[string]int)
	parents := make(map[string][]string)
	for _, dependency := range dependencies {
		parents[dependency.AppID] = dependency.ParentAppIDs
	}
	var calculate func(string) int
	calculate = func(appID string) int {
		if value, ok := depth[appID]; ok {
			return value
		}
		max := 0
		for _, parent := range parents[appID] {
			if value := calculate(parent) + 1; value > max {
				max = value
			}
		}
		depth[appID] = max
		return max
	}
	max := calculate(root)
	for _, dependency := range dependencies {
		if dependency.Action == "skip_optional" {
			continue
		}
		if value := calculate(dependency.AppID); value > max {
			max = value
		}
	}
	layers := make([][]string, max+1)
	for _, dependency := range dependencies {
		if dependency.Action == "skip_optional" {
			continue
		}
		layers[calculate(dependency.AppID)] = append(layers[calculate(dependency.AppID)], dependency.AppID)
	}
	layers[calculate(root)] = append(layers[calculate(root)], root)
	result := make([][]string, 0, len(layers))
	for _, layer := range layers {
		if len(layer) == 0 {
			continue
		}
		sort.Strings(layer)
		result = append(result, layer)
	}
	return result
}

func writeSimulationReport(output io.Writer, report SimulationReport) error {
	if _, err := fmt.Fprintf(output, "模拟%s：%s/%s\n", operationLabel(report.Operation), report.AppID, report.Version); err != nil {
		return err
	}
	fmt.Fprintf(output, "架构：%s\n节点：%s\n", report.Architecture.Value, selectionText(report.Node))
	if len(report.Models) == 0 {
		fmt.Fprintln(output, "模型：无模型 slot")
	} else {
		fmt.Fprintln(output, "模型：")
		for _, slot := range sortedSimulationKeys(report.Models) {
			fmt.Fprintf(output, "  %s：%s\n", slot, selectionText(report.Models[slot]))
		}
	}
	fmt.Fprintln(output, "共享存储：")
	for _, bucket := range report.SharedBuckets {
		fmt.Fprintf(output, "  %s\n", selectionText(bucket))
	}
	for _, setting := range report.Settings {
		fmt.Fprintf(output, "设置 %s：%s（%s）\n", setting.Key, setting.Value, setting.Source)
	}
	if len(report.Dependencies) > 0 {
		fmt.Fprintln(output, "依赖：")
		for _, dependency := range report.Dependencies {
			version := dependency.ResolvedVersion
			if version == "" {
				version = dependency.RequestedVersion
			}
			fmt.Fprintf(output, "  %s %s：%s（%s）\n", dependency.AppID, dependency.Alias, version, dependency.Action)
		}
	}
	if len(report.ExecutionOrder) > 0 {
		fmt.Fprintln(output, "依赖执行顺序：")
		for index, layer := range report.ExecutionOrder {
			fmt.Fprintf(output, "  第 %d 层：%s\n", index+1, strings.Join(layer, "、"))
		}
	}
	if report.PreserveExisting {
		fmt.Fprintln(output, "升级规则：同名 setting 保留现值，新增 setting 使用 manifest 默认值")
	}
	return nil
}

func selectionText(selection SimulationSelection) string {
	if selection.Mode == "auto" {
		return "平台自动选择"
	}
	if selection.Value == "" {
		return selection.Mode
	}
	return selection.Value + "（手动覆盖）"
}

func sortedSimulationKeys(values map[string]SimulationSelection) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	sort.Strings(result)
	return result
}

func contains(values []string, wanted string) bool {
	return slices.Contains(values, wanted)
}

func newInspectCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "inspect <工作目录或 .mpk>",
		Short: "输出包元数据",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			if strings.EqualFold(filepath.Ext(args[0]), ".tar") {
				file, err := os.Open(args[0])
				if err != nil {
					return fmt.Errorf("打开镜像归档: %w", err)
				}
				defer file.Close()
				summary, err := contract.InspectImageArchive(file)
				if err != nil {
					return err
				}
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(summary)
			}
			summary, cleanup, err := validatePath(args[0])
			if cleanup != nil {
				defer cleanup()
			}
			if err != nil {
				return err
			}
			var images []contract.PackageImage
			imageSummaries := map[string]*contract.ImageArchiveSummary{}
			var imageVolumeMatches []ImageVolumeMatch
			if !infoIsDirectory(args[0]) {
				images, imageSummaries, imageVolumeMatches, err = inspectPackageImageFacts(args[0], summary.Manifest)
				if err != nil {
					return err
				}
			}
			mounts := manifestMountFacts(summary.Manifest)
			encoder := json.NewEncoder(command.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(struct {
				Manifest       contract.Manifest                        `json:"manifest"`
				Size           int64                                    `json:"size"`
				SHA256         string                                   `json:"sha256"`
				FileCount      int                                      `json:"fileCount"`
				Images         []contract.PackageImage                  `json:"images,omitempty"`
				ImageSummaries map[string]*contract.ImageArchiveSummary `json:"imageSummaries,omitempty"`
				Mounts         []ManifestMountFact                      `json:"mounts,omitempty"`
				ImageVolumes   []ImageVolumeMatch                       `json:"imageVolumeMatches,omitempty"`
			}{summary.Manifest, summary.Size, summary.SHA256, summary.FileCount, images, imageSummaries, mounts, imageVolumeMatches})
		},
	}
	return command
}

func infoIsDirectory(input string) bool {
	info, err := os.Stat(input)
	return err == nil && info.IsDir()
}

func inspectPackageImageFacts(input string, manifest contract.Manifest) ([]contract.PackageImage, map[string]*contract.ImageArchiveSummary, []ImageVolumeMatch, error) {
	file, err := os.Open(input)
	if err != nil {
		return nil, nil, nil, err
	}
	defer file.Close()
	metadata, err := contract.InspectPackageMetadata(file, manifest.ID, manifest.Version)
	if err != nil {
		return nil, nil, nil, err
	}
	summaries := make(map[string]*contract.ImageArchiveSummary)
	images, err := contract.InspectPackageImages(file, *metadata, func(archive contract.PackageImageArchive) (*contract.ImageArchiveSummary, error) {
		summary, inspectErr := contract.InspectImageArchiveStream(archive.Body)
		if inspectErr != nil {
			return nil, inspectErr
		}
		summaries[archive.Path] = summary
		return summary, nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	volumeMatches, err := imageVolumeMatches(metadata, images, summaries)
	if err != nil {
		return nil, nil, nil, err
	}
	return images, summaries, volumeMatches, nil
}

func manifestMountFacts(manifest contract.Manifest) []ManifestMountFact {
	result := make([]ManifestMountFact, 0)
	for serviceName, service := range manifest.Services {
		for _, mount := range service.Mounts {
			rendered := "./" + mount.Source
			if mount.Subpath != "" {
				rendered += "/" + mount.Subpath
			}
			result = append(result, ManifestMountFact{
				Service: serviceName, Source: mount.Source, Subpath: mount.Subpath,
				Rendered: rendered, Target: mount.Target, ReadOnly: mount.ReadOnly,
			})
		}
	}
	sort.Slice(result, func(left, right int) bool {
		if result[left].Service != result[right].Service {
			return result[left].Service < result[right].Service
		}
		return result[left].Target < result[right].Target
	})
	return result
}

func imageVolumeMatches(metadata *contract.PackageMetadata, images []contract.PackageImage, summaries map[string]*contract.ImageArchiveSummary) ([]ImageVolumeMatch, error) {
	bindings, err := contract.ImageVolumeBindings(*metadata, images, summaries)
	if err != nil {
		return nil, err
	}
	result := make([]ImageVolumeMatch, 0, len(bindings))
	for _, binding := range bindings {
		result = append(result, ImageVolumeMatch{
			Architecture: binding.Architecture, Service: binding.Service, Image: binding.Image,
			Volume: binding.Volume, Source: binding.Source, Subpath: binding.Subpath, Matched: true,
		})
	}
	return result, nil
}

func initWorkspace(target, appID string, architectures []string, output io.Writer) error {
	architectures, err := normalizeArchitectures(architectures)
	if err != nil {
		return err
	}
	if len(architectures) == 0 {
		return errors.New("至少需要一个架构：amd64 或 arm64")
	}
	if appID == "" || strings.ContainsAny(appID, `/\\`) {
		return errors.New("应用标识不能为空且不能包含路径分隔符")
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("创建工作目录: %w", err)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return fmt.Errorf("读取工作目录: %w", err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("目标目录 %q 必须为空", target)
	}
	directories := []string{"icons", "overlay"}
	for _, architecture := range architectures {
		directories = append(directories, filepath.Join("images", architecture))
	}
	for _, directory := range directories {
		if err := os.MkdirAll(filepath.Join(target, directory), 0o755); err != nil {
			return fmt.Errorf("创建目录 %q: %w", directory, err)
		}
	}
	archYAML := strings.Join(architectures, ", ")
	manifest := fmt.Sprintf("schema_version: 1\nid: %s\nversion: 0.1.0\ndisplay_name: %s\ndescription: \"\"\ntype: web\narch: [%s]\ndependencies: []\nsettings: {}\nmodels: {}\nservices:\n  web:\n    lifecycle: {restart: unless-stopped}\n    endpoints:\n      - {name: web, protocol: http, container_port: 8080}\n", appID, appID, archYAML)
	files := map[string]string{
		"manifest.yaml": manifest,
		"about.md":      "# " + appID + "\n",
	}
	for _, architecture := range architectures {
		files["compose."+architecture+".yaml"] = fmt.Sprintf("services:\n  web:\n    image: %s/web:0.1.0\n", appID)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(target, name), []byte(content), 0o644); err != nil {
			return fmt.Errorf("写入 %q: %w", name, err)
		}
	}
	_, err = fmt.Fprintf(output, "已初始化 %s（%s）\n", target, strings.Join(architectures, ","))
	return err
}

func normalizeArchitectures(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		for _, item := range strings.Split(value, ",") {
			architecture := strings.ToLower(strings.TrimSpace(item))
			if architecture != contract.ArchAMD64 && architecture != contract.ArchARM64 {
				return nil, fmt.Errorf("不支持的架构 %q；只允许 amd64 或 arm64", architecture)
			}
			if _, exists := seen[architecture]; exists {
				continue
			}
			seen[architecture] = struct{}{}
			result = append(result, architecture)
		}
	}
	sort.Strings(result)
	return result, nil
}

func packWorkspace(source, outputPath string, validate bool, output io.Writer) error {
	absSource, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	absOutput, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if relative, relErr := filepath.Rel(absSource, absOutput); relErr == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("输出文件不能位于待打包目录内")
	}
	if err := os.MkdirAll(filepath.Dir(absOutput), 0o755); err != nil {
		return fmt.Errorf("创建输出目录: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(absOutput), ".metis-pack-*.mpk")
	if err != nil {
		return fmt.Errorf("创建临时包: %w", err)
	}
	temporaryPath := temporary.Name()
	committed := false
	defer func() {
		_ = temporary.Close()
		if !committed {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err = contract.BuildMPK(absSource, temporary); err != nil {
		return err
	}
	if err = temporary.Sync(); err != nil {
		return fmt.Errorf("同步临时包: %w", err)
	}
	if validate {
		if _, err = temporary.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err = contract.GateMPK(temporary, contract.GateOptions{}); err != nil {
			return err
		}
	}
	if err = temporary.Close(); err != nil {
		return err
	}
	if err = os.Rename(temporaryPath, absOutput); err != nil {
		return fmt.Errorf("提交输出包: %w", err)
	}
	committed = true
	_, err = fmt.Fprintf(output, "%s\n", outputPath)
	return err
}

func validatePath(input string) (*contract.PackageSummary, func(), error) {
	info, err := os.Stat(input)
	if err != nil {
		return nil, nil, err
	}
	path := input
	cleanup := func() {}
	if info.IsDir() {
		var buffer bytes.Buffer
		if err := contract.BuildMPK(input, &buffer); err != nil {
			return nil, nil, err
		}
		return validateReader(bytes.NewReader(buffer.Bytes()), cleanup)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { _ = file.Close() }
	return validateReader(file, cleanup)
}

func validateReader(reader io.ReadSeeker, cleanup func()) (*contract.PackageSummary, func(), error) {
	gate, err := contract.GateMPK(reader, contract.GateOptions{})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return &contract.PackageSummary{
		Manifest:       gate.Metadata.Manifest,
		Size:           gate.Size,
		SHA256:         gate.SHA256,
		AboutMD:        gate.Metadata.AboutMD,
		ReleaseNotesMD: gate.Metadata.ReleaseNotesMD,
		FileCount:      gate.Metadata.FileCount,
	}, cleanup, nil
}
