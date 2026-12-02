package trust_test

// `continuo trust` が、`claude.config_dir` を書いたときにその設定ディレクトリの `.claude.json` を読み書きすることを
// 確かめる（issue #369）。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/trust"
	"github.com/maimuzo/continuo/internal/workspace"
)

// 目的: `ClaudeConfigDir` を渡すと、`~/.claude.json` ではなく `<設定ディレクトリ>/.claude.json` に書き、
// バックアップもその隣に置き、`~/.claude.json` には触らないことを確かめる。
// 与える情報: 中身の違う `~/.claude.json` と設定ディレクトリの `.claude.json`。未信頼の clone。
// 成功条件: 設定ディレクトリの `.claude.json` だけが信頼済みになり、バックアップが設定ディレクトリに1つでき、
// `~/.claude.json` が1バイトも変わらないこと。
func TestTrustClaudeConfigDir_その設定ディレクトリのclaude_jsonに書く(t *testing.T) {
	repo := initRepo(t, "hello-world")
	home, homeFile := fakeHome(t, `{"projects":{}}`)
	configDir, _ := fakeHome(t, `{"projects":{},"numStartups":1}`)
	before, err := os.ReadFile(homeFile)
	if err != nil {
		t.Fatalf("~/.claude.json を読めません: %v", err)
	}
	clones := map[string]string{"octocat/hello-world": repo}
	opts := optionsFor(home, clones)
	opts.ClaudeConfigDir = configDir
	opts.Repositories = []string{"octocat/hello-world"}

	report, err := trust.Plan(context.Background(), opts)
	if err != nil {
		t.Fatalf("調べられなかった: %v", err)
	}
	if want := filepath.Join(configDir, ".claude.json"); report.ClaudeConfigPath != want {
		t.Errorf("調べたファイル = %q, want %q", report.ClaudeConfigPath, want)
	}
	result, err := trust.Apply(context.Background(), opts, report)
	if err != nil {
		t.Fatalf("登録できなかった: %v", err)
	}
	if len(result.Verified) != 1 {
		t.Fatalf("書いたあとの確認が通っていない: %+v", result)
	}
	if filepath.Dir(result.BackupPath) != configDir {
		t.Errorf("バックアップが設定ディレクトリの外にある: %s", result.BackupPath)
	}
	trusted, reason, err := workspace.CheckTrustForClonePath(repo, filepath.Join(configDir, ".claude.json"))
	if err != nil || !trusted {
		t.Errorf("設定ディレクトリの .claude.json が信頼済みになっていない: %v %s", err, reason)
	}
	after, err := os.ReadFile(homeFile)
	if err != nil {
		t.Fatalf("~/.claude.json を読めません: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("~/.claude.json を書き換えた:\n%s", after)
	}
}

// 目的: 設定ディレクトリに `.claude.json` が無いとき、作らずに止め、使う前の手順（ログイン）を案内することを確かめる。
// 与える情報: `.claude.json` の無い設定ディレクトリ。
// 成功条件: 誤りが ErrNoClaudeConfig を辿れ、文面に `CLAUDE_CONFIG_DIR='<パス>' claude` が入り、ファイルが作られないこと。
func TestTrustClaudeConfigDir_ログインしていなければ手順を添えて止める(t *testing.T) {
	repo := initRepo(t, "hello-world")
	home, _ := fakeHome(t, `{"projects":{}}`)
	configDir := t.TempDir()
	clones := map[string]string{"octocat/hello-world": repo}
	opts := optionsFor(home, clones)
	opts.ClaudeConfigDir = configDir
	opts.Repositories = []string{"octocat/hello-world"}

	report, err := trust.Plan(context.Background(), opts)
	if err != nil {
		t.Fatalf("調べられなかった: %v", err)
	}
	_, err = trust.Apply(context.Background(), opts, report)
	if !errors.Is(err, trust.ErrNoClaudeConfig) {
		t.Fatalf("ErrNoClaudeConfig を返していない: %v", err)
	}
	if !strings.Contains(err.Error(), "CLAUDE_CONFIG_DIR='"+configDir+"' claude") {
		t.Errorf("ログインの手順が入っていない: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(configDir, ".claude.json")); !os.IsNotExist(statErr) {
		t.Errorf(".claude.json を作った: %v", statErr)
	}
}
