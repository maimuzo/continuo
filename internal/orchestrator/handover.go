package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/atomicfile"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/instance"
	"github.com/maimuzo/continuo/internal/normalize"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// このファイルは、前の担当の側の引き継ぎ（issue #369。計画の「前の担当（run があるとき）」
// 「前の担当（run の無いとき）」）を持つ。
//
// **担当continuo の欄が他の continuo の選択肢になったら、この continuo は Status を1バイトも書かない。**
// Status は新しい担当が動かす。前の担当が書くと、新しい担当が着手しようとしているカンバンを横から書き換える。
//
//	run があるとき
//	  印を付ける         巡回ごと・turn の終わりごと・再開の前に欄を見て、他の continuo の値なら印を付ける
//	  push を頼む        いちばん新しい hold が自分のもので released が無ければ、push を頼む turn を1度だけ送る
//	  手を離す           pane を閉じ、印から外し、run の無いときの道へ渡す（Status・通知・after_run は無し）
//	run の無いとき
//	  pane を閉じ、push 済みで手元に変更が無ければ worktree を片付け、released を1度だけ書く
//	  （released.json に控え、自分の新しい hold が出るまで書き直さない）

// handoffPushPrompt は、担当が移ったときにエージェントへ送る push の頼みである（計画の「前の担当」）。
//
// **この1文だけを送る。**`max_dispatch_turns` には数えない（`refundTurn`）。
const handoffPushPrompt = "担当が移りました。commit して push し、手元の判断票と続きに要ることを issue に書いて、" +
	"`CONTINUO-STATUS: working` で終えてください"

// handoffPushDecision は、印の付いた run で push を頼むか手を離すかの判定である。
type handoffPushDecision int

const (
	// handoffPushUnknown は、コメントや立場を読めず判定できなかったことを表す（次の巡回で決め直す）。
	handoffPushUnknown handoffPushDecision = iota
	// handoffPushAsk は、いちばん新しい hold が自分のもので released が無いので、push を頼むことを表す。
	handoffPushAsk
	// handoffPushLeave は、push を頼まずに手を離すことを表す（期限切れで外された・別の hold が新しい）。
	handoffPushLeave
)

// ===== 印を付ける・外す =====

// observeAssignee は、読んだ担当continuo の値で、run の引き継ぎの印を付けるか外すかを決める（issue #369）。
//
//	値が自分の選択肢                         印が付いていれば外せるかを見る（`tryUnmarkHandoff`）
//	値が他の continuo の選択肢               印を付ける
//	値が空 ＋ 自分の hold が外れている         印を付ける（いちばん新しい hold が自分のものでない・released が付いた）
//	値が空 ＋ 自分の hold が生きている / hold が無い / hold を読めない … 何もしない
//	値が continuo の選択肢ではない           何もしない（誰へ移ったのかを言えない）
//
// **値が空のときの hold は、holdStateCached の覚えで読む**（issue の更新時刻が変わらなければ読み直さない。
// issue #369 実装レビュー4周目 HIGH）。
//
// **draft issue（ノード ID が無い）では何もしない。**担当continuo もコメントも書けない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// value: 読んだ値。
// 戻り値: 見たあとで印が付いていれば true。
func (o *Orchestrator) observeAssignee(ctx context.Context, rs *runState, value tracker.AssigneeItemValue) bool {
	issue := rs.issue()
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return rs.handoffMarked()
	}
	set, owner := valueOwner(value)
	self := o.selfID()
	if set {
		// **値が空でなくなったら、値が空のときに覚えた hold の材料を捨てる**（holdStateCached）。
		o.forgetHoldViews(nodeID)
	}
	switch {
	case set && owner == self:
		rs.markHandoffChecked(o.now())
		if rs.handoffMarked() {
			o.tryUnmarkHandoff(ctx, rs)
		}
	case set && owner != "":
		rs.markHandoffChecked(o.now())
		if rs.markHandoffMoved(describeValue(value)) {
			o.logger.Info("担当continuo の欄が別の continuo の選択肢になったので、引き継ぎの印を付けます"+
				"（この run は Status を書きません）",
				"identifier", issue.Identifier, "いまの値", describeValue(value))
			o.logReleasedRecord(ctx, issue, nodeID)
		}
	case set:
		// continuo の選択肢ではない値。誰へ移ったのかを言えないので、印は動かさない。
		rs.markHandoffChecked(o.now())
	default:
		if rs.handoffMarked() {
			// **印は付いたままにする。**他の continuo が欄を空にしても、自分の選択肢へ戻るまでは自分の担当ではない。
			break
		}
		// **巡回ごとに通るので、hold の材料は覚えを使う**（holdStateCached。issue #369 実装レビュー4周目 HIGH）。
		// 覚えを使わないと、値が空の run の数だけ、巡回ごとにコメントを全件読む。
		hold, known := o.holdStateCached(ctx, issue)
		if !known {
			break
		}
		rs.markHandoffChecked(o.now())
		if o.emptyValueStateFrom(hold) == emptyValueOwn {
			// hold が無い（前の版で着手した run など）・自分の hold が生きている・まだ誰も外していない。
			break
		}
		if rs.markHandoffMoved(describeValue(value)) {
			o.logger.Info("担当continuo の欄が空で、自分の hold が外れているので、引き継ぎの印を付けます"+
				"（この run は Status を書きません）",
				"identifier", issue.Identifier)
			o.logReleasedRecord(ctx, issue, nodeID)
		}
	}
	return rs.handoffMarked()
}

