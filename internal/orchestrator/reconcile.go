package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/ratelimit"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// resumeBackoff はバックオフが明けた run を拾い直す（設計 3-21 / 3-25）。
//
// **巡回の先頭で印の集合を1回走査する。**候補の取得より前に行うのは、空きスロットの計算
// （3-16 の段-1）にこの結果が影響するためである。
//
//	BackoffUntil がゼロ値、または未来  … 何もしない
//	BackoffUntil を過ぎている          … その run を再 dispatch する（段0 から入り直す）
//
// ctx: 呼び出しに適用するコンテキスト。
// dispatchAllowed: この巡回で dispatch してよいか（偽なら再 dispatch も見送る）。
func (o *Orchestrator) resumeBackoff(ctx context.Context, dispatchAllowed bool) {
	if !dispatchAllowed {
		// **この巡回は dispatch を見送ると決まっている**（Status の選択肢名か gh の認証が
		// 検査に落ちた）。再 dispatch も着手の段0 から入り直す dispatch なので同じく見送る。
		// **バックオフの印は残す**ので、次の巡回でまた拾える。
		return
	}
	now := o.now()
	for _, rs := range o.snapshotRuns() {
		snap := rs.snapshot()
		if snap.BackoffUntil.IsZero() || now.Before(snap.BackoffUntil) {
			continue
		}
		o.logger.Info("バックオフが明けたので再 dispatch します",
			"identifier", snap.Identifier, "retry_count", snap.RetryCount)
		o.redispatch(ctx, rs)
	}
}

// reconcileRunning は実行中の issue の Status を ID 指定で取り直して照合する
// （巡回の GraphQL リクエストの2本目。`SPEC.md` 8.5 Part B / 設計 3-10）。
//
//	terminal_states           … worker を止めて workspace を掃除する
//	active_states かつ routable … 手元のスナップショットを更新する
//	active_states だが routable でない … **workspace を掃除せずに** worker を止める
//	それ以外（引き渡し・見えない） … **workspace を掃除せずに** worker を止める
//
// **終端と引き渡しは、書いたのがカンバンの自動化なら turn の終わりを待つ**
// （`holdForAutomatedMove`。設計 3-74）。**人間が動かしたときはいままでどおり即座に止める。**
//
// **`active_states` のまま routable でなくなった run は、その待ちの対象にしない。**
// Status の引き渡しではなく、リポジトリの信頼登録が外れた等の理由で止めるのだから、
// **Status を誰が書いたかで振る舞いを変えてはならない。**
//
// **バックオフ待ちの run は触らない。**再 dispatch を待っている最中である。
//
// **worker を止める処理は別の goroutine で回す**（設計 3-8）。ここは巡回のループの
// 中であり、**`agent.prompt` を待ち受けつきで呼ぶ経路をブロックしたまま通してはならない。**
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) reconcileRunning(ctx context.Context) {
	// **先に担当continuo の欄を見て、引き継ぎの印を付け・外す**（issue #369。巡回ごと）。
	// 印の付いた run は、このあとの照合で Status を書く道へ入っても、本体の頭で手を離す道へ曲がる。
	o.observeRunAssignees(ctx)
	runs := o.snapshotRuns()
	if len(runs) == 0 {
		return
	}

	ids := make([]string, 0, len(runs))
	byID := make(map[string]*runState, len(runs))
	now := o.now()
	for _, rs := range runs {
		snap := rs.snapshot()
		if !snap.BackoffUntil.IsZero() && now.Before(snap.BackoffUntil) {
			continue
		}
		ids = append(ids, snap.IssueID)
		byID[snap.IssueID] = rs
	}
	if len(ids) == 0 {
		return
	}

	// **ここは「誰が Status を書いたか」も取る**（設計 3-61）。読むのは2か所である。
	// 終端と引き渡しの Status を、turn の終わりまで待つかどうか（`holdForAutomatedMove`）と、
	// 止めるときの案内（`automatedStateHint` の、対応表に無い Status の側）。
	// **対応表のキーの Status を書き戻すかどうかは、この記録では決めない**（設計 3-54。issue #299）。
	issues, err := o.tracker.FetchIssuesByIDs(ctx, ids)
	if err != nil {
		o.logger.Warn("実行中の issue を取り直せません（この巡回では照合しません）", "error", err)
		return
	}
	// **取り直しが返った時刻を控える**（設計 3-83b の段2）。用意の段3 は、巡回が見た Status と自分の取り直しの
	// 新しいほうで判定する。**処理した時刻を渡すと、前の issue の処理（担当continuo の判定の GraphQL など）のぶん
	// 新しく見え、素早く往復したときに古い値が勝つ。**用意の段3 の時刻も取り直しが返った直後に取っている。
	fetchedAt := o.now()

	seen := map[string]bool{}
	for _, issue := range issues {
		seen[issue.ID] = true
		rs, ok := byID[issue.ID]
		if !ok {
			continue
		}
		rs.setIssue(issue)

		// **direct chat の出入りは、下の switch より前に1回で決める**（設計 3-83）。
		// **`tracker.direct_chat_state` 以外へ動いたら、どの Status でも抜ける。**
		// 抜けないと `stopWorker` の門が閉じたままになり、**`Done` へ動かしても
		// pane が残り、worktree も片付かない。**
		o.updateDirectChatMode(ctx, rs, issue, fetchedAt)
		// 段5: **Status が `direct_chat_state` の run と、「用意中」の run は、`switch` へ入れない**（設計 3-83b）。
		//
		// **飛ばすかどうかは、カードの Status で決める。`rs.inDirectChatMode()` で決めてはならない**（設計 3-83f）。
		// 印は非同期に立つので、巡回が同期に読むと必ず隙間ができる。その隙間に落ちると、
		// 下の `default` が `stopAndReleaseAsync` を呼び、人間が話している pane を閉じて印まで外す。
		// **カードの Status は、いまこの巡回が取り直した値そのものなので、隙間が無い。**
		//
		// **用意中の run の後始末は用意の段3 が行う。**落とすと、作りかけの worktree で
		// `after_run` と片付けが走る。
		if config.IsDirectChatState(o.cfg.Tracker, issue.State) || rs.isPreparing() {
			continue
		}

		switch {
		case containsFold(o.cfg.Tracker.TerminalStates, issue.State):
			// **書いたのがカンバンの自動化なら、turn の終わりを待つ**（設計 3-74）。
			// 「PR がマージされたら Done」の自動化が turn の途中で走ると、
			// **走っている Claude Code を continuo 自身が殺してしまう。**
			if o.holdForAutomatedMove(rs, issue) {
				continue
			}
			// **同期で呼んではならない**（設計 3-8）。片付けの前にコメントを確かめる
			// 経路（3-25 の9段）は `agent.prompt` を待ち受けつきで呼び、既定では最大
			// 1時間返らない。巡回のループがそこで止まると、dispatch も stall 検知も
			// 全部止まる。
			o.finishRunAsync(ctx, rs, "", fmt.Sprintf("Status が %s になっていました", issue.State))
		case containsFold(o.cfg.Tracker.ActiveStates, issue.State) && issue.Dispatchable:
			// まだ作業中で routable である。スナップショットの更新だけ。
			// **外から動かされていた記録は消す**（設計 3-50 / 3-74）。エージェントが表明で
			// 戻したのだから、猶予の起点も捨てる。
			rs.clearExternalMove()
		case issue.State != "" && !o.isKnownState(issue.State):
			// **continuo が知らない Status である**（設計 3-50）。黙って止めない。
			o.handleUnknownState(ctx, rs, issue)
		case containsFold(o.cfg.Tracker.ActiveStates, issue.State):
			// **Status は作業中のままだが routable でない**（設計 3-13）。リポジトリの信頼
			// 登録が外れた場合などがここへ来る。**Status の引き渡しではないので、書いたのが
			// 自動化かどうかを見ない**（設計 3-74）。待っても routable には戻らない。
			o.logger.Info("作業中の Status のままですが dispatch できなくなったので worker を止めます（worktree は残します）",
				"identifier", issue.Identifier, "状態", issue.State)
			o.stopAndReleaseAsync(ctx, rs)
		default:
			// 引き渡し（`In Review` / `Blocked` など、設定に名前が出てくる Status）。
			// **continuo 自身が書いた Status なら、turn の終わりの経路が処理中である**（設計 3-74c）。
			if o.holdForOwnMove(rs, issue) {
				continue
			}
			// **ここも書いたのが自動化なら turn の終わりを待つ**（設計 3-74）。
			if o.holdForAutomatedMove(rs, issue) {
				continue
			}
			o.logger.Info("作業中でも完了でもない状態になったので worker を止めます（worktree は残します）",
				"identifier", issue.Identifier, "状態", issue.State)
			o.stopAndReleaseAsync(ctx, rs)
		}
	}

	for id, rs := range byID {
		if seen[id] {
			continue
		}
		// **「用意中」の run はこのループでも飛ばす**（設計 3-83f）。後始末は用意の段3 が行う。
		// 作りかけの worktree で `after_run` を走らせないためである。
		if rs.isPreparing() {
			continue
		}
		// **人間が引き取っている run は、ここでも印から外さない**（設計 3-83f）。
		// **pane は `stopAndReleaseAsync` の入口が守る。ここで見るのはログのためである。**
		// 下の WARN は「印から外します」と言い切っているので、外さないのに出すと嘘になる。
		if rs.inDirectChatMode() {
			o.logger.Warn("issue がカンバンから見えなくなりましたが、人間が引き取っているので何もしません（pane も印も残します）",
				"identifier", rs.issue().Identifier)
			continue
		}
		o.logger.Warn("issue がカンバンから見えなくなったので印から外します（continuo は面倒を見ません）",
			"identifier", rs.issue().Identifier)
		o.stopAndReleaseAsync(ctx, rs)
	}
}

