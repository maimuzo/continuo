package orchestrator

import (
	"context"
	"errors"

	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/i18n"
)

// paneEnvFailedError は、pane のシェルへ `CLAUDE_CONFIG_DIR` を渡せなかったので `agent.start` を叩かなかったことを表す
// （issue #369）。文面は中の誤りのまま出す。
//
// **復帰の失敗として扱ってはならない。**着手の段9 は、`--resume` での起動が失敗すると新しいセッションで
// 起動し直す（`restartWithNewSession`）。渡せなかったのは pane のシェルの側の問題で、セッションは関係ない。
// やり直すと、同じ30秒をもう一度待ったうえで、身元ファイルのセッション UUID まで捨ててしまう。
// 呼び出し側は isPaneEnvFailed で見分ける。
type paneEnvFailedError struct {
	err error
}

// Error は中の誤りの文面を返す。
func (e *paneEnvFailedError) Error() string { return e.err.Error() }

// Unwrap は中の誤り（herdr.PaneEnvError や ctx の打ち切り）を辿れるようにする。
func (e *paneEnvFailedError) Unwrap() error { return e.err }

// isPaneEnvFailed は、err が passClaudeConfigDir の失敗かを返す。
func isPaneEnvFailed(err error) bool {
	var target *paneEnvFailedError
	return errors.As(err, &target)
}

// passClaudeConfigDir は、`claude.config_dir` を書いた continuo だけが、`agent.start` を叩く直前に、
// pane のシェルへ `CLAUDE_CONFIG_DIR` を渡して読み戻す（issue #369。計画 15版の「着手とコメントを書かせる復元の
// pane への渡し方」）。
//
// **書いていなければ何もしない。**pane へ1文字も送らず、herdr も1度も呼ばない（いまの利用者の振る舞いを変えない）。
//
// **どの pane でも毎回送る。**`worktree.open` が新しく開いたもの・`already_open` で返したもの・復元で引き継いだもの
// の区別をしない。毎回送り直すので、再起動の前から開いていた pane にもいまの値が入る。
//
// 呼ぶ場所は2つである。
//
//	着手の段9（launchClaude）      … 初回の起動と、復帰に失敗したあとの起動のやり直しの両方が通る
//	コメントを書かせる復元（comment.go） … `--resume` で起こし直す前
//
// **起動を確かめる段のやり直し（`confirmStartupWithRestart` の中の `agent.start`）では呼ばない。**同じ pane で
// 1回目の前に読み戻しまで済んでおり、そこは Claude Code が起動の途中で前面に居ることがあるので、
// 門を通すと30秒で着手を失敗にしてしまう。
//
// ctx: 呼び出しに適用するコンテキスト。
// paneID: 渡す先の pane の ID。
// 戻り値: 渡せなければ *paneEnvFailedError（中に herdr.SendClaudeConfigDir の誤り。文面は計画どおり）。
func (o *Orchestrator) passClaudeConfigDir(ctx context.Context, paneID string) error {
	dir := o.cfg.Claude.ConfigDir
	if dir == "" {
		return nil
	}
	if err := herdr.SendClaudeConfigDir(ctx, o.herdr, paneID, dir, o.paneEnvOpts); err != nil {
		return &paneEnvFailedError{err: i18n.Errorf(i18n.KeyOrchestratorPassClaudeConfigDirFailed, err)}
	}
	o.logger.Debug("pane のシェルへ CLAUDE_CONFIG_DIR を渡し、届いたことを読み戻しました",
		"pane_id", paneID, "claude.config_dir", dir)
	return nil
}

// SetPaneEnvOptionsForTest は、pane へ `CLAUDE_CONFIG_DIR` を渡すときの予算と間隔を差し替える（issue #369）。
//
// **テストだけが呼ぶ。**既定の30秒を、テストが実時間で待たずに済むよう縮めるためにある。
// **Start より前に呼ぶこと**（走っている着手と同時に書き換えない）。
//
// opts: 予算と間隔。ゼロ値なら既定値に戻る。
func (o *Orchestrator) SetPaneEnvOptionsForTest(opts herdr.PaneEnvOptions) {
	o.paneEnvOpts = opts
}