// tryUnmarkHandoff は、欄が自分の選択肢へ戻った run の印を外せるかを見る（impl-brief の「印を外す」）。
//
//	自分の hold が生きている / いちばん新しい hold が自分のもので released が無い / hold が無い … 外す
//	自分の hold が期限切れで released が付いている … 新しい hold を書いてから外す（書けなければ外さない）
//	他の continuo の hold のほうが新しい … 外さない
//
// **push を頼む turn を送ったあとは外さない**（`clearHandoffMoved`）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) tryUnmarkHandoff(ctx context.Context, rs *runState) {
	issue := rs.issue()
	hold, known := o.holdStateOf(ctx, issue)
	if !known {
		return
	}
	self := o.selfID()
	switch {
	case !hold.Found || hold.OwnedLiveBy(self) || hold.LatestOwnedBy(self):
	case hold.Hold.OwnerID == self && hold.Released:
		if _, err := o.postHold(ctx, issue, issueNodeID(issue)); err != nil {
			o.logger.Warn("担当continuo の欄は自分へ戻りましたが、新しい hold を書けないので、引き継ぎの印は外しません",
				"identifier", issue.Identifier, "error", err)
			return
		}
	default:
		o.logger.Info("担当continuo の欄は自分へ戻りましたが、別の continuo の hold のほうが新しいので、引き継ぎの印は外しません",
			"identifier", issue.Identifier)
		return
	}
	if rs.clearHandoffMoved() {
		o.logger.Info("担当continuo の欄が自分の選択肢へ戻ったので、引き継ぎの印を外します", "identifier", issue.Identifier)
	}
}

// decideHandoffPush は、印の付いた run で push を頼むか手を離すかを決める（計画の「前の担当」）。
//
// **自分の hold が生きている（いちばん新しい hold が自分のもので、released が無く、期限も切れていない）ときだけ
// push を頼む**（issue #369 実装レビュー4周目）。期限が切れていれば、新しい担当は前の担当を待たずに着手する
// （handoff.Assess は生きた hold だけを待つ）ので、push を頼むと同じ branch で2者が動きうる。
// そのときは push を頼まずに手を離し（handoffPushLeave）、handOverWorktree が push していない変更があることを
// released に書く（branch・短い hash・worktree を残したこと）。
// 期限切れで外された（released が付いた）ときも、新しい担当が既に続きを始めているかもしれないので頼まない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: 判定。コメントや立場を読めなければ `handoffPushUnknown`。
func (o *Orchestrator) decideHandoffPush(ctx context.Context, rs *runState) handoffPushDecision {
	hold, known := o.holdStateOf(ctx, rs.issue())
	if !known {
		return handoffPushUnknown
	}
	if hold.OwnedLiveBy(o.selfID()) {
		return handoffPushAsk
	}
	return handoffPushLeave
}

// handoffAtTurnEnd は、turn の終わりで引き継ぎを扱う（`handleTurnEnd` の頭から呼ぶ）。
//
//	push を頼む turn の終わり … 表明を読まず、手を離す
//	印が無い                 … 欄を読み直し、他の continuo の値なら印を付ける
//	印が付いている           … 表明を読まずに、push を頼むか・手を離すか・次の巡回で決め直すかを決める
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: この run の turn ループを止めるなら true（2つ目が真のときだけ意味がある）。
// 戻り値の2つ目: ここで扱ったなら true。偽なら、いつもどおり表明を読む。
func (o *Orchestrator) handoffAtTurnEnd(ctx context.Context, rs *runState) (bool, bool) {
	if _, _, sent := rs.handoffState(); sent {
		o.logger.Info("push を頼んだ turn が終わったので、この issue から手を離します"+
			"（表明は読みません。Status を書きません。after_run も走らせません）",
			"identifier", rs.issue().Identifier)
		o.leaveForHandoff(ctx, rs)
		return true, true
	}
	issue := rs.issue()
	if issueNodeID(issue) != "" {
		// **巡回の写しは使わず、いま読み直す。**turn の終わりは巡回と別の時刻に来る。
		if value, ok := o.freshAssigneeValue(ctx, issue.ID); ok {
			o.observeAssignee(ctx, rs, value)
		}
	}
	if !rs.handoffMarked() {
		return false, false
	}
	o.logger.Info("引き継ぎの印が付いているので、この turn の表明は読みません", "identifier", issue.Identifier)
	switch o.decideHandoffPush(ctx, rs) {
	case handoffPushAsk:
		rs.setHandoffPushPending()
		return false, true
	case handoffPushLeave:
		o.leaveForHandoff(ctx, rs)
		return true, true
	default:
		// **立場やコメントを読めない。**送る印を立てて turn ループを抜け、次の巡回で決め直す。
		rs.setNeedsPrompt()
		return true, true
	}
}

// handoffBeforeTurn は、turn を送る前に引き継ぎを扱う（`turnLoop` の `max_dispatch_turns` の判定より前）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: push を頼む文面を送るなら true。
// 戻り値の2つ目: turn ループを抜けるなら true。
func (o *Orchestrator) handoffBeforeTurn(ctx context.Context, rs *runState) (bool, bool) {
	moved, pending, sent := rs.handoffState()
	if !moved {
		return false, false
	}
	if sent {
		o.leaveForHandoff(ctx, rs)
		return false, true
	}
	if !pending {
		switch o.decideHandoffPush(ctx, rs) {
		case handoffPushAsk:
			rs.setHandoffPushPending()
		case handoffPushLeave:
			o.leaveForHandoff(ctx, rs)
			return false, true
		default:
			rs.setNeedsPrompt()
			return false, true
		}
	}
	if !rs.takeHandoffPushPending() {
		return false, true
	}
	return true, false
}