// updateDirectChatMode は、取り直した Status で direct chat の出入りを決める（設計 3-83b の段1〜段4）。
//
// **この順序の正は設計 3-83b の表だけである。****`reconcileRunning` の `switch` より前に呼ぶ。**
//
//	段1 Status が `direct_chat_state` … 担当continuo を 3-83h の表で判定する
//	    0人か2人以上       → `failure_state` を書きに行き（ループの外）、印も立てる
//	    ログイン名が取れない → 印を立てる（用意の最中でも立てる）
//	    1人で自分ではない  → 手を離す（用意中の run では印を下ろすだけ。後始末は用意の段3）
//	    1人で自分          → 印を立てる（用意の最中でも立てる）
//	段2 それ以外の Status  … どの Status でも抜けさせる。**用意中の run では印を下ろし、
//	                          見た Status を記録へ書くだけにする**（`direct_chat_state` を見たときも書く）
//	段3 抜けたら          … 捨てるもの3つと時計1つ（3-83i）。`terminal_states` なら「直接抜けた」印
//	段4 抜けた先が作業中  … ループの外で `running_state`・hold を書いてから、続きの指示を送る印を立てる
//
// **段2 の用意中の判定と、用意の段3 の判定は、同じロック（`o.mu`）の中で行う**（設計 3-83b）。
//
// **抜ける判定を「`active_states` へ戻ったとき」に絞ってはならない。**絞ると `Done` へ動かしたときに
// 印が立ったままになり、`stopWorker` の門が pane を守り続けて worktree も片付かない。
//
// **turn 数は数え直さない**（設計 3-83j）。人間が2回切り替えるだけで上限が外れてはならない。
//
// **書き込みと `pane.close` は巡回のループの外で行う**（設計 3-83h / 3-8）。
// ここで決めるのは、どの表の行に当たったかと、印の出し入れだけである。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// issue: 取り直した issue。
// fetchedAt: その issue を取り直した時刻（取り直しが返った直後）。用意中の run の記録に使う。
func (o *Orchestrator) updateDirectChatMode(ctx context.Context, rs *runState, issue tracker.Issue, fetchedAt time.Time) {
	now := o.now()
	// **用意中かどうかと、見た Status の記録を、用意の段3 と同じロックの中で決める**（設計 3-83b の段2）。
	o.mu.Lock()
	preparing := rs.notePreparingSeen(issue.State, fetchedAt)
	o.mu.Unlock()

	if config.IsDirectChatState(o.cfg.Tracker, issue.State) {
		// 段1: 担当continuo の値を 3-83h の判定の表で判定する。**毎巡回当てる。入るときだけにしない。**
		verdict := o.judgeDirectChatAssignees(ctx, issue)
		if verdict != assigneeNotContinuo {
			o.clearDirectChatNotContinuoWarn(issue.ID)
		}
		switch verdict {
		case assigneeEmptyRepeated:
			// **印を持っていれば、あわせて direct chat の印も立てる**（書けるまでの巡回で turn を送らないため）。
			// 書いたあと、次の巡回で `failure_state` の既存の出口（3-83g）が pane を閉じる。
			o.enterDirectChat(rs, issue)
			o.writeDirectChatAssigneeFailureAsync(ctx, issue)
		case assigneeUnreadable, assigneeSelf, assigneeEmptyFirst:
			// **判定できないあいだ・空の1回目は turn を送らない側へ倒す**（順2・順3）。
			o.enterDirectChat(rs, issue)
		case assigneeNotContinuo:
			// **値が continuo の選択肢ではない。**誰へ移ったのかを言えないので、手を離さず触らない
			// （issue #369 実装レビュー4周目。枠の上限の道と同じ側）。走っている direct chat の run はそのまま続く。
			// pane を閉じると、カードは direct chat のまま pane の無いものとして残る。
			o.enterDirectChat(rs, issue)
			if o.noteDirectChatNotContinuoWarn(issue.ID) {
				value, _ := o.assigneeValueOf(ctx, issue.ID)
				o.logger.Warn("direct chat のカードの担当continuo の値が continuo の選択肢ではないので、この continuo は手を離さず、"+
					"何も書きません（走っている direct chat はそのまま続きます。この行は issue ごとに1回だけ出します）。"+
					"担当を移すなら、移す先の continuo の選択肢を選んでください",
					"identifier", issue.Identifier, "いまの値", describeValue(value))
			}
		case assigneeOther:
			if preparing {
				// **用意中の run では direct chat の印を下ろすだけにする**（判断票6周目）。
				// **`o.runs` の印は用意の段3 が外す。**用意の段2 が使っている pane を閉じないため。
				rs.leaveDirectChatMode()
				return
			}
			o.letGoOfDirectChatAsync(ctx, rs, issue)
		}
		return
	}

	if preparing {
		// 段2: **用意中の run では、direct chat の印を下ろし、見た Status を記録するだけにする。**
		// 段3・段4・段5・`running_state` の書き込み・hold は、用意の段3 に任せる（設計 3-83d の外れ方の表）。
		rs.leaveDirectChatMode()
		return
	}
	// 段2: **`direct_chat_state` 以外なら、どの Status でも抜けさせる。**
	if !rs.leaveDirectChatMode() {
		return
	}
	// **turn の終わりが立てた送る印を下ろす**（`decideAfterTurn` の direct chat の枝）。
	// 残すと、段4 の書き込み（`running_state`・hold）が終わる前に `wakeRuns` が指示を送る。
	// 送る印は、作業中へ戻したときだけ段4 が書き込みのあとで立て直す。
	rs.takeNeedsPrompt()
	// 段3: 捨てるもの3つは `leaveDirectChatMode` が同じ区間で捨てた。**stall の時計を引き直す**（設計 3-83i）。
	// **direct chat の間は `checkStalls` を飛ばしているので、最後に見た時刻は止まったままである。**
	// 引き直さないと、人間が黙って3時間考えていただけで、戻した巡回の `checkStalls` が
	// 「止まっている」と読み、指示を1回も送る前に pane を閉じて `failure_state` を書く。
	rs.resetStallClock(now)
	if containsFold(o.cfg.Tracker.TerminalStates, issue.State) {
		// **「direct chat から直接抜けた」印を立てる**（設計 3-83g）。`ensureAgentComment` が入口で見る。
		rs.setDirectExitToTerminal()
	}
	if !containsFold(o.cfg.Tracker.ActiveStates, issue.State) {
		o.logger.Info("direct chat を抜けました（作業中の Status ではないので、続きの指示は送りません）",
			"identifier", issue.Identifier, "状態", issue.State)
		return
	}
	// 段4: ループの外で後始末をし、終わってから続きの指示を送る印を立てる。
	o.returnFromDirectChatAsync(ctx, rs, issue)
}

// enterDirectChat は、印を持つ run を direct chat へ入れる（設計 3-83b の段1）。
//
// rs: 対象の run。
// issue: 取り直した issue。
func (o *Orchestrator) enterDirectChat(rs *runState, issue tracker.Issue) {
	if rs.enterDirectChatMode() {
		o.logger.Info("人間が引き取りました（turn は送らず、pane も worktree も残します）",
			"identifier", issue.Identifier, "状態", issue.State)
	}
}

// reconcileWorktrees は worktree を走査して身元ファイルを読み、Status を ID 指定で
// 取り直して照合する（巡回の GraphQL リクエストの3本目。設計 3-9 の手順7）。
//
//	cleanup.on_states に入っている            … worktree と branch を片付ける。**消えなかったら、
//	                                            3回続いたら知らせて Status を動かす**（`noteUncleaned`）
//	active_states に戻っていて pane が生きている … その pane を閉じる（手順7b）
//	それ以外（引き渡し・見えない）             … 何もしない。**pane も worktree も残す**
//
// **印に入っている worktree はここでは触らない。**実行中の照合（reconcileRunning）が見る。
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) reconcileWorktrees(ctx context.Context) {
	scanned, err := o.ws.Scan()
	if err != nil {
		o.logger.Warn("worktree の置き場所を走査できません", "error", err)
		return
	}

	type orphan struct {
		path     string
		identity *workspace.Identity
	}
	// **閉じる集合から、走査に出てこなくなった worktree を外す**（設計 3-83f）。
	// 片付けや `abandon` で worktree が消えたのに集合に残ると、`dispatchCandidates` が
	// 再起動までその issue を飛ばし続ける（開き直した issue に着手されず、ログにも出ない）。
	present := make(map[string]bool, len(scanned))
	for _, w := range scanned {
		if w.Identity != nil {
			present[w.Identity.ProjectItemID] = true
		}
	}
	o.pruneCloseSet(present)
	// **片付けを見送った通知を試みた集合からも、走査に出てこなくなった worktree を外す**（設計 3-9 の手順2c）。
	// **鍵は worktree のパスなので、上の `present` は流用しない。**走査が返した全部のパスで刈る
	// （run が握っている worktree も、身元ファイルを読めなかった worktree も残す）。
	// **下の早く返る枝より前に置く。**取り残しが0件の巡回でも、消えた worktree は外す。
	scannedPaths := make(map[string]struct{}, len(scanned))
	for _, w := range scanned {
		scannedPaths[w.Path] = struct{}{}
	}
	o.pruneDeferNotices(scannedPaths)
	o.pruneUncleanable(scannedPaths)

	var orphans []orphan
	ids := make([]string, 0, len(scanned))
	for _, w := range scanned {
		if w.Identity == nil {
			continue
		}
		if _, claimed := o.lookupRunByID(w.Identity.ProjectItemID); claimed {
			// run が握っている。**続きは数え直すが、run の終わりが控えたエラーは残す。**
			o.holdCleanupStreak(w.Path)
			continue
		}
		orphans = append(orphans, orphan{path: w.Path, identity: w.Identity})
		ids = append(ids, w.Identity.ProjectItemID)
	}
	if len(orphans) == 0 {
		return
	}

	// **「誰が Status を書いたか」は取らない**（設計 3-61）。見るのは `State` が
	// `cleanup.on_states` に入っているかだけである。
	issues, err := o.tracker.FetchIssuesByIDsWithoutTimeline(ctx, ids)
	if err != nil {
		o.logger.Warn("worktree の照合で issue を取り直せません", "error", err)
		return
	}
	states := make(map[string]tracker.Issue, len(issues))
	for _, issue := range issues {
		states[issue.ID] = issue
	}
	// **担当continuo の値をまとめて読む**（issue #369。計画の「前の担当（run の無いとき）」）。
	// この巡回の写しにあればそれを使い、無いものだけを読む。
	// **読めなければ、手を離す道だけを飛ばし、ほかはいつもどおり扱う。**Status で決める片付けは、
	// 片付けられないときの知らせ（`noteUncleaned`）が担当continuo を自分で読み、他の continuo の担当なら
	// Status を動かさない（issue #359）。飛ばさずに巡回ごと止めると、その数え上げが進まない。
	values, _ := o.orphanAssigneeValues(ctx, ids)

	budget := uncleanablePerPoll
	for _, orph := range orphans {
		issue, ok := states[orph.identity.ProjectItemID]
		if !ok {
			o.resetCleanupStreak(orph.path)
			// もう見えない issue の worktree。**勝手に消さない**（設計 3-4）。
			continue
		}
		// **担当continuo が他の continuo の選択肢なら、手を離して released を1度だけ書く**（issue #369）。
		// **Status で決める片付けへは進まない。**担当でない continuo は Status を書かない。
		// **`cleanup.on_states` の Status（Done など）は、いつもどおり片付けの道へ渡す。**片付けられれば消え、
		// 片付けられなければ、知らせの道が「他の continuo の担当なので Status は動かしていません」と書く（issue #359）。
		if v, known := values[orph.identity.ProjectItemID]; known && !o.ws.ShouldCleanup(issue.State) &&
			o.handOverIdleWorktree(ctx, orph.path, orph.identity, issue, v) {
			o.resetCleanupStreak(orph.path)
			continue
		}
		if o.ws.ShouldCleanup(issue.State) {
			// 手順7: `cleanup.on_states` に入っていれば片付ける。
			// **ここで pane を閉じない。**`worktree.remove` の応答は workspace ごと
			// 閉じるので、その中の pane も一緒に消える（設計 3-9 の手順3）。
			//
			// **巡回の中では待たない**（`NoWait`。issue #284）。同じリポジトリ本体で
			// statusline取得の workspace が開いていると、その clone は閉じるまで押さえられる。
			// 待つと巡回がそのぶん止まるので、何も消さずに次の巡回へ回す。
			result, err := o.ws.Cleanup(ctx, workspace.CleanupRequest{WorktreePath: orph.path, NoWait: true})
			if errors.Is(err, workspace.ErrCloneBusy) {
				o.logger.Info("リポジトリ本体で statusline取得の workspace が開いているので、取り残された worktree の片付けを次の巡回に回します",
					"identifier", issue.Identifier, "path", orph.path)
				continue
			}
			if err != nil {
				if ctx.Err() != nil {
					// 止める途中の失敗は、worktree の状態ではない。
					continue
				}
				o.logger.Warn("取り残された worktree を片付けられません",
					"identifier", issue.Identifier, "path", orph.path, "error", err)
				o.noteUncleaned(ctx, orph.path, orph.identity, issue, nil, err, &budget)
				continue
			}
			if result.Removed {
				o.forgetUncleanable(orph.path)
				o.logger.Info("取り残された worktree を片付けました",
					"identifier", issue.Identifier, "path", orph.path)
				continue
			}
			// **消えなかったら数え、続いていれば知らせて Status を動かす**（設計 3-9 の手順2c。issue #359）。
			// `cleanup.enabled` が偽の見送りは数えない（人間が自分で止めている）。
			if o.cfg.Cleanup.Enabled {
				o.noteUncleaned(ctx, orph.path, orph.identity, issue, result, nil, &budget)
			}
			continue
		}
		o.resetCleanupStreak(orph.path)
		// **印を持たずに Status が `direct_chat_state` の worktree は、閉じる集合へ入れる**（設計 3-83f）。
		// direct chat で引き取れなかった・人間が手で Claude Code を起こした pane は agent 名を持たない。
		// **入れないと、戻したときの着手がその pane をそのまま使い、生きた Claude Code の入力欄へ
		// `claude --resume …` を送る。****閉じるのは作業中の Status へ戻ったときだけである**（下）。
		if config.IsDirectChatState(o.cfg.Tracker, issue.State) {
			o.addToCloseSet(orph.identity.ProjectItemID, orph.path)
		}
		// 手順7b: **Status が `active_states` に戻ったときだけ** pane を閉じる。
		// この条件を外してはならない。**`In Review` / `Blocked` の run は、復元が
		// 「pane も worktree も残す」と決めて印に入れていない**（設計 3-4 の段5a）。
		// 条件なしに閉じると、復元の直後の巡回が、人間のレビュー待ちで正常に
		// 止まっている Claude Code を毎巡回で落とす。
		if !containsFold(o.cfg.Tracker.ActiveStates, issue.State) {
			// **閉じる集合の worktree は、閉じずに集合に残す**（設計 3-83f）。外すと、agent 名の無い
			// 生きた pane が印も集合も無いまま残り、`Blocked` → `Ready` と動かしたときの着手がそこへ
			// `agent.start` を送る。
			continue
		}
		// **閉じる集合に入っている worktree では、agent 名の無い pane も閉じる**（設計 3-9 の手順7b・3-83f）。
		inSet := o.inCloseSet(orph.identity.ProjectItemID)
		allClosed, closed := o.closeOrphanPane(ctx, orph.path, orph.identity, inSet)
		if allClosed && inSet {
			o.removeFromCloseSet(orph.identity.ProjectItemID)
		}
		// **閉じる対象を全部閉じられ、かつ1枚以上閉じたときだけ、閉じた記録を書く**（設計 3-85。issue #246）。
		// 0枚のときは書かない（印に入っていない active の worktree ごとに、巡回のたびにここへ来る）。
		// 閉じ損ねた pane が残っていれば書かない（Claude Code が生きたまま記録を付けない）。
		//
		// **巡回の中で書き込みを待つ**（設計 3-8 の例外。10秒の期限で1回）。同じ巡回の着手より前に
		// 記録を付けないと、着手の最初のメッセージが古い境目で組み立てられる。
		if allClosed && closed > 0 {
			o.recordOrphanClosed(ctx, orph.path, orph.identity, issue)
		}
	}
}

