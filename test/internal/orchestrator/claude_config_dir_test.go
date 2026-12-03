// `claude.config_dir` を書いた continuo が、pane のシェルへ `CLAUDE_CONFIG_DIR` を渡してから Claude Code を起動し、
// 会話の記録・ステータスラインの転送先をその設定ディレクトリから決めることを確かめる（issue #369）。
//
// **書かない利用者の振る舞いが1つも変わらないこと**もここで確かめる（pane へ1文字も送らない）。
package orchestrator_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/hookserver"
	"github.com/maimuzo/continuo/internal/ratelimit"
)

// PaneProcessInfo は、シェルが前面に居る pane を返す（issue #369）。
//
// **stub は `claude.config_dir` を書いたテストで着手を通さない**ので、既定の形だけを返す。
func (s *stubHerdr) PaneProcessInfo(_ context.Context, params herdr.PaneProcessInfoParams) (*herdr.PaneProcessInfoResult, error) {
	pid := uint32(100)
	return &herdr.PaneProcessInfoResult{
		Type: "pane_process_info",
		ProcessInfo: herdr.PaneProcessInfo{
			PaneID: params.PaneID, ShellPID: &pid, ForegroundProcessGroupID: &pid,
		},
	}, nil
}

// PaneSendText は送れたことにする（issue #369）。
func (s *stubHerdr) PaneSendText(_ context.Context, _ herdr.PaneSendTextParams) (*herdr.PaneSendTextResult, error) {
	return &herdr.PaneSendTextResult{Type: "ok"}, nil
}

// PaneWaitForOutput は印の行が出たことにする（issue #369）。
func (s *stubHerdr) PaneWaitForOutput(
	_ context.Context, params herdr.PaneWaitForOutputParams,
) (*herdr.PaneWaitForOutputResult, error) {
	return &herdr.PaneWaitForOutputResult{Type: "output_matched", PaneID: params.PaneID, MatchedLine: params.Match.Value}, nil
}

// newConfigDirFixture は、`claude.config_dir` を一時ディレクトリへ向けた fixture を組み立てる。
//
// **信頼の記録（`.claude.json`）を、その設定ディレクトリへ写す。**`claude.config_dir` を書いた continuo は
// `~/.claude.json` ではなく `<config_dir>/.claude.json` を読むので、写さないと着手の段0 で弾かれる。
//
// t: 呼び出し元のテスト。
// mutate: そのほかの設定の書き換え（nil なら無し）。
// 戻り値の1つ目: 組み立てた fixture。
// 戻り値の2つ目: 設定ディレクトリの絶対パス。
func newConfigDirFixture(t *testing.T, mutate func(cfg *config.Config)) (*fixture, string) {
	t.Helper()
	configDir := filepath.Join(t.TempDir(), "claude config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("設定ディレクトリを作成できません: %v", err)
	}
	fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) {
		cfg.Claude.ConfigDir = configDir
		if mutate != nil {
			mutate(cfg)
		}
	}})
	trust, err := os.ReadFile(filepath.Join(fx.HomeDir, ".claude.json"))
	if err != nil {
		t.Fatalf("~/.claude.json を読めません: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, ".claude.json"), trust, 0o600); err != nil {
		t.Fatalf("設定ディレクトリの .claude.json を書けません: %v", err)
	}
	return fx, configDir
}

// paneEnvMethods は pane へ CLAUDE_CONFIG_DIR を渡す3つのメソッドである。
var paneEnvMethods = []string{herdr.MethodPaneProcessInfo, herdr.MethodPaneSendText, herdr.MethodPaneWaitForOutput}

