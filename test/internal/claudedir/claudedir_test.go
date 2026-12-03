// この continuo が使う Claude Code の設定ディレクトリと、その中で continuo が読む場所の決め方を確かめる（issue #369）。
package claudedir_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/claudedir"
)

// 目的: `claude.config_dir` を書いたときはその中を、書かないときはいまどおりホームから決めることを確かめる。
// 与える情報: 書いた場合と書かない場合の値と、一時ディレクトリのホーム。
// 成功条件: 設定ディレクトリ・`.claude.json`・会話の記録の根が表のとおりであること。
// とくに、書かないときの `.claude.json` がホームの直下であること（設定ディレクトリの中ではない）。
func TestPaths_書いたときと書かないときの場所(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(t.TempDir(), "claude work")
	cases := []struct {
		name       string
		configured string
		dir        string
		file       string
		root       string
	}{
		{"書かない", "", filepath.Join(home, ".claude"), filepath.Join(home, ".claude.json"),
			filepath.Join(home, ".claude", "projects")},
		{"書いた", configDir, configDir, filepath.Join(configDir, ".claude.json"),
			filepath.Join(configDir, "projects")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := claudedir.Dir(tc.configured, home); err != nil || got != tc.dir {
				t.Errorf("Dir = %q, %v; want %q", got, err, tc.dir)
			}
			if got, err := claudedir.ConfigFile(tc.configured, home); err != nil || got != tc.file {
				t.Errorf("ConfigFile = %q, %v; want %q", got, err, tc.file)
			}
			if got, err := claudedir.TranscriptRoot(tc.configured, home); err != nil || got != tc.root {
				t.Errorf("TranscriptRoot = %q, %v; want %q", got, err, tc.root)
			}
		})
	}
}

// 目的: 書かないときは何も確かめず、書いたときは `.claude.json` が在るかを確かめ、無ければ使う前の手順を案内することを確かめる。
// 与える情報: 空の値・`.claude.json` の無い設定ディレクトリ・在る設定ディレクトリ。
// 成功条件: 空と在るときは nil。無いときは誤りの文面に、パスと `CLAUDE_CONFIG_DIR='<パス>' claude` と `continuo trust` が入ること。
func TestCheckLoggedIn_ログインしていなければ手順を返す(t *testing.T) {
	if err := claudedir.CheckLoggedIn(""); err != nil {
		t.Errorf("書いていないのに誤りを返した: %v", err)
	}
	configDir := t.TempDir()
	err := claudedir.CheckLoggedIn(configDir)
	if err == nil {
		t.Fatalf(".claude.json が無いのに誤りを返さない")
	}
	for _, want := range []string{filepath.Join(configDir, ".claude.json"), "CLAUDE_CONFIG_DIR='" + configDir + "' claude", "continuo trust"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("誤りの文面に %q が無い: %v", want, err)
		}
	}
	if err := os.WriteFile(filepath.Join(configDir, ".claude.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatalf(".claude.json を書けません: %v", err)
	}
	if err := claudedir.CheckLoggedIn(configDir); err != nil {
		t.Errorf(".claude.json が在るのに誤りを返した: %v", err)
	}
}
