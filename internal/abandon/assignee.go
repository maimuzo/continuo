package abandon

import (
	"context"
	"fmt"
	"strings"

	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/tracker"
)

// checkAssignee は、Status を書く前に担当continuo の欄を読み、担当が別の continuo へ移っていないかを
// 確かめる（issue #369。計画の「abandon と引き継ぎ」）。
//
// **前の担当のディレクトリで叩いた abandon が、新しい担当の issue の Status を書かないためにある。**
// 担当が移ったら前の担当のディレクトリで `continuo abandon` を叩くよう、released と WARN が案内する。
// そこで park（`failure_state` へ動かす）や `--to` を書くと、新しい担当が着手しようとしている
// カンバンを横から書き換えることになる。
//
//	Status を書かない実行（動いていない・`--to` が無い）  … 読まない（いまどおり）
//	カンバンから issue を引けない                        … 読まない（park と段5 がいまどおり止まる）
//	欄を読めない                                         … 何も消さずに止まる（理由を出す）
//	値が空・自分の選択肢・continuo の選択肢でない値       … いまどおり
//	値が別の continuo の選択肢                           … Status を書かない（park も `--to` も）。
//	                                                      continuo が動いていて pane が生きていれば、
//	                                                      `--force` でも止まる
//
// **pane が生きていて continuo が動いているときに止まるのは、待つ上限（既定50秒）では足りないからである。**
// 動いている前の担当は、走っている turn の終わりを待ってから push を頼む turn を送り、そのあとで pane を閉じる。
// abandon がその途中の pane を消すと、push の途中の作業を失う。released が書かれてから叩き直せば、
// pane は閉じている。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 対象の worktree の絶対パス。
// running: このディレクトリの continuo が動いていると判定したか。
// 戻り値: 続けてよければ ExitOK、止まるなら ExitStopped。
func (r *runner) checkAssignee(ctx context.Context, worktreePath string, running bool) int {
	if !running && strings.TrimSpace(r.opts.ToState) == "" {
		// **Status を1文字も書かない実行である。**読む理由が無い（API の枠も使わない）。
		return ExitOK
	}
	_, itemID, ok := r.currentState(ctx)
	if !ok {
		// **引けなかった理由は park と段5 が言う**（いまどおり、Status を書く前に止まる）。
		return ExitOK
	}
	tr, err := r.tracker(ctx)
	if err != nil {
		fmt.Fprintln(r.errOut, i18n.T(i18n.KeyAbandonErrAssigneeUnreadable, r.issue.Identifier(), err))
		return ExitStopped
	}
	values, err := tr.FetchAssigneeValuesByItemIDs(ctx, []string{itemID})
	if err != nil {
		// **読めないまま Status を書かない。**別の continuo の担当の issue を Blocked へ動かしうる。
		fmt.Fprintln(r.errOut, i18n.T(i18n.KeyAbandonErrAssigneeUnreadable, r.issue.Identifier(), err))
		return ExitStopped
	}
	var value tracker.AssigneeItemValue
	for _, v := range values {
		if v.ItemID == itemID {
			value = v
			break
		}
	}
	owner, isContinuo := tracker.OptionULID(value.OptionName)
	if value.FromOtherField || value.Empty() || !isContinuo || owner == r.selfULID {
		// **空・自分の選択肢・continuo の選択肢でない値は、いまどおり進む。**
		// 別の同じ名前の欄の値しか読めなかったときも、誰の値かを言えないので、いまどおりにする。
		return ExitOK
	}

	r.foreignOwner = true
	fmt.Fprintln(r.out, i18n.T(i18n.KeyAbandonAssigneeForeign, value.OptionName))
	if !running || r.opts.DryRun {
		// **動いていなければ、手を離させる相手がいない。**pane の扱いは段4 の前の stopIfPaneAlive がいまどおり決める。
		// `--dry-run` は何も消さないので止めない。
		return ExitOK
	}
	panes, err := r.panesOf(ctx, worktreePath)
	if err != nil || len(panes) == 0 {
		// **herdr が答えないときは、段4 の前の stopIfPaneAlive がいまどおり扱う**（`--force` で越える）。
		return ExitOK
	}
	// **`--force` でも止まる。**前の担当の continuo が push を頼んでいる途中の pane を消さない。
	fmt.Fprintln(r.errOut, i18n.T(i18n.KeyAbandonErrAssigneeForeignPaneAlive, strings.Join(paneIDs(panes), " ")))
	return ExitStopped
}