// clearQuotaWaitWhenBack は、枠が明けた run から枠待ちの印を外す（設計 3-27）。
//
// **外す契機は2つある。**
//
//	一、`resets_at` を過ぎたこと
//	二、使い切っている枠が1つも無くなったこと
//
// **二を落としてはならない。**`resets_at` が `null` で返る枠だけを使い切っていると、
// `QuotaResetAt` はゼロ値のままで、**一では永久に外れない。**
// turn のループは同じ判定を持っているが、
// **herdr が一時的に届かないと、待ちループは印を外さずに goroutine を畳む**（設計 3-27）。
// **そのとき外す者が1人もいなくなり、run はスロットと pane を continuo の再起動まで握り続ける。**
//
// **`checkStalls` の `claude.turn_timeout_ms` の門より前で呼ぶ。**
// **0 以下でも枠待ちの印は立つ**ので、門のあとに置くと、その設定の機械で一度も外れない。
// **`weekly_wait_limit_minutes: 0`（上限を設けない）と組み合わさると必ず当たる。**
// [docs/FAQ.md](../../docs/FAQ.md) が1台で動かす人に勧めている値である。
//
// **枠の写しは呼び出し側が1回のロックで取ったものを受け取る。**
// **ここで取り直すと、同じ巡回の中で run ごとに違う写しの答えが混ざる。**
//
// snap: この巡回で読んだ枠の写し。**nil でも、時刻で外す枝は通す**（下の理由）。
// now: いまの時刻。
func (o *Orchestrator) clearQuotaWaitWhenBack(snap *ratelimit.Snapshot, now time.Time) {
	// **写しが nil でも早戻りしてはならない**（issue #173）。
	//
	// **nil へ戻る経路は在る**（実装レビュー1周目の MEDIUM。`origin/main` を取り込んで生まれた）。
	// **`snapshotOf` は、期限内の期間が1つも無いと nil を返す**
	// （[internal/orchestrator/quota.go](quota.go) の `snapshotOf`）。
	// **保管している期間の `resets_at` を全部過ぎた瞬間に、写しは nil になる。**
	//
	// **だから早戻りは置かない。**置くと、下の2つの枝のうち
	// **時刻で外す枝まで一緒に止まる。**あちらは写しを1バイトも見ない。
	// **止まると、turn のループが畳んだあとに印を外す者が1人もいなくなり、
	// その run はスロットと pane を continuo の再起動まで握り続ける。**
	// **この関数は、まさにそれを防ぐために足したものである。**
	//
	// **代わりに、写しを見る枝だけを nil で止める**（下の `snap != nil`）。
	// **`AnySelected` は nil のレシーバに偽を返す**ので、そのまま進むと
	// 「使い切っている枠は無い」と読み、**待っている run の印を全部外す。**
	// **枠は尽きたままなので、外された run は打ち切られてリトライを積む。**
	//
	// **古い写しでも、最後に読めた値をそのまま使う**（issue #173）。
	// **`stale` で止めてはならない。**
	// 設計 3-77i が
	// 「**止めるのは入札だけである。**枠待ちの判定は、
	// 最後に読めた値を使い続ける（**読めないことを理由に走行中の run を捨てない**）」と決めている。
	//
	// **3周ぶん、ここを行ったり来たりした**（4周目に外す側を止め、5周目に立てる側も止め、
	// 6周目に両方戻した）。**片方だけ止めると印が永久に残り、両方止めると
	// 使用量 API が1回こけただけで枠待ちの run が待ちを抜けて指示を送る。**
	// **正しいのは、どちらも止めないことである。**
	full := snap.AnySelected(handoff.Full())
	for _, rs := range o.snapshotRuns() {
		st := rs.snapshot()
		if !st.WaitingQuota {
			continue
		}
		switch {
		case !st.QuotaResetAt.IsZero() && !now.Before(st.QuotaResetAt):
			// **ここでもログを出す**（issue #173）。
			// **「枠待ちと判定したので stall の時計を止めます」に対になる行が要る。**
			// **こちらがいちばん多い枝である**（枠は時刻で明ける）。
			// **出さないと、止まった run が再開したのかどうかを利用者が読めない。**
			rs.clearWaitingQuota(now)
			o.logger.Info("枠のリセット時刻を過ぎたので、枠待ちの印を外します"+
				"（入札できるとは限りません。余裕値はマージンのぶん手前で尽きます）",
				"identifier", st.Identifier, "resets_at", st.QuotaResetAt)
		case snap != nil && !full:
			o.logger.Info("使い切っている枠が無くなったので、枠待ちの印を外します"+
				"（入札できるとは限りません。余裕値はマージンのぶん手前で尽きます）",
				"identifier", st.Identifier)
			rs.clearWaitingQuota(now)
		}
	}
}