// observeRunAssignees は、巡回ごとに走っている run の欄を見て、印を付け・外し、印の付いた run を進める
// （計画の「巡回ごと（既定30秒）」）。**この巡回の写しを使う**（読み直さない）。
//
//	枠待ち                      … 手を離す（Claude Code は push できない）
//	turn が動いている           … 何もしない（turn の終わりで扱う）
//	行き先待ち・バックオフ・push を頼み終えた … 手を離す
//	turn が動いていない         … push を頼むなら送る印を立て、手を離すなら手を離す
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) observeRunAssignees(ctx context.Context) {
	quotaSnap := o.quotaSnapshot()
	for _, rs := range o.snapshotRuns() {
		if rs.isFinished() || rs.isTerminating() || rs.isPreparing() || rs.inDirectChatMode() {
			continue
		}
		snap := rs.snapshot()
		value, ok := o.assigneeValueInSnapshot(snap.IssueID)
		if !ok {
			continue
		}
		if !o.observeAssignee(ctx, rs, value) {
			continue
		}
		_, _, sent := rs.handoffState()
		switch {
		case o.isQuotaWaitingWith(quotaSnap, rs):
			// **枠待ちの Claude Code は push できない。**turn ループが枠の明けを待っていても手を離す
			// （`stopWorker` が待ちを打ち切る）。
			o.leaveForHandoffAsync(ctx, rs)
			continue
		case rs.turnLoopActive() || rs.awaitingTurnEnd():
			// turn が動いている（か、その終わりを待つ印が立っている）。終わりで扱う。
			continue
		case sent || snap.AwaitDestination || !snap.BackoffUntil.IsZero():
			o.leaveForHandoffAsync(ctx, rs)
			continue
		}
		switch o.decideHandoffPush(ctx, rs) {
		case handoffPushAsk:
			rs.setHandoffPushPending()
			rs.setNeedsPrompt()
		case handoffPushLeave:
			o.leaveForHandoffAsync(ctx, rs)
		}
	}
}

// ===== 手を離す =====

// leaveForHandoff は、印の付いた run から手を離す（turn ループから呼ぶ。終わらせる標識を待って取る）。
func (o *Orchestrator) leaveForHandoff(ctx context.Context, rs *runState) {
	rs.leaveDirectChatMode()
	if !rs.claimTerminal(ctx) {
		return
	}
	o.leaveForHandoffClaimed(ctx, rs)
}

// leaveForHandoffAsync は、印の付いた run から手を離す（巡回から呼ぶ。標識だけ同期で取り、別の goroutine で回す）。
func (o *Orchestrator) leaveForHandoffAsync(ctx context.Context, rs *runState) {
	if rs.beginTerminal() != terminalClaimed {
		return
	}
	rs.takeNeedsPrompt()
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.leaveForHandoffClaimed(ctx, rs)
	}()
}

// leaveForHandoffClaimed は、終わらせる標識を確保済みの run から手を離す（計画の「止める順」）。
//
//	direct chat を抜けさせる → pane を閉じる（閉じた記録は書かない）→ 印から外す → run の無いときの道
//
// **書かないもの。**Status・引き渡しの通知・エージェントへのコメントの催促（`ensureAgentComment`）・
// `workspace_hooks.after_run`・Status で決める片付け・リトライ（`addRetry`）。
// 担当は別の continuo へ移っており、この continuo が書くと新しい担当の作業と食い違う。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) leaveForHandoffClaimed(ctx context.Context, rs *runState) {
	rs.leaveDirectChatMode()
	snap := rs.snapshot()
	issue := rs.issue()
	o.logger.Warn("担当が移ったので、この issue から手を離します"+
		"（担当continuo は別の continuo です。Status を書きません。after_run も走らせません。pane を閉じます）",
		"identifier", issue.Identifier, "いまの値", rs.handoffMovedValue())
	cleanupCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx), time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
	defer cancel()
	o.stopWorker(cleanupCtx, rs, closedRecordSkip)
	o.release(rs)
	// **身元ファイルを読めなくても、worktree のパスが分からなくても、released は書く**（issue #369 実装レビュー4周目）。
	// 巡回の run の無い worktree の道は身元ファイルを読めない worktree を飛ばすので、ここで書かないと誰も書かず、
	// 新しい担当は hold の期限まで待たされる。handOverWorktree は身元無しでも item の ID と issue から書ける。
	var identity *workspace.Identity
	if snap.WorktreePath != "" {
		id, err := o.ws.ReadIdentity(snap.WorktreePath)
		if err != nil {
			o.logger.Warn("worktree の身元ファイルを読めないので、身元ファイル無しで released を書きます"+
				"（branch の名前は設定から組み立てます）",
				"identifier", issue.Identifier, "path", snap.WorktreePath, "error", err)
		} else {
			identity = id
		}
	}
	// **片付けと書き込みは時間がかかりうるので、pane を閉じる期限とは別に切る。**
	handCtx, cancelHand := context.WithTimeout(context.WithoutCancel(ctx), handOverBudget)
	defer cancelHand()
	o.handOverWorktree(handCtx, handOverTarget{
		Issue:        issue,
		WorktreePath: snap.WorktreePath,
		Identity:     identity,
		PaneClosed:   true,
	})
}

// divertForHandoff は、終わらせる標識を確保済みの run に引き継ぎの印が付いていれば、手を離す道へ曲げる
// （Status を書く本体の頭から呼ぶ。issue #369）。
//
// 戻り値: 曲げたなら true（呼び出し側はそのまま戻る）。
func (o *Orchestrator) divertForHandoff(ctx context.Context, rs *runState) bool {
	if !rs.handoffMarked() {
		return false
	}
	o.leaveForHandoffClaimed(ctx, rs)
	return true
}

// handOverBudget は、手を離したあとの片付けと released の書き込みに使う時間の上限である。
const handOverBudget = 2 * time.Minute

// ===== run の無いときの道 =====

