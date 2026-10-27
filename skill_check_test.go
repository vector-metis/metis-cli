package cli

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSkillCheckDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: crm-followup\ndescription: Follow up CRM leads\n---\n\nUse the CRM MCP.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "examples.md"), []byte("# Examples\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := runSkillCheck(root, "crm-followup")
	if !report.OK || report.Name != "crm-followup" || len(report.Files) != 2 || report.SHA256 == "" {
		t.Fatalf("report = %#v", report)
	}
}

func TestRunSkillCheckZipRejectsUnsafePath(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "skill.zip")
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("skills/crm-followup/../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = entry.Write([]byte("bad"))
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	report := runSkillCheck(filename, "")
	if report.OK || len(report.Findings) != 1 || !strings.Contains(report.Findings[0], "不安全路径") {
		t.Fatalf("report = %#v", report)
	}
}

func TestCheckSkillCommandJSON(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\ndescription: Demo skill\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := NewCommand("test")
	output := new(bytes.Buffer)
	command.SetOut(output)
	command.SetArgs([]string{"check-skill", root, "--name", "demo", "--json"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"ok": true`) || !strings.Contains(output.String(), `"sha256"`) {
		t.Fatalf("output = %s", output.String())
	}
}
