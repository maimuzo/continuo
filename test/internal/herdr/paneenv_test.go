package herdr_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/herdr"
)

// fakePaneEnvCaller は SendClaudeConfigDir に渡す偽の herdr の呼び出しである。
//
// processInfo は呼ばれるたびに順に1つずつ返す（尽きたら最後のものを返し続ける）。
// echoOn は「何回目の送信を、シェルが実行したことにするか」（1始まり。0 なら一度も実行しない）。
// シェルが実行した送信の印だけを wait_for_output が見つける。
type fakePaneEnvCaller struct {
	mu          sync.Mutex
	processInfo []func() (*herdr.PaneProcessInfoResult, error)
	echoOn      int

	infoCalls int
	sends     []herdr.PaneSendTextParams
	waits     []herdr.PaneWaitForOutputParams
	executed  []string // シェルが実行した送信が出した印の行
}

func (f *fakePaneEnvCaller) PaneProcessInfo(
	ctx context.Context, params herdr.PaneProcessInfoParams,
) (*herdr.PaneProcessInfoResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.infoCalls
	f.infoCalls++
	if i >= len(f.processInfo) {
		i = len(f.processInfo) - 1
	}
	return f.processInfo[i]()
}

func (f *fakePaneEnvCaller) PaneSendText(
	ctx context.Context, params herdr.PaneSendTextParams,
) (*herdr.PaneSendTextResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, params)
	if f.echoOn > 0 && len(f.sends) >= f.echoOn {
		// 送った1行から、シェルが出す印の行を作る（`export X='dir'; printf '…' 'nonce' "$X"`）。
		f.executed = append(f.executed, markerFromLine(params.Text))
	}
	return &herdr.PaneSendTextResult{Type: "ok"}, nil
}

func (f *fakePaneEnvCaller) PaneWaitForOutput(
	ctx context.Context, params herdr.PaneWaitForOutputParams,
) (*herdr.PaneWaitForOutputResult, error) {
	f.mu.Lock()
	f.waits = append(f.waits, params)
	executed := append([]string(nil), f.executed...)
	f.mu.Unlock()
	for _, line := range executed {
		if strings.Contains(line, params.Match.Value) {
			return &herdr.PaneWaitForOutputResult{Type: "output_matched", PaneID: params.PaneID, MatchedLine: line}, nil
		}
	}
	return nil, &herdr.Error{Code: herdr.ErrCodeTimeout, Message: "timed out waiting for output match"}
}

// markerFromLine は PaneEnvExportLine の1行から、シェルが実行したときに出る印の行を作る（偽のシェル）。
func markerFromLine(line string) string {
	// export CLAUDE_CONFIG_DIR='<dir>'; printf 'continuo-env-%s:%s\n' '<nonce>' "$CLAUDE_CONFIG_DIR"
	dirStart := strings.Index(line, "='") + 2
	dirEnd := strings.Index(line[dirStart:], "'") + dirStart
	dir := line[dirStart:dirEnd]
	rest := line[strings.Index(line, `\n' '`)+len(`\n' '`):]
	nonce := rest[:strings.Index(rest, "'")]
	return "continuo-env-" + nonce + ":" + dir
}

// shellInfo は「シェルが前面に居る」応答を返す。
func shellInfo() (*herdr.PaneProcessInfoResult, error) {
	pid := uint32(100)
	return &herdr.PaneProcessInfoResult{Type: "pane_process_info", ProcessInfo: herdr.PaneProcessInfo{
		PaneID: "w1:p1", ShellPID: &pid, ForegroundProcessGroupID: &pid,
	}}, nil
}

// busyInfo は「シェルの上で別のプログラムが前面に居る」応答を返す。
func busyInfo() (*herdr.PaneProcessInfoResult, error) {
	shell, fg := uint32(100), uint32(200)
	return &herdr.PaneProcessInfoResult{Type: "pane_process_info", ProcessInfo: herdr.PaneProcessInfo{
		PaneID: "w1:p1", ShellPID: &shell, ForegroundProcessGroupID: &fg,
	}}, nil
}

// nullInfo は shell_pid と foreground_process_group_id が null の応答を返す。
func nullInfo() (*herdr.PaneProcessInfoResult, error) {
	return &herdr.PaneProcessInfoResult{Type: "pane_process_info", ProcessInfo: herdr.PaneProcessInfo{PaneID: "w1:p1"}}, nil
}

// failInfo は pane.process_info の失敗を返す。
func failInfo() (*herdr.PaneProcessInfoResult, error) {
	return nil, &herdr.Error{Code: herdr.ErrCodeTransport, Message: "boom", Retryable: true}
}

