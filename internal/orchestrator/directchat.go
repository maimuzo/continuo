package orchestrator

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// directChatSetupFailure は、direct chat の用意（設計 3-83d の用意の段2）が落ちた記録である。
//
// **通常の着手の失敗の記録（`failureNote`）とは別の器である**（設計 3-83d）。
type directChatSetupFailure struct {
	// Count は続けて落ちた回数である。
	Count int
	// LastAt は最後に落ちた時刻である（次に試すまでの間隔の起点。設計 3-83c の門7）。
	LastAt time.Time
	// Reason は最後に落ちた理由の要約である（上限を超えたときのコメントに載せる）。
	Reason string
	// Writing は、上限を超えた issue へ書く経路（`failure_state` とコメント）が走っている最中であることを表す。
	//
	// **書くのは門7 の1箇所だけで、書いている最中は次の goroutine を立てない。**書き込みが巡回の間隔より
	// 長くかかると、2本が並んで書き、コメントが2件付きうる。
	Writing bool
}

// assigneeVerdict は、direct chat のカードの担当continuo の値を 3-83h の判定の表に当てた答えである。
type assigneeVerdict int

const (
	// assigneeEmptyRepeated は表の順1（巡回2回続けて空）である。**`failure_state` を書く。**
	assigneeEmptyRepeated assigneeVerdict = iota
	// assigneeUnreadable は表の順3（欄の値を読めない）である。
	assigneeUnreadable
	// assigneeOther は表の順4（他の continuo の選択肢）である。
	assigneeOther
	// assigneeSelf は表の順5（自分の選択肢）である。
	assigneeSelf
	// assigneeEmptyFirst は表の順2（空の1回目）である。印を持っていない continuo は何もせず、
	// 印を持っている continuo は走っている direct chat の run をそのまま続ける（turn は送らない）。
	assigneeEmptyFirst
	// assigneeNotContinuo は、値が continuo の選択肢ではない（人間が画面で足した選択肢・同じ名前の別の欄の値）
	// ことである（issue #369 実装レビュー4周目）。**誰へ移ったのかを言えないので、手を離さず触らない。**
	// 印を持っていない continuo は pane を用意せず、印を持っている continuo は走っている direct chat の run を
	// そのまま続ける（turn は送らない）。枠の上限の道（releaseVerdictNotContinuo）と同じ側へ倒す。
	assigneeNotContinuo
)

// judgeDirectChatAssignees は、direct chat のカードの担当continuo の値を 3-83h の判定の表に当てる（設計 3-83h）。
//
// **direct chat に入れるかを決めるのはここだけである。**
//
// **issue のコメントは1件も読まない。**材料は担当continuo の値（この巡回の写し）と、自分の ULID の2つだけである。
// **入札もしない。**
//
// **空は巡回2回続けてから落とす。**別の continuo が古い一覧で選択肢を書くと、自分の選択肢が一瞬消えて
// 値が空になる（3-77b）。持ち主は次の巡回で書き戻す。同じ巡回で2度呼ばれても1回と数える。
//
// ctx: 値が写しに無いときに読みに行くのに使う。
// issue: 判定する issue。
// 戻り値: 表のどの行に当たったか。
func (o *Orchestrator) judgeDirectChatAssignees(ctx context.Context, issue tracker.Issue) assigneeVerdict {
	value, ok := o.assigneeValueOf(ctx, issue.ID)
	return o.judgeDirectChatValue(issue.ID, value, ok)
}

// judgeDirectChatValue は、読んだ担当continuo の値を 3-83h の判定の表に当てる。
//
// issueID: 空の連続回数を数える item の ID。
// value: 担当continuo の値。
// ok: 値を読めたかどうか。
// 戻り値: 表のどの行に当たったか。
func (o *Orchestrator) judgeDirectChatValue(issueID string, value tracker.AssigneeItemValue, ok bool) assigneeVerdict {
	if !ok {
		// **読めなかった巡回で数えを戻す**（実装レビュー2周目）。続けて2回の空を、本当に続けて数える。
		o.clearDirectChatEmpty(issueID)
		return assigneeUnreadable
	}
	if value.Empty() {
		if o.noteDirectChatEmpty(issueID) {
			return assigneeEmptyRepeated
		}
		return assigneeEmptyFirst
	}
	o.clearDirectChatEmpty(issueID)
	return classifyDirectChatValue(o.selfID(), value)
}

// classifyDirectChatValue は、空でない担当continuo の値を、自分・他の continuo・continuo の選択肢でない値に分ける
// （空の数えを進めない。issue #369 実装レビュー4周目）。
//
// self: 自分の ULID。
// value: 空でない値。
func classifyDirectChatValue(self string, value tracker.AssigneeItemValue) assigneeVerdict {
	switch set, owner := valueOwner(value); {
	case !set:
		return assigneeEmptyFirst
	case owner == "":
		return assigneeNotContinuo
	case owner == self:
		return assigneeSelf
	}
	return assigneeOther
}

// noteDirectChatNotContinuoWarn は、direct chat のカードの値が continuo の選択肢でないことの WARN を
// 出してよいかを返す（item ごとに1回。issue #369 実装レビュー4周目）。
func (o *Orchestrator) noteDirectChatNotContinuoWarn(issueID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.directChatNotContinuoWarned == nil {
		o.assignees.directChatNotContinuoWarned = map[string]bool{}
	}
	if o.assignees.directChatNotContinuoWarned[issueID] {
		return false
	}
	o.assignees.directChatNotContinuoWarned[issueID] = true
	return true
}

// clearDirectChatNotContinuoWarn は、値が continuo の選択肢でなくなくなった item の WARN の札を下ろす。
func (o *Orchestrator) clearDirectChatNotContinuoWarn(issueID string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	delete(o.assignees.directChatNotContinuoWarned, issueID)
}

// splitDirectChatCandidates は、候補を direct chat のものとそれ以外に分ける（設計 3-83b）。
//
// **並び順は保つ。**どちらの側も、カンバンの並び順のまま処理する。
//
// candidates: 候補の取得の結果。
// 戻り値の1つ目: Status が `direct_chat_state` の候補。
// 戻り値の2つ目: それ以外の候補。
func (o *Orchestrator) splitDirectChatCandidates(candidates []tracker.Issue) ([]tracker.Issue, []tracker.Issue) {
	var directChat, others []tracker.Issue
	for _, issue := range candidates {
		if config.IsDirectChatState(o.cfg.Tracker, issue.State) {
			directChat = append(directChat, issue)
			continue
		}
		others = append(others, issue)
	}
	return directChat, others
}