// releaseQuotaWaitExceeded は、1週間の枠を待つ上限を超えた run を手放す
// （設計 3-27。issue #197）。
//
// **走っている run の手放しの入口はここ1本だけである**（人間の決定。2026-09-06）。
// **着手の前（run が無い）にだけ、もう1つ入口がある**（`ownIssueMarginGate`。issue #262）。
// Claude Code が動いていないので、下の「判断に要る材料」が要らない。
// turn 側の待ちループからは手放さない。**判断に要る材料を読むのが、この経路しかないためである。**
//
// **`checkStalls` の `claude.turn_timeout_ms` の門より前で呼ぶ。**
// **0 以下でも枠待ちの印は立つ**ので、門のあとに置くとその設定の機械で一度も効かない。
//
// **見る順序を入れ替えてはならない。**herdr へ問い合わせるのはいちばん最後である。
//
//  1. 1週間の枠の余裕が無く、待っても明けないか … 直前に読めた枠の写し。ただ
//  2. 無音が `claude.turn_timeout_ms` を超えたか … メモリ上の時計。ただ
//  3. pane が止まっているか                    … **herdr へ1回問い合わせる**（既定5秒の持ち時間）
//
// **枠待ちの印は見ない**（人間の決定。2026-09-06。issue #197）。
// **「1. 枠待ちの印が立っているか」と書いていた時期があるが、それは誤りである**
// （2026-09-29 に直した）。**印を門にすると、使用率90〜99 の帯で1度も手放せない。**
//
// **段3 を先に置くと、巡回のたびに走っている run の数だけ herdr を叩くことになる。**
// その間、stall 検知も枠の読み直しも止まる。
//
// **非同期に手放す。**担当continuo の値を空にする要求とコメントの投稿と pane を閉じる要求が乗るので、
// **同じ巡回で複数の run が超えると直列に積まれる**（設計 3-8）。
//
// ctx: 呼び出しに適用するコンテキスト。
// quotaSnap: この巡回で1回だけ読んだ枠の写し。
// now: この巡回の時刻。
// 戻り値: 手放しの対象だと判定した run の集合（打ち切りの側が、この巡回では飛ばす）。
func (o *Orchestrator) releaseQuotaWaitExceeded(
	ctx context.Context, quotaSnap *ratelimit.Snapshot, now time.Time,
) map[*runState]bool {
	// **手放しの対象だと判定した run を返す**（issue #173）。
	// **打ち切りの側は、この集合を飛ばす。**
	//
	// **飛ばさないと、90〜99%の帯で手放しが1回も成立しない。**
	// 枠待ちの印は使用率100でしか立たないので、92%の run は打ち切りの本体まで落ちる。
	// **そこで `agent_status` は `working` でなく、無音の閾値も超えているので、打ち切りが先に殺す。**
	// **手放しは2回続けて同じ連番を見る必要があるため、1回目の観測では必ず「まだ」と答える。**
	// **つまり、打ち切りが毎回勝つ。**
	// **入札と手放しの線を余裕値へ移した意味が、既定の設定で丸ごと消える。**
	// **読んだ `agent.get` の結果は持ち回さない**（issue #173）。
	//
	// **4周目に持ち回す形へ変えたが、5周目に戻した。**
	// **手放しの判定は run ごとに herdr を1回叩き、`herdr.read_timeout_ms`
	// （既定5000ミリ秒）まで待つ。**run が12件あれば、この関数を抜けるまでに60秒経ちうる。
	// **その写しを打ち切りの段1 が使い回すと、60秒前の状態で「止まっている」と決めることになる。**
	// **その間に動き出した run を打ち切ることになり、2回叩く費用より重い。**
	//
	// **2回叩くことは、[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の
	// 4-5 の #5 に「残っている」として記録してある。**
	handling := map[*runState]bool{}
	// **どの枠に余裕が無いかは、run ごとに変わらない**（issue #173）。
	// **ループの中で作ると、run の数だけ枠の一覧を走査して文字列を作り直すことになる。**
	// **読めない写しでは作らない**（issue #173）。
	// **そのときは `weeklyWaitExceededWith` が全部の run で偽を返すので、1度も読まれない。**
	//
	// **新しさは呼び出し側が問う**（実装レビュー4周目の MEDIUM）。
	// **`checkStalls` が `readQuota()` の新しい写し（`quotaReads.fresh`）を渡す**（新しくなければ nil）。
	// 理由は `weeklyWaitExceededWith` の doc にある。
	// **同じ期間の中で使用率は下がらないので、古い値でも回復待ちの判定には使える。**
	// **手放しの判定には使わない。**新しい写しだけを渡す（上のとおり）。
	var shortKinds string
	if quotaSnap != nil {
		shortKinds = strings.Join(quotaSnap.SelectedKinds(handoff.ShortWeekly(o.bidMargins(now))), ", ")
	}
	// **`claude.turn_timeout_ms` は、この巡回のあいだ1つの値に固定する**（issue #173）。
	// **ループの中で3回読んでいた**（`silence` の計算と `stallDetectionOff()` を2回）。
	// **巡回のあいだ1つの値に固定するのは、run ごとに違う門で判定しないためである。**
	// **`reloadConfig` は `o.cfg` を差し替えない**（書くのは `o.reloadable` である）。
	// **それでも1回だけ読む。**同じ値を3回読む意味が無く、読み方を直すときに3箇所を直すことになる。
	silence := time.Duration(o.cfg.Claude.TurnTimeoutMs) * time.Millisecond
	stallOff := silence <= 0
	// **写しは呼び出し側が1回だけ読む**（設計 3-27）。**ここで取り直してはならない。**
	// **`checkStalls` は、このあと同じ run に `noteWeeklyShort` を当てる。**
	// `OnStatusline` は statusline の受け口の goroutine から並行に走って写しを差し替えるので、
	// **2回読むと、こちらが「余裕が無い」と控えた時刻を、あちらが「余裕がある」で消しうる。**
	// **消えると、リセット時刻を読めない枠で上限を測る唯一の道（経過時間）が閉じる。**
	for _, rs := range o.snapshotRuns() {
		snap := rs.snapshot()
		// **人間が引き取っている run は手放さない**（設計 3-83。実装レビュー1周目の HIGH）。
		//
		// **打ち切りの側には同じ門が在るのに、こちらには無かった**（`checkStalls` の本体）。
		// **手放しは打ち切りより重い。**`workspace_hooks.after_run`（利用者が書いた `git push`）を
		// **人間の書きかけの木で走らせ、**担当continuo の値を空にし、
		// `released` のコメントを1件書いて、**別の機械の入札を呼ぶ。**
		//
		// **人間が pane で黙って読んでいるだけで、この窓に入る。**
		// `claude.turn_timeout_ms`（既定1時間）のあいだ指示を送らなければ
		// `LastBusyHookAt` と `LastSeenAt` が古くなり、`agent_status` は `idle` を返し、
		// `state_change_seq` も動かない。**そこへ1週間の余裕値が0以下だと、門が全部開く。**
		//
		// **`stopWorker` の側の門では防げない。**あちらは pane を閉じないだけで、
		// **担当continuo の値を空にするところと、`after_run` を走らせるところは、この関数の中にある。**
		if snap.DirectChatMode {
			continue
		}
		// **画面を持っていない run は、この経路で扱えない**（issue #197）。
		//
		// **`paneStopped` は herdr へ問い合わせる。**pane が既に閉じている run では
		// `agent.get` が誤りを返し、**そのたびに info の1行が出る。**
		// 1週間の枠の余裕が無いあいだ、**巡回のたびに run の数だけ積む。**
		// **issue #173 が読めるようにしようとしているログを、こちらが埋めることになる。**
		//
		// **手放せないことは変わらない。**確かめられない pane を閉じて担当を外す道は無い。
		// **打ち切りの経路（`checkStalls` の本体）が、同じ2つを同じ理由で外している。**
		if snap.AgentName == "" {
			continue
		}
		// **終わりに向かっている run は飛ばす**（issue #173）。
		// **別の goroutine が `finishRunClaimed` の途中で、pane を閉じたところかもしれない。**
		// **そこへ `agent.get` を投げると誤りが返り、run ごとに1回だけの info を1つ使い切る。**
		// **その run はそもそも手放しの候補ではない。**
		//
		// **`beginTerminal` で確かめてはならない。**あれは印を立てるので、
		// **turn ループが `terminating` を見て 500ms 待つことになる**（`turn.go`）。
		// **読むだけの `terminalBusy` を使う。**
		if rs.terminalBusy() {
			continue
		}
		if !snap.BackoffUntil.IsZero() && now.Before(snap.BackoffUntil) {
			continue
		}
		// **1回目の指示をまだ送り始めていない run は手放さない**（実装レビュー5周目の MEDIUM。
		// **6周目に説明と位置を直した**）。
		//
		// **この門が塞ぐのは、`beginTurn` を通るまでの窓である。**
		// **`SendFirstPrompt` を下ろすのは `beginTurn` で、`sendTurn` はその1行目で呼ぶ。**
		// **つまり `agent.prompt` を投げる前に下りる。**「送り終えた」ではなく「送り始めた」である。
		//
		// **`beginAttempt` から `beginTurn` までとは限らない**（実装レビュー7周目の MEDIUM）。
		// **`awaitFirst` の周は `sendTurn` を呼ばず `confirmTurnEnd` を呼ぶので、`beginTurn` を通らない。**
		// **だから、走っている turn が終わるまで印は真のまま残る。**
		// 作る経路は3つある（`startRun` の `ErrStartupBusy`・
		// `finishDirectChatSetup` の戻った枝・`turnTransient`）。
		// **`confirmTurnEnd` の待ちには上限が無い**ので、その turn が枠で固まったままだと、
		// **この門が手放しを止め続ける。****それでよいかは設計の判断である**（設計 3-27）。
		// **5周目は「送り終えていない run は手放さない」と書いたが、それは誤りだった。**
		// `beginTurn` を通した状態を作って測ると、手放しは起きる（2026-09-29 に測った）。
		//
		// **指示を投げたのに hook が1件も戻らない run は、この門の外である。**
		// **そちらは下の `paneStopped` が `idle` か `done` を2巡回続けて読むまで手放さない。**
		// **設計 3-27 が「1度も忙しい hook を受けていない run は、ゼロ値のままここを通る。通してよい」
		// と決めている。**塞ぐなら、先に設計を直すこと。
		//
		// **`Adopt` は2経路とも `SendFirstPrompt` を立てない**ので、引き継いだ run はこの門の外である。
		// **`AwaitTurnEnd` の経路は turn を走らせており、`needsPrompt` の経路は
		// 次の巡回で継続の指示を受ける**（設計 3-4 の段5c）。
		//
		// **位置は、枠の一覧を走査する門より前である。**あちらは run ごとに closure を2つ確保する
		// （`weeklyWaitExceededWith` の「組み立てるのは、下の門を全部抜けてから」と同じ向き）。
		// **こちらは bool を1つ読むだけなので、先に落とすほうが安い。**
		if snap.SendFirstPrompt {
			continue
		}
		// **「行き先を待つ」run は、下の3つの待ちを飛ばす**（issue #262。設計 3-27a の巡回の側の段3〜4）。
		//
		// **その run は、Claude Code が切り上げて turn を終えた合図（Stop）を受けたあとである。**
		// 下の3つの待ち（hook の届いた時刻・`runIdleForTurnTimeout`・打ち切りを無効にしている機械の
		// 待つ上限）は「指示を送った直後の run を手放さない」ためのもので、この run には当たらない。
		// **pane が止まっているかの確かめ（`paneStopped`）はそのまま通す**（1回目は必ず「まだ」と答えるので、
		// 担当が外れるのは早くて印を立ててから2回目の巡回）。
		//
		// **`paneStopped` は1回の巡回で1つの run に1回だけ呼ぶ。**前の呼び出しと比べて止まっているかを
		// 判定するので、2回呼ぶと2回目が「止まっている」と読む。その答えを、担当を外すかと、
		// 打ち切りから外すかの両方に使う。
		//
		// **Claude Code の状態を読めて止まっている限り、手放しの判定が偽でも打ち切りから外す**
		// （`handling` に入れる）。リセットの時刻を読めず、経過が待つ上限に届かないあいだに60分で打ち切ると、
		// やり直しの新しい試行が経過の起点（`WeeklyShortSince`）を消し、担当を外せないまま「固まった」で終わる。
		// **外しても失うものは無い。**その機械は1週間の期間のマージンを切っていて、新しい着手も止めている。
		// **読めない run と、動き出した run は、今どおり打ち切りに任せる**（`mine` が偽）。
		if snap.AwaitDestination {
			exceeded := o.weeklyWaitExceededWith(quotaSnap, rs)
			stopped, mine := o.paneStopped(ctx, rs, exceeded)
			if !mine {
				continue
			}
			if exceeded && stopped {
				// **手放しを撃った巡回では、打ち切りから守らない**（下の今までの枝と同じ決まり）。
				// 撃って失敗し続ける run を守ると、打ち切りが1回も来ず、pane と空きを握り続ける。
				o.releaseBecauseQuotaWaitAsync(ctx, rs, shortKinds)
				continue
			}
			handling[rs] = true
			continue
		}
		// **枠待ちの印は見ない**（人間の決定。2026-09-06。issue #197）。
		// **印は「使用率100」で立ち、この判定は「1週間の余裕値が0以下」で効く。**
		// **印を門にすると、100%でしか手放せなくなり、
		// 「入札するときの余裕値で判定して」という指示が効かなくなる。**
		if !o.weeklyWaitExceededWith(quotaSnap, rs) {
			continue
		}
		// **その run が進んでいないことを確かめる**（issue #197）。
		// **人間の指示は「今paneの内容が動いていたら止まるまで待って」である。**
		// **「動いていない」を pane の見た目だけで測ると、turn と turn のあいだの
		// ふつうの間や、進捗のコメントを書いている最中の run まで拾う。**
		// **既に一度、印を門にするのをやめている**（印は使用率100でしか立たないので、
		// 余裕値で判定するという決定が効かなくなる）。**代わりに、印の2つ目の条件だけを使う。**
		//
		//	claude.turn_timeout_ms のあいだ hook が1件も来ていない
		//
		// **これは「枠が満杯か」を1バイトも見ないので、余裕値の線を壊さない。**
		// **打ち切りを切っている機械では、この物差しが無い。**
		// **そのときは `agent_status` と `state_change_seq` だけで判断する**（`paneStopped`）。
		// **言えないことを理由に手放さないと、上限がその設定の機械で一度も効かない。**
		// **打ち切りの側と同じ門を先に置く**（issue #173）。
		// **`runIdleForTurnTimeout` は、この turn で hook を1件も受けていなければ
		// 経過を測らずに真を返す**（`beginTurn` が毎 turn そこを偽へ戻す）。
		// **門が無いと、指示を送った直後の run が「進んでいない」と読まれる。**
		// そこへ `agent_status` が2回続けて `idle` を返すと、
		// **枠が尽きてもいないのに、turn の開始から2巡回で担当を手放すことになる。**
		// **打ち切りの側は、同じ述語を `LastSeenAt` の門の後ろでしか呼んでいない。**
		// **`LastSeenAt` がゼロの run は、いまは存在しない**（`newRunState` が現在時刻を入れ、
		// 進める側しかない）。**それでも残す**（issue #173）。
		// **下の2つの門は、どちらもこの値からの経過を測る。**
		// **ゼロが入る経路が将来できたとき、1970年からの経過として通ってしまう。**
		// **通ると、着手した瞬間の run が「上限を超えた」と読まれて手放される。**
		if snap.LastSeenAt.IsZero() {
			continue
		}
		// **この門は「指示を送った直後の run を手放さない」ために在る**（issue #197）。
		//
		// **見るのは `LastBusyHookAt` である。`LastSeenAt` ではない**（issue #173）。
		// **`LastSeenAt` は、run を作った時点のほかに5箇所が進める**（`beginTurn` / `noteHook` /
		// `noteWorking` / `resetStallClock` / `clearWaitingQuota`）**が、
		// 最後の `clearWaitingQuota` は「枠が明けた」だけで、
		// この run が生きている証拠を1つも含まない。**
		// **`resetStallClock` は direct chat から作業中へ戻すときに進める**
		// （実装レビュー4周目の MEDIUM で数え上げに足した）。**あれは意図した動きで、
		// 戻った直後の run を `claude.turn_timeout_ms` ぶん守る。**
		// **5時間の枠が明けるたびに `claude.turn_timeout_ms`（既定1時間）ぶん再武装するので、
		// `weekly_wait_limit_minutes` に何を書いても手放しがそのぶん遠のく。**
		//
		// **`LastHookAt` でも代われない。**あちらは `SessionStart` と
		// `Notification`（`idle_prompt`）でも進む。**入力待ちで止まっている Claude Code は
		// 60秒ごとにそれを出す**ので（実測。設計 1-3）、**門が永久に開かなくなる。**
		//
		// **`LastBusyHookAt` は、turn を処理している間にしか出ない hook でだけ進む**
		// （`isBusyHook`。設計 3-80b）。**この門が本当に見たいものである。**
		//
		// **`AfterRunDone` の抜け道は消した**（5周目に足したもの）。
		// **あれは `clearWaitingQuota` が再武装させる問題への迂回で、
		// 根を直したので要らなくなった。**
		//
		// **1度も忙しい hook を受けていない run は、ゼロ値のままここを通る。**
		// **通してよい**（設計 3-27）。指示を送れば `UserPromptSubmit` が飛び、それは忙しい hook である
		// （`settings.go` が張る8種類のうちの1つ）。
		//
		// **ただし「指示を送った直後の run は必ずゼロ値ではない」とは書かない**
		// （実装レビュー7周目の LOW）。**`beginTurn` と1回目の hook のあいだは、
		// この門も下の `runIdleForTurnTimeout` も開く**（あちらは `hookSeenThisTurn` が偽のとき
		// 無条件に真を返す）。**そこを守るのは `paneStopped` だけである**
		// （`idle` か `done` を2巡回続けて読むまで手放さない）。**その帯は設計が「通してよい」と決めている。**
		if silence > 0 && !snap.LastBusyHookAt.IsZero() && now.Sub(snap.LastBusyHookAt) < silence {
			continue
		}
		if !stallOff && !o.runIdleForTurnTimeout(rs) {
			continue
		}
		// **打ち切りを切っている機械では、経過の床をここで置く**（issue #173）。
		//
		// **`claude.turn_timeout_ms` が0以下だと、上の2つの門がどちらも素通りになる。**
		// 残るのは `paneStopped` だけで、**turn と turn のあいだで `idle` に見えるだけの
		// 健全な run が、2巡回（既定60秒）で手放される。**
		// **`workspace_hooks.after_run` を書いていない機械では、そのとき push が走らない。**
		// **次に拾う機械は remote から作り直すので、push していない commit はその機械に見えない**
		// （この機械の worktree には残る）。
		//
		// **床には `weekly_wait_limit_minutes` を使う。**利用者が「1週間の枠をどれだけ待つか」
		// として書いた値であり、**新しい設定を増やさずに済む。**
		// **`WeeklyShortSince` は巡回のたびに控えている**ので、そのまま使える。
		//
		// **打ち切りが効いている機械では、この床は要らない。**上の2つの門が既に効いている。
		if stallOff {
			limit := time.Duration(o.cfg.RateLimit.WeeklyWaitLimitMinutes) * time.Minute
			if limit > 0 && (snap.WeeklyShortSince.IsZero() || now.Sub(snap.WeeklyShortSince) <= limit) {
				continue
			}
		}
		stopped, mine := o.paneStopped(ctx, rs, true)
		if !mine {
			// **この経路では二度と進まない run である**（`agent.get` を読めない、
			// または `working` / `blocked` / `unknown`）。**打ち切りに任せる。**
			// **飛ばすと、止める者が1人もいなくなる。**
			continue
		}
		if !stopped {
			// **止まったと確かめられていない。**次の巡回でやり直す。
			//
			// **この巡回だけ、打ち切りから守る**（issue #173）。
			// **守るのは「1回目の観測は必ず偽を返す」という2巡回ぶんの隙間だけである。**
			// **手放しを撃ったあとは、この集合では守らない。**撃って失敗し続ける run を守ると、
			// **打ち切りが1回も来ず、リトライも積まれず、`failure_state` へも落ちない。**
			// **pane とスロットを握ったまま、continuo を再起動するまで残る。**
			//
			// **ただし、撃った goroutine が終わらせる印を握っているあいだは、
			// 打ち切りのループが `terminalBusy` で飛ばす**（`checkStalls` の本体）。
			// 手放しは毎巡回、打ち切りより先に撃たれるので、**撃って見送る・失敗することが続く run は、
			// goroutine が戻るまでのあいだ、打ち切りからも外れ続ける。**
			// 続くのは GitHub へ読み書きできないあいだで、余裕が戻れば手放しの条件が外れて打ち切りが効く。
			handling[rs] = true
			continue
		}
		// **`shortKinds` は、判定に使ったこの写しから、ループの外で作ってある**（issue #173）。
		// **手放しの本体で読み直すと、判定した写しとログに出す数字が別々になる。**
		o.releaseBecauseQuotaWaitAsync(ctx, rs, shortKinds)
	}
	return handling
}

