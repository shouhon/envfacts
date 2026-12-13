package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/shouhon/envfacts/internal/cli"
)

func setupRoundtripEnvironment(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	userRoot := filepath.Join(base, "利用者 Scoop")
	globalRoot := filepath.Join(base, "共通 Scoop")
	external := filepath.Join(base, "外部 CLI")
	current := filepath.Join(userRoot, "apps", "engine", "current")
	shims := filepath.Join(userRoot, "shims")
	for _, dir := range []string{current, shims, filepath.Join(globalRoot, "apps"), external} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeRoundtripFile(t, filepath.Join(current, "scoop-manifest.json"), `{"version":"1.2.3","bin":[["engine.exe","alpha"]]}`)
	writeRoundtripFile(t, filepath.Join(current, "engine.exe"), "実行禁止")
	writeRoundtripFile(t, filepath.Join(shims, "alpha.exe"), "実行禁止")
	writeRoundtripFile(t, filepath.Join(shims, "alpha.shim"), fmt.Sprintf("path = %q\r\n", filepath.Join(current, "engine.exe")))
	for _, name := range []string{"sample.ps1", "sample.cmd", "sample.exe", "sample.v2.ps1", "alpha.cmd"} {
		writeRoundtripFile(t, filepath.Join(external, name), "実行禁止")
	}
	for key, value := range map[string]string{
		"USERPROFILE":     base,
		"XDG_CONFIG_HOME": filepath.Join(base, "設定"),
		"SCOOP":           userRoot,
		"SCOOP_GLOBAL":    globalRoot,
		"PATH":            shims + ";" + external,
	} {
		t.Setenv(key, value)
	}
	return base
}

func writeRoundtripFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestScanSavedRecordsAlwaysPassDiffValidation は scan が保存した各種記録が
// diff の整合性検証で invalid_record 等にならない契約を網羅的に確認する。
func TestScanSavedRecordsAlwaysPassDiffValidation(t *testing.T) {
	pathExts := []struct {
		name      string
		value     string
		hasIssues bool
	}{
		{name: "PATHEXT空", value: "", hasIssues: false},
		{name: "PATHEXT単一ps1", value: ".PS1", hasIssues: false},
		{name: "PATHEXT複数", value: ".CMD;.EXE", hasIssues: false},
		{name: "PATHEXT不正値のみ", value: "invalid", hasIssues: true},
		{name: "PATHEXT不正値混在", value: ".CMD;bad*ext;.EXE", hasIssues: true},
	}
	scanCases := []struct {
		name     string
		args     []string
		pathOnly bool
	}{
		{name: "全体自動選択", args: []string{"scan"}},
		{name: "全体明示省略拡張子", args: []string{"scan", "--command", "sample", "--command", "sample.v2", "--command", "alpha"}},
		{name: "全体明示拡張子付き", args: []string{"scan", "--command", "sample.ps1", "--command", "alpha.exe"}},
		{name: "全体不足混在", args: []string{"scan", "--command", "sample", "--command", "missing"}},
		{name: "PATH限定省略拡張子", args: []string{"scan", "--path-only", "--command", "sample", "--command", "sample.v2", "--command", "alpha"}, pathOnly: true},
		{name: "PATH限定明示拡張子付き", args: []string{"scan", "--path-only", "--command", "sample.ps1", "--command", "sample.v2.ps1"}, pathOnly: true},
		{name: "PATH限定不足混在", args: []string{"scan", "--path-only", "--command", "sample", "--command", "missing"}, pathOnly: true},
	}

	for _, pe := range pathExts {
		for _, sc := range scanCases {
			t.Run(pe.name+"/"+sc.name, func(t *testing.T) {
				base := setupRoundtripEnvironment(t)
				t.Setenv("PATHEXT", pe.value)

				recordPath := filepath.Join(base, "record.json")
				args := append(slices.Clone(sc.args), "--output", recordPath, "--json")
				var scanOut, scanErr bytes.Buffer
				scanCode := cli.Run(args, &scanOut, &scanErr)
				if scanCode == 64 {
					t.Fatalf("引数が不正扱いになりました: args=%v err=%s", args, scanErr.String())
				}
				if _, err := os.Stat(recordPath); err != nil {
					t.Fatalf("記録が保存されていません: %v", err)
				}

				var diffOut, diffErr bytes.Buffer
				diffCode := cli.Run([]string{"diff", "--before", recordPath, "--after", recordPath, "--json"}, &diffOut, &diffErr)
				result := decodeDiff(t, diffOut.Bytes())
				for _, issue := range result.Issues {
					if slices.Contains([]string{"invalid_record", "unreadable_record", "unsupported_schema_version"}, issue.Code) {
						t.Fatalf("scan が保存した記録を diff が不正と判定しました: code=%s issues=%+v", issue.Code, result.Issues)
					}
				}
				if len(result.Changes) != 0 {
					t.Fatalf("同一記録の比較で差分が発生しました: %+v", result.Changes)
				}
				if sc.pathOnly && !pe.hasIssues {
					if diffCode != 0 || result.Status != "unchanged" || len(result.Issues) != 0 {
						t.Fatalf("PATH限定記録の同一比較が unchanged になりませんでした: code=%d status=%s issues=%+v", diffCode, result.Status, result.Issues)
					}
				}
			})
		}
	}
}