// fastOpts はテスト用の短い予算と間隔、決まった順の一度きりの値である。
func fastOpts(budget time.Duration) herdr.PaneEnvOptions {
	var mu sync.Mutex
	n := 0
	return herdr.PaneEnvOptions{
		Budget:   budget,
		Interval: 5 * time.Millisecond,
		NewNonce: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			n++
			return "nonce" + string(rune('0'+n)), nil
		},
	}
}

const testConfigDir = "/tmp/claude config/acct-b"

// 目的: シェルが前面に居る pane へ、計画どおりの1行と改行を1回だけ送り、印の行を
// recent_unwrapped の substring で待って成功することを確認する（issue #369）。
// 与える情報: いつもシェルが前面に居て、1回目の送信を実行する偽の herdr。空白を含むパス。
// 成功条件: 誤りが nil。送った text が PaneEnvExportLine と同じで、待った条件が印の行と同じであること。
func TestSendClaudeConfigDir_シェルが前面なら送って読み戻す(t *testing.T) {
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){shellInfo}, echoOn: 1}
	if err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(time.Second)); err != nil {
		t.Fatalf("読み戻せるのに失敗した: %v", err)
	}
	if len(f.sends) != 1 {
		t.Fatalf("送った回数が1回でない: %d", len(f.sends))
	}
	want := `export CLAUDE_CONFIG_DIR='/tmp/claude config/acct-b'; printf 'continuo-env-%s:%s\n' 'nonce1' "$CLAUDE_CONFIG_DIR"` + "\n"
	if f.sends[0].Text != want || f.sends[0].PaneID != "w1:p1" {
		t.Fatalf("送った1行が計画と違う:\n got %q\nwant %q", f.sends[0].Text, want)
	}
	w := f.waits[0]
	if w.Source != herdr.ReadSourceRecentUnwrapped || w.Match.Type != herdr.OutputMatchSubstring ||
		w.Match.Value != "continuo-env-nonce1:/tmp/claude config/acct-b" || w.TimeoutMs != 5 {
		t.Fatalf("待った条件が計画と違う: %+v", w)
	}
}

// 目的: 前面がシェルでない・null・pane.process_info が失敗したあいだは何も送らず、
// シェルが前面に戻ってから送ることを確認する（Claude Code が前面に居る pane へ送ると入力になる。設計 3-80）。
// 与える情報: 別のプログラム → null → 失敗 → シェル の順に答える偽の herdr。
// 成功条件: 成功し、送信は1回だけで、pane.process_info を4回以上呼んでいること。
func TestSendClaudeConfigDir_シェルに戻るまで送らない(t *testing.T) {
	f := &fakePaneEnvCaller{
		processInfo: []func() (*herdr.PaneProcessInfoResult, error){busyInfo, nullInfo, failInfo, shellInfo},
		echoOn:      1,
	}
	if err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(time.Second)); err != nil {
		t.Fatalf("シェルに戻ったのに失敗した: %v", err)
	}
	if f.infoCalls < 4 || len(f.sends) != 1 {
		t.Fatalf("シェルに戻る前に送ったか、見直していない: infoCalls=%d sends=%d", f.infoCalls, len(f.sends))
	}
}

// 目的: 予算のあいだ一度もシェルが前面に戻らなければ、何も送らずに ErrPaneEnvShellNotForeground で失敗することを確認する。
// 与える情報: いつも別のプログラムが前面に居る偽の herdr。予算 60ms。
// 成功条件: errors.Is で ErrPaneEnvShellNotForeground と分かり、ErrPaneEnvNotEchoed ではなく、送信が0回であること。
func TestSendClaudeConfigDir_シェルに戻らなければ送らずに失敗(t *testing.T) {
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){busyInfo}, echoOn: 1}
	start := time.Now()
	err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(60*time.Millisecond))
	if !errors.Is(err, herdr.ErrPaneEnvShellNotForeground) || errors.Is(err, herdr.ErrPaneEnvNotEchoed) {
		t.Fatalf("前面がシェルに戻らない誤りになっていない: %v", err)
	}
	if len(f.sends) != 0 {
		t.Fatalf("シェルでない pane へ送った: %d 回", len(f.sends))
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("予算を守っていない: %v", elapsed)
	}
	var pe *herdr.PaneEnvError
	if !errors.As(err, &pe) || pe.PaneID != "w1:p1" || pe.Message == "" {
		t.Fatalf("PaneEnvError に pane と文面が入っていない: %#v", err)
	}
}