// paneStopped は「この run の pane が完全に止まっているか」を返す
// （設計 3-27。issue #197）。
//
// **人間の指示は「そのセッションのサブエージェントを含め完全停止するまで待って」である**
// （2026-09-06）。**2つとも満たしたときだけ「止まっている」とする。**
//
//	state_change_seq … 前に見た値から変わっていない（連番が 0 でない）
//	agent_status     … idle か done である
//
// **`agent_status` で `working` だけを弾くのでは足りない。**`unknown` は
// 「**agent は居るが herdr が状態を判定できない**」という意味であり（`internal/herdr/types.go`）、
// **確かめられていない。**`blocked` は人間の入力待ちなので、閉じると確認の画面ごと消える。
// **だから「止まっている」と言えるのは `idle` と `done` の2つだけである。**
//
// **`runningSubagentList()` は使えない。**一度は3つ目の条件にしたが、取り下げた。
//
// **あの一覧を空にする経路は4つあり、4つとも hook か次の turn で駆動する**
// （`docs/spec/turn_end_detect_mechanizm.md` の 3-8 に並べてある）。
//
//  1. 次の turn を始める（`runState.beginTurn`）
//  2. `SubagentStop` を受ける（`runState.noteSubagentStop`）
//  3. 待つ処理が残っていない `Stop`（`isEmptyStop`）が届く（`runstate.go` の `noteHook`）
//  4. `type` が `subagent` の申告が1件も無い `background_tasks` が届く（`Stop` に限らない。同じく `noteHook`）
//
// **枠待ちの最中は、4つとも起きない。**次の turn は枠が明けるまで送られず、hook も来ない。
// **つまり、枠が尽きた瞬間にサブエージェントが走っていた run は、一覧が永久に空にならず、
// この関数が二度と真を返さない。**手放しの仕組みが、いちばん効いてほしい場面で1回も動かなくなる。
//
// **サブエージェントは `agent_status` が受け持つ。**サブエージェントの出力も同じ pane へ出るので、
// **何かが動いているあいだ herdr は `working` を返す。**
// **`working` の決め方そのものは測ってある**
// （[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 3-4。
// herdr が当てた規則は `osc_title_working` で、端末タイトルのスピナー1文字を見ている）。
// **subagent が2つ走っている2分間は測ってある**（2026-09-29。同じ文書の 4-1 の限界(二)。60回とも `working` だった）。
// **測っていないのは「メインが完全に黙り、subagent だけが走っている瞬間」である**（同じ文書の6節）。
// **そこを測れていないので、`unknown` を「止まっている」に入れない形で安全側へ倒してある。**
//
// **herdr へ届かなければ「止まっていない」を返す。**確かめられないときは手放さない側へ倒す。
// この判定の先には GitHub への2回の書き込みと pane を閉じる操作がある。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// exceeded: この run が1週間の枠を待つ上限を超えているか。**偽で呼ぶのは「行き先を待つ」run だけである**
// （issue #262）。読めなかったときのログの文面が変わる（下の本体）。
// 戻り値: 完全に止まっていれば true。
// 戻り値の2つ目は「手放しの判定が面倒を見ている run か」である（issue #173）。
//
// **偽なら、打ち切りに任せる。**`agent.get` を読めない run と、`working` / `blocked` / `unknown` の run は、
// **手放しの経路では二度と進まない。**そこを打ち切りからも守ると、**止める者が1人もいなくなる。**
// **turn ループは総実行時間では打ち切らない**（`turn.go` の待ちの説明）ので、
// **その run は pane とスロットを握ったまま、continuo を再起動するまで残る。**
// **枠がいちばん苦しい局面で、打ち切りという最後の安全網が選択的に外れることになる。**
//
// **真になるのは `idle` か `done` を読めたときだけである。**
// **守りたいのは「1回目の観測は必ず偽を返す」という2巡回ぶんの隙間だけであり、それで足りる。**
func (o *Orchestrator) paneStopped(ctx context.Context, rs *runState, exceeded bool) (bool, bool) {
	agent, err := o.agentInfo(ctx, rs)
	if err != nil && !exceeded {
		// **上限を超えていない「行き先を待つ」run である**（issue #262）。
		// **「上限を超えていても手放しません」と書いてはならない。**超えていない。
		// **1回だけ出す印も使わない。**本当に超えたときに、そちらの1行が出なくなる。
		// 巡回のたびに出るので Debug にする。
		o.logger.Debug("画面の状態を読めないので、打ち切りの判定へ回します（行き先を待っている run）",
			"identifier", rs.issue().Identifier, "error", err)
		return false, false
	}
	if err != nil {
		// **run ごとに1回だけ出す**（issue #173。見送りの `Warn` と同じ理由）。
		// **人間が pane を閉じた run は、ここで永久に読めない。**
		// **`claude.turn_timeout_ms` が0以下だと打ち切りも来ないので、
		// 既定の30秒間隔で1時間に120行になる。**
		// **issue #173 が読めるようにしたいログを、そこで埋めることになる。**
		if rs.notePaneUnreadable() {
			// **「次の巡回でやり直します」と書いてはならない**（issue #173）。
			// **偽を2つ返すので、この run は `handling` に入らない。**
			// **同じ巡回の `checkStalls` が `agent.get` をもう1回叩き、同じ誤りを受け、
			// 枠待ちの印も立っていなければ、その場で打ち切る。**
			// **やり直す巡回は来ない。**そう書くと、来ない再挑戦を人間が待つ。
			o.logger.Info("画面の状態を読めないので、1週間の枠の上限を超えていても手放しません"+
				"（打ち切りの判定へ回します。この行は run ごとに1回だけ出します）",
				"identifier", rs.issue().Identifier, "error", err)
		}
		return false, false
	}
	// **読めたので、この文言の札を下ろす**（issue #173）。
	// **下ろさないと、attempt の序盤の1回の失敗が、その attempt のあいだ
	// 「画面の状態を読めない」を丸ごと黙らせる。**
	rs.clearPaneUnreadableWarned()
	if agent.AgentStatus != herdr.AgentStatusIdle && agent.AgentStatus != herdr.AgentStatusDone {
		return false, false
	}
	// **状態が変わっていれば、まだ動いている。**
	//
	// **`revision`（pane の版）と比べてはならない**（issue #173）。
	// **あれは画面を1バイトも見ていない。**herdr が増やすのは端末タイトルの本文が変わったときだけで、
	// **continuo の pane では issue の識別子で固定されるので永久に動かない。**
	// **実測（2026-09-08、herdr 0.8.2）で、働いている3つの pane が2分間ずっと `revision: 1` だった。**
	// **比べても常に「同じ」なので、この判定は実質「`agent_status` を2回読んだ」だけになっていた。**
	//
	// **`state_change_seq` は、その agent の状態が変わったときだけ刻み直される。**
	// **30秒あけた2回の読み取りの間に `working` の山が入っていれば、値が動くので気づける。**
	//
	// **`checkStalls` の側の時計（`LastSeenAt`）を進めてはならない。**進めると、
	// **手放しの門も打ち切りも「まだ閾値に達していない」と答え続け、
	// 止まった run を誰も片付けなくなる。**
	//
	// **だから、この判定は自分が読んだ連番だけを覚える。**
	// **2回続けて同じなら止まっている。**初回は必ず偽を返す。
	// **連番が0のとき**（連番を返さない herdr の版）**の門は、`noteQuotaProbe` が持っている。**
	// **ここには置かない**（issue #173）。**2箇所に書くと、呼ぶ側のほうが先に効いて
	// 呼ばれる側が死にコードになり、どちらが本物かを読む人が3つのコメントから探すことになる。**
	// **`noteQuotaProbe` が `(false, false)` を返すので、下の式は `(false, false)` になる。**
	// **結果は同じである。**
	stopped, first := rs.noteQuotaProbe(agent.StateChangeSeq)
	// **守るのは、1回目の観測を取った直後の1巡回だけである**（issue #173）。
	//
	// **3周目に「連番を読めたなら守る」へ広げたが、5周目に戻した。**
	// **広げると、連番が毎回変わる run が永久に守られる。**
	// 確認の画面を出しては消す agent は、巡回のたびに `idle` のまま連番だけが動く。
	// **手放しは2回続けて同じ連番を要るので成立せず、打ち切りも毎回飛ばされる。**
	// **その run は pane とスロットを握ったまま、continuo を再起動するまで残る。**
	//
	// **狭めたことで失うもの。**2回目の観測で連番が変わっていた run は、
	// **手放しではなく打ち切りで片付く。**
	// **それでよい。**`agent_status` が `idle`/`done` のまま無音の閾値を超えている run は、
	// **連番が動いていても「進んでいない」である**（`working` なら段1 が先に拾う）。
	// **打ち切りは pane を閉じてリトライを積み、理由のコメントを残す。**
	return stopped, stopped || first
}

