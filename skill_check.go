package cli

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	contract "github.com/vector-metis/metis-sdk-contracts"
)

const maxStandaloneSkillInput = int64(contract.MaxSkillSize) + (1 << 20)

// SkillCheckFile 是 check-skill 输出的单文件摘要；不包含正文，避免把技能内容写入 CI 日志。
type SkillCheckFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// SkillCheckReport 是独立 Skill 上传前可保存的稳定机器可读门禁结果。
type SkillCheckReport struct {
	OK         bool             `json:"ok"`
	Name       string           `json:"name,omitempty"`
	Files      []SkillCheckFile `json:"files,omitempty"`
	TotalBytes int64            `json:"totalBytes"`
	SHA256     string           `json:"sha256,omitempty"`
	Checks     []string         `json:"checks"`
	Findings   []string         `json:"findings,omitempty"`
}

func newCheckSkillCommand() *cobra.Command {
	var asJSON bool
	var name string
	command := &cobra.Command{
		Use:   "check-skill <Skill directory or .zip>",
		Short: "检查独立 Skill 包的结构和文件摘要",
		Long:  "读取 Skill 目录或 ZIP，校验路径、SKILL.md frontmatter、文件大小和 UTF-8；不会执行其中的脚本，也不会输出文件正文。",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			report := runSkillCheck(args[0], name)
			if asJSON {
				encoder := json.NewEncoder(command.OutOrStdout())
				encoder.SetIndent("", "  ")
				if err := encoder.Encode(report); err != nil {
					return err
				}
			} else if err := writeSkillCheckReport(command.OutOrStdout(), report); err != nil {
				return err
			}
			if !report.OK {
				return errors.New("Skill 检查失败")
			}
			return nil
		},
	}
	command.Flags().StringVar(&name, "name", "", "Skill 名称；目录或 ZIP 未包含 skills/{name} 时必填")
	command.Flags().BoolVar(&asJSON, "json", false, "输出机器可读 JSON")
	return command
}

func runSkillCheck(inputPath, explicitName string) SkillCheckReport {
	report := SkillCheckReport{
		Checks: []string{
			"Skill 名称和目录匹配",
			"文件路径无穿越、绝对路径或符号链接",
			"SKILL.md frontmatter 和 UTF-8",
			"文件数量、单文件大小和总大小",
			"SHA-256 文件摘要",
		},
	}
	files, skillName, err := readStandaloneSkillInput(inputPath, explicitName)
	if err != nil {
		report.Findings = []string{err.Error()}
		return report
	}
	metadata, err := contract.ValidateStandaloneSkillFiles(skillName, files)
	if err != nil {
		report.Name = skillName
		report.Findings = []string{err.Error()}
		return report
	}
	report.Name = skillName
	report.Files = make([]SkillCheckFile, 0, len(metadata))
	for _, file := range metadata {
		report.TotalBytes += file.Size
		report.Files = append(report.Files, SkillCheckFile{Path: file.Path, Size: file.Size, SHA256: file.SHA256})
	}
	report.SHA256 = skillMetadataDigest(report.Name, report.Files)
	report.OK = true
	return report
}

func writeSkillCheckReport(writer io.Writer, report SkillCheckReport) error {
	status := "失败"
	if report.OK {
		status = "通过"
	}
	if _, err := fmt.Fprintf(writer, "Skill 检查%s：%s\n文件：%d\n大小：%d\n摘要：%s\n", status, report.Name, len(report.Files), report.TotalBytes, report.SHA256); err != nil {
		return err
	}
	for _, finding := range report.Findings {
		if _, err := fmt.Fprintf(writer, "问题：%s\n", finding); err != nil {
			return err
		}
	}
	return nil
}