// 目的: process_info が失敗し続けたときも送らずに ErrPaneEnvShellNotForeground で失敗し、最後の herdr の誤りを辿れることを確認する。
// 与える情報: いつも transport の誤りを返す偽の herdr。予算 40ms。
// 成功条件: ErrPaneEnvShellNotForeground で、errors.As で *herdr.Error（transport）を辿れ、送信が0回であること。
func TestSendClaudeConfigDir_process_infoが失敗し続ければ送らずに失敗(t *testing.T) {
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){failInfo}}
	err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(40*time.Millisecond))
	if !errors.Is(err, herdr.ErrPaneEnvShellNotForeground) {
		t.Fatalf("前面がシェルに戻らない誤りになっていない: %v", err)
	}
	if !herdr.IsCode(err, herdr.ErrCodeTransport) {
		t.Fatalf("最後の herdr の誤りを辿れない: %v", err)
	}
	if len(f.sends) != 0 {
		t.Fatalf("前面が分からない pane へ送った: %d 回", len(f.sends))
	}
}

// 目的: 1回目の送信がシェルの起動中に失われても、送り直して読み戻せることを確認する
// （シェルの起動中に送った文字は失われることがある。dispatch.go の段10 の注記）。
// 一度きりの値は送るたびに変え、古い送信の印を新しい送信の印と取り違えない。
// 与える情報: 2回目の送信から実行する偽の herdr。
// 成功条件: 成功し、送信が2回で、2回の一度きりの値が違うこと。
func TestSendClaudeConfigDir_失われた送信を送り直す(t *testing.T) {
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){shellInfo}, echoOn: 2}
	if err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(time.Second)); err != nil {
		t.Fatalf("送り直せば届くのに失敗した: %v", err)
	}
	if len(f.sends) != 2 || f.sends[0].Text == f.sends[1].Text {
		t.Fatalf("一度きりの値を変えて送り直していない: %+v", f.sends)
	}
}

// 目的: 送っても印の行が予算のあいだに出なければ、ErrPaneEnvNotEchoed で失敗することを確認する
// （POSIX の export を受け付けないシェルなど。読み戻さないと既定のアカウントで動いてしまう）。
// 与える情報: シェルは前面に居るが、送信を1度も実行しない偽の herdr。予算 60ms。
// 成功条件: ErrPaneEnvNotEchoed と分かり、ErrPaneEnvShellNotForeground ではなく、送信が1回以上であること。
func TestSendClaudeConfigDir_読み戻せなければ受け取れない誤り(t *testing.T) {
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){shellInfo}}
	err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", testConfigDir, fastOpts(60*time.Millisecond))
	if !errors.Is(err, herdr.ErrPaneEnvNotEchoed) || errors.Is(err, herdr.ErrPaneEnvShellNotForeground) {
		t.Fatalf("受け取れなかった誤りになっていない: %v", err)
	}
	if len(f.sends) < 1 {
		t.Fatalf("1度も送っていない")
	}
	if !herdr.IsCode(err, herdr.ErrCodeTimeout) {
		t.Fatalf("最後の herdr の誤り（timeout）を辿れない: %v", err)
	}
}

// 目的: 2つの誤りの文面が違うことを確認する（計画: 前面がシェルに戻らない／シェルが受け取れない、で文面を分ける）。
// 与える情報: 上の2つの失敗。
// 成功条件: 2つの PaneEnvError の Message が違い、どちらも CLAUDE_CONFIG_DIR を名指しすること。
func TestSendClaudeConfigDir_2つの誤りの文面が違う(t *testing.T) {
	notShell := herdr.SendClaudeConfigDir(context.Background(),
		&fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){busyInfo}},
		"w1:p1", testConfigDir, fastOpts(20*time.Millisecond))
	notEcho := herdr.SendClaudeConfigDir(context.Background(),
		&fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){shellInfo}},
		"w1:p1", testConfigDir, fastOpts(20*time.Millisecond))
	var a, b *herdr.PaneEnvError
	if !errors.As(notShell, &a) || !errors.As(notEcho, &b) {
		t.Fatalf("PaneEnvError でない: %v / %v", notShell, notEcho)
	}
	if a.Message == b.Message {
		t.Fatalf("2つの文面が同じ: %q", a.Message)
	}
	for _, m := range []string{a.Message, b.Message} {
		if !strings.Contains(m, "CLAUDE_CONFIG_DIR") {
			t.Fatalf("文面が CLAUDE_CONFIG_DIR を名指ししていない: %q", m)
		}
	}
}