// prepareDirectChatPanes は direct chat の候補について pane を用意するかを決める（設計 3-83b / 3-83c）。
//
// **「いつ pane を用意するか」を決めるのは、この関数の門だけである**（設計 3-83c）。
// **上から順に見て、1つでも当たったら次の候補へ移る。**
//
//	門1 既に印を持っている                 … 何も出さない（巡回の側が direct chat へ入れる）
//	門2 draft issue である                  … Debug
//	門3 担当continuo が自分ではない          … 巡回2回続けて空なら `failure_state` を書く。別の continuo なら Debug
//	門4 この worktree に pane が1枚でもある  … Debug（「Claude Code が居るか」は判定しない）
//	門7 用意の失敗が上限を超えた            … 用意せず、書く経路だけを走らせる（門5 より前で見る）
//	門5 空きスロットが無い                  … Debug（人間の決定で、専用の知らせは作らない）
//	門6 着手の直前の検査（`preflight`）      … `preflight` が自分で出す
//	門7 用意が直前に落ちてから間隔が空いていない … Debug
//
// **この一覧に無い門は1つも通らない**（設計 3-83d の「この一覧に無い門」）。
// 入札の余裕値（`newWorkBlockedWith`）・担当の持ち回り（`handoffGate`）・`skipByFailure`・
// `tracker.required_labels`・`Dispatchable` である。
//
// **issue のコメントを1本も読まない。**コメントを読む枠には触らない（設計 3-83b）。
//
// **飛ばすたびに関門の記録を消す**（`clearGate`。設計 6-1）。
//
// ctx: 呼び出しに適用するコンテキスト。
// candidates: Status が `direct_chat_state` の候補（カンバンの並び順）。
func (o *Orchestrator) prepareDirectChatPanes(ctx context.Context, candidates []tracker.Issue) {
	// **専用の記録は、この巡回の候補に無い issue の分を消す**（設計 3-83d の用意の段2）。
	// **このパスが走った巡回でだけ消す。**候補の取得に失敗した巡回では、ここへ来ない。
	o.forgetDirectChatSetupFailuresNotIn(candidates)
	if len(candidates) == 0 {
		return
	}

	// **pane の写像は、この1パスで1回だけ作る**（設計 3-83b）。`pane.list` は機械中の pane を
	// 全部返すので、候補ごとに引き直すと巡回1回で候補の数だけ飛ぶ。**`agent.list` は投げない。**
	var panes directChatPaneIndex
	var panesErr error
	panesDone := false

	var claimed []claimedRun
	for _, issue := range candidates {
		if ctx.Err() != nil {
			break
		}
		// 門1: 既に印を持っている。**pane を持っているかは見ない**（設計 3-83c）。
		// 用意し直すには、印を持つ run に着手の段1 をもう一度踏ませることになる。
		if _, taken := o.lookupRunByID(issue.ID); taken {
			o.clearGate(issue.ID)
			continue
		}
		// 門2: draft issue は worktree を作れないので、用意は必ず用意の段2 で落ちる。
		// **`preflight` は落とさない**（信頼登録を要求しない設定では素通りする）ので、
		// ここで落とさないと30秒ごとに枠を取っては落ちるのを永久に繰り返す。
		if issue.Owner == "" || issue.Repo == "" {
			o.logger.Debug("draft issue なので、direct chat の pane は用意できません",
				"identifier", issue.Identifier)
			o.clearGate(issue.ID)
			continue
		}
		// 門3: 担当continuo が自分ではない（設計 3-83h）。
		switch o.judgeDirectChatAssignees(ctx, issue) {
		case assigneeEmptyRepeated:
			o.writeDirectChatAssigneeFailureAsync(ctx, issue)
			o.clearGate(issue.ID)
			continue
		case assigneeEmptyFirst, assigneeUnreadable:
			// **この巡回では何もしない**（設計 3-83h の順2・順3 の「印を持っていない continuo」）。
			o.logger.Debug("担当continuo が空か読めないので、この巡回では direct chat の pane を用意しません",
				"identifier", issue.Identifier)
			o.clearGate(issue.ID)
			continue
		case assigneeOther, assigneeNotContinuo:
			o.logger.Debug("担当continuo がこの continuo ではないので、direct chat の pane を用意しません",
				"identifier", issue.Identifier)
			o.clearGate(issue.ID)
			continue
		}
		// **pane を用意する前に、その branch が同じ PC の別の worktree に出ていないかを見る**（3-77b）。
		if o.branchCheckedOutElsewhere(ctx, issue) {
			o.clearGate(issue.ID)
			continue
		}
		// 門4: この worktree に pane が1枚でもある。**「Claude Code が居るか」は判定しない**（設計 3-83c）。
		if !panesDone {
			panes, panesErr = o.directChatPanes(ctx)
			panesDone = true
		}
		if panesErr != nil {
			// **「引けなかった」と「pane が無い」を混ぜない**（設計 3-83b）。混ぜると、herdr の socket が
			// 一瞬落ちただけで、人間が話している pane の隣に2枚目を開くことになる。
			o.logger.Warn("pane か workspace の一覧を取れないので、direct chat の pane は用意しません（次の巡回で見ます）",
				"identifier", issue.Identifier, "error", panesErr)
			o.clearGate(issue.ID)
			continue
		}
		exists, err := o.directChatPaneExists(panes, issue)
		if err != nil {
			o.logger.Warn("direct chat の worktree の置き場所を決められないので、この巡回では用意しません",
				"identifier", issue.Identifier, "error", err)
			o.clearGate(issue.ID)
			continue
		}
		if exists {
			o.logger.Debug("direct chat の worktree に pane が既にあるので、用意しません",
				"identifier", issue.Identifier)
			o.clearGate(issue.ID)
			continue
		}
		// 門7: 用意の失敗が上限を超えた。**用意せず、書く経路だけを走らせる**（設計 3-83d の用意の段2）。
		// **書くのはここだけである。**用意の段2 の失敗（`failDirectChatSetup`）は数えるだけで書かない。
		// 書けなかったら次の巡回でまた書く。**実際に書けたら（`Wrote`）記録を消す**（下の goroutine）。
		// **門5・門6 より前で見る。**書く経路は枠も `preflight` も使わないので、枠が埋まっている・
		// 検査に落ちるというだけで書き直しを止めてはならない。
		if body, over, start := o.beginDirectChatSetupLimitWrite(issue.ID); over {
			o.clearGate(issue.ID)
			if !start {
				o.logger.Debug("direct chat の用意の失敗が上限を超えた issue へ書いている最中なので、この巡回では書きません",
					"identifier", issue.Identifier)
				continue
			}
			o.logger.Debug("direct chat の用意の失敗が上限を超えているので、用意せず failure_state を書きます",
				"identifier", issue.Identifier, "上限", o.cfg.Agent.MaxRetries)
			o.wg.Add(1)
			go func(issue tracker.Issue) {
				defer o.wg.Done()
				defer o.endDirectChatSetupLimitWrite(issue.ID)
				// **実際に書けたら、専用の記録を消す。**残すと、索引の遅れでカードがまだ候補に見える間に
				// 人間が direct chat へ戻したとき、1回も用意し直さずにまた `failure_state` へ落とす。
				// 書けなかったら残す（次の巡回でまた書く）。
				if o.writeDirectChatFailure(ctx, issue, body) {
					o.forgetDirectChatSetupFailure(issue.ID)
				}
			}(issue)
			continue
		}
		// 門5: 空きスロット。**人間の決定で、枠が尽きたことを知らせる仕組みは作らない**（設計 3-83c）。
		// **出すのは Debug 1行だけである。**`clearGate` はこの分岐の外（下の共通の後始末）でも呼ぶ。
		// **見るのは全体の上限だけである**（`globalFreeSlot`）。Status ごとの上限は当てない。
		if free, limit := o.globalFreeSlot(); !free {
			o.logger.Debug("空きスロットが無いので、direct chat の pane を用意しません",
				"identifier", issue.Identifier, "上限に達した設定", "agent.max_concurrent_agents", "その上限", limit)
			o.clearGate(issue.ID)
			continue
		}
		// 門6: 着手の直前の検査。**信頼登録の判定をこの門より前に置いてはならない**（設計 3-83c）。
		// 先に落とすと、未信頼のリポジトリで direct chat を頼んだ人へ、直し方のコメントが1件も出ない。
		if !o.preflight(ctx, issue) {
			o.clearGate(issue.ID)
			continue
		}
		// 門7: 用意が直前に落ちてから、間隔が空いていない。
		if wait, ok := o.directChatSetupBackoff(issue.ID); ok {
			o.logger.Debug("direct chat の用意が直前に落ちたので、間隔を空けます",
				"identifier", issue.Identifier, "あと", wait)
			o.clearGate(issue.ID)
			continue
		}
		o.clearGate(issue.ID)

		// 用意の段1: 印を付け、「用意中」の記録を立てる（着手の段1）。
		// **`claimForDispatch` ではなく `o.claim` を直に呼ぶ**（設計 3-83d）。あれは印を付けたあとに
		// 写しの Status を `running_state` へ書き換える。**写しの Status は書き換えない。**
		// 書き換えると状態ごとの上限の勘定に入り、direct chat のカードを1枚置いただけで
		// 通常の着手を1件ぶん失う。
		rs, ok := o.claim(issue.ID, issue)
		if !ok {
			continue
		}
		rs.beginPreparing()
		// **閉じる集合にその worktree があれば外す**（設計 3-83f）。印を持った worktree には、
		// 閉じる規則を当てない。
		o.removeFromCloseSet(issue.ID)
		claimed = append(claimed, claimedRun{rs: rs, issue: issue})
	}
	if len(claimed) == 0 {
		return
	}

	// **用意の段2 と段3 は別の goroutine で回す**（設計 3-83d / 3-8）。用意の段2 は git の worktree 作成・
	// 利用者が書いた `workspace_hooks`・起動の待ちを順に通るので、同期に踏むと巡回が最大2分返らない。
	// **goroutine は1本だけ立てる。**印を付けた順に1本で処理する（`dispatchCandidates` と同じ扱い）。
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		for _, c := range claimed {
			if ctx.Err() != nil {
				return
			}
			o.setUpDirectChat(ctx, c.rs, c.issue)
		}
	}()
}

