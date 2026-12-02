package herdr_test

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/herdr"
)

// 実スキーマ（`herdr api schema --json` の `schemas.request.$defs`。2026-12-03、herdr 0.9.1）の引数の全集合である。
var (
	paneProcessInfoSchemaKeys   = []string{"pane_id"}
	paneSendTextSchemaKeys      = []string{"pane_id", "text"}
	paneWaitForOutputSchemaKeys = []string{"pane_id", "source", "match", "lines", "strip_ansi", "timeout_ms"}
)

// 目的: pane.process_info が pane_id を送り、本物の herdr と同じ形の応答から shell_pid・
// foreground_process_group_id・foreground_processes を読み、シェルが前面に居るかを判定できることを確認する（issue #369）。
// 与える情報: 2026-12-03 に herdr 0.9.1 で測った「シェルだけの pane」の応答（tty は出てこない）。
// 成功条件: 送った method と引数が実スキーマに収まり、ShellInForeground が真になること。
func TestPaneProcessInfo_シェルだけのpaneを読む(t *testing.T) {
	fs := newFakeServer(t, func(t *testing.T, n int32, line []byte, conn net.Conn) {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			t.Errorf("偽サーバがリクエストを解析できませんでした: %v", err)
			return
		}
		// **構造体で返さず、本物の herdr の wire の形をそのまま書く**（実測の応答の写し）。
		writeResult(t, conn, req.ID, map[string]any{
			"type": "pane_process_info",
			"process_info": map[string]any{
				"pane_id":                     "w1:p1",
				"shell_pid":                   89262,
				"foreground_process_group_id": 89262,
				"foreground_processes": []any{map[string]any{
					"pid": 89262, "name": "zsh", "argv0": "zsh", "argv": []any{"-zsh"}, "cmdline": "-zsh", "cwd": "/tmp/x",
				}},
			},
		})
	})

	client := herdr.New(fs.SocketPath(), herdr.Timeouts{Read: time.Second})
	result, err := client.PaneProcessInfo(context.Background(), herdr.PaneProcessInfoParams{PaneID: "w1:p1"})
	if err != nil {
		t.Fatalf("PaneProcessInfo が失敗した: %v", err)
	}
	info := result.ProcessInfo
	if result.Type != "pane_process_info" || info.PaneID != "w1:p1" {
		t.Fatalf("応答の type か pane_id を読めていない: %+v", result)
	}
	if info.ShellPID == nil || *info.ShellPID != 89262 {
		t.Fatalf("shell_pid を読めていない: %v", info.ShellPID)
	}
	if len(info.ForegroundProcesses) != 1 || info.ForegroundProcesses[0].Name != "zsh" {
		t.Fatalf("foreground_processes を読めていない: %+v", info.ForegroundProcesses)
	}
	if info.TTY != nil {
		t.Fatalf("出てこない tty が null として読めていない: %v", *info.TTY)
	}
	if !info.ShellInForeground() {
		t.Fatalf("shell_pid と foreground_process_group_id が同じなのに、シェルが前面に居ないと判定した")
	}

	params := sentParams(t, fs, herdr.MethodPaneProcessInfo)
	if params["pane_id"] != "w1:p1" {
		t.Fatalf("pane_id が想定と違う: %v", params)
	}
	assertSchemaKeys(t, params, herdr.MethodPaneProcessInfo, paneProcessInfoSchemaKeys)
}