// 目的: `claude.config_dir` を書いた continuo が、`agent.start` の直前に pane のシェルへ
// `export CLAUDE_CONFIG_DIR='<パス>'` と読み戻しの printf を送り、印の行を待ってから起動することを確かめる。
// 与える情報: 空白を含む設定ディレクトリ。シェルが前面に居て、送った1行を実行する pane（既定の台本）。
// 成功条件: pane.process_info → pane.send_text → pane.wait_for_output → agent.start の順に呼ばれること。
// 送った文字が設定ディレクトリを単一引用で囲んだ export の1行で、改行で終わること。待つ印に設定ディレクトリが入ること。
func TestClaudeConfigDir_agent_startの前にpaneのシェルへ送って読み戻す(t *testing.T) {
	fx, configDir := newConfigDirFixture(t, nil)
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "agent.start が呼ばれる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentStart) >= 1
	})

	var order []string
	var sent, waited string
	for _, r := range fx.Herdr.Requests() {
		switch r.Method {
		case herdr.MethodPaneProcessInfo, herdr.MethodPaneSendText, herdr.MethodPaneWaitForOutput, herdr.MethodAgentStart:
			order = append(order, r.Method)
		}
		if r.Method == herdr.MethodPaneSendText && sent == "" {
			sent, _ = r.Params["text"].(string)
		}
		if r.Method == herdr.MethodPaneWaitForOutput && waited == "" {
			if m, ok := r.Params["match"].(map[string]any); ok {
				waited, _ = m["value"].(string)
			}
		}
	}
	want := []string{herdr.MethodPaneProcessInfo, herdr.MethodPaneSendText, herdr.MethodPaneWaitForOutput, herdr.MethodAgentStart}
	if len(order) < len(want) || strings.Join(order[:len(want)], ",") != strings.Join(want, ",") {
		t.Fatalf("呼ぶ順が違う: %v, want 先頭が %v", order, want)
	}
	if !strings.HasPrefix(sent, "export CLAUDE_CONFIG_DIR='"+configDir+"'; ") || !strings.HasSuffix(sent, "\n") {
		t.Errorf("送った1行が export の形ではない: %q", sent)
	}
	if !strings.HasPrefix(waited, "continuo-env-") || !strings.HasSuffix(waited, ":"+configDir) {
		t.Errorf("待つ印に設定ディレクトリが入っていない: %q", waited)
	}
}

// 目的: `claude.config_dir` を書かない利用者では、pane へ1文字も送らず、herdr の3つのメソッドを1度も呼ばないことを確かめる
// （いまの振る舞いを変えない）。
// 与える情報: 既定の設定。
// 成功条件: agent.start は呼ばれ、pane.process_info・pane.send_text・pane.wait_for_output はどれも0回であること。
func TestClaudeConfigDir_書かなければpaneへ何も送らない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "agent.start が呼ばれる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentStart) >= 1
	})
	for _, m := range paneEnvMethods {
		if got := fx.Herdr.CountMethod(m); got != 0 {
			t.Errorf("claude.config_dir を書いていないのに %s を %d 回呼んだ", m, got)
		}
	}
}

// 目的: pane の前面がシェルに戻らないあいだは何も送らず、予算を使い切ったら `agent.start` を叩かずに
// 着手を失敗にすることを確かめる（Claude Code が前面に居る pane へ送ると、Claude Code への入力になる）。
// 与える情報: 前面のプロセスグループがシェルと違う pane。予算 300ms・間隔 50ms。
// 成功条件: pane.send_text も agent.start も呼ばれず、「pane の前面がシェルに戻らない」文面で着手が失敗すること。
func TestClaudeConfigDir_前面がシェルでなければ送らずに着手を失敗にする(t *testing.T) {
	fx, _ := newConfigDirFixture(t, nil)
	fx.Orc.SetPaneEnvOptionsForTest(herdr.PaneEnvOptions{Budget: 300 * time.Millisecond, Interval: 50 * time.Millisecond})
	fx.AllowLog("着手に失敗しました", "CLAUDE_CONFIG_DIR")
	fx.Herdr.Handle(herdr.MethodPaneProcessInfo, func(params map[string]any) (any, *rpcErr) {
		return map[string]any{
			"type": "pane_process_info",
			"process_info": map[string]any{
				"pane_id": params["pane_id"], "shell_pid": 100, "foreground_process_group_id": 200,
				"foreground_processes": []any{map[string]any{"pid": 200, "name": "claude", "cmdline": "claude"}},
			},
		}, nil
	})
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "着手の失敗がログに出る", func() bool {
		return strings.Contains(fx.Logs.String(), "pane の前面がシェルに戻らない")
	})
	if got := fx.Herdr.CountMethod(herdr.MethodPaneSendText); got != 0 {
		t.Errorf("前面がシェルでないのに pane.send_text を %d 回呼んだ", got)
	}
	if got := fx.Herdr.CountMethod(herdr.MethodAgentStart); got != 0 {
		t.Errorf("CLAUDE_CONFIG_DIR を渡せていないのに agent.start を %d 回呼んだ", got)
	}
}

// 目的: 送っても印の行が出ない（pane のシェルが export を実行しない）まま予算を使い切ったら、
// `agent.start` を叩かずに着手を失敗にすることを確かめる（既定のアカウントで黙って動かさない）。
// 与える情報: 常に timeout を返す pane.wait_for_output。予算 300ms・間隔 50ms。
// 成功条件: pane.send_text は1回以上呼ばれ、agent.start は呼ばれず、「受け取れませんでした」の文面で着手が失敗すること。
func TestClaudeConfigDir_読み戻せないまま時間切れなら着手を失敗にする(t *testing.T) {
	fx, _ := newConfigDirFixture(t, nil)
	fx.Orc.SetPaneEnvOptionsForTest(herdr.PaneEnvOptions{Budget: 300 * time.Millisecond, Interval: 50 * time.Millisecond})
	fx.AllowLog("着手に失敗しました", "CLAUDE_CONFIG_DIR")
	fx.Herdr.Handle(herdr.MethodPaneWaitForOutput, func(map[string]any) (any, *rpcErr) {
		return nil, &rpcErr{Code: "timeout", Message: "timed out waiting for output match"}
	})
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "着手の失敗がログに出る", func() bool {
		return strings.Contains(fx.Logs.String(), "受け取れませんでした")
	})
	if got := fx.Herdr.CountMethod(herdr.MethodPaneSendText); got < 1 {
		t.Errorf("pane.send_text を1度も呼んでいない")
	}
	if got := fx.Herdr.CountMethod(herdr.MethodAgentStart); got != 0 {
		t.Errorf("読み戻せていないのに agent.start を %d 回呼んだ", got)
	}
}