// recordOrphanClosed は、印に入っていない worktree の pane を閉じたあとで、閉じた記録を書く（設計 3-85）。
//
// **書く前に、取り直した issue が worktree の置き場所と同じリポジトリのものかを確かめる**
// （`issueAgreesWithPath` と同じ照合。身元ファイルの `project_item_id` はエージェントが書き換えられるので、
// 照らさないと無関係の issue に記録が付く）。**agent 名は見ない。**担当continuo が別の continuo のときは書かない
// （`recordWorkerClosed`）。
//
// ctx: 呼び出しに適用するコンテキスト。
// worktreePath: worktree の絶対パス（走査で得た値）。
// identity: worktree の身元ファイル（ログに出す名前にだけ使う）。
// issue: 取り直した issue。
func (o *Orchestrator) recordOrphanClosed(
	ctx context.Context, worktreePath string, identity *workspace.Identity, issue tracker.Issue,
) {
	owner, repo, err := o.ws.OwnerRepoOf(worktreePath)
	if err != nil || !strings.EqualFold(issue.Owner, owner) || !strings.EqualFold(issue.Repo, repo) {
		o.logger.Warn("取り直した issue が worktree の置き場所と違うリポジトリなので、Claude Code を閉じた記録は書きません",
			"path", worktreePath, "置き場所", owner+"/"+repo,
			"取り直した issue", issue.Identifier, "project_item_id", identity.ProjectItemID)
		return
	}
	o.recordWorkerClosed(ctx, issue)
}

// closeOrphanPane は印に入っていない worktree に付いている pane を閉じる
// （設計 3-9 の手順7b）。
//
// **閉じないと、次の巡回で同じ worktree に2つ目の Claude Code が立つ。**
//
// **身元ファイルの `herdr_workspace_id` を宛先にしてはならない。**身元ファイルは
// worktree の直下にあり、その worktree ではエージェントが `--permission-mode auto`（既定）で
// 動く（設計 3-16 の段9）。**つまりこの値はエージェントが書き換えられる。**
// 書き換えられた値をそのまま `pane.close` へ渡すと、**同じ機械で走っている別の run の
// Claude Code を turn の途中で殺せる。**
//
// **そこで身元ファイルを1つも使わず、herdr 自身に答えさせる。**`pane.list` を絞り込みなしで
// 引き、**pane の `cwd` がこの worktree のパスと同じ場所を指すものだけ**を閉じる。
// worktree のパスは封じ込め検査（設計 3-20）を通った置き場所の内側の実体であり、
// エージェントには書き換えられない。**照合はシンボリックリンクを解決してから行う**
// （置き場所は解決済みだが、pane の cwd は起動時の文字列がそのまま入りうる。設計 3-4 の段4）。
//
// **閉じる集合（設計 3-83f）に入っている worktree では、agent 名の無い pane も閉じる**（`includeUnnamed`）。
// **そのときは、その worktree を開いている herdr workspace の pane も cwd を問わず閉じる。**門4（設計 3-83c）と
// 同じ見方である。workspace は `workspace.list` の `checkout_path` で引くので、これも身元ファイルを使わない。
// **閉じ損ねたら WARN を1行出し、偽を返す。**呼び出し側は集合に残して次の巡回でやり直す
// （黙って着手されない issue を作らないため）。
//
// **閉じた枚数も返す**（設計 3-85）。1枚も無かったときも「全部閉じられた」は真なので、
// 閉じた記録を書くかはそれだけでは決められない。**その pane は既に無かった（`pane_not_found`）は、
// 閉じられたものとして数える。**
//
// ctx: 呼び出しに適用するコンテキスト。
// worktreePath: 対象の worktree の絶対パス（走査で得た値）。
// identity: worktree の身元ファイル（**ログに出す issue の名前にだけ使う**）。
// includeUnnamed: 真なら agent 名の無い pane も閉じる。
// 戻り値の1つ目: 閉じるべき pane を全部閉じられたら true（1枚も無かったときも true）。
// 戻り値の2つ目: 閉じた pane の枚数。
func (o *Orchestrator) closeOrphanPane(
	ctx context.Context, worktreePath string, identity *workspace.Identity, includeUnnamed bool,
) (bool, int) {
	want, ok := resolvePath(worktreePath)
	if !ok {
		// 解決できないパスは突き合わせの対象から外す（設計 3-4 の段4 と同じ判断）。
		o.logger.Warn("worktree のパスを解決できないので pane は閉じません",
			"identifier", identity.IssueIdentifier, "path", worktreePath)
		return false, 0
	}
	list, err := o.herdr.PaneList(ctx, herdr.PaneListParams{})
	if err != nil {
		o.logger.Warn("pane の一覧を取れないので pane は閉じません",
			"identifier", identity.IssueIdentifier, "path", worktreePath, "error", err)
		return false, 0
	}
	// **閉じる集合の worktree では、その worktree を開いている herdr workspace の pane も閉じる**（設計 3-83c の門4・3-83f）。
	// 着手の段8 の `resolvePane` は、workspace の中の1枚を cwd を見ずに使う。cwd だけで探すと、人間がその
	// workspace の pane で別のディレクトリへ移っていたときに閉じ損ね、そのシェルへ `agent.start` が届く。
	// **通常の道（`includeUnnamed` が偽）では `workspace.list` を投げない**（3-9 の手順7b は変えない）。
	worktreeWorkspaces := map[string]bool{}
	if includeUnnamed {
		workspaces, err := o.herdr.WorkspaceList(ctx)
		if err != nil {
			o.logger.Warn("workspace の一覧を取れないので pane は閉じません",
				"identifier", identity.IssueIdentifier, "path", worktreePath, "error", err)
			return false, 0
		}
		for _, ws := range workspaces.Workspaces {
			if ws.WorkspaceID == "" || ws.Worktree == nil || ws.Worktree.CheckoutPath == "" {
				continue
			}
			if got, ok := resolvePath(ws.Worktree.CheckoutPath); ok && got == want {
				worktreeWorkspaces[ws.WorkspaceID] = true
			}
		}
	}
	allClosed := true
	closed := 0
	for _, p := range list.Panes {
		if p.Agent == "" && !includeUnnamed {
			continue
		}
		got, ok := resolvePath(p.Cwd)
		if (!ok || got != want) && !worktreeWorkspaces[p.WorkspaceID] {
			continue
		}
		o.logger.Warn("印に入っていない worktree に生きた pane があったので閉じます",
			"identifier", identity.IssueIdentifier, "pane_id", p.PaneID, "cwd", p.Cwd,
			"agent 名が無くても閉じる", includeUnnamed)
		if _, err := o.herdr.PaneClose(ctx, herdr.PaneCloseParams{PaneID: p.PaneID}); err != nil {
			if paneAlreadyGone(err) {
				// **その pane はもう無い。**閉じられたものとして数える（設計 3-85）。
				closed++
				continue
			}
			o.logger.Warn("pane を閉じられませんでした（次の巡回でやり直します）", "pane_id", p.PaneID, "error", err)
			allClosed = false
			continue
		}
		closed++
	}
	return allClosed, closed
}