// setUpDirectChat は用意の段2 と段3 を踏む（設計 3-83d）。
//
// **巡回のループから同期で呼んではならない**（設計 3-8）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 用意の段1 で印を付けた run。
// issue: 対象の issue。
func (o *Orchestrator) setUpDirectChat(ctx context.Context, rs *runState, issue tracker.Issue) {
	// 用意の段2: 着手の段3〜段10 を踏む（**着手の段2 と段11 は踏まない**）。
	//
	// **`startRun` から入ってはならない**（設計 3-83d）。あれは着手の段2 を踏むので、
	// 用意の段2 が `ErrStatusNotWritten` で落ち、pane が1枚もできない。
	//
	// **`ErrStartupBusy` は失敗ではない**（herdr が登録していないだけで Claude Code は動いている）。
	// 用意の段3 へ「既に動いている」と伝える。
	err := o.startRunFromWorktree(ctx, rs, issue, false, true)
	busy := errors.Is(err, ErrStartupBusy)
	if err != nil && !busy {
		o.failDirectChatSetup(ctx, rs, issue, err)
		return
	}
	// **用意が成功したら、専用の記録を消す**（設計 3-83d の用意の段2）。
	o.forgetDirectChatSetupFailure(issue.ID)
	o.finishDirectChatSetup(ctx, rs, issue, busy)
}

// directChatSetupOutcome は用意の段3 の外れ方である（設計 3-83d の外れ方の表）。
type directChatSetupOutcome int

const (
	// setupEnter は direct chat へ入れたことを表す（issue へ1件書く）。
	setupEnter directChatSetupOutcome = iota
	// setupReturned は Status が作業中の Status になっていたことを表す（人間が戻した）。
	setupReturned
	// setupLost は印がもうこの run のものではないことを表す（自分で開いた pane を閉じる）。
	setupLost
	// setupAbandon は、担当continuo が自分ではなくなった・作業中でも direct chat でもない Status になった・
	// カードを取り直せなかった、のどれかである（自分で開いた pane を閉じ、印を外す）。
	setupAbandon
)

// finishDirectChatSetup は用意の段3 を踏む（設計 3-83d）。
//
// **カードを取り直し、`o.mu` を取ってから「用意中」を下ろす。**同じロックの中で、自分の取り直しと、
// 巡回が用意中に書いた記録（設計 3-83b の段2）のうち、**見た時刻が新しいほうの Status** で判定する。
//
// **ロックの中で行うのは、判定と印の出し入れだけである。**issue への書き込み・`running_state`・
// hold・`pane.close`・印を外す（`release`）はロックを放してから行う（判断票6周目。
// `o.release` は自分で `o.mu` を取るので、持ったまま呼ぶと固まる）。
//
// **hold のコメントはここでは書かない**（設計 3-83h）。書くのは作業中の Status へ戻ったときだけである。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 用意の段2 を通った run。
// issue: 対象の issue。
// busy: 用意の段2 が「Claude Code は既に動いている」（`ErrStartupBusy`）に着地したなら true。
// 作業中へ戻されていたとき、1回目の本文を送る前に走っている turn の終わりを待つかをこれで決める。
func (o *Orchestrator) finishDirectChatSetup(ctx context.Context, rs *runState, issue tracker.Issue, busy bool) {
	// **「誰が Status を書いたか」は取らない**（設計 3-61）。見るのは Status と担当continuo の値だけである。
	fetched, err := o.tracker.FetchIssuesByIDsWithoutTimeline(ctx, []string{issue.ID})
	ownAt := o.now()
	var current tracker.Issue
	haveCurrent := err == nil && len(fetched) > 0
	if haveCurrent {
		current = fetched[0]
	} else if err != nil {
		o.logger.Warn("direct chat の用意を終える前にカードを取り直せません（pane を閉じ、次の巡回でやり直します）",
			"identifier", issue.Identifier, "error", err)
	}

	// **自分のログイン名はロックの外で取る**（取りに行くと GraphQL を1本投げうる）。
	verdict := assigneeUnreadable
	if haveCurrent {
		// **巡回の写しは使わず、いま読み直す。**用意には数十秒かかり、そのあいだに人間が担当continuo を
		// 替えることがある。写しは用意を始めた巡回のものなので、替わったことが見えない。
		value, ok := o.freshAssigneeValue(ctx, current.ID)
		verdict = o.judgeDirectChatValue(current.ID, value, ok)
	}

	outcome := setupAbandon
	decided := ""
	o.mu.Lock()
	seenState, seenAt := rs.finishPreparing()
	if cur, ok := o.runs[issue.ID]; !ok || cur != rs || rs.isFinished() {
		// **印がもうこの run のものではない**（用意の最中に巡回が手を離した・`failure_state` へ落とした）。
		outcome = setupLost
	} else if haveCurrent {
		decided = current.State
		// **見た時刻が新しいほうの Status で判定する**（設計 3-83d）。素早く往復すると
		// 1回余計にやり直すだけで、害は無い。
		if !seenAt.IsZero() && seenAt.After(ownAt) {
			decided = seenState
		}
		switch {
		case config.IsDirectChatState(o.cfg.Tracker, decided) &&
			(verdict == assigneeSelf || verdict == assigneeUnreadable || verdict == assigneeEmptyFirst):
			// **値を読めない・空の1回目は、3-83h の順2・順3 の「印を持っている continuo」と同じく入れる。**
			outcome = setupEnter
			rs.clearSendFirstPrompt()
			rs.enterDirectChatMode()
		case containsFold(o.cfg.Tracker.ActiveStates, decided):
			outcome = setupReturned
			// **direct chat へ入っていたら下ろす。**巡回の段2 が既に下ろしているはずだが、
			// 印が立ったままだと `wakeRuns` が1回目の本文を送らない。
			rs.leaveDirectChatMode()
		default:
			outcome = setupAbandon
		}
	}
	o.mu.Unlock()

	switch outcome {
	case setupEnter:
		o.logger.Info("direct chat の pane を用意しました（ここから先は人間が話しかけます。continuo は指示を送りません）",
			"identifier", issue.Identifier, "状態", decided)
		o.postDirectChatReady(ctx, issue)
	case setupReturned:
		// **用意の最中に人間が作業中の Status へ戻した**（設計 3-83d の外れ方の表の1行目）。
		// **印は残し、`SendFirstPrompt` を立てたまま、送る印を立てる。**1回目の本文（5-3）が送られる。
		// Claude Code が既に動いていたなら、送る印の代わりに turn の終わりを待つ印を立てる（下）。
		// **書き込みが終わってから送る印を立てる**（判断票6周目）。
		o.logger.Info("direct chat の pane を用意している最中に作業中の Status へ戻されたので、1回目の指示を送ります",
			"identifier", issue.Identifier, "状態", decided)
		returned := current
		returned.State = decided
		// **控えの Status を戻った先へ書き換える。**控えは用意の段1 の `direct_chat_state` のままなので、
		// 残すと `wakeRuns` がカードは direct chat だと読んで、次の巡回が取り直すまで送らない。
		rs.setIssueState(decided)
		o.writeRunningStateOnReturn(ctx, rs, returned)
		o.postDirectChatHold(ctx, returned)
		if busy {
			// **Claude Code は既に動いている**（用意の段2 が `ErrStartupBusy` に着地した）。
			// **送る印ではなく、turn の終わりを待つ印を立てる**（通常の着手のこの道と同じ。設計 3-80）。
			// `SendFirstPrompt` は立ったままなので、走っている turn が終わった次の周で1回目の本文が送られる。
			// 送る印を立てると、`wakeRuns` が走っている turn へ1回目の本文を投げ、turn が混ざる。
			// **送る直前の確認の印も立てる**（送る直前に、まだ応答を書いている最中なら送らずに待つ）。
			rs.setBusyCheckBeforeSend()
			rs.setAwaitTurnEnd()
		} else {
			rs.setNeedsPrompt()
		}
	case setupLost:
		// **印はもう無いので、閉じないと誰も管理しない Claude Code が残る。**
		o.logger.Info("direct chat の用意を終える前に印が外れていたので、自分で開いた pane を閉じます",
			"identifier", issue.Identifier)
		o.closeDirectChatSetupPane(ctx, rs)
	default:
		// **用意の段2 が落ちたときと同じ後始末である。失敗としては数えない**（設計 3-83d）。
		// `ensureAgentComment` も `after_run` も通らない。
		o.logger.Info("direct chat の用意を終える前にカードが外れたので、自分で開いた pane を閉じて印を外します",
			"identifier", issue.Identifier, "状態", decided)
		o.abandonDirectChatSetup(ctx, rs)
	}
}