// 目的: `claude.config_dir` を書いた continuo のステータスラインの転送先が、continuo のプロセスの
// `CLAUDE_CONFIG_DIR` ではなく、`claude.config_dir` の settings.json から決まることを確かめる。
// 与える情報: プロセスの CLAUDE_CONFIG_DIR と claude.config_dir の両方の settings.json に、別々の statusLine。
// 成功条件: env の CONTINUO_STATUSLINE_COMMAND が claude.config_dir のほうのコマンドであること。
func TestClaudeConfigDir_ステータスラインの転送先をその設定ディレクトリから選ぶ(t *testing.T) {
	fx, configDir := newConfigDirFixture(t, func(cfg *config.Config) {
		cfg.RateLimit.Source = ratelimit.SourceStatusline
	})
	writeJSONFile(t, os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json",
		`{"statusLine":{"type":"command","command":"process-statusline.sh"}}`)
	writeJSONFile(t, configDir, "settings.json",
		`{"statusLine":{"type":"command","command":"account-statusline.sh"}}`)

	env := envOf(t, startAndReadIssueSettings(t, fx))

	if got := env[forwardEnvName]; got != "account-statusline.sh" {
		t.Errorf("env の %s = %q, want claude.config_dir の settings.json のコマンド", forwardEnvName, got)
	}
}

// 目的: `claude.config_dir` を書いた continuo では、会話の記録の根が `<config_dir>/projects` になり、
// その外の transcript_path が届いたら、いまどおり項目を落としたうえで
// 「CLAUDE_CONFIG_DIR が pane に届いていない」を1つの continuo で1度だけ書くことを確かめる。
// 与える情報: `Options.TranscriptRoot` を渡さない組み立て（本番と同じ決め方）。根の内側と外側に置いた transcript。
// 成功条件: 内側の transcript では WARN が出ないこと。外側を2回届けると、根の外で捨てた WARN が2回、
// 届いていない WARN が1回だけ出ること。
func TestClaudeConfigDir_根の外の記録が届いたら届いていないと1度だけ書く(t *testing.T) {
	// **根は起動の時点で在るものにしておく。**無い根は字句のまま持たれ、macOS の一時ディレクトリ
	// （/var → /private/var のシンボリックリンク）を解いた transcript_path と食い違う（いまの `~/.claude/projects` と同じ）。
	configDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("一時ディレクトリを解決できません: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(configDir, "projects"), 0o700); err != nil {
		t.Fatalf("記録の根を作成できません: %v", err)
	}
	fx := newStubFixture(t, stubFixtureOptions{
		Logs:   true,
		Mutate: func(cfg *config.Config) { cfg.Claude.ConfigDir = configDir },
	})
	defer fx.Close()
	adoptRun(fx, 188)
	session := "session-188"

	inside := writeTranscript(t, filepath.Join(configDir, "projects", "wt"), session+".jsonl", []any{
		typedUserLine("p1", "実装してください"),
	})
	fx.Orc.OnHook(hookserver.HookEvent{HookEventName: "PreToolUse", SessionID: session, TranscriptPath: inside})
	if n := fx.countLog("level=WARN"); n != 0 {
		t.Fatalf("根の内側の transcript で WARN が出た: %s", fx.Logs.String())
	}

	outside := writeTranscript(t, t.TempDir(), session+".jsonl", []any{
		typedUserLine("p1", "実装してください"),
	})
	for range 2 {
		fx.Orc.OnHook(hookserver.HookEvent{HookEventName: "PreToolUse", SessionID: session, TranscriptPath: outside})
	}
	if n := fx.countLog("許可された置き場所の外"); n != 2 {
		t.Errorf("根の外で捨てた WARN が %d 回（want 2）: %s", n, fx.Logs.String())
	}
	if n := fx.countLog("CLAUDE_CONFIG_DIR が pane に届いていない"); n != 1 {
		t.Errorf("届いていない WARN が %d 回（want 1）: %s", n, fx.Logs.String())
	}
}
