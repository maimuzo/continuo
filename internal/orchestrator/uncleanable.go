package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// 片付けられない worktree を、人間の目に入る Status へ動かす（設計 3-9 の手順2c。issue #359）。
//
// **知らせるのも動かすのも巡回（`reconcileWorktrees`）だけである。**run の終わり・復元・起動時の掃除で
// 残った worktree も、次の巡回が同じように拾う。
// **同じ worktree が3回続けて片付かなかったときに動かす。**一時的な失敗と直らない失敗は、
// エラーの種類では分けられない。続いたかどうかで分ける。

const (
	// uncleanableThreshold は、知らせて動かすまでに続けて片付かない回数である。
	uncleanableThreshold = 3
	// uncleanableRetryEvery は、Status を書けなかったあと、次に試みるまでの回数である。
	uncleanableRetryEvery = 10
	// uncleanablePerPoll は、1回の巡回で知らせる・書き込む worktree の数の上限である。
	// **巡回を止めすぎないため**（版を上げた直後は、残っている worktree が一度に並ぶ）。
	uncleanablePerPoll = 3
	// uncleanableExamineTimeout は、知らせる前の調べの期限である。
	uncleanableExamineTimeout = 5 * time.Second
	// uncleanableBodyLimit は、知らせる本文の文字数の上限である（GitHub の上限より十分小さい）。
	uncleanableBodyLimit = 20000
	// uncleanableReasonLimit は、知らせる理由の件数の上限である。
	// 片付けの理由は10件と「ほか何件」の1件なので、11件まで通す。
	uncleanableReasonLimit = 11
)

// cleanupStreak は、1つの worktree が巡回で続けて片付かなかった記録である。
type cleanupStreak struct {
	// count は続けて片付かなかった回数である。
	count int
	// notified は、この続きの中で、動かす側のコメントを試みたかどうかである。
	notified bool
	// nextMoveAt は、Status を次に試みてよい count である（0 ならまだ試みていない）。
	nextMoveAt int
}

// cleanupError は、片付けのエラーの控えである。
type cleanupError struct {
	// err はエラーである。
	err error
	// started は、消し始めてから落ちたかどうかである。
	started bool
}

// transientCleanupError は、worktree の状態ではないエラー（数えも控えもしないもの）かを返す。
func transientCleanupError(err error) bool {
	return errors.Is(err, workspace.ErrCloneBusy) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// noteCleanupError は片付けのエラーを控える。
//
// **消し始めてから落ちたエラーは、その最初の1件を残す。**あとの巡回は「git が答えない」としか言えず、
// 直接の原因が失われる。**消す前のエラーは、最新の1件で上書きする。**
//
// path: worktree の絶対パス。
// err: エラー。
func (o *Orchestrator) noteCleanupError(path string, err error) {
	if transientCleanupError(err) {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if old, ok := o.cleanupErrors[path]; ok && old.started {
		return
	}
	o.cleanupErrors[path] = cleanupError{err: err, started: errors.Is(err, workspace.ErrRemoveFailed)}
}

// dropStaleCleanupError は、git が答える見送りに変わった worktree の、消す前のエラーを捨てる。
func (o *Orchestrator) dropStaleCleanupError(path string, kinds []workspace.DeferKind) {
	for _, k := range kinds {
		if k == workspace.DeferGitUnavailable {
			return
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if old, ok := o.cleanupErrors[path]; ok && !old.started {
		delete(o.cleanupErrors, path)
	}
}

// forgetUncleanable は、その worktree の記録を全部捨てる（片付いた・着手した・Status を動かした）。
func (o *Orchestrator) forgetUncleanable(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.cleanupStreaks, path)
	delete(o.cleanupErrors, path)
}

// resetCleanupStreak は、片付ける Status でなくなった worktree の、続きと控えたエラーを捨てる
// （残すと、人間が手で作業したあとに「途中で落ちた残り」と誤って案内する）。
func (o *Orchestrator) resetCleanupStreak(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.cleanupStreaks, path)
	delete(o.cleanupErrors, path)
}

// holdCleanupStreak は、run が握っている worktree の続きだけを 0 に戻す（控えたエラーは残す）。
func (o *Orchestrator) holdCleanupStreak(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.cleanupStreaks, path)
}

// pruneUncleanable は、走査に出てこなくなった worktree の記録を捨てる。
func (o *Orchestrator) pruneUncleanable(present map[string]struct{}) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for path := range o.cleanupStreaks {
		if _, ok := present[path]; !ok {
			delete(o.cleanupStreaks, path)
		}
	}
	for path := range o.cleanupErrors {
		if _, ok := present[path]; !ok {
			delete(o.cleanupErrors, path)
		}
	}
}