// handOverTarget は、run の無いときの道で手を離す worktree である。
type handOverTarget struct {
	// Issue は取り直した issue である（ノード ID・URL を使う）。
	Issue tracker.Issue
	// WorktreePath は worktree の絶対パスである。
	WorktreePath string
	// Identity は worktree の身元ファイルである。
	Identity *workspace.Identity
	// PaneClosed は、pane を既に閉じたかである（run から手を離した道では真）。
	PaneClosed bool
	// DirectChat は、direct chat のあいだに担当が移った道かである（push したかは確かめない）。
	DirectChat bool
}

// handOverWorktree は、run の無い worktree から手を離し、released を1度だけ書く（計画の「run の無いとき」）。
//
//  1. released.json に「手を離した」の控え（handed_over）があれば何もしない（自分の新しい hold が出るまで書き直さない）。
//     **「自分から手放した」の控え（released）では止まらない**（issue #369 実装レビュー3周目 HIGH）。手放した道は
//     worktree に触っていないので、あとで人間が別の continuo を選んだら、ここが pane を閉じ worktree を扱う
//  2. pane を閉じる（閉じ損ねたら次の巡回でやり直す）
//  3. 先端の短い hash を取る
//  4. push 済みで手元に変更が無ければ worktree を片付ける（設定の require_* は見ず、`Inspect` で確かめる）
//  5. released を書く（push していない変更が残れば、branch・hash・worktree を残したこと・abandon の案内）
//  6. released.json に「手を離した」と控え、branch の控えと own-items.json から外す
//
// **Status は書かない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// t: 手を離す worktree。
// 戻り値: やり終えた（か、やることが無い）なら true。偽なら次の巡回でやり直す。
func (o *Orchestrator) handOverWorktree(ctx context.Context, t handOverTarget) bool {
	itemID := t.Issue.ID
	if itemID == "" && t.Identity != nil {
		itemID = t.Identity.ProjectItemID
	}
	if itemID == "" || o.handedOverWritten(itemID) {
		return true
	}
	if !o.beginHandOver(itemID) {
		// 別の goroutine が同じ item を手放している最中である。
		return false
	}
	defer o.endHandOver(itemID)
	if o.handedOverWritten(itemID) {
		return true
	}
	nodeID := issueNodeID(t.Issue)
	if nodeID == "" {
		o.logger.Info("draft issue なので released は書きません", "identifier", t.Issue.Identifier)
		return true
	}
	identity := t.Identity
	if identity == nil {
		identity = &workspace.Identity{ProjectItemID: itemID, IssueIdentifier: t.Issue.Identifier}
	}
	if !t.PaneClosed && !t.DirectChat {
		if allClosed, _ := o.closeOrphanPane(ctx, t.WorktreePath, identity, false); !allClosed {
			return false
		}
	}
	branch := identity.Branch
	if branch == "" {
		branch = o.branchNameFor(t.Issue)
	}
	r := handoff.Released{
		OwnerID:  o.selfID(),
		Owner:    o.selfDisplayName(),
		From:     o.selfID(),
		Branch:   branch,
		At:       o.now(),
		Reason:   handoff.ReleaseReasonHandedOver,
		Head:     worktreeHead(ctx, t.WorktreePath),
		IssueURL: issueURL(t.Issue),
	}
	if r.IssueURL == "" {
		r.IssueURL = identity.IssueURL
	}
	// **欄が空のまま手を離すとき（別の continuo の hold が新しい）は、本文の1行目を変える。**
	// 「別の continuo の選択肢になっています」と書くと、欄を見た人が食い違いに迷う。
	// **値が continuo の選択肢でないときも、そう書く**（issue #369 実装レビュー3周目）。direct chat の道は4周目から
	// 選択肢でない値では手を離さないので、ここへ来るのは、他の continuo の選択肢で手を離すと決めたあと、
	// released を書くまでに人間が選択肢でない値へ書き換えたときだけである。
	if v, ok := o.assigneeValueOf(ctx, itemID); ok {
		if set, owner := valueOwner(v); !set {
			r.EmptyValue = true
		} else if owner == "" {
			r.NotContinuoValue = true
		}
	}
	// branch の控えから外すときに使う clone のパスは、worktree を消す前に引く。
	clonePath := ""
	if owner, repo, ok := identityOwnerRepo(identity); ok {
		if p, err := o.ws.TrustedClonePath(owner, repo); err == nil {
			clonePath = p
		}
	}
	switch {
	case t.DirectChat:
		r.Reason = handoff.ReleaseReasonHandedOverDirectChat
		r.Pushed = handoff.PushedNotChecked
		r.Worktree = handoff.WorktreeKept
	case t.WorktreePath == "":
		// **worktree のパスが分からない run から手を離した**（issue #369 実装レビュー4周目）。worktree には触らず、
		// push したかも確かめずに、そう書いた released を書く（`worktree` の欄は空のまま）。
		r.Pushed = handoff.PushedUnknown
	case !o.settleWorktree(ctx, t, identity, &r):
		return false
	}
	if err := o.postOwnMarkedComment(ctx, nodeID, handoff.FormatReleased(r)); err != nil {
		o.logger.Warn("担当を手放したことを issue へ書けませんでした（次の巡回でやり直します）",
			"identifier", t.Issue.Identifier, "error", err)
		return false
	}
	holdURL := ""
	if hold, ok := o.holdStateOf(ctx, t.Issue); ok {
		holdURL = hold.HoldURL
	}
	o.noteReleasedWritten(itemID, holdURL, releasedKindHandedOver)
	if err := o.ws.ForgetBranch(clonePath, branch); err != nil {
		o.logger.Warn("branch の控えから外せませんでした", "identifier", t.Issue.Identifier, "branch", branch, "error", err)
	}
	o.forgetOwnItem(itemID)
	o.logger.Info("担当が別の continuo へ移ったので、released を書いて手を離しました",
		"identifier", t.Issue.Identifier, "branch", branch, "head", r.Head,
		"pushed", r.Pushed, "worktree", r.Worktree)
	return true
}