// failDirectChatSetup は、direct chat の用意（用意の段2）が落ちたときの後始末である（設計 3-83d）。
//
// **カンバンへは1バイトも書かない。**通常の着手の失敗は `failure_state` を書くか、バックオフして
// 再 dispatch する。**どちらも Status を動かすので、人間が置いたカードが `direct_chat_state` から外れる。**
//
// **自分が開いた pane は pane ID で閉じ、印を外す。**ここへ来るのは「用意を始める前に pane が
// 1枚も無かった」場合だけなので（門4）、**閉じる相手は continuo がたったいま開いたものである。**
//
// **落ちたことを専用の記録へ数え、次に試すまで間隔を空ける**（門7）。
// **通常の着手と同じ回数の上限（`agent.max_retries`）を超えたら、書く経路で `failure_state` を書き、
// 落ちた理由をコメントする**（人間が了承した形）。**書くのはここではなく、次の巡回の門7 である。**
// ここでも書くと、書き込みが巡回の間隔より長くかかったときに門7 の書き込みと重なり、コメントが2件付きうる。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 用意に失敗した run。
// issue: 対象の issue。
// err: 失敗の内容。
func (o *Orchestrator) failDirectChatSetup(ctx context.Context, rs *runState, issue tracker.Issue, err error) {
	count := o.noteDirectChatSetupFailure(issue.ID, err.Error())
	o.logger.Warn("direct chat の pane を用意できませんでした（カンバンは触りません。間隔を空けてやり直します）",
		"identifier", issue.Identifier, "続けて落ちた回数", count, "上限", o.cfg.Agent.MaxRetries, "error", err)
	o.mu.Lock()
	rs.finishPreparing()
	o.mu.Unlock()
	o.abandonDirectChatSetup(ctx, rs)
}

// beginDirectChatSetupLimitWrite は、用意の失敗が上限を超えているかを見て、超えていれば書く経路の番を取る
// （設計 3-83c の門7・3-83d の用意の段2）。
//
// **比べ方は通常の着手（`skipByFailure`）と同じ「回数が `agent.max_retries` を超えたら」である。**
// `agent.max_retries: 0` なら1回目の失敗で超える。「達したら」にすると、0 のときに一度も書かれない。
//
// **番は専用の記録の `Writing` で持つ。**判定と番を取るのを同じロックの中で行うので、2本目は立たない。
// 番を取ったら、書き終えたときに必ず `endDirectChatSetupLimitWrite` で返すこと。
//
// issueID: project item の ID。
// 戻り値の1つ目: 書く経路で issue へ書くコメント（番を取れたときだけ入る）。
// 戻り値の2つ目: 上限を超えていれば true。
// 戻り値の3つ目: 番を取れたら true（偽なら、別の goroutine が書いている最中である）。
func (o *Orchestrator) beginDirectChatSetupLimitWrite(issueID string) (string, bool, bool) {
	o.mu.Lock()
	note, ok := o.directChatSetupFailures[issueID]
	if !ok || note.Count <= o.cfg.Agent.MaxRetries {
		o.mu.Unlock()
		return "", false, false
	}
	if note.Writing {
		o.mu.Unlock()
		return "", true, false
	}
	note.Writing = true
	count, reason := note.Count, note.Reason
	o.mu.Unlock()
	return i18n.T(i18n.KeyOrchestratorDirectChatSetupLimit,
		count, reason, o.cfg.Tracker.DirectChatState, o.cfg.Tracker.FailureState), true, true
}

// endDirectChatSetupLimitWrite は、書く経路の番を返す（設計 3-83c の門7）。
//
// **記録が既に消えていれば何もしない**（書けてカードが候補から外れた巡回で消える）。
//
// issueID: project item の ID。
func (o *Orchestrator) endDirectChatSetupLimitWrite(issueID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if note, ok := o.directChatSetupFailures[issueID]; ok {
		note.Writing = false
	}
}

// abandonDirectChatSetup は、用意した run の自分で開いた pane を閉じ、印を外す（設計 3-83d）。
//
// **`stopWorker` を通さない。**あれは direct chat の門で必ず止まるので、自分で開いた pane を
// 1枚も閉じられない。**pane の ID を直接閉じる。**
//
// **`claimTerminal` を通す**（設計 3-56）。書き戻しが飛んでいたら終わるまで待つ。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) abandonDirectChatSetup(ctx context.Context, rs *runState) {
	if rs.claimTerminal(ctx) {
		o.closeDirectChatSetupPane(ctx, rs)
		o.release(rs)
	}
}

// closeDirectChatSetupPane は、direct chat の用意か打ち切りで、自分が開いた pane を閉じる（設計 3-83d / 3-83f）。
//
// **`stopWorker` を通らない。**あれは direct chat の run では必ず門で止まる。
//
// **`markWorkerStopped` は呼ぶ。**この run を待っている turn ループがあった場合に返らなくなるのを防ぐ。
//
// **閉じたら、閉じた記録の扱いを `stopWorker` と同じ規則で決める**（設計 3-85。`settleClosedRecord`）。
// 閉じた pane でその run の `agent.start` が済んでいたか、保留が立っていれば書く。
// **`agent.start` の前のシェルを閉じただけなら、保留が無い限り書かない。**閉じ損ねたら書かず、保留も捨てる。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: pane が残っていないなら true（閉じられた・既に無かった・閉じる pane が無かった）。閉じ損ねたら false。
func (o *Orchestrator) closeDirectChatSetupPane(ctx context.Context, rs *runState) bool {
	rs.mu.Lock()
	paneID := rs.PaneID
	rs.PaneID = ""
	rs.mu.Unlock()
	rs.markWorkerStopped()
	if paneID == "" {
		return true
	}
	// **期限は付ける。**herdr が応答しないときに停止が永久に返らなくなるのを防ぐ（`stopWorker` と同じ扱い）。
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx),
			time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
		defer cancel()
	}
	if _, err := o.herdr.PaneClose(ctx, herdr.PaneCloseParams{PaneID: paneID}); err != nil {
		if paneAlreadyGone(err) {
			o.logger.Info("閉じようとした pane はもうありませんでした",
				"identifier", rs.issue().Identifier, "pane_id", paneID)
			o.settleClosedRecord(ctx, rs, paneID, true, closedRecordWrite)
			return true
		}
		o.logger.Warn("direct chat のために開いた pane を閉じられませんでした",
			"identifier", rs.issue().Identifier, "pane_id", paneID, "error", err)
		o.settleClosedRecord(ctx, rs, paneID, false, closedRecordWrite)
		return false
	}
	o.logger.Info("direct chat のために開いた pane を閉じました",
		"identifier", rs.issue().Identifier, "pane_id", paneID)
	o.settleClosedRecord(ctx, rs, paneID, true, closedRecordWrite)
	return true
}