// noteUncleaned は、巡回で片付かなかった worktree を数え、続いていれば知らせて動かす。
//
// ctx: 呼び出しに適用するコンテキスト。
// path: worktree の絶対パス（走査で得た値）。
// identity: worktree の身元ファイル（ログと、見送った時刻にだけ使う）。
// issue: 取り直した issue。
// result: 見送りの結果（エラーなら nil）。
// cleanErr: 片付けのエラー（見送りなら nil）。
// budget: この巡回で知らせてよい残りの数。**使ったら減らす。**
func (o *Orchestrator) noteUncleaned(
	ctx context.Context, path string, identity *workspace.Identity, issue tracker.Issue,
	result *workspace.CleanupResult, cleanErr error, budget *int,
) {
	if ctx.Err() != nil || (cleanErr != nil && transientCleanupError(cleanErr)) {
		// 止める途中か、次の巡回で変わる失敗である。数えない。
		return
	}
	if cleanErr != nil {
		o.noteCleanupError(path, cleanErr)
	} else {
		o.dropStaleCleanupError(path, result.Kinds)
	}
	o.mu.Lock()
	streak, ok := o.cleanupStreaks[path]
	if !ok {
		streak = &cleanupStreak{}
		o.cleanupStreaks[path] = streak
	}
	streak.count++
	count, notified, nextMoveAt := streak.count, streak.notified, streak.nextMoveAt
	noted, hasErr := o.cleanupErrors[path]
	o.mu.Unlock()
	if count < uncleanableThreshold {
		return
	}

	repoOK, slugOK := o.ws.IssueMatchesPath(path, toIssueRef(issue))
	if !repoOK {
		if !o.deferNoticeWasTried(path) {
			owner, repo, err := o.ws.OwnerRepoOf(path)
			o.logger.Warn("取り直した issue が worktree の置き場所と違うリポジトリなので、片付けを見送った通知は書きません（Status も動かしません）",
				"path", path, "置き場所", owner+"/"+repo,
				"取り直した issue", issue.Identifier, "project_item_id", identity.ProjectItemID, "error", err)
			o.markDeferNoticeTried(path)
		}
		return
	}
	blocked, optionsOK := o.statusesOtherThan(o.cfg.Cleanup.OnStates...)
	if !optionsOK {
		// 選択肢をまだ読めていない。次の巡回で見直す。
		return
	}
	mine, known := o.mayMoveForAssignees(ctx, issue)
	if !known {
		return
	}
	why := ""
	switch {
	case !slugOK:
		why = i18n.T(i18n.KeyOrchestratorUncleanableNotMovingSlug)
	case !mine:
		why = i18n.T(i18n.KeyOrchestratorUncleanableNotMovingOther)
	case containsFold(o.cfg.Cleanup.OnStates, o.cfg.Tracker.FailureState):
		why = i18n.T(i18n.KeyOrchestratorUncleanableNotMovingFailure)
	}
	if why != "" {
		if o.deferNoticeWasTried(path) || !identity.CleanupDeferredAt.IsZero() || issueNodeID(issue) == "" {
			return
		}
		if *budget <= 0 {
			return
		}
		*budget--
		body, _ := o.uncleanableBody(ctx, path, issue, result, cleanErr, noted, hasErr, slugOK,
			i18n.T(i18n.KeyOrchestratorUncleanableNotMoving, why), false)
		o.postCleanupDeferred(ctx, issue.Identifier, path, issueNodeID(issue), body)
		return
	}
	if notified && count < nextMoveAt {
		return
	}
	if *budget <= 0 {
		return
	}
	*budget--
	summary := uncleanableSummary(result, noted, hasErr)
	if !notified {
		body, plain := o.uncleanableBody(ctx, path, issue, result, cleanErr, noted, hasErr, slugOK,
			i18n.T(i18n.KeyOrchestratorUncleanableMoving, workspace.SafeText(o.cfg.Tracker.FailureState, 80)), true)
		o.postUncleanable(ctx, issue, path, body, summary, plain)
	}
	o.mu.Lock()
	streak.notified = true
	streak.nextMoveAt = count + uncleanableRetryEvery
	o.mu.Unlock()
	o.moveUncleanable(ctx, issue, path, blocked, summary)
}

