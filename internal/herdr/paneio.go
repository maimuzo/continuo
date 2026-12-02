package herdr

import (
	"context"
	"encoding/json"

	"github.com/maimuzo/continuo/internal/i18n"
)

// pane のプロセスを読み、pane へ文字を送り、pane の出力を待つ3つのメソッドである（issue #369）。
//
// **pane のシェルへ `CLAUDE_CONFIG_DIR` を渡して読み戻すため（paneenv.go の SendClaudeConfigDir）に使う。**
// メソッド名・params の引数名・result の形は 2026-12-03 に herdr 0.9.1 の
// `herdr api schema --json`（読み取りだけ）で確かめ、同じ日に socket API を直接叩いて応答の形を測った。
// 0.8.x で同じ形かは確かめていない。
const (
	// MethodPaneProcessInfo は pane のシェルと前面のプロセスを読むメソッド名である。
	MethodPaneProcessInfo = "pane.process_info"
	// MethodPaneSendText は pane へ文字をそのまま送るメソッド名である（キーの名前ではなく文字そのもの）。
	MethodPaneSendText = "pane.send_text"
	// MethodPaneWaitForOutput は pane の出力に指定の文字列が出るまで待つメソッド名である。
	MethodPaneWaitForOutput = "pane.wait_for_output"
)

// PaneProcessInfoParams は pane.process_info の params である
// （`schemas.request.$defs.PaneProcessInfoParams`。引数は pane_id だけで、型の上では null も取る）。
//
// **continuo は必ず pane_id を送る。**省くと herdr は呼び出し元の pane を見る（continuo は pane の外で動く）。
type PaneProcessInfoParams struct {
	// PaneID は読む pane の ID である。
	PaneID string `json:"pane_id"`
}

// PaneProcessInfoProcess は前面のプロセスグループに居る1つのプロセスである
// （`schemas.success_response.$defs.PaneProcessInfoProcess`。必須は pid と name）。
type PaneProcessInfoProcess struct {
	// PID はプロセスの ID である。
	PID uint32 `json:"pid"`
	// Name はプロセスの名前である（例: "zsh"・"sleep"。`/bin/sh` で起動した bash は "bash"）。
	Name string `json:"name"`
	// Argv0 は argv[0] である（null を取りうる。ログインシェルは "-zsh" ではなく "zsh" で出た）。
	Argv0 *string `json:"argv0,omitempty"`
	// Argv は引数の全部である（null を取りうる）。
	Argv []string `json:"argv,omitempty"`
	// Cmdline は引数を空白で繋いだものである（null を取りうる。例: "-zsh"・"sleep 30"）。
	Cmdline *string `json:"cmdline,omitempty"`
	// Cwd はプロセスの作業ディレクトリである（null を取りうる）。
	Cwd *string `json:"cwd,omitempty"`
}

// PaneProcessInfo は pane のシェルと前面のプロセスである
// （`schemas.success_response.$defs.PaneProcessInfo`。必須は pane_id だけ）。
//
// **ShellPID と ForegroundProcessGroupID はどちらも null を取りうる**ので、ポインタで持つ。
// null を 0 に化けさせると、両方 null のときに「同じ値だからシェルが前面に居る」と誤って判定する。
//
// 実測（2026-12-03、herdr 0.9.1）:
//   - シェルだけの pane: shell_pid と foreground_process_group_id が同じ値（例: 89262 と 89262）。
//     workspace.create の直後（0秒）から同じ値だった
//   - シェルの上で `sleep 30` が前面に居る pane: foreground_process_group_id が sleep の pid
//     （例: 89262 と 90130）。sleep が終わると同じ値に戻った
//   - シェルの上で別のシェル（bash・sh・dash）を起動した pane: foreground_process_group_id は内側の
//     シェルの pid で、shell_pid（pane が起動した外側のシェル）とは一致しない
//   - tty は応答に出てこなかった（null として扱う）
type PaneProcessInfo struct {
	// PaneID は読んだ pane の ID である。
	PaneID string `json:"pane_id"`
	// ShellPID は pane が起動したシェルのプロセスの ID である。null を取りうる。
	ShellPID *uint32 `json:"shell_pid,omitempty"`
	// ForegroundProcessGroupID は pane の端末の前面のプロセスグループの ID である。null を取りうる。
	ForegroundProcessGroupID *uint32 `json:"foreground_process_group_id,omitempty"`
	// ForegroundProcesses は前面のプロセスグループに居るプロセスである。
	ForegroundProcesses []PaneProcessInfoProcess `json:"foreground_processes,omitempty"`
	// TTY は pane の端末の名前である。null を取りうる。
	TTY *string `json:"tty,omitempty"`
}