// settleWorktree は、push 済みで手元に変更が無ければ worktree を片付け、結果を released へ写す。
//
// 戻り値: 次へ進んでよいなら true。偽なら（clone を押さえられている）次の巡回でやり直す。
func (o *Orchestrator) settleWorktree(
	ctx context.Context, t handOverTarget, identity *workspace.Identity, r *handoff.Released,
) bool {
	base := normalize.SafeName(identity.Base)
	lo, err := o.ws.Inspect(ctx, workspace.CleanupRequest{WorktreePath: t.WorktreePath, Base: base})
	switch {
	case err != nil:
		r.Pushed = handoff.PushedUnknown
		r.Worktree = handoff.WorktreeKept
		r.KeptReason = err.Error()
		return true
	case lo.HasLoss():
		r.Pushed = handoff.PushedNo
		if len(lo.Undetermined) > 0 || lo.UnpushedUnknown || lo.DirtyFilesUnknown {
			r.Pushed = handoff.PushedUnknown
		}
		r.Worktree = handoff.WorktreeKept
		r.KeptReason = joinReasons(append(append([]string{}, lo.Reasons...), lo.Undetermined...))
		return true
	}
	r.Pushed = handoff.PushedYes
	res, err := o.ws.Cleanup(ctx, workspace.CleanupRequest{WorktreePath: t.WorktreePath, Base: base, NoWait: true})
	switch {
	case errors.Is(err, workspace.ErrCloneBusy):
		o.logger.Info("リポジトリ本体で statusline取得の workspace が開いているので、手を離す片付けを次の巡回に回します",
			"identifier", t.Issue.Identifier, "path", t.WorktreePath)
		return false
	case err != nil:
		r.Worktree = handoff.WorktreeKept
		r.KeptReason = err.Error()
	case res.Removed:
		r.Worktree = handoff.WorktreeRemoved
		o.forgetUncleanable(t.WorktreePath)
	default:
		r.Worktree = handoff.WorktreeKept
		r.KeptReason = joinReasons(res.Reasons)
	}
	return true
}

// joinReasons は、人間が読む理由の並びを1行にまとめる（空なら "-"）。
func joinReasons(reasons []string) string {
	out := make([]string, 0, len(reasons))
	for _, r := range reasons {
		if s := strings.TrimSpace(r); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, " / ")
}