// checkStalls は stall を判定する（設計 3-21 / 3-27 の評価順）。
//
// **測るのは「hook が届かず、`agent_status` も `working` でない時間」であって、turn の総実行時間ではない。**
// `SPEC.md` 10.6 は `turn_timeout_ms` を *"maximum silence interval while a turn stream is
// active; each app-server output resets it, so it is not a total turn runtime cap"*
// （turn の流れが動いている間の最大の沈黙の間隔。app-server の出力ごとにリセットされる。
// 総実行時間の上限ではない）と定めている。continuo には app-server が無いので、
// **「app-server の出力」に相当するものを herdr の `agent_status` で測る**
// （[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 4-1。issue #173）。
// **`revision`（画面の版）ではない。**あれは continuo の pane では永久に動かない（3-2）。
//
// **時計が動いていない run について、上から順に見る。**
//
//  1. `agent_status` が `working` か（agent.get）
//     → `working` なら時計を起こし直す。**1つの turn に何時間かかっていても打ち切らない**
//  2. `working` ではない。枠待ちか（percent が 100 かつ この run から hook が来ていない）
//     → 枠待ちなら「時計を止めている」標識を付けて終わり。**殺さない**
//  3. 枠待ちでもない
//     → worker を止め、リトライを積む
//
// **段1 を段2 より前に置く。順番を入れ替えてはならない**（設計 3-27。issue #197）。
// **枠待ちの条件は「長い1つのツール呼び出し」と区別できない。**
// 後ろに置くと、**正常に走っている run が枠待ちと名乗り、stall の時計が止まったまま戻らない。**
//
// **枠待ちの run は判定そのものを飛ばす**（`WaitingQuota` が立っている間は時計が止まっている）。
// **`LastSeenAt` は進めない**（進めると、枠が明けたあとに「最後に動いていた時刻」が分からなくなる）。
//
// **`claude.turn_timeout_ms` が 0 以下なら判定そのものを行わない**（`SPEC.md` 8.4 の
// *"If stall_timeout_ms <= 0, skip stall detection entirely"*）。
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) checkStalls(ctx context.Context) {
	// **1週間の枠を待つ上限は、打ち切りの判定を切っていても効かせる**（設計 3-27。issue #197）。
	// **下の `silence <= 0` より前に呼ぶ。**`claude.turn_timeout_ms` が 0 以下でも
	// **枠待ちの印は立つ**（`isQuotaWaiting` は hook を1件も受けていない run では
	// 無音の長さを見ない）。**あとに置くと、その設定の機械で上限が一度も効かない。**
	//
	// **枠の写しは、この巡回で1回だけ読む**（設計 3-27。issue #197）。
	// **手放しの側と、下の `noteWeeklyShort` の側で別々に読んではならない。**
	// `OnStatusline` は statusline の受け口の goroutine から、mutex を取って保管値を差し替える
	// （`pollAPI` は巡回の先頭で、この関数と同じ goroutine から呼ばれるので、並行にはならない）。
	// **2回のあいだに差し替わると、片方が控えた「余裕が無くなった時刻」を、もう片方が消しうる。**
	//
	// **だから `readQuota` が写しを1回のロックで返す**（実装レビュー6周目の MEDIUM。issue #262 で `quotaForPoll` から替えた）。
	// **`quotaSnapshot` と `quotaForBid` を続けて呼ぶ形へ戻してはならない。**
	// **あれは別々にロックを取るので、この不変条件を破る。**
	now := o.now()
	// **3つの写しを1回の錠で取る**（issue #262）。`stale` と `fresh` は、今の `quotaForPoll` の
	// 2つと同じものである。`usable` は、マージンを切ったかの判定（`margin-status` と
	// 「行き先を待つ」run）が使う（設計 3-27a）。
	reads := o.readQuota()
	quotaSnap, quotaFresh := reads.stale, reads.fresh
	// **`margin-status` を巡回のたびに書き直す**（issue #262）。Claude Code は作業の区切りでこれを読み、
	// マージンを切っていれば自分で切り上げる。**下の `silence <= 0` より前に置く。**
	// 打ち切りを無効にしている機械でも、書き直さないと `expires_at` が過ぎて Claude Code が信じなくなる。
	o.writeMarginStatus(reads.usable)
	// **「行き先を待つ」run の行き先を決め直す**（issue #262。設計 3-27a の巡回の側の段1〜2）。
	// **手放し（`releaseQuotaWaitExceeded`）より前に置く。**リセットされた run や `Blocked` に当たる run を、
	// 手放しの判定より先に外すためである。**`silence <= 0` より前に置く**（打ち切りを無効にしている機械でも動かす）。
	o.reconcileAwaitDestination(ctx, reads.usable, now)
	// **手放しと、その起点の記録にだけは、新しさを問う写しを渡す**（設計 3-27。実装レビュー3周目の HIGH）。
	//
	// **設計 3-27 が「判定に使う枠の写しは、直前の読み取りに成功しているものだけである。
	// 資格情報が切れて写しが凍っている機械は、1件も手放さない」と決めている。**
	// **3-77i の「最後に読めた値を使い続ける」は「止める」側の判断で、
	// 手放しは pane を閉じて担当を外す不可逆な操作なので、同じ向きに倒してはならない。**
	//
	// **09:00 に資格情報が切れた機械は、そのときの「週次100%」を1日中返し続ける。**
	// **倒すと、その機械が抱えている run を毎巡回で1件ずつ手放す。**
	// **口座を切り替えた機械では、実際の枠は回復している。**
	//
	// **印を外す側（`clearQuotaWaitWhenBack`）と立てる側（`isQuotaWaitingWith`）は、
	// いまのまま新しさを問わない。**あちらは不可逆ではなく、
	// **止めると印が永久に残る**（1周目の MEDIUM）。
	releasing := o.releaseQuotaWaitExceeded(ctx, quotaFresh, now)
	// **時刻を取り直す**（issue #173）。
	// **`releaseQuotaWaitExceeded` は run ごとに herdr を1回叩く。**
	// `herdr.read_timeout_ms`（既定5000ミリ秒）まで待つので、
	// **run が12件あれば60秒経っていることがある。**
	// **そのまま使うと、下で書く時計が全部その秒数だけ古くなる。**
	//
	// **写しのほうは取り直さない**（実装レビュー5周目の LOW）。
	// **残りがある。**その60秒のあいだに期限が切れた期間は、この巡回の写しにはまだ入っている
	// （`snapshotOf` は読んだ時点の時計で除くため）。**だから枠待ちの印が1巡回ぶん遅れて外れる。**
	// **それでも取り直さない。**2回読むと、こちらが「余裕が無い」と控えた時刻を、
	// **並行して走る `OnStatusline` が差し替えた写しで「余裕がある」と消しうる。**
	// **遅れは次の巡回（既定30秒）で解ける。消えた時刻は戻らない。**
	now = o.now()

	// **余裕が無くなった時刻は、枠待ちの印の有無によらず、巡回のたびに控える**（設計 3-27）。
	// **`weeklyWaitExceededWith` の中だけで控えてはならない。**
	// **あれは3つの早戻りを持つ**（写しが nil／上限が0以下／余裕の無い1週間の枠が無い）。
	// **とくに3つ目は「余裕が戻った巡回」なので、そこで消せないと永久に残る。**
	// **「印が立っている run しか通らない」と書いていた時期があるが、それは誤りである**
	// （2026-09-29 に直した。**この判定は印を1バイトも読まない**）。
	// **消されないと、何日か普通に動いたあと1週間の枠の余裕がもう一度無くなったときに、
	// 何日も前の時刻との差で「上限を超えた」と判定し、1分も待たずに手放す。**
	//
	// **下の `silence <= 0` の門より前に置く。**`claude.turn_timeout_ms` を0以下にしている
	// 機械では、あとに置くと**この記録も走らない。**
	// **読めなくなった写しでは控えない**（issue #197）。
	// **nil の写しは「余裕がある」と答えるので、そのまま控えると
	// `WeeklyShortSince` がゼロへ戻り、経過で測る道が閉じる。**
	// **手放しの側が同じ理由で拒んでいるものを、こちらだけ受け入れてはならない。**
	//
	// **新しさも問う**（実装レビュー3周目の HIGH）。**手放しと同じ写しを使う。**
	// **ここだけ古い写しを受け入れると、凍った写しで起点が進み続け、
	// 次に値が1度読めた瞬間に「上限を超えた」と判定して手放す。**
	// **手放しへ新しさを求めた意味が無くなる。**
	//
	// **残りがある**（実装レビュー7周目の LOW）。**`rate_limit.refresh_interval_ms` を
	// `rate_limit.poll_interval_ms` より大きく引き延ばした機械では、
	// `weekly_scoped` の仮の期限が切れて写しから落ちても、写しはまだ「新しい」と判定される。**
	// **そのとき `noteWeeklyShort(false, …)` が起点を0へ戻すので、経過の時計が振り出しへ戻る。**
	// **`weekly_scoped` は `resets_at` を `null` で返すので、経過で測る枝しか無い。**
	// **だから usage API が繰り返し落ちる機械では、上限が効かないまま先延ばしされうる。**
	// **倒れる向きは安全側である**（手放さずに担当を保つ）。
	// **既定値（どちらも300000ミリ秒）では、新しさが仮の期限より30秒早く切れるので窓は開かない。**
	//
	// **判定は門の中で作る**（issue #173）。**外に出すと、写しが古い巡回でも
	// 枠の一覧を走査して closure を2つ確保することになる。**捨てる値である。
	if quotaFresh != nil {
		// **余裕の無い1週間の枠があるかを、同じ写しから見る。**
		weeklyShort := quotaFresh.AnySelected(handoff.ShortWeekly(o.bidMargins(now)))
		for _, rs := range o.snapshotRuns() {
			rs.noteWeeklyShort(weeklyShort, now)
		}
	}

	// **枠が明けた run の印を外すのも、`silence <= 0` より前で行う。**
	// **あとに置くと、`claude.turn_timeout_ms` を0以下にしている機械では、
	// 一度立った印を外す者が1人もいなくなる**（下の `clearQuotaWaitWhenBack` の説明）。
	// **印を外す側は、写しが古くても走らせる**（issue #173）。
	//
	// **立てる側と外す側で、非対称にしてはならない。**
	// **立てる側**（下の段2 の `isQuotaWaitingWith`）**にも、古い写しの門は置いていない。**
	// **どちらも、最後に読めた値をそのまま使う**（6周目に決着させた。設計 3-77i）。
	// **手放しだけは別で、新しさを問う**（設計 3-27。上の `readQuota` の理由）。
	// **片側だけ止めると、古い写しで立った印を誰も外せなくなる。**
	// **資格情報が切れた機械は、切れる直前の値を1日中返す。**
	// **その値が100%だったら、待っている run の打ち切りの時計が永久に止まる。**
	//
	// **外すのは安全な向きである。**外して困るのは「まだ枠が尽きているのに時計が動く」ことだけで、
	// **そのとき run は打ち切られてリトライを積む。**握ったまま残るよりはるかに軽い。
	o.clearQuotaWaitWhenBack(quotaSnap, now)

	silence := time.Duration(o.cfg.Claude.TurnTimeoutMs) * time.Millisecond
	if silence <= 0 {
		return
	}

	for _, rs := range o.snapshotRuns() {
		snap := rs.snapshot()
		if snap.DirectChatMode {
			// **人間が画面の前にいる**（設計 3-83）。**画面が止まっていても打ち切らない。**
			// 打ち切ると `failure_state` へ落ちて Status がdirect chat から外れ、
			// **direct chat を抜けた次の巡回で pane が閉じる。**
			continue
		}
		if snap.WaitingQuota {
			// **印の出し入れは、上の `clearQuotaWaitWhenBack` が済ませている。**
			// **上限は上の `releaseQuotaWaitExceeded` が見ている。**ここでは見ない。
			continue
		}
		// **別の経路が終わらせている最中の run は飛ばす**（issue #173）。
		// **手放しを撃った run は、その goroutine が印を握っている。**
		// **ここで `agent.get` を叩くと、閉じたばかりの pane に当たって
		// 「agent の状態を読めませんでした（止まったものとして扱います）」を出す。**
		// **手放した run について、その文面は嘘である。**
		// **`handling` へ入れて守るのではない**（撃ったあとも守ると、
		// 撃って失敗し続ける run が永久に守られる）。**握られている間だけ飛ばす。**
		if rs.terminalBusy() {
			continue
		}
		if releasing[rs] {
			// **手放しの対象である**（issue #173）。**打ち切ってはならない。**
			// **枠待ちの印は使用率100でしか立たない**ので、90〜99%の帯の run はここまで落ちる。
			// **手放しは2回続けて同じ連番を見る必要があり、1回目の観測では必ず「まだ」と答える。**
			// **飛ばさないと、打ち切りが毎回先に殺し、手放しが1回も成立しない。**
			// **枠が足りないだけの issue が `failure_state` へ落ちる**——
			// **issue #173 が直そうとしている症状そのものである。**
			continue
		}
		if !snap.BackoffUntil.IsZero() && now.Before(snap.BackoffUntil) {
			continue
		}
		if snap.AgentName == "" || snap.LastSeenAt.IsZero() {
			continue
		}
		if now.Sub(snap.LastSeenAt) < silence {
			continue
		}

		// 1. agent.get で agent の状態を取り、`working` なら待ち続ける。
		//
		// **`working` は、長い1回のツール呼び出しの最中でも返る**
		// （[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 4-1。
		// `go test` を走らせながら2秒おきに60回読み、**60サンプル全部が `working` だった**）。
		// **「1つの指示に何時間かかっても打ち切らない」という約束を果たす唯一の信号である。**
		//
		// **`revision`（pane の版）を見てはならない**（issue #173）。
		// **あれは画面を1バイトも見ていない。**herdr が増やすのは端末タイトルの本文が変わったときだけで、
		// **continuo の pane では issue の識別子で固定されるので永久に動かない。**
		// **実測で、働いている3つの pane が2分間ずっと `revision: 1` だった。**
		// **つまり、この段は1度も発火していなかった。**
		//
		// **`state_change_seq` も見てはならない。**`working` が続く間は動かないので、
		// **長いツール呼び出しでは `revision` と同じく発火しない。**
		// **そのうえ、状態が往復する run では毎回動くので、永久に打ち切れなくなる。**
		//
		// **枠待ちの判定より前に置く**（設計 3-27。issue #197）。
		// **枠待ちの条件は「使用率が100」と「hook が来ていない」の2つで、
		// 「枠を待っている」と「長い1つの仕事をしている」を区別できない。**
		// hook はツールが終わってから飛ぶので、**1時間を超える1回のツール呼び出しの
		// 最中は1件も来ない。**そこへ週次の枠が満杯だと条件が両方そろい、
		// **正常に走っている run を枠待ちと名乗らせて stall の時計を止める。**
		// **後ろに置くと、その run は本当に固まっても誰にも止められない。**
		//
		// **時計を進めるのは `working` のときだけである。**
		// **`working` の run は、そもそも枠待ちではない。**
		// だから「枠待ちの run は `LastSeenAt` を進めない」という約束は破れない。
		// **ここで読み直す**（issue #173）。
		// **手放しの判定が読んだ写しを使い回してはならない。**
		// **あちらは run ごとに herdr を待つので、最後の run では60秒前の写しになりうる。**
		agent, err := o.agentInfo(ctx, rs)
		if err == nil && agent.AgentStatus == herdr.AgentStatusWorking {
			rs.noteWorking(now)
			o.logger.Info("agent が working なので待ち続けます（turn の総実行時間では打ち切りません）",
				"identifier", snap.Identifier,
				"agent_status", string(agent.AgentStatus))
			continue
		}
		if err != nil {
			o.logger.Warn("agent の状態を読めませんでした（止まったものとして扱います）",
				"identifier", snap.Identifier, "error", err)
		}

		// 2. 動いていない。枠待ちかを見る。
		// **古い写しでも立てる**（issue #173。上の `clearQuotaWaitWhenBack` と同じ理由）。
		if o.isQuotaWaitingWith(quotaSnap, rs) {
			// **ここでは手放さない**（人間の決定。2026-09-06。issue #197）。
			// **走っている run の手放しの入口は `releaseQuotaWaitExceeded` の1本だけである。**
			// **ここで何もしなくても、次の巡回でそちらが拾う**（そちらは枠待ちの印を見ない）。
			// **遅れるのは巡回1回ぶん（既定30秒）である。**
			//
			// **2箇所に置いてはならない。**片方だけが直る形になり、
			// **同じ問いに違う答えが返る**（それがこの issue の元の症状である）。
			resetAt, _ := o.quotaResetAtOf(quotaSnap)
			rs.setWaitingQuota(resetAt)
			o.logger.Info("枠待ちと判定したので stall の時計を止めます",
				"identifier", snap.Identifier, "resets_at", resetAt)
			continue
		}

		// 3. `working` でも枠待ちでもないまま閾値を超えた。worker を止め、リトライを積む。
		// **「版が止まったまま」ではない**（issue #173）。**画面の版を見る形は消した。**
		// **同期で呼んではならない**（設計 3-8）。打ち切りになった場合は 3-25 の9段を
		// 通り、`agent.prompt` の待ち受けで既定1時間返らない。
		o.abandonRunAsync(ctx, rs, o.stalledReason(snap, agent, err, now, reads))
	}
}