// mayMoveForAssignees は、担当continuo の値から見て、この continuo が Status を動かしてよいかを返す（issue #369）。
//
// **別の continuo が引き継いで終えた issue を、手放した continuo が動かさない。**
// 値が自分の選択肢なら動かす。値が空なら、自分の hold が外れていないとき（emptyValueStateFrom が「自分のもの」。
// verifyHandoff と同じ判定。hold の材料は holdStateCached の覚えを使う）だけ動かす。それ以外なら動かさない。
//
// ctx: 値を読みに行くときに使う。
// issue: 取り直した issue。
// 戻り値の1つ目: 動かしてよければ true。
// 戻り値の2つ目: 値・コメント・立場を読めなければ false（次の巡回で見直す）。
func (o *Orchestrator) mayMoveForAssignees(ctx context.Context, issue tracker.Issue) (bool, bool) {
	value, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return false, false
	}
	if o.isOwnValue(value) {
		o.forgetHoldViews(issueNodeID(issue))
		return true, true
	}
	if !value.Empty() {
		o.forgetHoldViews(issueNodeID(issue))
		return false, true
	}
	// **巡回ごとに通るので、hold の材料は覚えを使う**（holdStateCached。issue #369 実装レビュー4周目 HIGH）。
	hold, known := o.holdStateCached(ctx, issue)
	if !known {
		return false, false
	}
	return o.emptyValueStateFrom(hold) == emptyValueOwn, true
}

// postUncleanable は、動かす側のコメントを1回だけ試みる。**やり直さない**（設計 3-85）。
//
// **書けなくても Status は動かす。**動かした記録に理由が、WARN に手順まで残る。
func (o *Orchestrator) postUncleanable(
	ctx context.Context, issue tracker.Issue, path, body, summary string, plain []string,
) {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closedRecordWriteTimeout)
	defer cancel()
	if err := o.postComment(writeCtx, nodeID, body); err != nil {
		o.logger.Warn("片付けられない worktree を issue へ知らせられませんでした（やり直しません）",
			"identifier", issue.Identifier, "path", path, "error", err,
			"理由", summary, "手順", strings.Join(plain, " / "))
	}
}

// moveUncleanable は、取り直した Status が cleanup.on_states のどれかのときだけ failure_state を書く。
//
// **`protectedStates` の例外である**（設計 4-1）。終わった issue へ書くのは、ここだけである。
func (o *Orchestrator) moveUncleanable(
	ctx context.Context, issue tracker.Issue, path string, blocked []string, summary string,
) {
	moveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closedRecordWriteTimeout)
	moved, err := o.tracker.UpdateStatus(moveCtx, issue.ID, o.cfg.Tracker.FailureState, blocked)
	cancel()
	if err != nil {
		o.logger.Warn("片付けられない worktree の issue の Status を動かせません（間を空けてやり直します）",
			"identifier", issue.Identifier, "path", path,
			"遷移先", o.cfg.Tracker.FailureState, "error", err)
		return
	}
	if !moved.Wrote {
		o.logger.Info("片付けられない worktree の issue の Status を動かしませんでした（取り直すと動かす対象ではありませんでした）",
			"identifier", issue.Identifier, "path", path, "取り直した Status", moved.Previous)
		return
	}
	o.logger.Info("片付けられない worktree の issue を人間へ渡しました",
		"identifier", issue.Identifier, "path", path, "遷移先", o.cfg.Tracker.FailureState)
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), closedRecordWriteTimeout)
	defer cancelRecord()
	o.postStatusMove(recordCtx, issue.Identifier, issueNodeID(issue),
		newStatusMove(moved, o.cfg.Tracker.FailureState),
		i18n.T(i18n.KeyOrchestratorUncleanableMoveReason, summary))
	o.forgetUncleanable(path)
}

// uncleanableSummary は、動かした記録に入れる理由を1行で返す。
func uncleanableSummary(result *workspace.CleanupResult, noted cleanupError, hasErr bool) string {
	// **途中で落ちたときは、そのエラーが直接の原因である。**今回の見送りの理由は、その結果の症状になる。
	if hasErr && noted.started {
		return workspace.SafeText(workspace.ErrorText(noted.err), workspace.SafeReasonLimit)
	}
	if result != nil && len(result.Reasons) > 0 {
		return workspace.SafeText(result.Reasons[0], workspace.SafeReasonLimit)
	}
	if hasErr {
		return workspace.SafeText(workspace.ErrorText(noted.err), workspace.SafeReasonLimit)
	}
	return "-"
}