// worktreeHead は worktree の先端の短い hash を返す。取れなければ空文字。
func worktreeHead(ctx context.Context, path string) string {
	if path == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "git", "-C", path, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// handOverIdleWorktree は、run の無い worktree の担当continuo を見て、他の continuo の担当なら手を離す
// （`reconcileWorktrees` から呼ぶ）。
//
//	値が他の continuo の選択肢                        手を離す
//	値が空 ＋ 自分の hold が外れている（emptyValueStateOf が「取られた」） 手を離す
//	値が空 ＋ 自分から手放した（emptyValueStateOf が「自分から手放した」） 何もしないが true（worktree にも触らない）
//	値が空 ＋ 取られた ＋ 自分から手放した控え（released）がある ＋ いちばん新しい hold が他の continuo の生きた hold でない
//	                                                                    何もしないが true（自分から手放したあとの他の continuo の
//	                                                                    出入りを「取られた」と書かない。issue #369 実装レビュー4周目）
//	それ以外（自分の値・continuo の選択肢でない値・空で自分の hold・読めない） 何もしない
//
// **自分から手放した issue（着手の取りやめ・1週間の手放し・取り下げ）には、値が空のあいだは2通目の released を書かない**
// （issue #369 実装レビュー2周目）。手放した道が released を書き終えていて、worktree を残すと決めている。
// 「欄が空になり別の continuo が取りました」と書くと事実と違い、残すと言った worktree を消しうる。
// **ただし、あとで値が他の continuo の選択肢になったら、手を離す**（issue #369 実装レビュー3周目 HIGH）。
// 自分から手放した控え（released）は handOverWorktree を止めないので、pane を閉じ、push 済みなら片付け、
// worktree の扱いを書いた released を1度書く。放っておくと、同じ PC の新しい担当は branch が出ていて着手できない。
//
// **値が空の道も入れる。**run から手を離したあとで released を書き損ねたとき（handover.go の
// 「次の巡回でやり直します」）、値が空のままだと、ここが拾わなければ誰もやり直さない。
//
// ctx: 呼び出しに適用するコンテキスト。
// path: worktree の絶対パス。
// identity: 身元ファイル。
// issue: 取り直した issue。
// value: 担当continuo の値。
// 戻り値: 他の continuo の担当なので、この巡回ではこの worktree にほかの扱い（Status で決める片付けなど）を
// しないなら true。
func (o *Orchestrator) handOverIdleWorktree(
	ctx context.Context, path string, identity *workspace.Identity, issue tracker.Issue, value tracker.AssigneeItemValue,
) bool {
	set, owner := valueOwner(value)
	if set {
		// **値が空でなくなったら、値が空のときに覚えた hold の材料を捨てる**（holdStateCached）。
		o.forgetHoldViews(issueNodeID(issue))
	}
	switch {
	case set && owner != "" && owner != o.selfID():
	case !set:
		if issueNodeID(issue) == "" {
			return false
		}
		if o.handedOverWritten(issue.ID) {
			// 既に手を離して released を書いた。コメントを読み直さない（巡回ごとの読み取りを増やさない）。
			// **自分から手放した控え（released）はここで止めない**（handOverWorktree と同じ分け方）。
			// 値が空のあいだは下の emptyValueStateFrom が「自分から手放した」と読んで何もしない。
			return true
		}
		// **巡回ごとに通るので、hold の材料は覚えを使う**（holdStateCached。issue #369 実装レビュー4周目 HIGH）。
		hold, known := o.holdStateCached(ctx, issue)
		if !known {
			return false
		}
		switch o.emptyValueStateFrom(hold) {
		case emptyValueOwn:
			return false
		case emptyValueReleasedBySelf:
			// 自分から手放した。released は書き終えている。Status で決める片付けもしない（releasedWritten と同じ扱い）。
			return true
		}
		// **自分から手放した控え（released）があるときは、いちばん新しい hold が他の continuo の生きた hold のときだけ
		// 手を離す**（issue #369 実装レビュー4周目）。自分が手放したあと、別の continuo が hold を書いて、その continuo も
		// 自分で手放した（値は空）なら、自分の hold は他の continuo に取られたのではない。そこで「欄が空になり、
		// 別の continuo が担当を取りました」の released を書くと事実と違う。worktree にも触らない。
		if o.releasedBySelfWritten(issue.ID) && !(hold.Live && hold.Hold.OwnerID != o.selfID()) {
			return true
		}
	default:
		return false
	}
	o.handOverWorktree(ctx, handOverTarget{Issue: issue, WorktreePath: path, Identity: identity})
	return true
}

// orphanAssigneeValues は、run の無い worktree の item の担当continuo の値を集める。
// **この巡回の写しにあればそれを使い、無いものだけをまとめて読む**（`FetchAssigneeValuesByItemIDs`）。
//
// 戻り値の1つ目: item の ID → 値。
// 戻り値の2つ目: 読めたなら true。
func (o *Orchestrator) orphanAssigneeValues(ctx context.Context, ids []string) (map[string]tracker.AssigneeItemValue, bool) {
	out := make(map[string]tracker.AssigneeItemValue, len(ids))
	var missing []string
	for _, id := range ids {
		if v, ok := o.assigneeValueInSnapshot(id); ok {
			out[id] = v
			continue
		}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return out, true
	}
	values, err := o.fetchValuesChunked(ctx, uniqueStrings(missing))
	if err != nil {
		o.logger.Warn("run の無い worktree の担当continuo を読めないので、この巡回では扱いません", "error", err)
		return nil, false
	}
	for _, v := range values {
		out[v.ItemID] = v
	}
	return out, true
}

// foreignOwnedNow は、その issue の担当continuo がいま他の continuo の選択肢かを読み直す（復元から呼ぶ）。
//
// **読めないときは偽を返す**（いまの振る舞いを変えない）。
func (o *Orchestrator) foreignOwnedNow(ctx context.Context, issue tracker.Issue) bool {
	_, foreign := o.foreignValueNow(ctx, issue)
	return foreign
}

// foreignValueNow は foreignOwnedNow と同じ判定で、他の continuo の選択肢だったときの値も返す。
//
// 戻り値の1つ目: 読み直した値（2つ目が偽なら空）。
// 戻り値の2つ目: 他の continuo の選択肢なら true。**読めないときは偽**（止めない側）。
func (o *Orchestrator) foreignValueNow(ctx context.Context, issue tracker.Issue) (tracker.AssigneeItemValue, bool) {
	if issueNodeID(issue) == "" {
		return tracker.AssigneeItemValue{}, false
	}
	value, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return tracker.AssigneeItemValue{}, false
	}
	set, owner := valueOwner(value)
	if set && owner != "" && owner != o.selfID() {
		return value, true
	}
	return tracker.AssigneeItemValue{}, false
}

// divertIfHandedOff は、終わらせる標識を確保済みの run で、Status・通知を書く直前と after_run の直前に、
// 担当が他の continuo へ移っていないかを見る（issue #369 実装レビュー2周目）。
//
// **入口の divertForHandoff だけでは足りない。**終わり処理はバックグラウンド処理の待ち・`ensureAgentComment`・
// `after_run` で長く待つ。そのあいだに欄が他の continuo の選択肢へ書き換えられても、巡回の
// observeRunAssignees は終わらせている run を飛ばすので、印が付かない。印の無いまま Status を書くと、
// 新しい担当の issue を横から書き換え、after_run の `git push` は新しい担当の branch と食い違う。
//
//	印が付いている                 divertForHandoff と同じ（手を離す道へ入る）
//	欄を読み直すと他の continuo の選択肢  印を付けて、手を離す道へ入る（Status を書かず、after_run を走らせず、released）
//	それ以外・読めない             何もしない（止めない側。foreignOwnedNow と同じ倒し方）
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: 手を離す道へ入ったなら true（呼び出し側はそのまま戻る）。
func (o *Orchestrator) divertIfHandedOff(ctx context.Context, rs *runState) bool {
	if o.divertForHandoff(ctx, rs) {
		return true
	}
	issue := rs.issue()
	value, foreign := o.foreignValueNow(ctx, issue)
	if !foreign {
		return false
	}
	if rs.markHandoffMoved(describeValue(value)) {
		o.logger.Info("終わらせている途中で担当continuo が別の continuo の選択肢になったので、引き継ぎの印を付けます"+
			"（この run は Status を書きません）",
			"identifier", issue.Identifier, "いまの値", describeValue(value))
	}
	o.leaveForHandoffClaimed(ctx, rs)
	return true
}