// noteDirectChatSetupFailure は用意の失敗を専用の記録へ1つ数える（設計 3-83d）。
//
// issueID: project item の ID。
// reason: 落ちた理由。
// 戻り値: 数え終わったあとの回数。
func (o *Orchestrator) noteDirectChatSetupFailure(issueID, reason string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	note, ok := o.directChatSetupFailures[issueID]
	if !ok {
		note = &directChatSetupFailure{}
		o.directChatSetupFailures[issueID] = note
	}
	note.Count++
	note.LastAt = o.now()
	note.Reason = summaryLine(reason)
	return note.Count
}

// forgetDirectChatSetupFailure は用意の失敗の記録を消す（用意が成功したときと、門7 の書く経路が実際に書けたとき。設計 3-83d）。
//
// issueID: project item の ID。
func (o *Orchestrator) forgetDirectChatSetupFailure(issueID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.directChatSetupFailures, issueID)
}

// forgetDirectChatSetupFailuresNotIn は、この巡回の direct chat の候補に無い issue の記録を消す（設計 3-83d）。
//
// candidates: この巡回の direct chat の候補。
func (o *Orchestrator) forgetDirectChatSetupFailuresNotIn(candidates []tracker.Issue) {
	keep := make(map[string]bool, len(candidates))
	for _, issue := range candidates {
		keep[issue.ID] = true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for id := range o.directChatSetupFailures {
		if !keep[id] {
			delete(o.directChatSetupFailures, id)
		}
	}
}

// directChatSetupBackoff は、用意が直前に落ちてから間隔が空いていないかを返す（設計 3-83c の門7）。
//
// **間隔は通常の着手のバックオフと同じ計算である**（`retryBackoff`）。
//
// issueID: project item の ID。
// 戻り値の1つ目: あと何秒待つか。
// 戻り値の2つ目: まだ待つなら true。
func (o *Orchestrator) directChatSetupBackoff(issueID string) (time.Duration, bool) {
	o.mu.Lock()
	note, ok := o.directChatSetupFailures[issueID]
	var count int
	var last time.Time
	if ok {
		count, last = note.Count, note.LastAt
	}
	o.mu.Unlock()
	if !ok || count == 0 {
		return 0, false
	}
	wait := retryBackoff(count-1, time.Duration(o.cfg.Agent.MaxRetryBackoffMs)*time.Millisecond)
	left := last.Add(wait).Sub(o.now())
	if left <= 0 {
		return 0, false
	}
	return left, true
}

// writeDirectChatAssigneeFailureAsync は、担当continuo が巡回2回続けて空の direct chat のカードへ
// `failure_state` を書きに行く（設計 3-83h の判定の表の順1）。
//
// **巡回のループの外で書く**（設計 3-83h / 3-8）。巡回のループの中で決めるのは、
// どの表の行に当たったかと、印の出し入れだけである。
//
// **判定に使った値は、その巡回の取得の値である。**書く直前に取り直さない（設計 3-83h）。
//
// **書いている最中の issue には、次の goroutine を立てない**（上限の書き込みの `Writing` と同じ番）。
// 呼び出し元は門3 と巡回の段1 の2つで、どちらも巡回ごとに呼ぶ。書き込みが巡回の間隔より長くかかると、
// 2本が並んで書き、同じ機械がコメントを2件付けうる。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue（その巡回で読んだ値）。
func (o *Orchestrator) writeDirectChatAssigneeFailureAsync(ctx context.Context, issue tracker.Issue) {
	o.mu.Lock()
	if o.directChatAssigneeWriting[issue.ID] {
		o.mu.Unlock()
		o.logger.Debug("担当continuo が空の direct chat のカードへ書いている最中なので、この巡回では書きません",
			"identifier", issue.Identifier)
		return
	}
	o.directChatAssigneeWriting[issue.ID] = true
	o.mu.Unlock()
	body := i18n.T(i18n.KeyOrchestratorDirectChatAssigneeEmpty,
		o.cfg.Tracker.DirectChatState, o.cfg.Tracker.FailureState)
	o.logger.Warn("direct chat のカードの担当continuo が巡回2回続けて空なので、failure_state へ動かします",
		"identifier", issue.Identifier, "failure_state", o.cfg.Tracker.FailureState)
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		defer func() {
			o.mu.Lock()
			delete(o.directChatAssigneeWriting, issue.ID)
			o.mu.Unlock()
		}()
		o.writeDirectChatFailure(ctx, issue, body)
	}()
}

// writeDirectChatFailure は、direct chat のカードへ `failure_state` を書く（設計 3-83h の「書く経路」）。
//
// **3-83e の不変条件2（`direct_chat_state` のカードへ Status を書かない）の、唯一の例外である。**
// **呼ぶ場面は2つある。**担当continuo が巡回2回続けて空のときと、用意の失敗が上限に達したとき。
//
// **取り直した Status が `direct_chat_state` のときだけ書く（許可リスト）。**
// `UpdateStatus` は書く前に取り直し、取り直した値が拒否リストにあれば書かない。
// **そこで拒否リストを「カンバンの選択肢のうち `direct_chat_state` 以外の全部」にする。**
// 人間が既に `Ready` などへ動かしていれば書かない。**拒否リストを `terminal_states` などにすると、
// 人間が戻した直後のカードを遅れた機械が上書きする。**
//
// **取り直した値が未設定（空）なら書かない。**選択肢の一覧では表せないので、拒否リストへ空文字を
// 1つ足して表す（`UpdateStatus` は取り直した値と拒否リストを同じ正規化で比べる）。
//
// **選択肢の写しが空なら書かず、WARN を1行出す。**起動直後に写しが取れていないと、
// 0人のカードが黙って残るためである。
//
// **コメントは `UpdateStatus` が実際に書いたとき（`Wrote`）だけ書く。**見張っている全台が
// 書こうとするが、実際に書けるのは取り直しの時点で先に書いた1台である。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// body: 書けたときに issue へ書くコメント（`<!-- continuo:self -->` は `postComment` が足す）。
// 戻り値: `failure_state` を実際に書けた（`Wrote`）なら true。コメントを書けたかは問わない。
func (o *Orchestrator) writeDirectChatFailure(ctx context.Context, issue tracker.Issue, body string) bool {
	blocked, ok := o.statusesOtherThan(o.cfg.Tracker.DirectChatState)
	if !ok {
		o.logger.Warn("カンバンの Status の選択肢をまだ読めていないので、direct chat のカードへ failure_state を書けません"+
			"（次の巡回でやり直します）",
			"identifier", issue.Identifier)
		return false
	}
	moved, err := o.tracker.UpdateStatus(ctx, issue.ID, o.cfg.Tracker.FailureState, blocked)
	if err != nil {
		o.logger.Warn("direct chat のカードへ failure_state を書けませんでした（次の巡回でやり直します）",
			"identifier", issue.Identifier, "failure_state", o.cfg.Tracker.FailureState, "error", err)
		return false
	}
	if !moved.Wrote {
		// **既にその値だった（`Reached`）・人間が動かしていた・別の機械が先に書いた、のどれかである。**
		// **コメントは書かない。**
		o.logger.Info("direct chat のカードへ failure_state を書きませんでした（取り直すと direct chat ではありませんでした）",
			"identifier", issue.Identifier, "取り直した Status", moved.Previous)
		return false
	}
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return true
	}
	if err := o.postComment(ctx, nodeID, body); err != nil {
		o.logger.Warn("direct chat のカードを failure_state へ動かした理由を issue へ書けませんでした",
			"identifier", issue.Identifier, "error", err)
	}
	return true
}

