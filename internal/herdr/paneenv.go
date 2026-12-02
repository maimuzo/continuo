package herdr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/i18n"
)

// pane のシェルへ `CLAUDE_CONFIG_DIR` を渡し、届いたことを読み戻す部品である（issue #369）。
//
// **`claude.config_dir` を書いた continuo だけが、`agent.start` を叩く直前に呼ぶ。**
// Claude Code は起動したときの環境変数 `CLAUDE_CONFIG_DIR` で設定ディレクトリ（＝ Claude アカウント）を選ぶ。
// `worktree.open` と `agent.start` は環境変数を取らず、設計 4-5（人間の決定）は pane を分割しないので、
// pane のシェルへ `export` を打ち込む。
//
// 手順は次のとおり。
//
//  1. pane.process_info で、pane が起動したシェルそのものが前面に居るか（foreground_process_group_id ==
//     shell_pid）を確かめる。シェルでない・値が null・呼び出しが失敗したときは、送らずに Interval ごとに見直す
//     （Claude Code が前面に居る pane へ送ると、Claude Code への入力になる。設計 3-80）
//  2. シェルなら、`export CLAUDE_CONFIG_DIR='<パス>'; printf 'continuo-env-%s:%s\n' '<一度きりの値>' "$CLAUDE_CONFIG_DIR"`
//     と改行を pane.send_text で送る
//  3. pane.wait_for_output（source: recent_unwrapped、match: substring）で
//     `continuo-env-<一度きりの値>:<パス>` を Interval だけ待つ。**送った文字そのものには展開したあとのパスが
//     出ない**（`%s:%s` と `"$CLAUDE_CONFIG_DIR"` のまま映る）ので、出ればシェルが実行している
//  4. 出なければ 1 へ戻って送り直す（シェルの起動中に送った文字は失われることがある）
//
// 予算（Budget）を使い切ったら、一度も送れなかったときは ErrPaneEnvShellNotForeground、
// 送ったが読み戻せなかったときは ErrPaneEnvNotEchoed を包んだ *PaneEnvError を返す。
//
// **変数を printf の独立した最後の引数にし、後ろに `:` を続けない。**zsh は `$VAR:` の後ろの英字を
// 修飾子として展開する。二重引用は、空白を含むパスのために外さない。
//
// 実測（2026-12-03、herdr 0.9.1）: この1行と改行を送ると、zsh 5.9・bash 3.2・`/bin/sh`（macOS では
// bash 3.2 の sh モード）・dash のどれでも、pane のシェルとしても、シェルの上で起動した入れ子のシェル
// としても、空白を含むパスで output_matched が返った。workspace.create の直後に送った1回目も一致した。

// ClaudeConfigDirEnv は Claude Code が設定ディレクトリを選ぶ環境変数の名前である。
const ClaudeConfigDirEnv = "CLAUDE_CONFIG_DIR"

// paneEnvMarkerPrefix は読み戻しの印の行の頭である。印の行は `continuo-env-<一度きりの値>:<パス>` になる。
const paneEnvMarkerPrefix = "continuo-env-"

// 予算と間隔の既定値である。**`agent.start` の `agent_pane_busy` のやり直し
// （internal/orchestrator/dispatch.go の agentStartBusyBudget と agentStartRetryDelay）と同じ値にする**（計画 15版）。
// Claude Code が既に走っている pane は、いまも agent_pane_busy で予算を使い切って失敗するので、
// 同じ値にすれば振る舞いが変わらない。
const (
	// DefaultPaneEnvBudget はシェルが前面に戻るのを待ち、読み戻すまでの全体の上限である。
	DefaultPaneEnvBudget = 30 * time.Second
	// DefaultPaneEnvInterval は pane.process_info を見直す間隔であり、送ったあとに読み戻しを待つ長さでもある。
	DefaultPaneEnvInterval = 500 * time.Millisecond
)

// ErrPaneEnvShellNotForeground は、予算のあいだ一度も pane のシェルが前面に居なかった
// （前面がシェルでない・値が null・pane.process_info が失敗した）ので、何も送らなかったことを表す。
var ErrPaneEnvShellNotForeground = errors.New("pane_env_shell_not_foreground")

// ErrPaneEnvNotEchoed は、送ったが予算のあいだに印の行が出なかった
// （pane のシェルが `export` と `printf` を実行しなかった）ことを表す。
var ErrPaneEnvNotEchoed = errors.New("pane_env_not_echoed")

// ErrPaneEnvUnsafeValue は、渡す値が `'`・改行・NUL を含むので送らなかったことを表す。
// **設定の検査（`claude.config_dir`）が先に弾くので、ここへは来ない前提である。**来たら呼び出し側の誤り。
var ErrPaneEnvUnsafeValue = errors.New("pane_env_unsafe_value")