// ShellInForeground は、pane が起動したシェルそのものが前面に居るかを返す
// （`foreground_process_group_id` が `shell_pid` と同じ）。
//
// **どちらかが null なら偽を返す。**分からないときに「シェルが前面に居る」と決めると、
// Claude Code が前面に居る pane へ文字を送り、Claude Code への入力にしてしまう（設計 3-80）。
//
// 戻り値: 両方の値が在り、同じなら真。
func (p PaneProcessInfo) ShellInForeground() bool {
	if p.ShellPID == nil || p.ForegroundProcessGroupID == nil {
		return false
	}
	return *p.ShellPID == *p.ForegroundProcessGroupID
}

// PaneProcessInfoResult は pane.process_info の result である
// （実測: `{"type":"pane_process_info","process_info":{…}}`）。
type PaneProcessInfoResult struct {
	// Type は応答の変種を表す判別子である（"pane_process_info"）。
	Type string `json:"type"`
	// ProcessInfo は pane のシェルと前面のプロセスである。
	ProcessInfo PaneProcessInfo `json:"process_info"`
}

// PaneProcessInfo は pane.process_info を呼び、pane のシェルと前面のプロセスを読む。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: 読む pane の ID。
// 戻り値: pane のシェルと前面のプロセス。herdr のエラー応答は *Error として返る。
func (c *Client) PaneProcessInfo(ctx context.Context, params PaneProcessInfoParams) (*PaneProcessInfoResult, error) {
	raw, err := c.call(ctx, MethodPaneProcessInfo, params, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result PaneProcessInfoResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodPaneProcessInfo, err)
	}
	return &result, nil
}

// PaneSendTextParams は pane.send_text の params である
// （`schemas.request.$defs.PaneSendTextParams`。必須は pane_id と text の2つで、引数もこの2つだけ）。
type PaneSendTextParams struct {
	// PaneID は送り先の pane の ID である。
	PaneID string `json:"pane_id"`
	// Text は送る文字である。**改行もそのまま送る**（末尾に "\n" を付けるとシェルが行を実行する。
	// 2026-12-03 に zsh・bash・sh・dash で測った）。
	Text string `json:"text"`
}

// PaneSendTextResult は pane.send_text の result である（実測: `{"type":"ok"}`）。
type PaneSendTextResult struct {
	// Type は応答の変種を表す判別子である（"ok"）。
	Type string `json:"type"`
}

// PaneSendText は pane.send_text を呼び、pane へ文字をそのまま送る。
//
// **送った文字が pane の前面のプロセスへ届くことしか保証しない。**シェルが実行したかは、
// PaneWaitForOutput で出力を読み戻して確かめる（シェルの起動中に送った文字は失われることがある）。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: 送り先の pane の ID と、送る文字。
// 戻り値: herdr の応答。herdr のエラー応答は *Error として返る。
func (c *Client) PaneSendText(ctx context.Context, params PaneSendTextParams) (*PaneSendTextResult, error) {
	raw, err := c.call(ctx, MethodPaneSendText, params, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result PaneSendTextResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodPaneSendText, err)
	}
	return &result, nil
}

// OutputMatchType は pane.wait_for_output の一致の仕方である（`schemas.request.$defs.OutputMatch` の type）。
type OutputMatchType string