// 目的: `'`・改行・NUL を含むパスは、herdr を1度も呼ばずに断ることを確認する（単一引用を抜けて別のコマンドになる）。
// 与える情報: それぞれを含むパス。
// 成功条件: ErrPaneEnvUnsafeValue で、process_info も send_text も呼んでいないこと。
func TestSendClaudeConfigDir_引用を抜ける値は送らない(t *testing.T) {
	for _, dir := range []string{"/tmp/a'b", "/tmp/a\nb", "/tmp/a\x00b", "/tmp/a\rb"} {
		f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){shellInfo}, echoOn: 1}
		err := herdr.SendClaudeConfigDir(context.Background(), f, "w1:p1", dir, fastOpts(time.Second))
		if !errors.Is(err, herdr.ErrPaneEnvUnsafeValue) {
			t.Fatalf("%q を断っていない: %v", dir, err)
		}
		if f.infoCalls != 0 || len(f.sends) != 0 {
			t.Fatalf("%q で herdr を呼んだ: info=%d sends=%d", dir, f.infoCalls, len(f.sends))
		}
	}
}

// 目的: ctx を打ち切ると、予算を待たずにすぐ戻ることを確認する（停止処理を30秒止めない）。
// 与える情報: いつも別のプログラムが前面に居る偽の herdr、予算 10秒、20ms 後に打ち切る ctx。
// 成功条件: context.Canceled を辿れ、1秒以内に戻ること。
func TestSendClaudeConfigDir_ctxを打ち切るとすぐ戻る(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	f := &fakePaneEnvCaller{processInfo: []func() (*herdr.PaneProcessInfoResult, error){busyInfo}}
	start := time.Now()
	err := herdr.SendClaudeConfigDir(ctx, f, "w1:p1", testConfigDir, fastOpts(10*time.Second))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("打ち切りとして返っていない: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("打ち切っても予算まで待った: %v", elapsed)
	}
}

// 目的: 既定の予算と間隔が、agent.start の agent_pane_busy のやり直しと同じ 30秒・500ms であることを固定する（計画 15版）。
// 与える情報: なし（package の定数）。
// 成功条件: 30秒と500ms であること。
func TestPaneEnvの既定値はagent_pane_busyのやり直しと同じ(t *testing.T) {
	if herdr.DefaultPaneEnvBudget != 30*time.Second || herdr.DefaultPaneEnvInterval != 500*time.Millisecond {
		t.Fatalf("既定値が違う: %v / %v", herdr.DefaultPaneEnvBudget, herdr.DefaultPaneEnvInterval)
	}
}

// 目的: 送る1行を本物のシェル（sh・bash・zsh・dash のうち手元に在るもの）に実行させ、印の行がそのまま出ることを確認する。
// **送った文字そのもの（コマンドの行）には印の行が現れない**ことも確かめる（現れると、実行しなくても一致してしまう）。
// 与える情報: 空白と `:` と英字を含むパス（zsh の `$VAR:` の修飾子に当たらないこと）。手元の設定ファイルを読ませない空の環境。
// 成功条件: どのシェルでも標準出力が印の行と改行だけで、送った行に印の行が含まれないこと。
func TestPaneEnvExportLine_本物のシェルで印の行が出る(t *testing.T) {
	const dir = "/tmp/claude config:h/acct-b"
	line := herdr.PaneEnvExportLine(dir, "0123abcd")
	marker := herdr.PaneEnvMarker(dir, "0123abcd")
	if strings.Contains(line, marker) {
		t.Fatalf("送る行に印の行がそのまま含まれている（実行しなくても一致する）: %q", line)
	}
	ran := 0
	for _, sh := range []string{"sh", "bash", "zsh", "dash"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("%s が無いので飛ばす", sh)
			continue
		}
		ran++
		cmd := exec.Command(path)
		cmd.Stdin = strings.NewReader(line)
		// **手元の設定ファイルを読ませない。**環境を空にし、HOME と ZDOTDIR を空のディレクトリへ向け、
		// BASH_ENV を渡さない（利用者の .zshenv などが何かを出すと、印の行と比べる結果が手元しだいになる）。
		home := t.TempDir()
		cmd.Env = []string{"HOME=" + home, "ZDOTDIR=" + home, "PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s が1行を実行できない: %v", sh, err)
		}
		if string(out) != marker+"\n" {
			t.Fatalf("%s の出力が印の行と違う:\n got %q\nwant %q", sh, out, marker+"\n")
		}
	}
	if ran == 0 {
		t.Skip("試せるシェルが1つも無い")
	}
}