// statusesOtherThan は、`UpdateStatus` を許可リストとして使うための拒否リストを返す
// （設計 3-83h の「書く経路」と 3-83g の `running_state` の書き込み）。
//
// **中身は、カンバンの選択肢のうち allowed 以外の全部と、空文字である。**`UpdateStatus` は書く直前に
// 取り直した値と拒否リストを同じ正規化で比べるので、取り直した値が allowed のときだけ書く。
// **空文字を足すのは、未設定（空）の Status へ書かないためである**（選択肢の一覧では表せない）。
// 取り直しを1本増やさずに済む。
//
// allowed: 書いてよい、取り直した値。
// 戻り値の1つ目: 拒否リスト。
// 戻り値の2つ目: 選択肢の写しが空なら false（**呼び出し側は書かない**。起動直後に写しが取れていないとき）。
func (o *Orchestrator) statusesOtherThan(allowed ...string) ([]string, bool) {
	options := o.tracker.StatusOptionNames()
	if len(options) == 0 {
		return nil, false
	}
	blocked := make([]string, 0, len(options)+1)
	for _, opt := range options {
		if containsFold(allowed, opt) {
			continue
		}
		blocked = append(blocked, opt)
	}
	return append(blocked, ""), true
}

// letGoOfDirectChatAsync は、担当continuo が別の continuo に替わった direct chat の run から手を離す
// （設計 3-83h の「手を離す経路」）。
//
//	段1 direct chat を抜けさせる（印を下ろし、捨てるもの3つと時計を処理する）
//	段2 引き継ぎの手を離す道（`leaveForHandoffClaimed`）と同じ形で片付ける。Status を書かず、`after_run` を走らせず、
//	    コメントを書かない。pane を閉じ、印を外す。worktree は残す
//	段3 巡回のループの外で行う
//
// **抜けたあとは direct chat の run ではないので、`stopWorker` の門は開く。**
// **`after_run` を走らせない理由。**外された機械が push すると、新しい担当の continuo の続きと衝突する（3-77c）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run（用意中ではないもの）。
// issue: 取り直した issue。
func (o *Orchestrator) letGoOfDirectChatAsync(ctx context.Context, rs *runState, issue tracker.Issue) {
	// **送る印を先に下ろす**（turn の終わりが立てたもの。`decideAfterTurn` の direct chat の枝）。
	// 残したまま印を下ろすと、`release` までの間に `wakeRuns` が人間の pane へ続きの指示を送る。
	rs.takeNeedsPrompt()
	// 段1。
	rs.leaveDirectChatMode()
	rs.resetStallClock(o.now())
	if rs.beginTerminal() != terminalClaimed {
		// **既に終わらせる処理が走っている。**そちらが片付ける。
		return
	}
	o.logger.Warn("direct chat のカードの担当continuo が別の continuo に替わったので、この continuo は手を離します"+
		"（pane を閉じます。push しません。カンバンへは書きません。after_run も走らせません。worktree は残します）",
		"identifier", issue.Identifier)
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		// **後片付けは「止めろ」と言われても最後までやる**（`stopAndReleaseAsync` と同じ理由）。
		cleanupCtx, cancel := context.WithTimeout(
			context.WithoutCancel(ctx), time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
		defer cancel()
		// **閉じた記録は書かない**（設計 3-85）。担当を外された機械は issue へ書かない（設計 3-83h）。
		worktreePath := rs.snapshot().WorktreePath
		o.stopWorker(cleanupCtx, rs, closedRecordSkip)
		o.release(rs)
		// **released だけは1度書く**（issue #369）。新しい担当と人間が、前の担当が手を離したことと、
		// push したかを確かめていないこと（人間が操作中だった）を issue から読めるようにする。
		// worktree は残す（人間が操作していた中身を消さない）。
		handCtx, cancelHand := context.WithTimeout(context.WithoutCancel(ctx), handOverBudget)
		defer cancelHand()
		o.postDirectChatHandedOver(handCtx, issue, worktreePath)
	}()
}

// directChatPaneIndex は、門4 が「この worktree に pane が1枚でもあるか」を引くための写像である（設計 3-83c）。
type directChatPaneIndex struct {
	// cwds は、pane の cwd（シンボリックリンク解決済み）の集合である。
	cwds map[string]bool
	// workspacesWithPanes は、pane を1枚でも持つ herdr workspace の ID の集合である。
	workspacesWithPanes map[string]bool
	// worktreeWorkspaces は、herdr workspace が開いている作業ディレクトリ（`checkout_path`。
	// シンボリックリンク解決済み）から workspace の ID を引く写像である。
	worktreeWorkspaces map[string]string
}

// directChatPanes は、この巡回で使う pane の写像を1回だけ作る（設計 3-83b）。
//
// **候補1件ごとに引き直してはならない。**`pane.list` は機械中の pane を全部返すので、
// 候補が N 件あると巡回1回で N 本になる。**`pane.list` と `workspace.list` を1回ずつ投げる。**
//
// **引けなかったときは、その理由を返す。**呼び出し側は「pane が無い」と混ぜてはならない。
//
// ctx: `pane.list` と `workspace.list` に適用するコンテキスト。
// 戻り値の1つ目: 門4 が引く写像。
// 戻り値の2つ目: どちらかを引けなかった理由。
func (o *Orchestrator) directChatPanes(ctx context.Context) (directChatPaneIndex, error) {
	// **`agent.list` は投げない**（設計 3-83b）。pane の有無しか要らない。
	index := directChatPaneIndex{
		cwds:                map[string]bool{},
		workspacesWithPanes: map[string]bool{},
		worktreeWorkspaces:  map[string]string{},
	}
	list, err := o.herdr.PaneList(ctx, herdr.PaneListParams{})
	if err != nil {
		return index, err
	}
	for _, pane := range list.Panes {
		if pane.WorkspaceID != "" {
			index.workspacesWithPanes[pane.WorkspaceID] = true
		}
		if pane.Cwd == "" {
			continue
		}
		if resolved, ok := resolvePath(pane.Cwd); ok {
			index.cwds[resolved] = true
		}
	}
	workspaces, err := o.herdr.WorkspaceList(ctx)
	if err != nil {
		return index, err
	}
	for _, ws := range workspaces.Workspaces {
		if ws.Worktree == nil || ws.Worktree.CheckoutPath == "" {
			continue
		}
		checkout := ws.Worktree.CheckoutPath
		if resolved, ok := resolvePath(checkout); ok {
			checkout = resolved
		}
		index.worktreeWorkspaces[checkout] = ws.WorkspaceID
	}
	return index, nil
}