// uncleanableBody は、片付けられない worktree を知らせるコメントの本文を作る。
//
// **名前・パス・エラーの文は、全部 SafeText を通す。**
//
// 戻り値の1つ目: 本文。
// 戻り値の2つ目: 手順だけを並べたもの（ログに出す）。
func (o *Orchestrator) uncleanableBody(
	ctx context.Context, path string, issue tracker.Issue,
	result *workspace.CleanupResult, cleanErr error, noted cleanupError, hasErr, slugOK bool,
	moveLine string, moving bool,
) (string, []string) {
	var undeletable []workspace.Undeletable
	var scanErr error
	if result != nil && len(result.Undeletable) > 0 {
		// **片付けが調べ終えている。**調べ直して期限で切れると、直接の原因が落ちる。
		undeletable = result.Undeletable
	} else {
		examineCtx, cancel := context.WithTimeout(ctx, uncleanableExamineTimeout)
		defer cancel()
		undeletable, scanErr = o.ws.FindUndeletable(examineCtx, path)
	}
	in := workspace.GuidanceInput{
		WorktreePath:   path,
		Undeletable:    undeletable,
		ScanIncomplete: scanErr != nil,
		Err:            cleanErr,
		RemovalStarted: hasErr && noted.started,
		PrevState:      issue.State,
		DispatchState:  o.cfg.Tracker.DispatchState,
		ConfigPath:     o.configPath,
	}
	if slugOK && issue.URL != nil {
		in.IssueURL = *issue.URL
	}
	var reasons []string
	var dirty []string
	dirtyMore := false
	if result != nil {
		in.Kinds = result.Kinds
		reasons = append(reasons, result.Reasons...)
		dirty, dirtyMore = result.DirtyEntries, result.DirtyMore
	}
	// **見送りの理由と、消し切れないものを合わせて出す。**片方だけ直しても、また片付かないためである。
	for _, u := range undeletable {
		if result != nil && len(result.Undeletable) > 0 {
			// 片付けの理由に入っている（上限もそこで掛かっている）。
			break
		}
		reason := workspace.UndeletableReason(u)
		if !containsFold(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	if scanErr != nil {
		reasons = append(reasons, i18n.T(i18n.KeyOrchestratorUncleanableScan))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableTitle, workspace.SafeText(path, 300)), moveLine)
	if len(reasons) > 0 {
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableReasons))
		for i, r := range reasons {
			if i >= uncleanableReasonLimit {
				fmt.Fprintf(&b, "- … (%d)\n", len(reasons)-i)
				break
			}
			fmt.Fprintf(&b, "- %s\n", workspace.SafeText(r, workspace.SafeReasonLimit))
		}
	}
	var errTexts []string
	if hasErr {
		errTexts = append(errTexts, workspace.SafeText(workspace.ErrorText(noted.err), workspace.SafeReasonLimit))
	}
	if cleanErr != nil {
		// **控えと今回が違えば、両方出す。**片方だけでは、直すものを取り違える。
		if text := workspace.SafeText(workspace.ErrorText(cleanErr), workspace.SafeReasonLimit); !containsFold(errTexts, text) {
			errTexts = append(errTexts, text)
		}
	}
	if len(errTexts) > 0 {
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableError))
		for _, text := range errTexts {
			fmt.Fprintf(&b, "- %s\n", text)
		}
	}
	if hasErr && noted.started {
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableHalf))
	}
	fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableOverview))
	for _, line := range o.ws.Overview(ctx, path, undeletable, dirty, dirtyMore) {
		fmt.Fprintf(&b, "- %s\n", line)
	}
	var plain []string
	if moving {
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableQuestion))
	}
	for _, step := range in.FirstSteps() {
		plain = append(plain, step)
		fmt.Fprintf(&b, "\n%s\n", step)
	}
	if moving {
		// **控える段は、権限を直す段より前に置く。**権限を直すと、次の巡回が片付けうる。
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableBackup))
		for _, step := range in.PermissionSteps() {
			plain = append(plain, step)
			fmt.Fprintf(&b, "\n%s\n", step)
		}
		fmt.Fprintf(&b, "\n%s\n", i18n.T(i18n.KeyOrchestratorUncleanableChoose))
		for _, choice := range in.Choices() {
			plain = append(plain, choice)
			fmt.Fprintf(&b, "- %s\n", choice)
		}
	}
	body := b.String()
	if runes := []rune(body); len(runes) > uncleanableBodyLimit {
		body = string(runes[:uncleanableBodyLimit]) + "\n…"
	}
	return body, plain
}