func readStandaloneSkillInput(inputPath, explicitName string) (map[string][]byte, string, error) {
	info, err := os.Lstat(inputPath)
	if err != nil {
		return nil, "", fmt.Errorf("读取 Skill 输入: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("Skill 输入不能是符号链接")
	}
	if info.IsDir() {
		return readSkillDirectory(inputPath, explicitName)
	}
	if !info.Mode().IsRegular() || info.Size() > maxStandaloneSkillInput {
		return nil, "", fmt.Errorf("Skill ZIP 必须是普通文件且不超过 %d 字节", maxStandaloneSkillInput)
	}
	return readSkillZip(inputPath, explicitName)
}

func readSkillDirectory(root, explicitName string) (map[string][]byte, string, error) {
	name := strings.TrimSpace(explicitName)
	if name == "" {
		name = filepath.Base(filepath.Clean(root))
	}
	if name == "." || name == string(filepath.Separator) {
		return nil, "", errors.New("无法从目录推断 Skill 名称，请使用 --name")
	}
	files := make(map[string][]byte)
	var total int64
	err := filepath.WalkDir(root, func(pathName string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("Skill 目录包含符号链接 %q", pathName)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("Skill 目录包含非普通文件 %q", pathName)
		}
		relative, err := filepath.Rel(root, pathName)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if relative == "." || strings.Contains(relative, "../") || strings.HasPrefix(relative, "/") {
			return fmt.Errorf("Skill 路径无效 %q", relative)
		}
		content, err := readBoundedFile(pathName, contract.MaxSkillSize)
		if err != nil {
			return err
		}
		total += int64(len(content))
		if total > contract.MaxSkillSize {
			return fmt.Errorf("Skill 文件总大小超过 %d 字节", contract.MaxSkillSize)
		}
		files["skills/"+name+"/"+relative] = content
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("读取 Skill 目录: %w", err)
	}
	return files, name, nil
}

func readSkillZip(filename, explicitName string) (map[string][]byte, string, error) {
	archive, err := zip.OpenReader(filename)
	if err != nil {
		return nil, "", fmt.Errorf("读取 Skill ZIP: %w", err)
	}
	defer archive.Close()
	files := make(map[string][]byte)
	name := strings.TrimSpace(explicitName)
	var total int64
	for _, entry := range archive.File {
		if entry.Name == "" || strings.HasSuffix(entry.Name, "/") {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(entry.Name)))
		if clean != entry.Name || filepath.IsAbs(entry.Name) || strings.Contains(entry.Name, "\\") || strings.HasPrefix(clean, "../") {
			return nil, "", fmt.Errorf("Skill ZIP 包含不安全路径 %q", entry.Name)
		}
		if entry.Mode()&os.ModeSymlink != 0 || !entry.Mode().IsRegular() {
			return nil, "", fmt.Errorf("Skill ZIP 包含非普通文件 %q", entry.Name)
		}
		if !strings.HasPrefix(clean, "skills/") {
			return nil, "", fmt.Errorf("Skill ZIP 文件必须位于 skills/{name}/ 下：%q", entry.Name)
		}
		rest := strings.TrimPrefix(clean, "skills/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, "", fmt.Errorf("Skill ZIP 路径必须是 skills/{name}/{path}：%q", entry.Name)
		}
		if name == "" {
			name = parts[0]
		} else if name != parts[0] {
			return nil, "", fmt.Errorf("Skill ZIP 包含多个 Skill：%q", parts[0])
		}
		if entry.UncompressedSize64 > uint64(contract.MaxSkillSize) {
			return nil, "", fmt.Errorf("Skill 文件 %q 超过大小限制", entry.Name)
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, "", err
		}
		content, readErr := io.ReadAll(io.LimitReader(reader, contract.MaxSkillSize+1))
		closeErr := reader.Close()
		if readErr != nil {
			return nil, "", readErr
		}
		if closeErr != nil {
			return nil, "", closeErr
		}
		if int64(len(content)) > contract.MaxSkillSize {
			return nil, "", fmt.Errorf("Skill 文件 %q 超过大小限制", entry.Name)
		}
		total += int64(len(content))
		if total > contract.MaxSkillSize {
			return nil, "", fmt.Errorf("Skill 文件总大小超过 %d 字节", contract.MaxSkillSize)
		}
		if _, exists := files[clean]; exists {
			return nil, "", fmt.Errorf("Skill ZIP 包含重复文件 %q", clean)
		}
		files[clean] = content
	}
	if name == "" {
		return nil, "", errors.New("Skill ZIP 为空")
	}
	return files, name, nil
}

func readBoundedFile(filename string, limit int64) ([]byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("Skill 文件 %q 超过大小限制", filename)
	}
	return content, nil
}

func skillMetadataDigest(name string, files []SkillCheckFile) string {
	ordered := append([]SkillCheckFile(nil), files...)
	sort.Slice(ordered, func(left, right int) bool { return ordered[left].Path < ordered[right].Path })
	encoded, _ := json.Marshal(struct {
		Name  string           `json:"name"`
		Files []SkillCheckFile `json:"files"`
	}{Name: name, Files: ordered})
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