// postDirectChatHandedOver は、direct chat の手を離す経路（設計 3-83h）のあとで、released を1度だけ書く
// （push したかは確かめない。人間が操作中だった）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// worktreePath: worktree の絶対パス。
func (o *Orchestrator) postDirectChatHandedOver(ctx context.Context, issue tracker.Issue, worktreePath string) {
	var identity *workspace.Identity
	if worktreePath != "" {
		if id, err := o.ws.ReadIdentity(worktreePath); err == nil {
			identity = id
		}
	}
	o.handOverWorktree(ctx, handOverTarget{
		Issue: issue, WorktreePath: worktreePath, Identity: identity, PaneClosed: true, DirectChat: true,
	})
}

// ===== released.json =====

// releasedEntry は released.json の1件である。
//
// **2つの使い方がある。**`Pending` が偽なら「released を書いた」の控え（どの道で書いたかは `Kind`）、
// 真なら「欄を空にしたのに released を書けなかったので、書き直しを待っている」の控えである
// （releaseOwnValue・releaseStrayHold。issue #369 実装レビュー1周目 HIGH）。
// **書き直し待ちは再起動でも残す。**残さないと、自分の生きた hold が期限まで残り、
// 自分は空の値＋自分の hold で再着手し、他の continuo は idle_timeout のあいだ待たされる。
type releasedEntry struct {
	// At は released を書いた時刻（書き直し待ちなら、書けなかった時刻）である。
	At time.Time `json:"at"`
	// HoldURL は、書いたときのいちばん新しい hold のコメントの URL である（読めなければ空）。
	// **記録のためだけにある。**書き直しを止める控えの消去は postHold（clearReleasedWritten）が行い、
	// この値は判定に使わない。
	HoldURL string `json:"hold_url,omitempty"`
	// Pending は、released の書き直しを待っているかである。
	Pending bool `json:"pending,omitempty"`
	// Kind は、書いた released がどの道のものかである（`Pending` が偽のときだけ意味を持つ。issue #369 実装レビュー3周目）。
	//
	//	releasedKindHandedOver  handOverWorktree が書いた（pane・worktree の扱いまで済ませた）
	//	releasedKindReleased    自分から手放した道が書いた（releaseOwnValue・releaseStrayHold・書き直し）。worktree には触っていない
	//
	// **空は handed_over と読む。**この欄を持たない前の版の控えは、handOverWorktree だけが書いていた
	// （2周目より前）か、自分から手放した道の控えを区別していなかった。後者を handed_over と読むと、
	// あとで別の continuo が選ばれても手を離さないが、それは前の版と同じ振る舞いで、新しく壊れるものは無い。
	Kind string `json:"kind,omitempty"`
	// NodeID は、書き直す先の issue のノード ID である（書き直し待ちのときだけ）。
	NodeID string `json:"node_id,omitempty"`
	// Identifier は、ログに出す issue の識別子である（書き直し待ちのときだけ）。
	Identifier string `json:"identifier,omitempty"`
	// Branch は、書き直す released の branch である（書き直し待ちのときだけ）。
	Branch string `json:"branch,omitempty"`
	// Reason は、書き直す released の理由である（書き直し待ちのときだけ。`handoff.ReleaseReason…`）。
	Reason string `json:"reason,omitempty"`
}

// releasedFile は released.json の中身である。
type releasedFile struct {
	// Items は item の ID → 控えである。
	Items map[string]releasedEntry `json:"items"`
}

// releasedPath は released.json の絶対パスを返す。置き場所が分からなければ空文字（控えを持つだけで書かない）。
func (o *Orchestrator) releasedPath() string {
	if o.inst != nil {
		return o.inst.Paths().ReleasedPath()
	}
	if o.stateDir != "" {
		return filepath.Join(o.stateDir, instance.ReleasedFileName)
	}
	return ""
}

// loadReleasedLocked は released.json を1度だけ読む。**呼ぶ側が assignees.mu を持っていること。**
func (o *Orchestrator) loadReleasedLocked() {
	if o.assignees.releasedLoaded {
		return
	}
	o.assignees.releasedLoaded = true
	if o.assignees.released == nil {
		o.assignees.released = map[string]releasedEntry{}
	}
	path := o.releasedPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			o.logger.Warn("released.json を読めないので、空の控えから始めます", "path", path, "error", err)
		}
		return
	}
	var f releasedFile
	if err := json.Unmarshal(data, &f); err != nil {
		o.logger.Warn("released.json を解釈できないので、空の控えから始めます", "path", path, "error", err)
		return
	}
	for id, e := range f.Items {
		if strings.TrimSpace(id) != "" {
			o.assignees.released[id] = e
		}
	}
}

// saveReleasedLocked は控えを released.json へ書く（一時ファイルへ書いてから差し替える）。
// **呼ぶ側が assignees.mu を持っていること。**
func (o *Orchestrator) saveReleasedLocked() {
	path := o.releasedPath()
	if path == "" {
		return
	}
	data, err := json.MarshalIndent(releasedFile{Items: o.assignees.released}, "", "  ")
	if err != nil {
		return
	}
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		o.logger.Warn("released.json を書けませんでした", "path", path, "error", err)
	}
}

// released.json の控えの種類（releasedEntry.Kind）である。
const (
	// releasedKindHandedOver は、handOverWorktree が手を離して released を書いた控えである。
	releasedKindHandedOver = "handed_over"
	// releasedKindReleased は、自分から手放した道（worktree に触らない）が released を書いた控えである。
	releasedKindReleased = "released"
)

// handedOver は、その控えが「handOverWorktree が手を離した」ものかを返す（空の Kind は前の版の控えとして handed_over と読む）。
func (e releasedEntry) handedOver() bool {
	return !e.Pending && (e.Kind == "" || e.Kind == releasedKindHandedOver)
}