// OutputMatchType の取りうる値である（実スキーマの oneOf と1対1）。
const (
	// OutputMatchSubstring は Value を部分文字列として探す。
	OutputMatchSubstring OutputMatchType = "substring"
	// OutputMatchRegex は Value を正規表現として探す（herdr 側の正規表現の方言に従う）。
	OutputMatchRegex OutputMatchType = "regex"
)

// OutputMatch は pane.wait_for_output の一致の条件である（type と value の2つとも必須）。
type OutputMatch struct {
	// Type は一致の仕方である。
	Type OutputMatchType `json:"type"`
	// Value は探す文字列（または正規表現）である。
	Value string `json:"value"`
}

// PaneWaitForOutputParams は pane.wait_for_output の params である
// （`schemas.request.$defs.PaneWaitForOutputParams`。引数は pane_id / source / match / lines /
// strip_ansi / timeout_ms で、**必須は pane_id・source・match の3つ**）。
type PaneWaitForOutputParams struct {
	// PaneID は出力を待つ pane の ID である。
	PaneID string `json:"pane_id"`
	// Source は読む対象である（ReadSource の4つ。CLI の `recent-unwrapped` ではなく
	// API の綴りの `recent_unwrapped` を送る）。
	Source ReadSource `json:"source"`
	// Match は一致の条件である。
	Match OutputMatch `json:"match"`
	// Lines は読む行数である。0 なら送らず、herdr の既定に任せる。
	Lines int `json:"lines,omitempty"`
	// StripANSI は ANSI エスケープ列を落とすかである。送らない（nil）と herdr の既定（true）に従う。
	StripANSI *bool `json:"strip_ansi,omitempty"`
	// TimeoutMs は herdr 側で待つ上限（ミリ秒）である。0 なら送らず、herdr の既定に任せる。
	// **期限までに一致しなければ、herdr はエラーコード `timeout`（ErrCodeTimeout）を返す**
	// （実測: 2026-12-03。message は "timed out waiting for output match"）。
	TimeoutMs int `json:"timeout_ms,omitempty"`
}

// PaneWaitForOutputResult は pane.wait_for_output の result である
// （実測: `{"type":"output_matched","pane_id":…,"revision":…,"matched_line":…,"read":{…}}`）。
type PaneWaitForOutputResult struct {
	// Type は応答の変種を表す判別子である（"output_matched"）。
	Type string `json:"type"`
	// PaneID は出力を待った pane の ID である。
	PaneID string `json:"pane_id"`
	// Revision は一致した時点の pane の内容の版である。
	Revision uint64 `json:"revision"`
	// MatchedLine は一致した行である。null を取りうる（そのときは空文字）。
	MatchedLine string `json:"matched_line,omitempty"`
	// Read は一致した時点で読んだ pane の内容である。
	Read PaneRead `json:"read"`
}

// PaneWaitForOutput は pane.wait_for_output を呼び、pane の出力に Match が出るまで待つ。
//
// **socket の読み取りの上限は herdr 側の待ち受けより必ず長くする**（waitReadBudget。AgentWait と同じ理由。
// 同じ値だと continuo 側が先に切れ、herdr の `timeout` を受け取れない）。TimeoutMs を書いたときは
// その値に Read ぶんの余裕を足し、書かないときは Turn に余裕を足す。ctx に期限があればそちらを使う。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: 待つ pane・読む対象・一致の条件・herdr 側の上限。
// 戻り値: 一致した行と、その時点の pane の内容。期限までに一致しなければ ErrCodeTimeout の *Error。
func (c *Client) PaneWaitForOutput(
	ctx context.Context,
	params PaneWaitForOutputParams,
) (*PaneWaitForOutputResult, error) {
	budget := waitReadBudget(c.timeouts.Turn, 0, c.timeouts.Read)
	if params.TimeoutMs > 0 {
		budget = waitReadBudget(0, params.TimeoutMs, c.timeouts.Read)
	}
	raw, err := c.call(ctx, MethodPaneWaitForOutput, params, budget)
	if err != nil {
		return nil, err
	}
	var result PaneWaitForOutputResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodPaneWaitForOutput, err)
	}
	return &result, nil
}