// 目的: シェルが前面に居るかの判定が、別のプロセスが前面に居るときと、値が null のときに偽になることを確認する（issue #369）。
// **null を 0 に化けさせると、両方 null のときに「同じ値」と誤って判定し、Claude Code への入力として送ってしまう。**
// 与える情報: 前面が sleep の応答（実測の値）、shell_pid が null の応答、両方 null の応答。
// 成功条件: 3つとも ShellInForeground が偽になること。
func TestPaneProcessInfo_前面がシェルでないかnullなら偽(t *testing.T) {
	cases := map[string]string{
		"前面がsleep":       `{"pane_id":"w1:p1","shell_pid":89262,"foreground_process_group_id":90130,"foreground_processes":[{"pid":90130,"name":"sleep"}]}`,
		"shell_pidがnull": `{"pane_id":"w1:p1","shell_pid":null,"foreground_process_group_id":90130}`,
		"両方null":         `{"pane_id":"w1:p1","shell_pid":null,"foreground_process_group_id":null}`,
		"両方無い":           `{"pane_id":"w1:p1"}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			var info herdr.PaneProcessInfo
			if err := json.Unmarshal([]byte(raw), &info); err != nil {
				t.Fatalf("解析できない: %v", err)
			}
			if info.ShellInForeground() {
				t.Fatalf("シェルが前面に居ると誤って判定した: %s", raw)
			}
		})
	}
}

// 目的: pane.send_text が pane_id と text の2つだけを送り、改行をそのまま届けることを確認する（issue #369）。
// 与える情報: 末尾に改行を持つ文字と、本物の herdr と同じ `{"type":"ok"}` の応答。
// 成功条件: 届いた text が送った文字と同じで、引数が実スキーマに収まること。
func TestPaneSendText_改行を含む文字をそのまま送る(t *testing.T) {
	fs := newFakeServer(t, func(t *testing.T, n int32, line []byte, conn net.Conn) {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			t.Errorf("偽サーバがリクエストを解析できませんでした: %v", err)
			return
		}
		writeResult(t, conn, req.ID, map[string]any{"type": "ok"})
	})

	const text = "echo hello\n"
	client := herdr.New(fs.SocketPath(), herdr.Timeouts{Read: time.Second})
	result, err := client.PaneSendText(context.Background(), herdr.PaneSendTextParams{PaneID: "w1:p1", Text: text})
	if err != nil {
		t.Fatalf("PaneSendText が失敗した: %v", err)
	}
	if result.Type != "ok" {
		t.Fatalf("応答の type が想定と違う: %q", result.Type)
	}
	params := sentParams(t, fs, herdr.MethodPaneSendText)
	if params["pane_id"] != "w1:p1" || params["text"] != text {
		t.Fatalf("送った引数が想定と違う: %v", params)
	}
	assertSchemaKeys(t, params, herdr.MethodPaneSendText, paneSendTextSchemaKeys)
}

// 目的: pane.wait_for_output が source に API の綴り（recent_unwrapped）を、match に type と value を、
// timeout_ms を送り、一致したときの応答から matched_line を読むことを確認する（issue #369）。
// 与える情報: substring の一致の条件と、2026-12-03 に測った output_matched の応答の形。
// 成功条件: 送った引数がそのまま届き、実スキーマに収まり、matched_line が読めること。
func TestPaneWaitForOutput_一致した行を読む(t *testing.T) {
	fs := newFakeServer(t, func(t *testing.T, n int32, line []byte, conn net.Conn) {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			t.Errorf("偽サーバがリクエストを解析できませんでした: %v", err)
			return
		}
		writeResult(t, conn, req.ID, map[string]any{
			"type":         "output_matched",
			"pane_id":      "w1:p1",
			"revision":     0,
			"matched_line": "continuo-env-abc:/tmp/cfg dir",
			"read": map[string]any{
				"pane_id": "w1:p1", "workspace_id": "w1", "tab_id": "w1:t1", "source": "recent_unwrapped",
				"format": "text", "text": "continuo-env-abc:/tmp/cfg dir\n$", "revision": 0, "truncated": false,
			},
		})
	})

	client := herdr.New(fs.SocketPath(), herdr.Timeouts{Read: time.Second})
	result, err := client.PaneWaitForOutput(context.Background(), herdr.PaneWaitForOutputParams{
		PaneID:    "w1:p1",
		Source:    herdr.ReadSourceRecentUnwrapped,
		Match:     herdr.OutputMatch{Type: herdr.OutputMatchSubstring, Value: "continuo-env-abc:/tmp/cfg dir"},
		TimeoutMs: 500,
	})
	if err != nil {
		t.Fatalf("PaneWaitForOutput が失敗した: %v", err)
	}
	if result.Type != "output_matched" || result.MatchedLine != "continuo-env-abc:/tmp/cfg dir" {
		t.Fatalf("応答を読めていない: %+v", result)
	}

	params := sentParams(t, fs, herdr.MethodPaneWaitForOutput)
	if params["source"] != "recent_unwrapped" {
		t.Fatalf("source が API の綴りになっていない: %v", params["source"])
	}
	match, ok := params["match"].(map[string]any)
	if !ok || match["type"] != "substring" || match["value"] != "continuo-env-abc:/tmp/cfg dir" {
		t.Fatalf("match が想定と違う: %v", params["match"])
	}
	if params["timeout_ms"] != float64(500) {
		t.Fatalf("timeout_ms が想定と違う: %v", params["timeout_ms"])
	}
	if _, ok := params["lines"]; ok {
		t.Fatalf("0 の lines を送っている: %v", params)
	}
	assertSchemaKeys(t, params, herdr.MethodPaneWaitForOutput, paneWaitForOutputSchemaKeys)
}

// 目的: 期限までに一致しなかったとき、herdr が返す `timeout` を ErrCodeTimeout として受け取れることを確認する
// （continuo 側の読み取りの上限が herdr 側より先に切れると、ErrCodeReadTimeout に化けて見分けられない）。
// 与える情報: 待ち受けの長さ（200ms）だけ待ってから、実測の文面の `timeout` を返す偽サーバ。Read は 100ms。
// 成功条件: 戻りの誤りが ErrCodeTimeout であること（ErrCodeReadTimeout でないこと）。
func TestPaneWaitForOutput_時間切れはherdrのtimeoutで返る(t *testing.T) {
	fs := newFakeServer(t, func(t *testing.T, n int32, line []byte, conn net.Conn) {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			t.Errorf("偽サーバがリクエストを解析できませんでした: %v", err)
			return
		}
		time.Sleep(200 * time.Millisecond)
		writeErrorResponse(t, conn, "", "timeout", "timed out waiting for output match")
	})

	client := herdr.New(fs.SocketPath(), herdr.Timeouts{Read: 100 * time.Millisecond})
	_, err := client.PaneWaitForOutput(context.Background(), herdr.PaneWaitForOutputParams{
		PaneID:    "w1:p1",
		Source:    herdr.ReadSourceRecentUnwrapped,
		Match:     herdr.OutputMatch{Type: herdr.OutputMatchSubstring, Value: "never"},
		TimeoutMs: 200,
	})
	if !herdr.IsCode(err, herdr.ErrCodeTimeout) {
		t.Fatalf("herdr の timeout として受け取れていない: %v", err)
	}
}

// 目的: workspace.create に env を渡すと、その値がそのまま送られることを確認する
// （issue #369。statusline取得の pane へ CLAUDE_CONFIG_DIR を渡す経路）。
// 与える情報: 空白を含む値の env と、本物の herdr と同じ形の応答。
// 成功条件: 送った env が同じ値で届き、引数が実スキーマに収まること。
func TestWorkspaceCreate_envを渡すとそのまま送る(t *testing.T) {
	fs := newFakeServer(t, func(t *testing.T, n int32, line []byte, conn net.Conn) {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			t.Errorf("偽サーバがリクエストを解析できませんでした: %v", err)
			return
		}
		writeResult(t, conn, req.ID, map[string]any{
			"type":      "workspace_created",
			"workspace": map[string]any{"workspace_id": "w20"},
			"tab":       map[string]any{"tab_id": "w20:t1", "workspace_id": "w20"},
			"root_pane": map[string]any{"pane_id": "w20:p1", "workspace_id": "w20"},
		})
	})

	client := herdr.New(fs.SocketPath(), herdr.Timeouts{Read: time.Second})
	focus := false
	if _, err := client.WorkspaceCreate(context.Background(), herdr.WorkspaceCreateParams{
		Cwd:   "/tmp/x",
		Label: herdr.StatuslineFetchLabel,
		Focus: &focus,
		Env:   map[string]string{herdr.ClaudeConfigDirEnv: "/tmp/cfg dir"},
	}); err != nil {
		t.Fatalf("WorkspaceCreate が失敗した: %v", err)
	}
	params := sentParams(t, fs, herdr.MethodWorkspaceCreate)
	env, ok := params["env"].(map[string]any)
	if !ok || len(env) != 1 || env[herdr.ClaudeConfigDirEnv] != "/tmp/cfg dir" {
		t.Fatalf("env が想定と違う: %v", params["env"])
	}
	assertSchemaKeys(t, params, herdr.MethodWorkspaceCreate, workspaceCreateSchemaKeys)
}