// releasedWritten は、その item へ released を書いた控えがあるかを返す（書き直し待ちは数えない。種類は問わない）。
func (o *Orchestrator) releasedWritten(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	e, ok := o.assignees.released[itemID]
	return ok && !e.Pending
}

// handedOverWritten は、その item で handOverWorktree が手を離して released を書いた控えがあるかを返す
// （issue #369 実装レビュー3周目 HIGH）。**自分から手放した控え（releasedKindReleased）は数えない。**
func (o *Orchestrator) handedOverWritten(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	e, ok := o.assignees.released[itemID]
	return ok && e.handedOver()
}

// releasedBySelfWritten は、その item で自分から手放した道（releaseOwnValue・releaseStrayHold・書き直し）が
// released を書いた控え（releasedKindReleased）があるかを返す（issue #369 実装レビュー4周目）。
func (o *Orchestrator) releasedBySelfWritten(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	e, ok := o.assignees.released[itemID]
	return ok && !e.Pending && e.Kind == releasedKindReleased
}

// notePendingReleased は、欄を空にしたのに released を書けなかった item を「書き直し待ち」に控える
// （released.json にも書く）。
//
// **控えているあいだ、その issue には着手しない**（handoffGate）。自分の生きた hold が残っていても、
// 自分はもう手放している。巡回ごとに retryPendingReleased が書き直す。
// **既に「書いた」の控えがあるときは上書きしない**（書いた released は issue に在る）。
func (o *Orchestrator) notePendingReleased(issue tracker.Issue, nodeID, branch, reason string) {
	if issue.ID == "" || nodeID == "" {
		return
	}
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	if e, ok := o.assignees.released[issue.ID]; ok && !e.Pending {
		return
	}
	o.assignees.released[issue.ID] = releasedEntry{
		At: o.now().UTC(), Pending: true,
		NodeID: nodeID, Identifier: issue.Identifier, Branch: branch, Reason: reason,
	}
	o.saveReleasedLocked()
}

// releasePending は、その item が released の書き直し待ちかを返す。
func (o *Orchestrator) releasePending(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	e, ok := o.assignees.released[itemID]
	return ok && e.Pending
}

// retryPendingReleased は、書き直し待ちの released を書き直す（巡回ごと）。
//
// **書けたら、書き直し待ちを「書いた」の控えへ置き換える。**書けなければ控えたまま次の巡回でやり直す。
// 控えの間に自分の新しい hold を書いたら（postHold → clearReleasedWritten）、控えは消えている。
// その released は古い hold を手放す知らせなので、新しい hold のあとに書いてはならない。
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) retryPendingReleased(ctx context.Context) {
	type pending struct {
		itemID string
		entry  releasedEntry
	}
	o.assignees.mu.Lock()
	o.loadReleasedLocked()
	var list []pending
	for id, e := range o.assignees.released {
		if e.Pending {
			list = append(list, pending{itemID: id, entry: e})
		}
	}
	o.assignees.mu.Unlock()
	for _, p := range list {
		// **投稿の直前に、錠の中で控えを読み直す。**一覧を取ってからここまでに自分の新しい hold を書いていれば
		// （postHoldWith → clearReleasedWritten）、控えは消えている。その released は古い hold を手放す知らせなので、
		// 新しい hold のあとに書くと、新しい hold まで手放したと読まれる（issue #369 実装レビュー2周目）。
		if !o.releasePending(p.itemID) {
			continue
		}
		if err := o.postReleased(ctx, p.entry.NodeID, o.selfID(), p.entry.Branch, p.entry.Reason); err != nil {
			o.logger.Warn("担当continuo の値を空にしたあとの released を、まだ書けません"+
				"（書けるまで、この issue には着手しません。他の continuo は idle_timeout のあいだ待ちます。次の巡回でやり直します）",
				"identifier", p.entry.Identifier, "error", err)
			continue
		}
		// **書き直し待ちを「書いた」の控えへ置き換える**（releaseOwnValue と同じ。消すだけにすると、次の巡回で
		// run の無い worktree の道が自分の released を「取られた」と読み、2通目を書く）。
		o.assignees.mu.Lock()
		if e, ok := o.assignees.released[p.itemID]; ok && e.Pending {
			o.assignees.released[p.itemID] = releasedEntry{At: o.now().UTC(), Kind: releasedKindReleased}
			o.saveReleasedLocked()
		}
		o.assignees.mu.Unlock()
		o.logger.Info("書けていなかった released を書き直しました", "identifier", p.entry.Identifier)
	}
}

// noteReleasedWritten は、その item へ released を書いたことを控える。
//
// kind: どの道で書いたか（releasedKindHandedOver か releasedKindReleased）。
func (o *Orchestrator) noteReleasedWritten(itemID, holdURL, kind string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	o.assignees.released[itemID] = releasedEntry{At: o.now().UTC(), HoldURL: holdURL, Kind: kind}
	o.saveReleasedLocked()
}

// clearReleasedWritten は、その item の控えを消す（自分の新しい hold を書いたとき）。
func (o *Orchestrator) clearReleasedWritten(itemID string) {
	if itemID == "" {
		return
	}
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	o.loadReleasedLocked()
	if _, ok := o.assignees.released[itemID]; !ok {
		return
	}
	delete(o.assignees.released, itemID)
	o.saveReleasedLocked()
}

// beginHandOver は、その item を手放す処理を始める（同じ item を2本で手放さない）。
func (o *Orchestrator) beginHandOver(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.handingOver == nil {
		o.assignees.handingOver = map[string]bool{}
	}
	if o.assignees.handingOver[itemID] {
		return false
	}
	o.assignees.handingOver[itemID] = true
	return true
}

// endHandOver は、その item を手放す処理を終える。
func (o *Orchestrator) endHandOver(itemID string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	delete(o.assignees.handingOver, itemID)
}
