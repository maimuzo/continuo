package doctor_test

// `claude.config_dir`（issue #369）を書いた continuo で、doctor が `.claude.json` をその設定ディレクトリから読み、
// まだログインしていなければ使う前の手順を案内することを確かめる。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/doctor"
)

// writeConfigDirLocal は WORKFLOW.md の隣の WORKFLOW.local.md に `claude.config_dir` を書く。
//
// t: 呼び出し元のテスト。
// fx: 対象の fixture。
// 戻り値: 作った設定ディレクトリの絶対パス。
func writeConfigDirLocal(t *testing.T, fx *fixture) string {
	t.Helper()
	configDir := filepath.Join(fx.Root, "claude-work")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("設定ディレクトリを作れません: %v", err)
	}
	localPath := filepath.Join(filepath.Dir(fx.WorkflowPath), "WORKFLOW.local.md")
	body := "---\nclaude:\n  config_dir: " + configDir + "\n---\n"
	if err := os.WriteFile(localPath, []byte(body), 0o600); err != nil {
		t.Fatalf("WORKFLOW.local.md を書けません: %v", err)
	}
	return configDir
}

// 目的: `claude.config_dir` の設定ディレクトリに `.claude.json` が無いとき、`Claude の設定` が `✗` になり、
// 直し方に使う前の4つの手順（`CLAUDE_CONFIG_DIR=<パス> claude` でログイン → 設定 → `continuo trust` → 起動）が入ることを確かめる。
// 与える情報: `.claude.json` の無い設定ディレクトリを書いた WORKFLOW.local.md（`~/.claude.json` は信頼済み）。
// 成功条件: `Claude の設定` が `✗`、直し方に `CLAUDE_CONFIG_DIR='<パス>' claude` と `continuo trust` が入ること。
// `信頼登録` が `✓` にならないこと（`~/.claude.json` ではなく設定ディレクトリの中を読む）。
func TestDoctorClaudeConfigDir_ログインしていなければ手順を案内する(t *testing.T) {
	fx := newFixture(t)
	configDir := writeConfigDirLocal(t, fx)

	report := fx.Run(t)

	res := assertSymbol(t, report, doctor.LabelClaudeHome, doctor.SymbolMissing)
	remedies := strings.Join(res.Remedies, "\n")
	if !strings.Contains(remedies, "CLAUDE_CONFIG_DIR='"+configDir+"' claude") || !strings.Contains(remedies, "continuo trust") {
		t.Errorf("直し方にログインの手順が入っていない: %v", res.Remedies)
	}
	if got := resultOf(t, report, doctor.LabelTrust); got.Symbol == doctor.SymbolOK {
		t.Errorf("設定ディレクトリに .claude.json が無いのに信頼登録が ✓ になった（~/.claude.json を読んでいる）: %+v", got)
	}
}

// 目的: `claude.config_dir` を書いたとき、`信頼登録` が `~/.claude.json` ではなくその設定ディレクトリの
// `.claude.json` を読むことを確かめる。
// 与える情報: `~/.claude.json` では未承認、設定ディレクトリの `.claude.json` では承認済みの clone。
// 成功条件: `Claude の設定` と `信頼登録` が `✓` になること。
func TestDoctorClaudeConfigDir_信頼登録をその設定ディレクトリから読む(t *testing.T) {
	fx := newFixture(t)
	configDir := writeConfigDirLocal(t, fx)
	writeTrustFile(t, fx.Home, fx.RepoDir, false)
	writeTrustFile(t, configDir, fx.RepoDir, true)

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelClaudeHome, doctor.SymbolOK)
	assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolOK)
}