// directChatPaneExists は、その issue の worktree に pane が1枚でもあるかを返す（設計 3-83c の門4）。
//
// **当たるのは2通りである。**どちらか一方でも当たれば「ある」と答える。
//
//	cwd がその worktree である pane がある
//	その worktree を開いている herdr workspace に pane が1枚でもある（cwd は問わない）
//
// **2つ目は、用意の段2 が pane を引くのと同じ見方である**（`resolvePane` は `worktree.open` が返した
// workspace の中の1枚を、cwd を見ずに使う）。cwd だけで見ると、人間がその workspace の pane で
// 別のディレクトリへ移っていたときに門4 を通り抜け、段2 がその pane を掴んで `agent.start` を投げる。
//
// **「Claude Code が居るか」では判定しない。**判定する手段が無いためである。
// herdr が agent を登録していないことは、Claude Code が居ないことを意味しない（3-80）。
// **取り違えて `agent.start` を投げると、人間が話している画面へ `claude …` というコマンド行が届く。**
// **だから「pane が1枚でもあれば触らない」に倒す。**取りこぼす側の代償は「人間が自分で立て直す」であり、
// 取り違える側の代償は「会話が汚れる」である。**前者は人間が気づけるが、後者は気づけない。**
//
// panes: この巡回で1回だけ作った写像（`directChatPanes` の戻り値）。
// issue: 対象の issue。
// 戻り値の1つ目: pane が1枚でもあれば true。
// 戻り値の2つ目: worktree の置き場所を決められなかった場合のエラー
// （**エラーのときは「分からない」なので、触らない側に倒すこと**）。
func (o *Orchestrator) directChatPaneExists(panes directChatPaneIndex, issue tracker.Issue) (bool, error) {
	loc, warnings, err := workspace.Locate(o.ws.ResolvedRoot(), o.cfg.Herdr.Worktree.BranchTemplate, toIssueRef(issue))
	if err != nil {
		return false, err
	}
	// **正規化で情報が落ちたことを黙って捨てない**（着手の段3 の呼び出しと同じ扱い）。
	for _, w := range warnings {
		o.logger.Warn("worktree の置き場所の正規化で情報が落ちました",
			"identifier", issue.Identifier, "警告", w.Message)
	}
	want, ok := resolvePath(loc.Path)
	if !ok {
		// **まだ worktree が無い。**`resolvePath` は実体のあるパスしか解決しないので、
		// ここは「これから作る」場合に必ず通る。**pane も在りようがない。**
		want = loc.Path
	}
	if panes.cwds[want] {
		return true, nil
	}
	if id, ok := panes.worktreeWorkspaces[want]; ok && panes.workspacesWithPanes[id] {
		return true, nil
	}
	return false, nil
}

// postDirectChatReady は「話しかけられます」を issue へ1件書く（設計 3-83d の用意の段3）。
//
// **これを書かないと、人間はカードを動かしたあと、いつ pane ができたのかを知る手段が無い。**
// continuo は Status を動かさないので、カンバンは1バイトも変わらない。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
func (o *Orchestrator) postDirectChatReady(ctx context.Context, issue tracker.Issue) {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		// draft issue にはコメントできない。
		return
	}
	// **先頭の印は付けない。**`postComment` が `self_marker` を付ける。
	body := i18n.T(i18n.KeyOrchestratorDirectChatReady,
		o.cfg.Tracker.StatusSignalPrefix,
		o.cfg.Tracker.FailureState,
		strings.Join(o.cfg.Tracker.ActiveStates, " / "),
	)
	// **`o.tracker.PostComment` を直に呼ばない。**手元の絶対パスを縮める1箇所を迂回する
	// （`test/internal/redact` が機械で止めている）。
	if err := o.postComment(ctx, nodeID, body); err != nil {
		o.logger.Warn("direct chat の案内を issue へ書けませんでした（pane は用意できています）",
			"identifier", issue.Identifier, "error", err)
	}
}

// postDirectChatHold は、direct chat から作業中の Status へ戻したときに hold のコメントを1件書く
// （設計 3-83h の「戻したときに hold を書く」）。
//
// **人間向けの文だけを入札の hold と別に決める。**先頭の印と、そのあとの JSON は入札の hold と同じにする
// （`owner_id` に自分の ULID、`branch` にこの run の branch）。`ParseHold` は `owner_id` を読めないと
// hold として数えないので、**JSON を落とすと hold が無いのと同じになる。**
//
// **書けなかったら WARN を1行出して続ける。**戻した run は止めない。
//
// **書かないと何が起きるか。**用意した run には hold が1件も無いので、期限を数える起点が無く、
// この continuo が落ちても他の continuo が期限で外せない。**書けば、戻した時点から18時間（3-77b）を数え直す。**
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
func (o *Orchestrator) postDirectChatHold(ctx context.Context, issue tracker.Issue) {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return
	}
	// **入札の hold と同じ道で書く**（postHoldWith）。書けたら released.json の控えを消す。
	if _, err := o.postHoldWith(ctx, issue, nodeID, handoff.FormatDirectChatHold); err != nil {
		o.logger.Warn("direct chat から戻したことを hold に書けませんでした（run は続けます）",
			"identifier", issue.Identifier, "error", err)
	}
}

// writeRunningStateOnReturn は、direct chat から `dispatch_state` へ戻されたときに `running_state` を書く
// （設計 3-83g の表の2行目）。
//
// **`dispatch_state` そのものとの一致で判定する**（`directChatReturnState`）。
// **3-83g の書き込みと用意の段3 は、この同じ関数を呼ぶ**（`UpdateStatus` の呼び出しを増やさない。設計 3-83d）。
//
// **書けなくても続ける。**指示を送るほうが、Status の見た目より重い。次の巡回で書き直しはしない
// （判断票6周目。既存の 3-83g の書き込みと同じ扱い）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 戻した run。
// issue: 取り直した issue（`State` は戻された先）。
func (o *Orchestrator) writeRunningStateOnReturn(ctx context.Context, rs *runState, issue tracker.Issue) {
	target, need := directChatReturnState(o.cfg.Tracker, issue.State)
	if !need {
		return
	}
	// **書く直前に取り直した値が `dispatch_state` のときだけ書く（許可リスト）。**
	// 拒否リスト（`protectedStates`）だけだと、書くまでの短い間に人間が `Blocked` などへ動かしたカードを
	// `running_state` で上書きする（通常の着手の段2 が許可リストで守るのと同じ理由）。
	blocked, ok := o.statusesOtherThan(o.cfg.Tracker.DispatchState)
	if !ok {
		o.logger.Warn("カンバンの Status の選択肢をまだ読めていないので、direct chat から戻った issue の Status を書けません（指示は送ります）",
			"identifier", issue.Identifier, "書こうとした Status", target)
		return
	}
	moved, err := o.tracker.UpdateStatus(ctx, issue.ID, target, blocked)
	switch {
	case err != nil:
		o.logger.Warn("direct chat から戻った issue の Status を書けませんでした（指示は送ります）",
			"identifier", issue.Identifier, "書こうとした Status", target, "error", err)
	case moved.Reached:
		rs.setIssueState(target)
		rs.setLastWrittenState(target)
		o.postStatusMove(ctx, issue.Identifier, issueNodeID(issue),
			newStatusMove(moved, target),
			"direct chat から continuo の管理へ戻ったためです")
	}
}

// directChatReturnState は、direct chat から戻った先で書くべき Status を返す（設計 3-83g）。
//
// **`dispatch_state`（既定 `Ready`）へ戻されたときだけ、`running_state` を書く。**
// 書かないと2つ壊れる。状態ごとの上限（`agent.max_concurrent_agents_by_state`）は
// `running_state` の run だけを数えるので1つ超えて走る。そして着手の段2 はこの run では
// 二度と通らないので、カードは永久に着手待ちに見える。
//
// **「`active_states` にあって `running_state` でない」で判定してはならない。**
// 3つ目の作業中 Status を書いている利用者のカードを勝手に書き換えることになる。
//
// cfg: tracker の設定。
// state: 戻った先の Status。
// 戻り値の1つ目: 書くべき Status 名。
// 戻り値の2つ目: 書く必要があるなら true。
func directChatReturnState(cfg config.TrackerConfig, state string) (string, bool) {
	if !strings.EqualFold(strings.TrimSpace(state), strings.TrimSpace(cfg.DispatchState)) {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(cfg.DispatchState), strings.TrimSpace(cfg.RunningState)) {
		// **設定の検査が起動前に弾いているので、ここへは来ない。**来ても書きに行かない。
		return "", false
	}
	return cfg.RunningState, true
}