// PaneEnvError は SendClaudeConfigDir の失敗である。
//
// errors.Is で Reason（ErrPaneEnvShellNotForeground / ErrPaneEnvNotEchoed / ErrPaneEnvUnsafeValue）を、
// errors.As で Last（最後に受けた herdr の誤り。無ければ nil）を辿れる。
type PaneEnvError struct {
	// Reason は失敗の種類である（上の3つの番兵のどれか）。
	Reason error
	// PaneID は渡そうとした pane の ID である。
	PaneID string
	// Message は人間へ出す文面である（i18n の資源から引いたもの）。
	Message string
	// Last は最後に受けた herdr の誤りである（無ければ nil）。
	Last error
}

// Error は error インターフェースを満たす。
func (e *PaneEnvError) Error() string {
	if e.Last != nil {
		return i18n.T(i18n.KeyHerdrPaneEnvErrorWithCause, e.Message, e.PaneID, e.Last)
	}
	return i18n.T(i18n.KeyHerdrPaneEnvErrorWithoutCause, e.Message, e.PaneID)
}

// Unwrap は errors.Is / errors.As が Reason と Last の両方を辿れるようにする。
func (e *PaneEnvError) Unwrap() []error {
	if e.Last != nil {
		return []error{e.Reason, e.Last}
	}
	return []error{e.Reason}
}

// PaneEnvCaller は SendClaudeConfigDir が使う herdr の呼び出しである。*Client が満たす。
// テストで偽の呼び出しに差し替えるためにインターフェースにしてある。
type PaneEnvCaller interface {
	// PaneProcessInfo は pane.process_info を呼ぶ。
	PaneProcessInfo(ctx context.Context, params PaneProcessInfoParams) (*PaneProcessInfoResult, error)
	// PaneSendText は pane.send_text を呼ぶ。
	PaneSendText(ctx context.Context, params PaneSendTextParams) (*PaneSendTextResult, error)
	// PaneWaitForOutput は pane.wait_for_output を呼ぶ。
	PaneWaitForOutput(ctx context.Context, params PaneWaitForOutputParams) (*PaneWaitForOutputResult, error)
}

// PaneEnvOptions は SendClaudeConfigDir の予算と間隔である。ゼロ値なら既定値を使う。
type PaneEnvOptions struct {
	// Budget は全体の上限である。0 以下なら DefaultPaneEnvBudget。
	Budget time.Duration
	// Interval は見直しの間隔であり、送ったあとに読み戻しを待つ長さでもある。0 以下なら DefaultPaneEnvInterval。
	Interval time.Duration
	// NewNonce は一度きりの値を作る関数である。nil なら crypto/rand の8バイトを16進にしたもの。
	// テストで値を決め打ちするために差し替える。
	NewNonce func() (string, error)
}

// withDefaults は 0 以下の値と nil を既定値で埋めた写しを返す。
func (o PaneEnvOptions) withDefaults() PaneEnvOptions {
	if o.Budget <= 0 {
		o.Budget = DefaultPaneEnvBudget
	}
	if o.Interval <= 0 {
		o.Interval = DefaultPaneEnvInterval
	}
	if o.NewNonce == nil {
		o.NewNonce = newPaneEnvNonce
	}
	return o
}

// newPaneEnvNonce は一度きりの値（8バイトの乱数を16進にした16文字）を作る。
func newPaneEnvNonce() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// PaneEnvExportLine は pane へ送る1行（末尾の改行を含む）を組み立てる。
//
// dir: 渡す設定ディレクトリの絶対パス。`'`・改行・NUL を含まないこと（呼び出し側が確かめる）。
// nonce: 一度きりの値（16進の文字だけ）。
// 戻り値: `export CLAUDE_CONFIG_DIR='<dir>'; printf 'continuo-env-%s:%s\n' '<nonce>' "$CLAUDE_CONFIG_DIR"` と改行。
func PaneEnvExportLine(dir, nonce string) string {
	return "export " + ClaudeConfigDirEnv + "='" + dir + "'; printf '" + paneEnvMarkerPrefix +
		`%s:%s\n' '` + nonce + `' "$` + ClaudeConfigDirEnv + `"` + "\n"
}

// PaneEnvMarker は、シェルが PaneEnvExportLine の1行を実行したときに出る印の行を返す。
//
// dir: 渡した設定ディレクトリ。
// nonce: PaneEnvExportLine に渡した一度きりの値。
// 戻り値: `continuo-env-<nonce>:<dir>`。
func PaneEnvMarker(dir, nonce string) string {
	return paneEnvMarkerPrefix + nonce + ":" + dir
}

// unsafeForSingleQuote は、単一引用の中に置けない文字（`'`・改行・復帰・NUL）を含むかを返す。
func unsafeForSingleQuote(s string) bool {
	return strings.ContainsAny(s, "'\n\r\x00")
}

