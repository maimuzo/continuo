package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
)

// 目的: issue #369 で消した3つのキーを書いたままだと、キー名と消してほしい旨を出して起動を止めることを確かめる。
//
// **未知のキーとして落とすだけだと、利用者は何をすればよいか分からない。**
// 与える情報: 消したキーを1つずつ書いた front matter。
// 成功条件: config.Load がエラーを返し、その文にキーの完全な名前と「この行を消してください」が含まれること。
func TestLoad_issue369で消したキーは名前を出して止める(t *testing.T) {
	cases := []struct {
		key   string
		front string
	}{
		{"tracker.provider.handoff.recheck_interval_ms", validFrontMatter + "    handoff:\n      recheck_interval_ms: 1000\n"},
		{"tracker.provider.handoff.on_assignee_gate", validFrontMatter + "    handoff:\n      on_assignee_gate: warn_only\n"},
		{"claude.hook_bridge", validFrontMatter + "claude:\n  hook_bridge:\n    listen: /tmp/x.sock\n"},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			path := writeWorkflow(t, c.front, "")
			_, err := config.Load(path)
			if err == nil {
				t.Fatal("消したキーを受け付けた")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.key) {
				t.Errorf("キーの名前が無い: %q", msg)
			}
			if !strings.Contains(msg, "この行を消してください") && !strings.Contains(msg, "Delete this line") {
				t.Errorf("消してほしい旨が無い: %q", msg)
			}
		})
	}
}

// 目的: continuo_local_name の形の検査を確かめる（issue #369。小文字英数字とハイフン、32文字まで）。
//
// 与える情報: 通る値と通らない値。
// 成功条件: 通る値は読めて Config に入り、通らない値はキー名を出して落ちること。
func TestLoad_continuo_local_nameの形(t *testing.T) {
	for _, ok := range []string{"worker1", "a", "0-b-c", strings.Repeat("a", config.MaxLocalNameLen)} {
		path := writeWorkflow(t, validFrontMatter+"continuo_local_name: \""+ok+"\"\n", "")
		loaded, err := config.Load(path)
		if err != nil {
			t.Fatalf("%q を受け付けない: %v", ok, err)
		}
		if loaded.Config.ContinuoLocalName != ok {
			t.Fatalf("読めた値 = %q", loaded.Config.ContinuoLocalName)
		}
	}
	for _, bad := range []string{"Worker", "-a", "a_b", "a.b", "あ", strings.Repeat("a", config.MaxLocalNameLen+1)} {
		assertLoadFailsWith(t, validFrontMatter+"continuo_local_name: \""+bad+"\"\n", "continuo_local_name")
	}
}

// 目的: claude.config_dir の検査を確かめる（issue #369）。
//
// 与える情報: 在るディレクトリ・`~` で始まるパス・相対パス・在らないパス・単引用符を含むパス。
// 成功条件: 在るディレクトリは絶対パスで読め、それ以外はキー名を出して落ちること。
func TestLoad_claude_config_dirの検査(t *testing.T) {
	const src = "rate_limit:\n  source: statusline\n"
	dir := t.TempDir()
	path := writeWorkflow(t, validFrontMatter+src+"claude:\n  config_dir: \""+dir+"\"\n", "")
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("在るディレクトリを受け付けない: %v", err)
	}
	if loaded.Config.Claude.ConfigDir != dir {
		t.Fatalf("読めた値 = %q", loaded.Config.Claude.ConfigDir)
	}

	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude-work"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("HOME", home)
	path = writeWorkflow(t, validFrontMatter+src+"claude:\n  config_dir: \"~/.claude-work\"\n", "")
	loaded, err = config.Load(path)
	if err != nil {
		t.Fatalf("~ で始まるパスを受け付けない: %v", err)
	}
	if loaded.Config.Claude.ConfigDir != filepath.Join(home, ".claude-work") {
		t.Fatalf("~ が展開されていない: %q", loaded.Config.Claude.ConfigDir)
	}

	quoted := filepath.Join(t.TempDir(), "it's")
	if err := os.Mkdir(quoted, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, bad := range []string{"relative/dir", filepath.Join(dir, "missing"), quoted} {
		assertLoadFailsWith(t, validFrontMatter+src+"claude:\n  config_dir: \""+bad+"\"\n", "claude.config_dir")
	}
}

// 目的: claude.config_dir と rate_limit.source: oauth_usage_api の組み合わせで起動を止めることを確かめる（issue #369）。
//
// 与える情報: config_dir だけを書き、rate_limit.source を既定のままにした front matter。
// 成功条件: エラーに claude.config_dir と oauth_usage_api の両方が含まれること。
func TestLoad_config_dirとoauth_usage_apiは組み合わせられない(t *testing.T) {
	dir := t.TempDir()
	front := validFrontMatter + "rate_limit:\n  source: oauth_usage_api\nclaude:\n  config_dir: \"" + dir + "\"\n"
	path := writeWorkflow(t, front, "")
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("組み合わせを受け付けた")
	}
	if !strings.Contains(err.Error(), "claude.config_dir") || !strings.Contains(err.Error(), "oauth_usage_api") {
		t.Fatalf("エラー文: %v", err)
	}
}

// 目的: claude.env に CLAUDE_CONFIG_DIR を書くと起動を止めることを確かめる（issue #369）。
//
// 与える情報: claude.env に CLAUDE_CONFIG_DIR を書いた front matter。
// 成功条件: エラーに CLAUDE_CONFIG_DIR と claude.config_dir の両方が含まれること。
func TestLoad_claude_envのCLAUDE_CONFIG_DIRは止める(t *testing.T) {
	front := validFrontMatter + "claude:\n  env:\n    CLAUDE_CONFIG_DIR: /tmp/x\n"
	path := writeWorkflow(t, front, "")
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("claude.env の CLAUDE_CONFIG_DIR を受け付けた")
	}
	if !strings.Contains(err.Error(), "CLAUDE_CONFIG_DIR") || !strings.Contains(err.Error(), "claude.config_dir") {
		t.Fatalf("エラー文: %v", err)
	}
}