// returnFromDirectChatAsync は、direct chat から作業中の Status へ戻した run の後始末を行う
// （設計 3-83b の段4・3-83g）。
//
// **巡回のループから同期で呼んではならない。**ここは通信を最大3本以上行う
// （`UpdateStatus` は取り直しと書き込み、hold の `PostComment`、記録の `PostComment`）。
//
// **続きの指示を送る印は、書き込みが終わってから立てる**（設計 3-83b の段4）。
// **送る直前に `agent.get` で応答を書いている最中かを見る**（`busyCheckBeforeSend`。turn ループが見る）。
// 人間が話しかけた直後（応答を書いている最中）に戻すのは自然な操作で、そこへ投げると turn が混ざる。
//
// **turn 数は数え直さない**（設計 3-83j）。人間が2回切り替えるだけで上限が外れる形にはしない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 戻す run。
// issue: 取り直した issue。
func (o *Orchestrator) returnFromDirectChatAsync(ctx context.Context, rs *runState, issue tracker.Issue) {
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.writeRunningStateOnReturn(ctx, rs, issue)
		o.postDirectChatHold(ctx, issue)
		o.logger.Info("continuo の管理へ戻りました（同じ pane へ続きの指示を送ります）",
			"identifier", issue.Identifier, "状態", issue.State)
		rs.setBusyCheckBeforeSend()
		rs.setNeedsPrompt()
	}()
}

// abortTerminalForHuman は「人間が direct chat へ引き取ったので、この run を終わらせるのをやめる」を判定する
// （設計 3-83f）。
//
// **終わらせる処理は、印を取ってから終わるまでに長くかかる。**その間に人間がカードを動かすことがある。
// **`stopWorker` の門だけでは足りない。**あの門は pane を守るが、この経路はそのあとで印まで外す。
//
// **終え方は、その run の `PaneID` と、その pane で `agent.start` が済んでいるかで分ける。**
// **コードの位置では分けない**（`stopWorker` は direct chat の印があると閉じずに戻るので、
// 位置では pane の生死が決まらない）。
//
//	`PaneID` が空でなく `agent.start` が済んでいる … 終わらせる処理をやめ、印を残す（巡回が direct chat へ入れる）
//	`PaneID` が空、または `agent.start` がまだ     … 後者なら自分で開いた pane を ID で閉じ、印を外す
//	                                                 （次の巡回で 3-83c が pane を用意し直す）
//
// **どちらでも、終端の権利（`claimTerminal` で取ったもの）を `endTerminal` で返す。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 終わらせようとしていた理由（ログに出す）。
// 戻り値: やめたなら true（呼び出し元はそこで止まる）。
func (o *Orchestrator) abortTerminalForHuman(ctx context.Context, rs *runState, reason string) bool {
	if !rs.inDirectChatMode() {
		return false
	}
	// **esc で閉じた印を下ろす**（issue #347）。人間が引き取ったあとの会話では、
	// 「直前の確認の画面は continuo が閉じた」が当てはまるとは限らない。
	rs.clearEscClosedToolPrompt()
	paneID, started := rs.paneState()
	if paneID != "" && started {
		o.logger.Info("人間が引き取ったので、この run を終わらせるのをやめます（pane も印も worktree も残します）",
			"identifier", rs.issue().Identifier, "やめた理由", summaryLine(reason))
		// **止めた印が立っていたら、新しい世代を始める。**ここへ来るのは `ensureAgentComment` が段2 で
		// `stopWorker` を通し（止めた印が立つ）、段5 で新しい pane に `--resume` で立て直したあとだけである
		// （`stopWorker` も `closeDirectChatSetupPane` も `PaneID` を空にするので、それ以外の道では
		// この枝へ入らない）。**残すと、戻したときの turn ループが `currentWorker` で即座に抜け、
		// 同じ pane で続かないまま stall で打ち切られる。**
		//
		// **`SendFirstPrompt` は前の値へ戻す。**`beginAttempt` は立てるが、戻したときに送るのは
		// 継続の指示である（設計 3-83g）。**`resumed` は真にする**（同じセッションなので累計トークンを畳み込まない）。
		if rs.stoppedByContinuo() {
			sendFirst := rs.snapshot().SendFirstPrompt
			rs.beginAttempt(true)
			if !sendFirst {
				rs.clearSendFirstPrompt()
			}
		}
		rs.endTerminal()
		return true
	}
	// **pane の無い印を残してはならない**（誰も気づかない。設計 3-83j）。印を外せば、
	// 次の巡回で 3-83c が pane を用意し直す。**Status を書かず、コメントを書かない。**
	o.logger.Info("人間が引き取りましたが、この run の pane はもう Claude Code を持っていないので印を外します"+
		"（次の巡回で pane を用意し直します）",
		"identifier", rs.issue().Identifier, "やめた理由", summaryLine(reason), "pane_id", paneID)
	// **この枝は、`stopWorker` を通らずに run を手放す唯一の道である**（設計 3-85）。
	// 報告の書かせ直しの段2 で閉じた Claude Code の閉じた記録（保留）は、ここで書かないと誰も書かない。
	// **シェルを閉じられたら保留を書き、閉じ損ねたら捨てる**（`closeDirectChatSetupPane` が決める）。
	// **pane の ID が空なら、保留を書く。**段2 で閉じた Claude Code はもう動いていない。
	// `release` 自身は変えない（ctx を受け取らない）。
	if paneID != "" {
		// **continuo が開いたばかりのシェルである**（`agent.start` がまだ済んでいない）。
		o.closeDirectChatSetupPane(ctx, rs)
	} else {
		o.settleClosedRecord(ctx, rs, "", false, closedRecordWrite)
	}
	rs.endTerminal()
	o.release(rs)
	return true
}

// cardInDirectChat は、run の控えの Status（最後に取り直したカードの Status）が `direct_chat_state` かを返す
// （設計 3-83f）。
//
// **送る側（`wakeRuns` と turn ループの先頭）は、印（`inDirectChatMode`）とこれの両方で見る。**
// 印を立てるのは巡回の段1 だけなので、turn の終わりが控えを `direct_chat_state` にしてから
// 段1 が印を立てるまでの間（巡回の取り直しが失敗した・巡回の途中で turn が終わった）は、印だけでは当たらない。
// **控えは作業中へ戻した巡回で `reconcileRunning` が上書きする**ので、戻したあとの送る道は塞がない。
//
// rs: 対象の run。
// 戻り値: 控えの Status が `direct_chat_state` なら true。
func (o *Orchestrator) cardInDirectChat(rs *runState) bool {
	return config.IsDirectChatState(o.cfg.Tracker, rs.issue().State)
}

// addToCloseSet は、worktree を「agent 名を問わず閉じる worktree の集合」へ入れる（設計 3-83f）。
//
// **閉じるのは、印を持たずに Status が `active_states` へ戻った巡回だけである**（`reconcileWorktrees`）。
// それ以外の Status では、閉じずに集合に残す。
//
// itemID: project item の ID。
// path: worktree の絶対パス。
func (o *Orchestrator) addToCloseSet(itemID, path string) {
	if itemID == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closeSet[itemID] = path
}

// removeFromCloseSet は、閉じる集合から外す（設計 3-83f）。
//
// **外すのは3つの場面だけである。**閉じ終えたとき・走査に出てこなくなったとき・用意の段1 で印を付けたとき。
//
// itemID: project item の ID。
func (o *Orchestrator) removeFromCloseSet(itemID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.closeSet, itemID)
}

// inCloseSet は、閉じる集合に入っているかを返す（設計 3-83f）。
//
// **集合にあるあいだは、通常の候補のループ（`dispatchCandidates`）はその issue を飛ばす。**
// **direct chat の1パスは集合を見ない。**見ると、`Blocked` や `In Review` から入った issue
// （worktree が残り、印が無い）に pane が永久に来ない。
//
// itemID: project item の ID。
// 戻り値: 入っていれば true。
func (o *Orchestrator) inCloseSet(itemID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.closeSet[itemID]
	return ok
}

// pruneCloseSet は、走査に出てこなくなった worktree を閉じる集合から外す（設計 3-83f）。
//
// present: 走査で身元ファイルを読めた worktree の project item の ID。
func (o *Orchestrator) pruneCloseSet(present map[string]bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for id := range o.closeSet {
		if !present[id] {
			delete(o.closeSet, id)
		}
	}
}