// SendClaudeConfigDir は pane のシェルへ `CLAUDE_CONFIG_DIR` を渡し、届いたことを読み戻す（issue #369）。
//
// **呼んでよいのは `claude.config_dir` を書いた continuo が `agent.start` を叩く直前だけである。**
// 書いていない利用者では呼ばない（何も送らず、いまと同じに動く）。
// 手順と実測はこのファイルの冒頭を見ること。
//
// ctx: 呼び出しに適用するコンテキスト。打ち切られたら、待ちの途中でもすぐに ctx.Err() を包んで返す。
// c: herdr の呼び出し（*Client）。
// paneID: 渡す先の pane の ID。
// dir: 設定ディレクトリの絶対パス（`~` を展開したあと）。`'`・改行・NUL を含めば何も送らずに誤りを返す。
// opts: 予算と間隔。ゼロ値なら 30秒・500ms。
// 戻り値: 読み戻せたら nil。失敗は *PaneEnvError（errors.Is で ErrPaneEnvShellNotForeground /
// ErrPaneEnvNotEchoed / ErrPaneEnvUnsafeValue を見分ける）か、ctx の打ち切り（errors.Is(err, context.Canceled)
// などで辿れる）。
func SendClaudeConfigDir(
	ctx context.Context,
	c PaneEnvCaller,
	paneID string,
	dir string,
	opts PaneEnvOptions,
) error {
	if unsafeForSingleQuote(dir) {
		return &PaneEnvError{
			Reason:  ErrPaneEnvUnsafeValue,
			PaneID:  paneID,
			Message: i18n.T(i18n.KeyHerdrPaneEnvUnsafeValue, ClaudeConfigDirEnv),
		}
	}
	opts = opts.withDefaults()
	deadline := time.Now().Add(opts.Budget)
	waitMs := int(opts.Interval / time.Millisecond)
	if waitMs <= 0 {
		waitMs = 1
	}

	sent := false
	var lastErr error
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			// **時間で打ち切る。**回数で打ち切ると、シェルの起動が遅いマシンで足りなくなる（AgentStartWithRetry と同じ）。
			if !time.Now().Before(deadline) {
				return paneEnvTimeout(paneID, sent, lastErr)
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		info, err := c.PaneProcessInfo(ctx, PaneProcessInfoParams{PaneID: paneID})
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			// **失敗しても送らずに見直し続ける**（計画 15版）。前面が分からない pane へは送らない。
			lastErr = err
			if err := sleepCtx(ctx, opts.Interval); err != nil {
				return err
			}
			continue
		}
		if !info.ProcessInfo.ShellInForeground() {
			lastErr = nil
			if err := sleepCtx(ctx, opts.Interval); err != nil {
				return err
			}
			continue
		}

		nonce, err := opts.NewNonce()
		if err != nil {
			return err
		}
		if _, err := c.PaneSendText(ctx, PaneSendTextParams{
			PaneID: paneID,
			Text:   PaneEnvExportLine(dir, nonce),
		}); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			lastErr = err
			if err := sleepCtx(ctx, opts.Interval); err != nil {
				return err
			}
			continue
		}
		sent = true

		_, err = c.PaneWaitForOutput(ctx, PaneWaitForOutputParams{
			PaneID:    paneID,
			Source:    ReadSourceRecentUnwrapped,
			Match:     OutputMatch{Type: OutputMatchSubstring, Value: PaneEnvMarker(dir, nonce)},
			TimeoutMs: waitMs,
		})
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		// herdr の `timeout`（印が出なかった）も、それ以外の失敗も、送り直しで受ける。
		// wait_for_output が待った長さが間隔の代わりなので、ここでは眠らない。
		lastErr = err
		if !IsCode(err, ErrCodeTimeout) {
			// 待ち受けが即座に失敗した（pane_not_found など）ときに、間を置かずに叩き続けない。
			if err := sleepCtx(ctx, opts.Interval); err != nil {
				return err
			}
		}
	}
}

// paneEnvTimeout は予算を使い切ったときの誤りを作る。
//
// sent: 一度でも送ったか。送っていれば ErrPaneEnvNotEchoed、送っていなければ ErrPaneEnvShellNotForeground。
func paneEnvTimeout(paneID string, sent bool, last error) error {
	if sent {
		return &PaneEnvError{
			Reason:  ErrPaneEnvNotEchoed,
			PaneID:  paneID,
			Message: i18n.T(i18n.KeyHerdrPaneEnvNotEchoed, ClaudeConfigDirEnv),
			Last:    last,
		}
	}
	return &PaneEnvError{
		Reason:  ErrPaneEnvShellNotForeground,
		PaneID:  paneID,
		Message: i18n.T(i18n.KeyHerdrPaneEnvShellNotForeground, ClaudeConfigDirEnv),
		Last:    last,
	}
}

// sleepCtx は d だけ待つ。ctx が先に終われば ctx.Err() を返す。
func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