// stalledReason は「`agent_status` が `working` にならないまま閾値を超えた」ときに
// 人間へ見せる文面を作る
// （設計 3-34b の形。何が起きたか →【確かめ方】→【よくある原因】→【対処】）。
//
// **`herdr agent read` を案内してはならない**（設計 3-34b）。この文面を載せたコメントの
// 直後に `pane.close` を呼ぶので、人間が読むときには agent が消えている。
//
// snap: 対象の run の写し。
// agent: agent.get が返した情報。**読めなかったときも `AgentStatus` は `unknown` で届く**
// （`agentInfo` が誤りのときにそう埋めて返す）。読めたかどうかは getErr で見分ける。
// getErr: agent.get の誤り。読めたときは nil。
// now: いまの時刻。
// reads: この巡回で1回だけ読んだ写し（1行目の末尾に足す使用率の1文に使う。issue #273）。
// 戻り値: issue のコメントとログに載せる理由の文字列。
func (o *Orchestrator) stalledReason(snap runSnapshot, agent herdr.Agent, getErr error, now time.Time, reads quotaReads) string {
	// **`agent.get` が誤りを返したときは、状態を1つも読めていない。**
	// **「`working` ではありませんでした」とも「`unknown` でした」とも書かない**
	// （実装レビュー2周目と3周目の LOW）。読めていない観測を言い切ることになる。
	//
	// **状態が空かどうかで見分けてはならない**（実装レビュー4周目の LOW）。
	// **`agentInfo` は誤りのとき、状態を空ではなく `unknown` にして返す。**
	// 空で見分けると、誤りの経路がこの枝を通らず、「そのとき見た状態: unknown」と書くことになる。
	// **誤りそのものを見る。**
	observed := "herdr へ状態を聞いたところ `working` ではありませんでした（そのとき見た状態: " +
		string(agent.AgentStatus) + "）。"
	if getErr != nil || agent.AgentStatus == "" {
		observed = "herdr へ状態を聞きましたが、読めませんでした（herdr が答えなかったか、agent が居ませんでした）。"
	}
	// **「一度も working になりませんでした」と書いてはならない**
	// （[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 4-1）。
	// **`agent.get` を読むのは、無音が閾値を超えた巡回だけである。**`working` が返れば
	// `noteWorking` が時計を起こし直して巡回を抜けるので、**ここへ落ちてくる run は
	// 「閾値を超えたあと、初めて `working` 以外を読んだ」1サンプルしか持っていない。**
	// **持っていない観測を文面に書くと、読んだ人は herdr か Claude Code の側を疑って原因を探す**
	// （5-1 の 2026-08-27 と同じ形の誤りである）。
	//
	// **そのままコピーして叩けるコマンドにする。**worktree のパスを埋め込まないと、
	// 読んだ人はまず「どこで叩くのか」を探すところから始めることになる。
	// **持っていないものは案内しない。**着手の途中で落ちた run は worktree も
	// 会話の記録も持っておらず、その行は【調べるところ】にも出ない（3-34b）。
	var parts []string
	if snap.WorktreePath != "" {
		parts = append(parts, fmt.Sprintf(
			"次のコマンドで、作業がどこまで進んでいたかを見てください。\n"+
				"```sh\ngit -C %q status\ngit -C %q log --oneline -5\n```",
			snap.WorktreePath, snap.WorktreePath))
	}
	if snap.TranscriptPath != "" {
		parts = append(parts,
			"下記の「Claude Code の会話の記録」を開き、末尾で何をしていたかを見てください。")
	}
	check := strings.Join(parts, "\n")
	if check == "" {
		// **worktree も会話の記録もまだ無い**（着手の途中で画面が止まった）。
		// 見に行ける場所が1つも無いので、次の巡回で何が起きるかだけを伝える。
		check = "この run は worktree も会話の記録もまだ持っていません。" +
			"continuo は pane を閉じ、リトライの回数が残っていれば着手からやり直します。"
	}
	// **そのとき continuo が持っていた使用率を、1行目の末尾に載せる**（issue #273）。
	// 打ち切られた issue を開いた人が、レートリミットが関係していたのかを判断できるようにする。
	// **値は、この巡回で1回だけ読んだ使える値である。**中で読み直さない。
	quotaSentence, quotaUnread := o.quotaSentenceForStall(reads, now)
	quotaCause := ""
	if quotaUnread {
		quotaCause = " / レートリミットに達していたが、continuo が使用率を読めていなかった"
	}
	return fmt.Sprintf(
		"continuo は herdr へ `agent.get` を投げて Claude Code の状態（`agent_status`）を見ています。"+
			// **「hook が1件も届かなかった」と書いてはならない**（issue #173）。
			// **測っているのは `LastSeenAt` で、あれは hook のほかに
			// turn を送った・枠待ちを外した・`working` を見たでも進む**（`LastSeenAt` の説明）。
			// **枠待ちが明けた61分後に固まった run は「61分のあいだ hook が届かなかった」と
			// 名乗るが、明ける直前までは届いていたかもしれない。**
			// **読んだ人を hook の socket の調査へ走らせることになる。**
			"%s のあいだ、この run が進んだ形跡がありませんでした。%s"+
			"**止まったものと判断して打ち切りました。**%s"+
			"\n【確かめ方】%s"+
			"\n【よくある原因】確認の画面が出て人間の入力を待っていた / "+
			"応答の来ない相手を待ち続けていた / エージェントが応答を返し終えたまま次の指示を待っていた%s。"+
			"\n【対処】原因を直してから Status を着手待ちへ戻してください。"+
			"何も動かないまま待つ時間は WORKFLOW.md の `claude.turn_timeout_ms` で変えられます"+
			"（いまは %d ミリ秒）。**この値は turn の総実行時間の上限ではありません。**"+
			"`agent_status` が `working` である限り、1つの指示に何時間かかっても打ち切りません。",
		formatDuration(now.Sub(snap.LastSeenAt)), observed, quotaSentence,
		check, quotaCause, o.cfg.Claude.TurnTimeoutMs)
}

// formatDuration は経過時間を人間が読める日本語にする（`1時間3分` の形）。
//
// **`time.Duration.String()` を人間に見せない。**`1h3m0.5s` は読み手に伝わらない。
//
// d: 表す長さ。負なら 0 として扱う。
// 戻り値: 日本語の長さ（1分未満は「1分未満」）。
func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Minute)
	if total < 1 {
		return "1分未満"
	}
	if total < 60 {
		return fmt.Sprintf("%d分", total)
	}
	if total%60 == 0 {
		return fmt.Sprintf("%d時間", total/60)
	}
	return fmt.Sprintf("%d時間%d分", total/60, total%60)
}

// reconcileAwaitDestination は、「行き先を待つ」印の立った run の行き先を決め直す
// （issue #262。設計 3-27a の巡回の側の段1〜2）。
//
// **巡回のたびに、`checkStalls` の頭（`silence <= 0` の早い戻りより前）で呼ぶ。**
// 打ち切りを無効にしている機械でも、印を下ろしたり `Blocked` へ戻したりできるようにするためである。
//
//	direct chat のあいだ                     … 何もしない（入れたときに印は下りている）
//	この run を終わらせる処理が走っている     … 何もしない（巡回の手放しが担当を外そうとしているなど）
//	使用率を読めていない（使える値が無い）     … 印を下ろし、作業へ戻す（設計 3-77i）
//	Claude Code が動けない（使用率100%）      … 何もしない（リセットを待つ。担当を外すかは巡回の手放しが見る）
//	マージンを切った期間がもう無い             … 印を下ろし、作業へ戻す
//	行き先が Blocked                          … 印を下ろし、Status を Blocked へ動かす
//	行き先が「行き先を待つ」のまま             … 何もしない（担当を外すのは巡回の手放し）
//
// **作業へ戻すときは、60分の打ち切りの時計を今に引き直してから `NeedsPrompt` を立てる。**
// 引き直さないと、同じ巡回の後ろの打ち切りが、turn ループを起こし直す前に「固まった」として打ち切る。
// 同じ巡回の後ろの `wakeRuns` が turn ループを起こし、そのときの `buildTurnText` が指示を決める。
//
// **使える値は、リセットの時刻を過ぎた期間を含まず、最後に読めてから30分は残る。**
// だからリセットの直後の数分（新しい値が無い）にも、印は下りない。
//
// ctx: 呼び出しに適用するコンテキスト。
// usable: この巡回で1回だけ読んだ使える値。
// now: いまの時刻。
func (o *Orchestrator) reconcileAwaitDestination(ctx context.Context, usable *ratelimit.Snapshot, now time.Time) {
	for _, rs := range o.snapshotRuns() {
		snap := rs.snapshot()
		if !snap.AwaitDestination || snap.DirectChatMode {
			continue
		}
		if rs.terminalBusy() {
			continue
		}
		// **バックオフ中の run は飛ばす**（巡回のほかの段と同じ門）。打ち切られてバックオフに入った run は、
		// 明けると `redispatch` が着手し直す。ここで `Blocked` へ戻すと、終わらせる処理と着手し直しが同じ issue で重なる。
		// **やり直しの新しい試行は、印を下ろして最初の turn で判定し直す**（`beginAttempt`）。
		if !snap.BackoffUntil.IsZero() && now.Before(snap.BackoffUntil) {
			continue
		}
		if usable == nil {
			o.returnFromAwaitDestination(rs, now, "使用率を読めていない（最後に読めてから30分を過ぎたか、期間が全部リセットされた）ので、止めずに作業へ戻します")
			continue
		}
		if usable.AnySelected(handoff.CannotWork()) {
			continue
		}
		switch handoff.Decide(usable, o.bidMargins(now), o.weeklyWaitLimit(), now, handoff.PhaseRunning) {
		case handoff.DestNone:
			o.returnFromAwaitDestination(rs, now, "マージンを切った期間がもう無いので、作業へ戻します")
		case handoff.DestBlocked:
			// **今の `finishRunAsync` と同じ組み立てで終わらせる。**`finishRun` を呼ばないのは、
			// 中の `claimTerminal` が、先に取った権利を「ほかが取っている」と読んで何もせずに戻るためである。
			// **権利を取れたときだけ印を下ろす。**取れなければ、印を立てたまま次の巡回で引き直す。
			if rs.beginTerminal() != terminalClaimed {
				continue
			}
			rs.clearAwaitDestination()
			rs.takeNeedsPrompt()
			reason := o.marginCutBlockedReason(usable)
			o.logger.Info("行き先を待っていた run の行き先が Blocked に変わったので、Status を戻します",
				"identifier", snap.Identifier, "マージンを切った期間", o.marginCutKinds(usable))
			o.wg.Add(1)
			go func() {
				defer o.wg.Done()
				o.finishRunClaimed(ctx, rs, o.cfg.Tracker.FailureState, reason)
			}()
		}
	}
}

// returnFromAwaitDestination は、「行き先を待つ」印を下ろして作業へ戻す（issue #262）。
//
// rs: 対象の run。
// now: いまの時刻（60分の打ち切りの時計を引き直す）。
// why: ログに出す理由。
func (o *Orchestrator) returnFromAwaitDestination(rs *runState, now time.Time, why string) {
	if !rs.clearAwaitDestination() {
		return
	}
	rs.resetStallClock(now)
	rs.setNeedsPrompt()
	o.logger.Info("行き先を待っていた run の印を下ろしました。"+why,
		"identifier", rs.issue().Identifier)
}
