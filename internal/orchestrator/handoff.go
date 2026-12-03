package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/ratelimit"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// maxHandoffFetchesPerPoll は、1回の巡回で持ち回りのためにコメントを読む issue の数の上限である
// （設計 3-77a）。
//
// **上限を置かないと、巡回が返らなくなる。**担当continuo が空の候補1件につき
// `FetchAllComments` が走り、コメントの多い issue では最大 maxCommentPages 回の
// GraphQL になる。**入札に負け続ける機械は空きスロットを埋めないので、
// `dispatchCandidates` のループは候補の最後まで止まらない。**
// 104件のカンバンでは、30秒の巡回1回が数百リクエストになる。
//
// **使い切ったらその巡回は打ち切る。**候補はカンバンの並び順で来るので、
// **上から順に見ることは保たれる。**次の巡回で続きを見る。
const maxHandoffFetchesPerPoll = 10

// quotaReleaseWriteBudget は、1週間の枠の上限で担当を手放すときに GitHub へ書く上限である
// （設計 3-27。issue #197）。
//
// **`herdr.read_timeout_ms`（既定5秒）を使い回さない。**あちらは socket の応答を待つ上限で、
// **GraphQL を2本（担当continuo の値を空にする・`released` を書く）投げるには足りない。**初回は
// `gh` の持ち主の取得も乗る。**足りないと毎巡回でやり直し、run はスロットと pane を握ったまま残る。**
//
// **30秒にする。**`internal/ratelimit` が HTTP の全体の上限に使っている値と同じで、
// **GitHub が遅いときの1回ぶんとして実測のある長さである。**
const quotaReleaseWriteBudget = 30 * time.Second

// quotaReleaseCheckBudget は、手放してよいかを確かめるあいだの上限である（issue #197）。
//
// **段0 は `gh` を2回叩く**（`viewerIdentity` と `refreshIssue`）。
// **`context.WithoutCancel` で切られないようにしてあるので、上限を付けないと期限が1つも無くなる。**
// **`gh` が死んだ回線で固まると、この goroutine は永久に返らない。**
// `releaseBecauseQuotaWaitAsync` が `wg.Add(1)` しているので、
// **`Close` の `wg.Wait()` もそこで永久に止まり、continuo が終われなくなる。**
//
// **書き込みの側（`quotaReleaseWriteBudget`）と同じ値にしてある。**
// 読み取り2回なので、書き込み2回より長くかかる理由が無い。
const quotaReleaseCheckBudget = 30 * time.Second

// handoffDecision は handoffGate の答えである。
type handoffDecision struct {
	// proceed は、この機械が着手してよいかである。
	proceed bool
	// acquired は、**この巡回でこの continuo が担当continuo の値を書いた**かである。
	//
	// **着手を取りやめるときに、書いた値を空にし戻すために持つ**（設計 3-77g）。
	// 空にし戻さないと、着手しなかった issue に自分の値と hold だけが残り、
	// **ほかの continuo は「期限内の担当」と読んで idle_timeout のあいだ触らない。**
	acquired bool
	// heldHere は、**この巡回の関門が着手の前に書いた hold** である（NeedHold と、入札に勝って書いた hold。
	// 書いていなければゼロ値）。
	//
	// **着手を取りやめるときに、取り下げてよい hold をこれで決める**（releaseStrayHold。issue #369 実装レビュー3周目）。
	// 以前から生きている自分の hold を取り下げると、worktree の扱いを書く handOverWorktree の released を止めてしまう。
	heldHere handoff.Hold
	// stop は、この巡回でこれ以上候補を見ないかである（コメントを読む予算を使い切った）。
	stop bool
}

// handoffGate は「この continuo がこの issue を処理してよいか」を、着手の前に決める
// （設計 3-77 / 3-77a / 3-77b / 3-77c。issue #369）。
//
// **見るのは担当continuo の欄の値とコメントの全件だけである。**issue の担当者（assignee）は読まない。
//
//	値が自分の選択肢 ＋ 生きた hold が他の持ち主のもの   前の担当を待つ（着手しない）
//	値が自分の選択肢 ＋ それ以外                         着手・引き継ぎへ進む（生きた hold が自分のものでなければ hold を書く）
//	値が空 ＋ 生きた hold が自分のもの                   着手へ進む
//	値が空 ＋ 生きた hold が他の持ち主のもの             触らない
//	値が空 ＋ 生きた hold が無い                         入札する。勝ったら自分の値を書いて hold を書く
//	値が他の continuo の選択肢 ＋ その持ち主の hold が期限切れ
//	                                                     値を空にし、released を書いてから入札をやり直す
//	値が他の continuo の選択肢 ＋ それ以外               触らない。入札もしない
//	値が continuo の選択肢ではない                        触らない。案内を1回だけ書く
//
// **入札・hold・Status を書く前に、その issue の branch が同じ PC の別の worktree に出ていないかを見る**
// （`branchCheckedOutElsewhere`）。出ていれば、その巡回では見送る（失敗に数えない）。
//
// **締め切りを待つあいだ、巡回はブロックしない。**入札を1件書いたら偽を返して次の巡回へ譲り、
// 締め切りが過ぎた巡回で勝敗を決める。**締め切りは issue のコメントから読める**
// （いちばん古い入札の時刻 + `bid_window_ms`）ので、待ちを記憶に持たなくてよい。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 着手しようとしている issue。
// quotaSnap: この巡回で1回だけ読んだ、入札の判定に使ってよい写し（読めていなければ nil）。
// usable: 同じ錠で読んだ使える値（issue #262）。担当が自分の issue の、着手の前の判定に使う。
// 戻り値: 着手してよいか・この巡回で値を書いたか・この巡回を打ち切るか。
func (o *Orchestrator) handoffGate(
	ctx context.Context, issue tracker.Issue, quotaSnap, usable *ratelimit.Snapshot,
) handoffDecision {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		// **draft issue にはコメントも担当continuo も書けない。**そもそも Dispatchable が偽なので
		// ここへは来ないが、来たら止めない（判定できないものを判定したことにしない）。
		return handoffDecision{proceed: true}
	}
	// **自分から手放したのに released を書けていない issue には着手しない**（releaseOwnValue の控え）。
	// 自分の生きた hold が残っていても、それは手放した hold である。巡回の頭の retryPendingReleased が書けたら外れる。
	if o.releasePending(issue.ID) {
		o.logger.Info("手放したことを知らせる released をまだ書けていないので、この issue には着手しません"+
			"（巡回ごとに書き直します）", "identifier", issue.Identifier)
		return handoffDecision{}
	}

	// **戻り口は多い。1つずつ後始末を書かない**（設計 6-2）。
	//
	// judged は「この巡回でこの issue を判定できたか」である。**既定は真。**
	// **判定できなかった経路だけが偽を入れる**（値を読めない・読み取りの枠を使い切った・
	// コメントを読めない・印の立場を読めない）。そこで記録を消すと、材料が揃わなかっただけの巡回で数え直しになる。
	// noted は「関門で止めたか」である。真なら noteGate が記録を書き直している。
	judged := true
	noted := false
	defer func() {
		if judged && !noted {
			o.clearGate(issue.ID)
		}
	}()

	value, ok := o.assigneeValueOf(ctx, issue.ID)
	if !ok {
		o.logger.Warn("担当continuo の値を読めないので、この巡回では着手しません", "identifier", issue.Identifier)
		judged = false
		return handoffDecision{}
	}
	set, owner := valueOwner(value)
	self := o.selfID()

	// **コメントを読まずに答えが出るものを先に処理する。**
	//
	// **コメントの取得は issue 1件につき1本以上の GraphQL である。**候補が多いカンバンで
	// 全件に掛けると、巡回1回のリクエストが候補の数だけ増える（設計 3-31）。
	if set && owner == "" {
		reason := GateReasonForeignOption
		if value.FromOtherField {
			// **同じ名前の別の欄の値しか読めなかった。**担当continuo を空にしても解消しない（使う欄はもう空かもしれない）
			// ので、「continuo の選択肢ではない値」の案内を出さず、欄が2つあることを案内する（issue #369 実装レビュー3周目）。
			reason = GateReasonDuplicateField
			o.logger.Warn("担当continuo という名前の欄が2つあり、continuo は作られたのがいちばん古い欄を使っています。"+
				"この issue の値はもう1つの欄にしか入っていないので触りません。もう1つの欄を消すか名前を変えてください",
				"identifier", issue.Identifier)
		} else {
			o.logger.Warn("担当continuo の値が continuo の選択肢ではないので触りません。"+
				"着手させるには、GitHub の画面で担当continuo を空にするか、処理させたい continuo の選択肢を選んでください",
				"identifier", issue.Identifier, "担当continuo", describeValue(value))
		}
		noted = true
		if o.noteGate(issue, reason, []string{describeValue(value)}) {
			o.postForeignOptionNotice(ctx, issue, nodeID, reason)
		}
		return handoffDecision{}
	}

	// **入札できない continuo は、値が空の issue のコメントを読まない**（設計 3-77a）。
	// **ただし、控えに載っている item は読む。**自分の選択肢が一瞬消えて値が空になっただけなら、
	// 生きた hold が自分のものなので着手してよい（3-77b）。
	bid, skip := o.evaluateBidWith(quotaSnap)
	if !set && skip != handoff.SkipNone && !o.isOwnItem(issue.ID) {
		o.logger.Debug("入札しません（この issue は他の continuo に任せます）",
			"identifier", issue.Identifier, "理由", skip.String())
		return handoffDecision{}
	}

	if !o.takeHandoffFetch() {
		o.logger.Info("持ち回りの判定に使うコメントの読み取りが、この巡回の上限に達しました（続きは次の巡回で見ます）",
			"identifier", issue.Identifier, "1回の巡回の上限", maxHandoffFetchesPerPoll)
		judged = false
		return handoffDecision{stop: true}
	}
	comments, _, err := o.tracker.FetchAllComments(ctx, nodeID, o.cfg.Tracker.Provider.Comments)
	if err != nil {
		o.logger.Warn("コメントを読めないので、この巡回では着手しません（担当の持ち回りを判定できません）",
			"identifier", issue.Identifier, "error", err)
		judged = false
		return handoffDecision{}
	}
	views, err := o.trustedCommentViews(ctx, issue, comments)
	if err != nil {
		judged = false
		return handoffDecision{}
	}

	assessment := handoff.Assess(handoff.Situation{
		ValueSet:     set,
		ValueOwnerID: owner,
		Comments:     views,
		SelfID:       self,
		Now:          o.now(),
		IdleTimeout:  o.handoffIdleTimeout(),
	})

	switch assessment.Action {
	case handoff.ActionProceed:
		// **担当が既にこの continuo にある issue である。**着手の前に、レートリミットのマージンを見る
		// （issue #262。設計 3-27a）。
		d := o.ownIssueMarginGate(ctx, issue, quotaSnap, usable)
		if !d.proceed {
			return d
		}
		// **Status と hold を書く前に、その branch が同じ PC の別の worktree に出ていないかを見る**（3-77b）。
		if o.branchCheckedOutElsewhere(ctx, issue) {
			return handoffDecision{}
		}
		if assessment.NeedHold {
			// **新しい担当として着手する。**hold を書いてから着手する（3-77c の「新しい担当」）。
			held, err := o.postHold(ctx, issue, nodeID)
			if err != nil {
				o.logger.Warn("hold のコメントを書けないので、この巡回では着手しません（次の巡回でやり直します）",
					"identifier", issue.Identifier, "error", err)
				return handoffDecision{}
			}
			d.heldHere = held
		}
		return d
	case handoff.ActionWaitPrevious:
		o.logger.Info("担当continuo はこの continuo ですが、前の担当の hold がまだ生きているので待ちます"+
			"（前の担当の released か、期限切れのあとで着手します）",
			"identifier", issue.Identifier, "前の担当", assessment.OwnerID,
			"hold の時刻", assessment.Hold.At, "最後に動いた時刻", assessment.Hold.LastActive)
		return handoffDecision{}
	case handoff.ActionSkipSelfUnknown:
		o.logger.Warn("この continuo の ULID が分からないので、担当を判定しません", "identifier", issue.Identifier)
		return handoffDecision{}
	case handoff.ActionSkipHeld:
		o.logger.Debug("ほかの continuo が期限内で担当しているので触りません（入札もしません）",
			"identifier", issue.Identifier, "担当", assessment.OwnerID,
			"最後に動いた時刻（無ければ hold の時刻）", assessment.Hold.LastActive)
		return handoffDecision{}
	case handoff.ActionSkipForeignValue:
		// **上の早い戻りで既に処理している。**ここへは来ない。
		return handoffDecision{}
	case handoff.ActionRelease:
		released, ok := o.clearExpiredValue(ctx, issue, nodeID, value, assessment)
		if !ok {
			return handoffDecision{}
		}
		// **値を空にしたので、誰の担当でもない状態から入札をやり直す**
		// （RUCM「issueの担当を入札で決める」の代替フロー「他人の担当」が、担当を外したあと基本フローの入札の段へ戻る）。
		//
		// **いま書いた released を、読んだコメントの写しへ足す**（設計 3-77e）。
		// 足さないと、入札の回の区切りが**古い hold の時刻のまま**になり、
		// **前の回の遅い入札が今の回のものとして数えられる。**
		views = append(views, released)
	case handoff.ActionBid:
	}

	if skip != handoff.SkipNone {
		// **値を空にしたあとに、この continuo が入札できないことがある。**
		// 空にしたこと自体は残るので、次に入札できる continuo が拾う。
		o.logger.Info("入札しません（この issue は他の continuo に任せます）",
			"identifier", issue.Identifier, "理由", skip.String())
		return handoffDecision{}
	}
	// **入札を書く前に、その branch が同じ PC の別の worktree に出ていないかを見る**（3-77b）。
	// 見ないと、着手できない issue に巡回ごとに入札と hold が積まれる。
	if o.branchCheckedOutElsewhere(ctx, issue) {
		return handoffDecision{}
	}
	return o.bidForIssue(ctx, issue, nodeID, bid, views)
}

// evaluateBidWith は、この機械が書く入札の中身と、入札してよいかを、渡された写しで決める
// （設計 3-77）。
//
// **GitHub を1バイトも読まない。**枠の写しだけで決まるので、
// **コメントを読む前に呼んで、入札できない機械を先に落とせる。**
//
// **写しは呼び出し側が1回だけ読む。**ここで写しを取り直してはならない。
// **同じ巡回の中で `dispatchCandidates` が既に同じ判定をしている**（値が空の issue を落とす門）。
// **2回読むと、`OnStatusline` が並行に差し替えた写しで答えが割れ、
// 「なぜ着手しないか」を出した1行と、実際に落ちた理由が別の読み取りから作られる。**
//
// snap: この巡回で読んだ、入札の判定に使ってよい写し（読めていなければ nil）。
// 戻り値の1つ目: 組み立てた入札（入札しないときの中身は使わない）。
// 戻り値の2つ目: 入札しないと決めた理由。SkipNone なら入札してよい。
func (o *Orchestrator) evaluateBidWith(snap *ratelimit.Snapshot) (handoff.Bid, handoff.SkipReason) {
	now := o.now()
	return handoff.Evaluate(
		snap,
		// **`rate_limit.source: none` は「読めなかった」ではない**（設計 3-27 の逃げ道）。
		// 運用者が枠で判定しないと決めた状態なので、そこで黙らせると
		// **その機械は1件も処理しなくなる。**
		o.cfg.RateLimit.Source != ratelimit.SourceNone,
		o.bidMargins(now),
		now,
	)
}

// clearExpiredValue は、期限の切れた担当の値を空にし、released のコメントを1件書く（設計 3-77b の「期限切れ」）。
//
// **消す直前に値をもう一度読み、まだ同じ値のときだけ空にする。**読んでから消すまでに人間が
// 別の continuo へ書き換えていたら、欄に触らない。
// **released の `from` には、外された側の ULID を書く。**このコメントを書くのは外した側である。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// nodeID: 下敷きの GitHub issue のノード ID。
// seen: 判定に使った値。
// assessment: 期限切れと判定した結果（外す担当と、読んだ hold が入っている）。
// 戻り値の1つ目: 書いた released のコメントの写し（入札の回の区切りに使う）。
// 戻り値の2つ目: 空にできたら true。**できなければ false**（コメントも書かない）。
func (o *Orchestrator) clearExpiredValue(
	ctx context.Context, issue tracker.Issue, nodeID string,
	seen tracker.AssigneeItemValue, assessment handoff.Assessment,
) (handoff.CommentView, bool) {
	current, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return handoff.CommentView{}, false
	}
	if current.OptionID != seen.OptionID || current.FromOtherField != seen.FromOtherField {
		o.logger.Info("期限の切れた担当を外そうとしましたが、読み直すと担当continuo が変わっていたので触りません",
			"identifier", issue.Identifier, "判定に使った値", describeValue(seen), "いまの値", describeValue(current))
		return handoff.CommentView{}, false
	}
	if err := o.tracker.ClearAssigneeValue(ctx, issue.ID); err != nil {
		o.logger.Warn("期限の切れた担当continuo の値を空にできません（次の巡回でやり直します）",
			"identifier", issue.Identifier, "担当continuo", describeValue(current), "error", err)
		return handoff.CommentView{}, false
	}
	o.noteWrittenValue(issue, "", "")
	o.logger.Info("期限の切れた担当を外しました（入札をやり直します）",
		"identifier", issue.Identifier, "外した担当continuo", describeValue(current),
		"最後に動いた時刻（無ければ hold の時刻）", assessment.Hold.LastActive,
		"期限", o.handoffIdleTimeout())

	now := o.now()
	r := handoff.Released{
		OwnerID: o.selfID(),
		Owner:   o.selfDisplayName(),
		From:    assessment.OwnerID,
		Branch:  assessment.Hold.Hold.Branch,
		At:      now,
	}
	body := handoff.FormatReleased(r)
	// **いま書いたばかりなので、作成時刻と更新時刻は同じである。**
	// **投稿者は入れない。**この写しは回の区切りを決めるためだけのもので、
	// **`RoundStart` は本文と作成時刻しか見ない。**
	view := handoff.CommentView{Body: body, CreatedAt: now, UpdatedAt: now}
	if err := o.postOwnMarkedComment(ctx, nodeID, body); err != nil {
		// **値は既に空になっている。**コメントを書けなかったことで入札を止めない
		// （止めると、値が空の issue が誰にも拾われなくなる）。
		o.logger.Warn("担当を外したことを issue へ書けませんでした",
			"identifier", issue.Identifier, "error", err)
		// **書けなかったコメントを回の区切りに使わない。**issue には残っていないので、
		// ほかの continuo はその区切りを読めない。
		return handoff.CommentView{}, true
	}
	return view, true
}

// bidForIssue は値が空の issue に入札し、勝っていれば自分の値を書く（設計 3-77）。
//
// **巡回1回でここを通り抜けるとは限らない。**入札を書いた巡回は偽を返し、
// 締め切りが過ぎた巡回でもう一度ここへ来て勝敗を決める。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// nodeID: 下敷きの GitHub issue のノード ID。
// bid: この continuo が書く入札（evaluateBidWith が組み立てたもの）。
// comments: issue に付いているコメントの全件（立場で絞ったあとのもの）。
// 戻り値: 着手してよいか。**hold を書けなかったときは、勝っていても着手しない**
// （書いた値を空にし戻すので acquired も立てない。設計 3-77g）。
func (o *Orchestrator) bidForIssue(
	ctx context.Context,
	issue tracker.Issue,
	nodeID string,
	bid handoff.Bid,
	comments []handoff.CommentView,
) handoffDecision {
	// **数えるのは、いまの回の入札だけである**（設計 3-77e）。
	// **前の回の入札は issue に残り続ける**（1回ごとに新しいコメントを書くので消えない）。
	// **書く側の識別子は、ここで埋める**（issue #369）。
	//
	// **埋め忘れてはならない。**下で `posted` をそのまま勝敗の判定へ混ぜるので、
	// **空のままだと、その巡回では自分が勝っても「負けた」と読む。**
	self := o.selfID()
	bid.OwnerID = self
	bid.Owner = o.selfDisplayName()

	window := o.handoffBidWindow()
	bids := handoff.RoundBids(comments, o.now(), window)
	if _, already := handoff.HasBidBy(bids, self); !already {
		posted, ok := o.postBid(ctx, issue, nodeID, bid)
		if !ok {
			return handoffDecision{}
		}
		bids = append(bids, posted)
	}

	deadline, ok := handoff.Deadline(bids, window)
	if !ok {
		// **入札が1件も無い。**自分の入札を書けなかったということなので、次の巡回でやり直す。
		return handoffDecision{}
	}
	if o.now().Before(deadline) {
		o.logger.Debug("入札の締め切りを待ちます",
			"identifier", issue.Identifier, "締め切り", deadline, "届いている入札", len(bids))
		return handoffDecision{}
	}

	winner, ok := handoff.Winner(handoff.BidsBefore(bids, deadline))
	if !ok {
		return handoffDecision{}
	}
	if winner.OwnerID != self {
		o.logger.Info("入札に負けたので着手しません",
			"identifier", issue.Identifier, "勝った continuo", winner.Owner,
			"勝った判定スコア", winner.Score, "この continuo の判定スコア", bid.Score)
		return handoffDecision{}
	}

	// **書く直前に読み直す。**締め切りを待つあいだに、人間か別の continuo が値を入れていることがある。
	// 入れられた値を上書きすると、人間が選んだ担当や、別の continuo の担当を奪う。
	// 値が空か自分の選択肢のときだけ書く。それ以外なら書かずに見送る。
	// **この道ではまだ hold を書いていない**（hold は値を書いたあと）ので、取り下げる hold も無い
	// （releaseStrayHold は呼ばない。issue #369 実装レビュー3周目）。
	current, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		o.logger.Warn("入札に勝ちましたが、書く直前に担当continuo の値を読み直せないので書きません（次の巡回でやり直します）",
			"identifier", issue.Identifier)
		return handoffDecision{}
	}
	if !current.Empty() && !o.isOwnValue(current) {
		o.logger.Info("入札に勝ちましたが、書く直前に読み直すと担当continuo に別の値が入っているので、書かずに見送ります",
			"identifier", issue.Identifier, "いまの値", describeValue(current))
		return handoffDecision{}
	}
	if err := o.setOwnAssigneeValue(ctx, issue); err != nil {
		o.logger.Warn("入札に勝ちましたが担当continuo の値を書けません（次の巡回でやり直します）",
			"identifier", issue.Identifier, "error", err)
		return handoffDecision{}
	}
	o.logger.Info("入札に勝ったので担当continuo に自分を書きました",
		"identifier", issue.Identifier, "担当continuo", o.selfDisplayName(),
		"判定スコア", winner.Score, "届いた入札", len(bids))

	held, err := o.postBidHold(ctx, issue, nodeID)
	if err != nil {
		// **hold を書けないまま着手させてはならない**（設計 3-77g）。
		//
		// 値はあるが hold が無い状態は、**期限を数える起点が無い**ので、この continuo が落ちても
		// 他の continuo が期限で外せない（3-77b の「hold が1件も無いときは、欄に触らない」）。
		// **だから着手しない。**`undoHandoffAcquire` で書いた値を空にし戻し、
		// 誰も担当していない状態から次の巡回で入札をやり直す。
		o.logger.Warn("hold のコメントを書けないので、着手を見送って担当continuo の値を空にし戻します",
			"identifier", issue.Identifier, "error", err)
		o.undoHandoffAcquire(ctx, issue)
		return handoffDecision{}
	}
	// **書いた hold を heldHere に入れる**（issue #369 実装レビュー4周目）。着手の直前の読み直しで担当が
	// 別の continuo へ移っていて取りやめるとき、releaseStrayHold がこの hold を hold_withdrawn で終わらせる。
	// 入れないと何もせず、続く undoHandoffAcquire が理由の無い「担当continuo は空になりました」を書く。
	return handoffDecision{proceed: true, acquired: true, heldHere: held}
}

// postHold は、この continuo の hold のコメントを1件書く（設計 3-77b）。**入札を経ない hold に使う**
// （新しい担当として着手する関門の NeedHold・欄が自分へ戻ったときの書き直し）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// nodeID: 下敷きの GitHub issue のノード ID。
// 戻り値の1つ目: 書いた hold（書けなければゼロ値）。
// 戻り値の2つ目: 書けなかった理由。
func (o *Orchestrator) postHold(ctx context.Context, issue tracker.Issue, nodeID string) (handoff.Hold, error) {
	return o.postHoldWith(ctx, issue, nodeID, handoff.FormatHold)
}

// postBidHold は、入札に勝ったときの hold のコメントを1件書く（本文に入札で決まったことを足す。issue #369 実装レビュー3周目）。
func (o *Orchestrator) postBidHold(ctx context.Context, issue tracker.Issue, nodeID string) (handoff.Hold, error) {
	return o.postHoldWith(ctx, issue, nodeID, handoff.FormatBidHold)
}

// postHoldWith は、自分の hold のコメントを1件書く。**hold を書く道は全部ここを通す**
// （入札の hold は postHold、direct chat から戻したときの hold は postDirectChatHold）。
//
// **書けたら released.json の控えを消す**（issue #369）。消さないと、次にまた担当が移ったときに
// released を書き直さず、書き直し待ちの released が新しい hold を手放す知らせとして後から書かれる。
//
// format: 本文の組み立て方（handoff.FormatHold・handoff.FormatBidHold・handoff.FormatDirectChatHold）。
// 戻り値の1つ目: 書いた hold（書けなければゼロ値）。
// 戻り値の2つ目: 書けなかった理由。
func (o *Orchestrator) postHoldWith(
	ctx context.Context, issue tracker.Issue, nodeID string, format func(handoff.Hold) string,
) (handoff.Hold, error) {
	h := handoff.Hold{
		OwnerID: o.selfID(),
		Owner:   o.selfDisplayName(),
		Branch:  o.branchNameFor(issue),
		At:      o.now(),
	}
	if err := o.postOwnMarkedComment(ctx, nodeID, format(h)); err != nil {
		return handoff.Hold{}, err
	}
	o.clearReleasedWritten(issue.ID)
	return h, nil
}

// undoHandoffAcquire は、この巡回で書いた担当continuo の値を空にし戻す（設計 3-77g）。
//
// **着手を取りやめたときに呼ぶ。**値と hold を書いたあとで着手をやめると、
// **ほかの continuo はそれを「期限内の担当」と読み、`idle_timeout_ms`（既定18時間）触らない。**
// **この機械では通らない検査（信頼していないリポジトリ）でも、別の機械では通ることがある。**
//
// **released のコメントを書く。**手放したことを、ほかの continuo と人間の両方が読めるようにする。
// **入札の回もそこで区切られる**（設計 3-77e）。
//
// **値を空にできなかったときは、何も書かずに戻る**（released も書かない）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
func (o *Orchestrator) undoHandoffAcquire(ctx context.Context, issue tracker.Issue) {
	// **理由は空で渡す。**ここは着手を取りやめる経路で、`workspace_hooks.after_run` を
	// 走らせていない。**3-77c の「この branch へ push しないでください」がそのまま正しい。**
	if !o.releaseOwnValue(ctx, issue, "着手を取りやめましたが", "") {
		return
	}
	o.logger.Info("着手を取りやめたので、書いた担当continuo の値を空にし戻しました",
		"identifier", issue.Identifier, "担当continuo", o.selfDisplayName())
}

// releaseTargetFor は「どの issue から手放すか」を先に決める（設計 3-77c / 3-77g）。
//
// **書き込みを1バイトも行わない。**手放せるかどうかだけを先に知りたい経路が使う
// （`after_run` を走らせる前に、draft issue でないかを確かめる）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// failurePrefix: 決められなかったときの警告の頭に付ける語。
// 戻り値: 手放せる issue なら true。
func (o *Orchestrator) releaseTargetFor(issue tracker.Issue, failurePrefix string) bool {
	if issueNodeID(issue) == "" {
		// **draft issue には担当continuo もコメントも書けない。****黙って戻らない。**
		// 呼び出し側は毎巡回でここへ来るので、1行も出さないと理由が分からないまま止まる。
		o.logger.Warn(failurePrefix+"、この issue には担当continuo を書けません（draft issue です）",
			"identifier", issue.Identifier)
		return false
	}
	return true
}

// weeklyWaitExceededWith は「1週間の枠が明けるのを待つ上限を超えたか」を、
// 渡された写しから返す（設計 3-27。issue #197）。
//
// **記録はここでしない。読むだけである**（issue #173）。
// **控えるのは `checkStalls` の1箇所だけにしてある。**
// **2箇所で書くと、それぞれが持つ「読めない写しでは控えない」の門を、
// 片方だけ直したときに黙って食い違う。**
// **`WeeklyShortSince` は、`resets_at` を1つも読めない機械で上限を測る唯一の道である。**
// **`checkStalls` の `noteWeeklyShort` を「重複だ」と思って消してはならない。**
//
// **測り方は2通りある。**
//
//	余裕の無い1週間の枠が全部 `resets_at` を持つ … いちばん遅い時刻までの残りで測る
//	1つでも持たない                              … 余裕が無くなってからの経過で測る
//
// **5時間の枠だけに余裕が無いなら、いつまでも待つ**（2026-08-26 の人間の決定
// 「5時間枠 → 待つ。担当は変えない」）。
//
// **`quotaResetAt()` を使ってはならない。**あれは種別を選ばないので、
// **1週間の枠を待っているのに5時間の枠の時刻で判定してしまう。**
// 5時間の枠が明けるたびに枠待ちの印が外れるため、上限に届くのがそのぶん遅れる。
//
// **直前の読み取りに失敗しているときは、手放さない。**この判定は GitHub へ2回書き、
// pane を閉じる。**古い写しで動かすと、既に明けている枠を根拠に担当を外すことになる。**
// **経過の時計は止めない。**読めるようになった時点で、そのまま効く。
//
// **判定の軸は「リセットまでの残り時間」である。**2026-08-26 に人間が承認した表が、
// 1週間の枠を「上限以内なら待つ／上限より先なら引き渡す」で分けている。
// **その上限が `rate_limit.weekly_wait_limit_minutes`（既定300分＝5時間）である。**
//
// **写しを取り直す版は置かない。**run ごとに取り直すと、
// **同じ巡回の中で run ごとに違う答えが返る**（`OnStatusline` は statusline の受け口の goroutine から
// 並行に走り、途中で写しを差し替える）。**片方の run の起点が消え、もう片方が進み続ける。**
//
// snap: この巡回で1回だけ読んだ枠の写し。
// rs: 判定する run。
// 戻り値: 上限を超えていれば true。
func (o *Orchestrator) weeklyWaitExceededWith(
	snap *ratelimit.Snapshot, rs *runState,
) bool {
	// **「使い切っている」ではなく「余裕が無い」で数える**（人間の決定。2026-09-06。issue #197）。
	// **入札に使う余裕値と同じ線である**（`handoff.Short`）。
	// **線は2本である**（設計 3-27）。**手放しは余裕値、枠待ちの印は使用率100 で、別物である。**
	// **2本あることから生まれる競走は、評価順で解いた**（手放しの判定を、打ち切りが
	// run を1件ずつ見るループより前で走り切らせる）。**1本へ揃えてはならない。**
	// 理由は設計 3-27 にある（1本化は 2026-09-06 に一度書いて翌日取り下げた。
	// 使用率90%では Claude Code は普通に応答するので、固まった run が最大6時間残る）。
	//
	// **組み立てるのは、下の門を全部抜けてからである**（issue #173）。
	// **入口で組み立てると、写しが読めない巡回でも run の数だけ closure を2つ確保して捨てる。**
	//
	// **読めなくなった写しでは、判定も記録もしない**（issue #197）。
	// **この判定は GitHub へ2回書き、pane を閉じる。**
	//
	// **新しさは呼び出し側が問う**（実装レビュー4周目の MEDIUM）。
	// **`checkStalls` が `readQuota()` の新しい写し（`quotaReads.fresh`。新しくなければ nil）を渡す。**
	// **設計 3-27 が「判定に使う枠の写しは、直前の読み取りに成功しているものだけである。
	// 資格情報が切れて写しが凍っている機械は、1件も手放さない」と決めている。**
	// **ここで `quotaSnapshot` を渡す形へ戻してはならない。**
	// 09:00 に資格情報が切れた機械は、そのときの「週次100%」を1日中返し続けるので、
	// **抱えている run を毎巡回で1件ずつ、`after_run` を走らせて手放す。**
	// **同じ期間の中で使用率は下がらないので、古い値でも回復待ちの判定に使える。**
	// **新しさを問うのは、入札（`quotaForBid`）と、この手放しの判定である。**
	//
	// **記録の前で戻る。**nil の写しは「余裕がある」と答えるので、そのまま控えると
	// **`WeeklyShortSince` がゼロへ戻り、経過で測る道が永久に閉じる。**
	// **読めるようになった時点で、そこから測り直す。**
	if snap == nil {
		return false
	}
	limit := time.Duration(o.cfg.RateLimit.WeeklyWaitLimitMinutes) * time.Minute
	if limit <= 0 {
		// **0 以下は「上限を設けない」**（`claude.turn_timeout_ms` と同じ向き）。
		// **5時間の枠だけならいつまでも待つ。**
		//
		// **枠の一覧を走査する前に返す**（issue #173）。上限を設けていない機械では、
		// **run ごと・巡回ごとの走査がまるごと要らない。**
		return false
	}
	// **1つだけ組み立てて、下の `LatestResetForWaitLimit` にも同じものを渡す**（issue #173）。
	// **「余裕が無い」と数えた集合と、リセット時刻を引く集合がずれてはならない。**
	shortWeekly := handoff.ShortWeekly(o.bidMargins(o.now()))
	if !snap.AnySelected(shortWeekly) {
		return false
	}
	// **`WeeklyShortSince` は、ここまで来てから読む**（issue #173）。
	// **入口で読むと、上の2つの門で戻る巡回でも run の鍵を取ることになる。**
	//
	// **ここでは控えない。読むだけである**（issue #173）。
	// **控える場所は `checkStalls` の1箇所だけにする。**
	// **2箇所で書くと、それぞれが持つ「読めない写しでは控えない」の門を、
	// 片方だけ直したときに黙って食い違う。**`WeeklyShortSince` は、
	// **`resets_at` を1つも読めない機械で上限を測る唯一の道である。**
	// **食い違って0へ戻ると、その道が永久に閉じる。**
	//
	// **巡回は、この判定より後で控える。**だから枠が短くなった最初の巡回では
	// **ゼロのままで、経過で測る枝は発火しない。**それでよい（1巡回ぶん遅れるだけである）。
	since := rs.snapshot().WeeklyShortSince
	// **人間が書いた式そのものである**（2026-08-26 / 2026-09-06）。
	//
	//	現在時刻 + weekly_wait_limit_minutes < 1週間の枠のリセット時刻
	//
	// 移項すると `リセット時刻 − 現在時刻 > 上限` になる。**待っても明けないという意味である。**
	//
	// **選ぶ枠は `shortWeekly` と同じものにする。**`weeklyShort` を数えた集合と
	// **リセット時刻を引く集合がずれると、「余裕が無い」と答えた枠の明ける時刻を見ないまま手放す。**
	if resetAt, ok := snap.LatestResetForWaitLimit(shortWeekly); ok {
		return resetAt.Sub(o.now()) > limit
	}
	// **リセット時刻を1つでも読めないときは、経過で測る。**
	// **消してはならない。**`resets_at` が `null` の枠だけが逼迫している機械は、永久に待つことになる。
	return !since.IsZero() && o.now().Sub(since) > limit
}

// releaseBecauseQuotaWaitAsync は、待つ上限を超えた run を止めて担当を手放す
// （設計 3-27 / 3-77c。issue #197）。
//
// **巡回のループから呼んでよいのはこちらである。**`ClearAssigneeValue` とコメントの投稿と
// pane を閉じる要求が乗るので、**同じ巡回で複数の run が超えると直列に積まれる。**
//
// **印は同期に確保してから goroutine を起こす。**確保できなければ何もしない
// （書き戻しの最中なら、次の巡回でやり直す）。**二重には走らない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// shortKinds: 余裕が無かった枠の種別を並べた文字列（ログへ出す）。
func (o *Orchestrator) releaseBecauseQuotaWaitAsync(ctx context.Context, rs *runState, shortKinds string) {
	if rs.beginTerminal() != terminalClaimed {
		return
	}
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		// **戻り値は捨ててよい**（issue #173）。
		// **見送っても、turn ループは抜けていない。**
		// `currentWorker` は `terminating` を見るが、**turn ループはそれで抜けずに待つ**
		// （`turn.go` の `workerRetired` と `terminatingPollInterval`）。
		// **`endTerminal` が印を下ろせば、そのまま指示を送る側へ戻る。**
		// **「行き先を待つ」印の立った run は例外で、turn ループは抜けている**（issue #262）。
		// 見送ったあとは、印が立ったままなので、次の巡回の手放しが試し直す。
		//
		// **立て直してはならない。**`awaitFirst` を真にすると来ない `Stop` を待って空回りし、
		// **偽にすると `max_dispatch_turns` を1つ焼いて `LastSeenAt` を進めるので、
		// 「次の巡回でやり直す」が `claude.turn_timeout_ms` ぶん遅れる。**
		// **どちらも試して、どちらも誤りだった。**
		_ = o.releaseBecauseQuotaWaitClaimed(ctx, rs, shortKinds)
	}()
}

// releaseBecauseQuotaWaitClaimed は、終わらせる印を確保したあとの本体である。
//
// **順番を入れ替えてはならない。**
//
//	0a. まだ自分が担当か                     … **分からなければ after_run を走らせずに戻る**
//	0b. 外す相手が決まるか                    … **決まらなければ after_run を走らせずに戻る**
//	1.  workspace_hooks.after_run を走らせる … 利用者が書いた push がここで動く。**不可逆である**
//	2.  自分の担当continuo の値を空にし、released を書く   … **失敗したら pane を閉じずに戻る**
//	3.  worker を止める                       … pane を閉じる
//	4.  印から外す                            … スロットを空ける
//
// **段の名前は設計 3-27 の表と同じにする**（実装レビュー3周目の LOW）。
// **段0a を落とすと、6段を5段と数えることになり、設計と突き合わせられない。**
//
// **worker を先に止めてはならない。**止めると `paneStopped` が二度と真を返さず
// （`agent.get` が「居ない」で誤りを返す）、**段2 に失敗したときのやり直しが永久に来ない。**
// **割り込みは `currentWorker` が `terminating` を見ることで防いでいる。**
//
// **走っているサブエージェントを待つ段は置かない**（6段の段4 で issue #197 へ記録した）。
// **`paneStopped` が `agent_status` と `state_change_seq` で「完全に止まっている」を確かめてから来る。**
// **待ち受ける `SubagentStop` は枠待ちの最中に来ない**ので、置くと必ず猶予を使い切り、
// **`agent_status` が `idle` だと確かめたあとで「書きかけかもしれません」と毎回 `Warn` を出す。**
//
// **段0 を置く理由。**`RunAfterRunOnce` は実行の前に印を立て、**印を消すのは着手と片付けだけである。**
// **draft issue と「`gh` の持ち主を取れない」の2つは、走らせる前に分かる。**
// 先に確かめれば、**その2つで after_run の印を無駄に消費しない。**
//
// **`viewerIdentity` を取れないときは段0 で戻る。**
// **段2 の書き込みが失敗したときは、pane を閉じずに戻る。**
// **そのときは次の巡回でやり直す**（`after_run` は印で二度と走らない）。
//
// **段1 を段2 より先に置く。**逆にすると、`released` を読んだ次の機械が、
// **こちらの `git push` が終わる前に同じ branch で作業を始めうる**
// （`workspace_hooks.timeout_ms` を入札の締め切りより長くしている設定で起きる）。
//
// **段1 で `after_run` を走らせる。**担当を失ったときの止め方（3-77c）は走らせないが、
// **あちらは「担当が既に別の機械へ移っている」ので、push すると新しい担当の続きと衝突する。**
// **こちらは自分から手放す側で、まだ担当である。**衝突する相手がいない。
// **人間の決定「push して引き渡す」は、この経路で果たす。**
//
// **段2 が失敗したときの後始末は無い。**`after_run` を設定している機械では、既に走っており、
// `RunAfterRunOnce` は印を戻さない。**`after_run` が push していれば、remote に無いのは
// そのあとに積んだ commit だけである**（設定していない機械では、push は1度も走っていない）。
// そのことを `Warn` で1行出す。
// **残るのは `ClearAssigneeValue` が一時的に落ちる場合だけである**（段0 で残り2つを潰した）。
//
// **段4 を落としてはならない。**`beginTerminal` は印を立てたまま返らないので、
// **`release` を呼ばないと、その run は印に残り続けてスロットを永久に埋める。**
//
// **カンバンへは1バイトも書かない**（設計 3-77c）。**worktree も消さない。**
// push していない変更が残っているかもしれず、人間が中身を見て判断できる状態のまま置く。
//
// ctx: 呼び出しに適用するコンテキスト。**この中で作り直すので、期限切れでもよい。**
// rs: 対象の run。
// shortKinds: 余裕が無かった枠の種別を並べた文字列（ログへ出す）。
// 戻り値: run を印から外したら true。見送って run を残したら false。
func (o *Orchestrator) releaseBecauseQuotaWaitClaimed(ctx context.Context, rs *runState, shortKinds string) bool {
	issue := rs.issue()
	// **`shortKinds`（どの枠に余裕が無いか）は、呼び出し側が受け取って渡す。**
	// **ここで `readQuota` を呼び直してはならない**（issue #173）。
	// **手放すと決めたのは巡回が1回のロックで取った写しであり、
	// この goroutine が走るころには 次の巡回の `pollAPI` か、並行に走る `OnStatusline` が差し替えているか、古い印が付いている。**
	// **読み直すと、判定した写しとログに出す数字が別々の読み取りから作られる。**
	// **利用者が claude.ai の画面と突き合わせたときに、どちらが根拠か決められなくなる。**
	//
	// **載せないという選択も採らない。**`weekly_scoped`（1週間のモデル別の枠）が原因のときに、
	// **理由が既定の水準で出ないのは、issue #173 が直そうとしている症状そのものである。**

	// **後片付けは「止めろ」と言われても最後までやる**（`stopAndReleaseAsync` と同じ理由）。
	// **`stopWorker` は待ちの ctx を殺す**ので、そのまま使うと後続の書き込みが打ち切られる。
	//
	// **段0 から段4 まで、全部これを使う。**
	// **段0 だけ生の `ctx` を渡してはならない。**この関数は非同期の goroutine から
	// 呼ばれるので、**巡回の ctx は先に切れる。**切れた ctx で段0a を呼ぶと
	// 「確かめられなかった」に落ち、切れた ctx で段0b を呼ぶと毎巡回で `Warn` が出る。
	keepCtx := context.WithoutCancel(ctx)

	// **段0a。まだ自分が担当かを確かめる。**
	// **枠待ちのあいだ、担当は自分の意思と無関係に外れる**（設計 3-77c。
	// `tracker.provider.handoff.idle_timeout_ms` は既定18時間で、
	// **枠待ち中は hook が来ないので進捗のコメントも増えない**）。
	// **3-77c は「担当を外されたら、その branch へ push してはならない」と決めている。**
	// **確かめずに段1 の `after_run` を走らせると、利用者が書いた `git push` が
	// 別の continuo の branch へ飛ぶ。**
	//
	// **既存の確かめでは間に合わない。**`handleTurnEnd` は turn の終わりでしか走らず、
	// **枠待ちの run には turn の終わりが来ない。**
	//
	// **3-77c の穴を塞いだと読んではならない。**この段は `weekly_wait_limit_minutes` の
	// 内側にしかない。**`0`（上限を設けない）にした機械では、枠待ちの run は
	// 担当が移ったことに気づかないままである。**塞いだのは
	// 「自分から手放すときに push 先を間違えない」ことだけである。
	// **期限を付ける**（issue #197）。`keepCtx` は切られないので、
	// **ここで上限を置かないと `gh` が固まったときに誰も止められない。**
	checkCtx, cancelCheck := context.WithTimeout(keepCtx, quotaReleaseCheckBudget)
	defer cancelCheck()
	// **確かめられない run は、しばらく置く**（issue #197）。
	// **issue がカンバンから見えなくなった run は、ここで永久に確かめられない。**
	// **毎巡回で herdr と `gh` を叩き、`Warn` を1行出し続けることになる。**
	// **見えなくなった run は `reconcileRunning` が止める。**そちらへ任せる。
	verdict, newAccount := o.mayReleaseOwnWork(checkCtx, rs)
	if verdict != releaseVerdictUnknown {
		// **確かめられたので、この文言の札を下ろす**（issue #173）。
		// **下ろさないと、attempt の序盤の1回の失敗が、その attempt のあいだ
		// 「いまの担当を確かめられない」を丸ごと黙らせる。**
		rs.clearQuotaReleaseUnknownWarned()
	}
	if verdict != releaseVerdictNotContinuo && verdict != releaseVerdictUnknown {
		// **値が continuo の選択肢でなくなくなったので、その札も下ろす**（issue #369 実装レビュー4周目）。
		rs.clearQuotaReleaseNotContinuoWarned()
	}
	switch {
	case verdict == releaseVerdictUnknown:
		// **分からないなら手放さない。**次の巡回でやり直す。
		// **`verifyHandoff` と向きを変える。**あちらは「走っている run を止めてよいか」なので、
		// **分からないときは止めない側へ倒す。**こちらは「push してよいか」なので、
		// **分からないときは push しない側へ倒す。**
		// **run ごとに1回だけ出す**（issue #173）。
		// **issue がカンバンから見えなくなった run は、ここで永久に確かめられない。**
		// **毎巡回で出すと、既定の30秒間隔で1時間に120行になる。**
		// **理由を読みやすくするのが issue #173 の目的なので、そこを埋めてはならない。**
		// **見えなくなった run は `reconcileRunning` が止める。**
		if rs.noteQuotaReleaseUnknown() {
			// **「行き先を待つ」run では、打ち切りは来ない**（issue #262）。その run は止まっている限り
			// 打ち切りの対象から外してある（`releaseQuotaWaitExceeded`）。**来ない打ち切りを案内してはならない。**
			if rs.snapshot().AwaitDestination {
				o.logger.Warn("枠の上限で担当を手放そうとしましたが、いまの担当を確かめられないので見送ります"+
					"（次の巡回でやり直します。この行は run ごとに1回だけ出します）。"+
					"この run は切り上げを終えて行き先を待っているので、打ち切りは来ません",
					"identifier", issue.Identifier)
			} else {
				o.logger.Warn("枠の上限で担当を手放そうとしましたが、いまの担当を確かめられないので見送ります"+
					"（次の巡回でやり直します。この行は run ごとに1回だけ出します）。"+
					"無音が claude.turn_timeout_ms を超えているので、同じ巡回の打ち切りが先に拾うこともあります",
					"identifier", issue.Identifier)
			}
		}
		rs.endTerminal()
		return false
	case verdict == releaseVerdictNotContinuo:
		// **値が continuo の選択肢ではない（人間が画面で足した選択肢・同じ名前の別の欄の値）。**
		// 誰へ移ったのかを言えないので、手放さず、止めもしない（verifyHandoff の「continuo の選択肢ではない値」と同じ側。
		// issue #369 実装レビュー3周目）。止めて「別の continuo の選択肢になっています」と書くと事実と違う。
		// 次の巡回でやり直す。**run ごとに1回だけ出す**（札は上の「確かめられない」と分ける。issue #369 実装レビュー4周目。
		// 共有すると、先に出したほうがもう一方を attempt のあいだ黙らせる）。
		if rs.noteQuotaReleaseNotContinuo() {
			o.logger.Warn("枠の上限で担当を手放そうとしましたが、担当continuo の値が continuo の選択肢ではないので見送ります"+
				"（手放しも止めもしません。次の巡回でやり直します。この行は run ごとに1回だけ出します）。"+
				"担当continuo を空にするか、この continuo の選択肢へ戻してください",
				"identifier", issue.Identifier)
		}
		rs.endTerminal()
		return false
	case verdict == releaseVerdictLost:
		// **`after_run` を走らせず、カンバンへも書かず、担当continuo の欄にも触らない**（3-77c）。
		// **終わらせる最中の標識は確保したまま渡す。**いったん戻すと、その隙に別の goroutine が掴む。
		o.stopHandoffLostClaimed(keepCtx, rs, newAccount)
		return true
	}

	// **段0b。外す相手を先に確かめる。**`after_run` は `RunAfterRunOnce` が実行の前に印を立て、
	// **印を消すのは着手と片付けだけである。**先に走らせて外す相手が分からなかった場合、
	// **この run が枠明けに完走しても `finishRun` の `after_run` が印に弾かれて1回も走らない。**
	// **draft issue と「`gh` の持ち主を取れない」の2つは、走らせる前に分かる。**
	if !o.releaseTargetFor(issue, "枠の上限で担当を手放そうとしましたが") {
		rs.endTerminal()
		return false
	}

	// **段1。`after_run` を、担当を外す前に走らせる。**
	//
	// **turn ループは新しい指示を送らない。**`currentWorker` が `terminating` を見るので、
	// **印を取った時点で、待ちループは送るのをやめて待ちに入る**（issue #197）。
	// **「割り込むことは無い」とは書かない**（実装レビュー6周目の HIGH）。
	// **待ちから戻ったあとの門は `workerRetired` で、`terminating` を見ない。**
	// **だから、印を取ったあとに turn が終わると、その処理が進もうとする。**
	// **それを止めるのは `turn.go` の「印が下りるまで待ってから処理する」段である。**
	// **worker を先に止める形にしてはならない。**止めると `paneStopped` が
	// **二度と真を返さなくなり**（`agent.get` が「居ない」で誤りを返す）、
	// **段2 の書き込みに失敗したときのやり直しが永久に来ない。**
	// **順番を入れ替えてはならない。**外してから push すると、`released` を読んだ次の機械が
	// **こちらの `git push` が終わる前に、同じ branch で作業を始めうる**
	// （`workspace_hooks.timeout_ms` を入札の締め切りより長くしている設定で起きる）。
	//
	// **止められても走らせる。**ここで `ctx` をそのまま渡すと、Ctrl+C の直後に
	// **`git push` が1バイトも走らずに終わる。**
	//
	// **持ち時間は足さない。**`workspace.RunHook` が `workspace_hooks.timeout_ms`
	// （既定60秒）を自分で掛ける。**ここで同じ長さをもう1枚重ねると、
	// 外側のほうが先に始まっているぶん先に切れ、hook の側の後始末を通らずに
	// `context deadline exceeded` だけが残る。**
	// **段1 の直前で、人間が引き取っていないかをもう1度見る**（実装レビュー3周目の HIGH）。
	//
	// **巡回の門（`releaseQuotaWaitExceeded` の `snap.DirectChatMode`）は写しを1回見るだけである。**
	// **そこからここへ着くまでに最大90秒ある**（`paneStopped` が run ごとに
	// `herdr.read_timeout_ms`、段0a が `quotaReleaseCheckBudget`）。
	// **`reconcileRunning` は `terminalBusy` を見ずに `updateDirectChatMode` を呼ぶ**ので、
	// **その窓で人間がカードを `direct_chat_state` へ動かすと印が立つ。**
	//
	// **立ったまま進むと3つが起きる。**段1 が利用者の `after_run`（`git push`）を
	// **人間が編集中の worktree で走らせ**、段3 の `stopWorker` は門で止まって pane を閉じず、
	// 段4 が run の登録から外す。**人間が居る pane が残ったまま、continuo がその run を忘れる。**
	//
	// **ここで戻る。**`after_run` をまだ1バイトも走らせていないので、取り返しがつく。
	if rs.inDirectChatMode() {
		o.logger.Info("枠の上限で担当を手放そうとしましたが、人間が引き取ったので見送ります"+
			"（pane も worktree も担当continuo の値もそのまま残します）",
			"identifier", issue.Identifier)
		rs.endTerminal()
		return false
	}

	afterRunOK, afterRunSkip := o.runAfterRunOK(keepCtx, rs)

	// **段2。GitHub への書き込みには、herdr の持ち時間を使わない。**
	// `herdr.read_timeout_ms`（既定5秒）は**socket の応答を待つ上限**であり、
	// **担当continuo の値を空にする・`released` を書くという2本の GraphQL に足りない。**
	// **足りないと毎巡回でやり直し、run はスロットと pane を握ったまま残る。**
	writeCtx, cancelWrite := context.WithTimeout(keepCtx, quotaReleaseWriteBudget)
	// **`after_run` が走らなかったときは、理由を分ける。**
	// **`released` の本文が「実行済みです。remote の続きから始めてください」と断言する**ので、
	// **走っていないのにその文を出すと、次に拾う機械が入っていない commit の続きから始める。**
	reason := handoff.ReleaseReasonWeeklyWaitLimit
	if !afterRunOK {
		reason = handoff.ReleaseReasonWeeklyWaitLimitNoPush
	}
	ok := o.releaseOwnValue(writeCtx, issue, "枠の上限で担当を手放そうとしましたが", reason)
	cancelWrite()
	if !ok {
		// **pane を閉じない。**閉じると `paneStopped` が二度と真を返さず、やり直しが来ない。
		// **印も外さない。**次の巡回でやり直す。
		//
		// **`after_run` を設定している機械では、既に走っている。**`RunAfterRunOnce` は実行の前に
		// 印を立てるので、**この run が枠明けに完走しても、`finishRun` の `after_run` は走らない。**
		// **`after_run` が push していれば、push そのものは段1 で済んでいる。**そのあとに積んだ commit だけが
		// push されないまま残る（既定の設定は `after_run` を持たないので、そこでは push は走っていない）。
		// **黙って進めない。**次に何を見ればよいかを1行で出す。
		// **attempt ごとに1回だけ出す**（issue #173）。
		// **`ClearAssigneeValue` が落ち続ける run は、毎巡回ここへ来る。**
		// **既定の30秒間隔で1時間に120行になる。**
		// **すぐ上の `releaseOwnValue`（欄を空にして released を書く）の `Warn` には札を付けていない**ので、
		// **この札で消えるのは半分である**（合計240行のうち120行）。**残る半分は既存の行で、
		// 枠の話のために触ると、`releaseOwnValue` を呼ぶ他の経路のログの出方まで変わる。**
		if rs.noteQuotaReleaseFailed() {
			o.logger.Warn("枠の上限で担当を手放せませんでした（次の巡回でやり直します。この行は1回だけ出します）。"+
				"workspace_hooks.after_run を設定している機械では、この attempt ではもう走りません"+
				"（走らせたかどうかと結果は、この行の属性にあります）",
				"identifier", issue.Identifier,
				"after_run が成功したか", afterRunOK,
				"after_run を走らせなかった理由", afterRunSkip,
				"weekly_wait_limit_minutes", o.cfg.RateLimit.WeeklyWaitLimitMinutes,
				"余裕の無い1週間の枠", shortKinds)
		}
		rs.endTerminal()
		return false
	}

	// **段3。pane を閉じるのは herdr の持ち時間で足りる。**socket の応答を1回待つだけである。
	//
	// **先に direct chat を抜けさせる**（実装レビュー3周目の HIGH）。
	// **段2 を通った時点で、担当continuo の値はこの continuo の選択肢ではなくなっている。**
	// **担当でない機械の pane を残してはならない**（3-77c の「担当を外された機械は、
	// その branch へ push してはならない」と同じ向きである）。
	// **抜けさせないと `stopWorker` が門で止まり、pane を閉じないまま
	// 下の `release` が run の登録から外す。**
	// **上の段1 の直前の門をすり抜けた窓（段1 と段2 のあいだに人間が引き取った）だけが、ここへ来る。**
	// **`leaveDirectChatMode` は印が立っていなければ偽を返して何もしない。**
	rs.leaveDirectChatMode()
	cleanupCtx, cancel := context.WithTimeout(
		keepCtx, time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
	defer cancel()
	// **閉じた記録は書かない**（設計 3-85c の表の「担当が別の機械へ移ったとき」の行。
	// この引数は `origin/main` の PR #297 を取り込んで生まれた）。
	// **段2 で `releaseOwnValue` が済んでいる**（担当continuo の欄を空にし、released を書いた）ので、この機械はもう担当ではない。
	// **担当を外された機械は issue へ書かない**（3-77c・3-83h）。
	// **保留の印も捨てる。**次に担当する機械が、自分が閉じたときに自分の記録を書く。
	o.stopWorker(cleanupCtx, rs, closedRecordSkip)
	// **段4。run の登録から外す。**落とすとスロットを永久に埋める。
	o.release(rs)
	o.logger.Info("1週間の枠が明けるのを待つ上限を超えたので、担当を手放しました"+
		"（次の担当は入札で決め直します。worktree は残します。カンバンへは書きません）",
		"identifier", issue.Identifier, "手放した担当continuo", o.selfDisplayName(),
		"after_run が成功したか", afterRunOK,
		// **`released` の本文が「どちらかはログに出ています」と約束している**ので、理由を載せる
		// （実装レビュー2周目の MEDIUM。3周目に別の行から、この行の欄へ移した）。
		// **別の行にすると、段2 が落ち続ける run で毎巡回積む**（3周目の MEDIUM）。
		// **成功したときは空である。**
		"after_run を走らせなかった理由", afterRunSkip,
		"weekly_wait_limit_minutes", o.cfg.RateLimit.WeeklyWaitLimitMinutes,
		"余裕の無い1週間の枠", shortKinds)
	return true
}

// postBid は入札のコメントを1件書く（設計 3-77a）。
//
// **入札のたびに新しいコメントを書く。**編集して使い回さない。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// nodeID: 下敷きの GitHub issue のノード ID。
// bid: 書く入札。
// 戻り値の1つ目: 書いた入札（投稿の時刻を埋めたもの）。
// 戻り値の2つ目: 書けたら true。
func (o *Orchestrator) postBid(
	ctx context.Context, issue tracker.Issue, nodeID string, bid handoff.Bid,
) (handoff.Bid, bool) {
	// **締め切りまでの長さを渡す。**コメントに「担当は約何分後に決まるか」を書くためである
	// （設計 3-77a）。issue を開いた人が、待てばよいのかを読めるようにする。
	if err := o.postOwnMarkedComment(ctx, nodeID, handoff.FormatBid(bid, o.handoffBidWindow())); err != nil {
		o.logger.Warn("入札のコメントを書けません（次の巡回でやり直します）",
			"identifier", issue.Identifier, "error", err)
		return handoff.Bid{}, false
	}
	o.logger.Info("入札しました",
		"identifier", issue.Identifier, "continuo", bid.Owner,
		"5時間余裕値", bid.FiveHour, "1週間余裕値", bid.Weekly, "判定スコア", bid.Score)
	// **投稿の時刻は自分の時計で埋める。**GitHub が付けた時刻は次の巡回で読み直す。
	// **この写しを使うのはこの巡回の締め切りの計算だけである。**
	bid.PostedAt = bid.At
	return bid, true
}

// handoffBidWindow は入札を締め切るまでの長さを返す（`tracker.provider.handoff.bid_window_ms`）。
//
// **0 のときも 0 のまま返す。**`idle_timeout_ms` と違って、**0 は未設定ではなく
// 「締め切りを待たずに勝者を決める」という指定である**（設計 3-77 / config の検査もそう書いている）。
// 既定へ差し替えると、その設定にした人が3分待たされる。
//
// 戻り値: 入札を締め切るまでの長さ。
func (o *Orchestrator) handoffBidWindow() time.Duration {
	return time.Duration(o.cfg.Tracker.Provider.Handoff.BidWindowMs) * time.Millisecond
}

// handoffIdleTimeout は担当を外すまでの長さを返す。
//
// **0 なら既定の18時間を使う**（設定に書かなくても効く）。
//
// 戻り値: 担当の continuo の最後の進捗報告からこれだけ経つと担当を外す長さ。
func (o *Orchestrator) handoffIdleTimeout() time.Duration {
	ms := o.cfg.Tracker.Provider.Handoff.IdleTimeoutMs
	if ms <= 0 {
		ms = config.DefaultHandoffIdleTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

// **既定は `config.DefaultHandoffIdleTimeoutMs` が持つ。**
// ここで定数を2つ目に置くと、設定の検査と実行時の値がずれる。

// viewerIdentity は、この機械が使っている gh の持ち主（ログイン名とノード ID）を返す。
//
// **使うのはログイン名である**（印の投稿者が自分のものかを見分ける。issue #369）。
//
// **一度取れたら覚えておく。**持ち主が変わるのは `gh auth switch` を人間が叩いたときだけで、
// その操作は continuo を止めずに行うものではない。
//
// **取れなかったときは `ghLoginRetryInterval` を空けてから取り直す**（設計 3-65 と同じ間隔）。
// 空けないと、`gh` が落ちているあいだ**巡回の候補ごとに GraphQL を1本ずつ投げる。**
//
// **取れたログイン名は `selfLogin` と突き合わせる**（設計 3-77f）。
// **同じ問いを2つの経路で聞いている**（`gh api user` と GraphQL の `viewer`）。
// **食い違ったら WARN を1行残す。**印と投稿者を突き合わせる経路（`hasRunComment`）と
// 持ち回りの経路が、別の名前で比べていることに気づけるようにする。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値の1つ目: 持ち主。
// 戻り値の2つ目: 取れれば true。
func (o *Orchestrator) viewerIdentity(ctx context.Context) (tracker.Assignee, bool) {
	o.mu.Lock()
	cached := o.viewer
	lastTried := o.viewerLastTriedAt
	o.mu.Unlock()
	if cached.ID != "" && cached.Login != "" {
		return cached, true
	}
	if !lastTried.IsZero() && o.now().Before(lastTried.Add(ghLoginRetryInterval)) {
		// **前に試して駄目だったばかりである。**候補ごとに投げ直さない。
		return tracker.Assignee{}, false
	}

	v, err := o.tracker.FetchViewer(ctx)
	if err != nil || v.ID == "" || v.Login == "" {
		o.mu.Lock()
		o.viewerLastTriedAt = o.now()
		o.mu.Unlock()
		if err != nil {
			o.logger.Warn("gh の持ち主を GraphQL から取れません", "error", err)
		}
		return tracker.Assignee{}, false
	}
	o.mu.Lock()
	o.viewer = v
	o.mu.Unlock()
	o.warnIfViewerDiffers(v.Login)
	return v, true
}

// warnIfViewerDiffers は、2つの経路で取れた持ち主が食い違っていたら WARN を1行残す
// （設計 3-77f）。
//
// **同じ問いを2つの経路で聞いている。**`ensureGHLogin` は `gh api user` を、
// `viewerIdentity` は GraphQL の `viewer` を引く。
// **どちらも同じ `gh` の認証を使うので、ふつうは一致する。**
// **食い違うのは `gh auth switch` を継続中に叩いたときだけである。**
// そのとき、印と投稿者を突き合わせる経路と持ち回りの経路が違う名前で比べることになる。
//
// **`selfLogin` は書き換えない**（設計 3-65）。あちらは「`gh api user` で取れたか」を
// 表しており、**取れていないあいだは取り直し続ける**という約束が乗っている。
// ここで埋めると、その取り直しが黙って止まる。
//
// login: GraphQL が返した持ち主のログイン名。
func (o *Orchestrator) warnIfViewerDiffers(login string) {
	o.ghLoginMu.Lock()
	current := o.selfLogin
	o.ghLoginMu.Unlock()
	if current == "" || strings.EqualFold(current, login) {
		return
	}
	o.logger.Warn("gh の持ち主が2つの経路で食い違っています（`gh auth switch` を叩きましたか）",
		"gh api user", current, "GraphQL の viewer", login)
}

// takeHandoffFetch は、持ち回りの判定でコメントを読む枠を1つ取る（設計 3-77a）。
//
// **1回の巡回で読める issue の数に上限を置く**（maxHandoffFetchesPerPoll）。
// **入札に負け続ける機械は空きスロットを埋めないので、候補のループが最後まで止まらない。**
// 104件のカンバンでは、30秒の巡回1回が数百リクエストになる。
//
// 戻り値: 枠を取れたら true。**偽ならこの巡回はここで打ち切る。**
func (o *Orchestrator) takeHandoffFetch() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.handoffFetches >= maxHandoffFetchesPerPoll {
		return false
	}
	o.handoffFetches++
	return true
}

// resetHandoffFetchBudget は、コメントを読む枠を巡回1回ぶんに戻す（設計 3-77a）。
//
// **巡回の頭で呼ぶ。**
func (o *Orchestrator) resetHandoffFetchBudget() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.handoffFetches = 0
}

// branchNameFor は、この issue のために使う branch の名前を返す（hold のコメントに書く）。
//
// **issue から一意に決まる**（`herdr.worktree.branch_template`）ので、担当が移っても同じ名前になる。
// **次の機械は、前の機械が push した続きから始められる。**
//
// issue: 対象の issue。
// 戻り値: branch の名前。組み立てられなければ空文字（hold のコメントの branch が空になるだけ）。
func (o *Orchestrator) branchNameFor(issue tracker.Issue) string {
	name, _, err := workspace.RenderBranch(o.cfg.Herdr.Worktree.BranchTemplate, toIssueRef(issue))
	if err != nil {
		o.logger.Warn("hold のコメントに書く branch 名を組み立てられません",
			"identifier", issue.Identifier, "error", err)
		return ""
	}
	return string(name)
}

// toCommentViews は tracker のコメントを、判定に要る形へ写す。
//
// **更新時刻も写す**（設計 5-3k）。エージェントは進捗の報告を
// **いちばん下にある自分のコメントへ書き足す**ので（設計 5-3j）、
// **これを落とすと、書き続けている機械の持ち回りの期限が1秒も進まない。**
//
// comments: issue に付いているコメントの全件。
// 戻り値: 判定に渡す形の写し。
func toCommentViews(comments []tracker.Comment) []handoff.CommentView {
	out := make([]handoff.CommentView, 0, len(comments))
	for _, c := range comments {
		out = append(out, handoff.CommentView{
			Author: c.Author,
			// **URL を落とさない。**立場を REST で確かめるときに、ここからコメントの ID を取り出す
			// （`trustedCommentViews`）。落とすと、他人が書いた印の立場を1件も読めない。
			URL:       c.URL,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			UpdatedAt: c.UpdatedAt,
		})
	}
	return out
}

// handoffLostOnResume は、作業を再開する前に担当が自分のままかを確かめる（設計 3-77c）。
//
// **1度も確かめていない run にだけ効く。**復元した run がそれである。
// **確かめずに turn を送ると、担当が移っていても丸ごと1回ぶん働く。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: 担当が移っていれば true。
// 戻り値の2つ目: いまの担当continuo の値（選択肢の名前）。1つ目が false なら空文字。
func (o *Orchestrator) handoffLostOnResume(ctx context.Context, rs *runState) (bool, string) {
	if !rs.handoffNeverChecked() {
		return false, ""
	}
	return o.verifyHandoff(ctx, rs)
}

// verifyHandoff は、いま担当が自分（この continuo）のままかを担当continuo の欄から読み直す（設計 3-77c / 3-77d）。
//
// **担当が移っていたら true を返す。**呼び出し側はその run を止める
// （引き継ぎの印・push を頼む turn は段 P3b がこの判定の上に載せる）。
//
//	値が自分の選択肢                                      移っていない
//	値が他の continuo の選択肢                            移った
//	値が空 ＋ 生きた hold が自分のもの                    移っていない（選択肢が一瞬消えただけ）
//	値が空 ＋ いちばん新しい hold が自分のものでない
//	         か、自分の hold に released が付いた           移った
//	値が空 ＋ hold を確かめられない                        分からないので止めない
//	値が continuo の選択肢ではない                         分からないので止めない
//	値を読めない                                          分からないので止めない
//
// **分からないときは止めない側へ倒す。**`gh` に一度届かなかっただけで走っている run を捨てない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: 担当が移っていれば true。
// 戻り値の2つ目: いまの担当continuo の値（選択肢の名前。空なら「（空）」）。1つ目が false なら空文字。
func (o *Orchestrator) verifyHandoff(ctx context.Context, rs *runState) (bool, string) {
	issue := rs.issue()
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		// **draft issue には担当continuo もコメントも書けない。**判定できないものを判定したことにしない。
		return false, ""
	}
	// **巡回の写しは使わず、いま読み直す。**turn の終わりは巡回と別の時刻に来るので、写しは最大で
	// 巡回1回ぶん古い。自分が書いた値を写しへ入れているので、写しを使うと替わったことが見えない。
	value, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return false, ""
	}
	set, owner := valueOwner(value)
	self := o.selfID()
	switch {
	case set && owner == self:
		rs.markHandoffChecked(o.now())
		return false, ""
	case set && owner != "":
		rs.markHandoffChecked(o.now())
		o.logReleasedRecord(ctx, issue, nodeID)
		return true, describeValue(value)
	case set:
		// **continuo の選択肢ではない値である。**誰へ移ったのかを言えないので止めない。
		rs.markHandoffChecked(o.now())
		return false, ""
	}
	// **値が空である。**生きた hold が自分のものなら、選択肢が一瞬消えただけである（3-77b）。
	taken, known := o.emptyValueTakenFromSelf(ctx, issue)
	if !known {
		return false, ""
	}
	rs.markHandoffChecked(o.now())
	if !taken {
		return false, ""
	}
	o.logReleasedRecord(ctx, issue, nodeID)
	return true, describeValue(value)
}

// emptyValueTakenFromSelf は、担当continuo の値が空の issue で、自分の hold が外れているか
// （＝その issue はもう自分のものではないか）を hold から決める（issue #369）。
//
// **値が空のときの「自分のものか」は、全部この1つで決める**（verifyHandoff・observeAssignee・
// mayReleaseOwnWork・mayMoveForAssignees・handOverIdleWorktree）。
//
//	自分の hold が生きている                                     自分のもの（選択肢が一瞬消えただけ。3-77b）
//	いちばん新しい hold が自分のもので released が無い（期限切れでも） 自分のもの（外す側は値を空にしてから released を書くので、その間の窓）
//	hold が1件も無い                                             自分のもの扱い（復元した run・前の版で着手した run。誰のものでもない）
//	自分の hold に、自分で released を書いた（自分から手放した）     自分のものではない（取られたのではない）
//	それ以外（他の continuo の hold が新しい・自分の hold に他の continuo が released を書いた） 自分のものではない
//
// **自分から手放した issue も「自分のものではない」と読む。**区別が要るのは handOverIdleWorktree だけで、
// そこは emptyValueStateOf を使う（2通目の released を書かない。issue #369 実装レビュー2周目）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// 戻り値の1つ目: 自分のものではないなら true。
// 戻り値の2つ目: コメントや立場を読めて答えを出せたなら true。**偽なら「分からない」である。**
func (o *Orchestrator) emptyValueTakenFromSelf(ctx context.Context, issue tracker.Issue) (bool, bool) {
	st, known := o.emptyValueStateOf(ctx, issue)
	if !known {
		return false, false
	}
	return st != emptyValueOwn, true
}

// emptyValueState は、担当continuo の値が空の issue が、この continuo から見てどういう状態かである。
type emptyValueState int

const (
	// emptyValueOwn は、自分のもの（自分の hold が外れていない・hold が無い）である。
	emptyValueOwn emptyValueState = iota
	// emptyValueTaken は、取られた（他の continuo の hold が新しい・自分の hold を他の continuo が外した）である。
	emptyValueTaken
	// emptyValueReleasedBySelf は、自分から手放した（自分の hold に、自分で released を書いた）である。
	// **もう自分のものではないが、取られたのでもない。**released は手放した道が書き終えている。
	emptyValueReleasedBySelf
)

// emptyValueStateOf は、担当continuo の値が空の issue の状態を hold から決める（emptyValueTakenFromSelf の表）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// 戻り値の1つ目: 状態。
// 戻り値の2つ目: コメントや立場を読めて答えを出せたなら true。**偽なら「分からない」である。**
func (o *Orchestrator) emptyValueStateOf(ctx context.Context, issue tracker.Issue) (emptyValueState, bool) {
	hold, known := o.holdStateOf(ctx, issue)
	if !known {
		return emptyValueOwn, false
	}
	return o.emptyValueStateFrom(hold), true
}

// emptyValueStateFrom は、読んだ hold の状態を emptyValueTakenFromSelf の表に当てる（GitHub を読まない）。
//
// **巡回ごとに値が空の issue を見る道は、holdStateCached で読んだ hold をこれに渡す**
// （issue #369 実装レビュー4周目 HIGH。毎巡回コメントを全件読まない）。
func (o *Orchestrator) emptyValueStateFrom(hold handoff.HoldState) emptyValueState {
	self := o.selfID()
	switch {
	case !hold.Found || hold.OwnedLiveBy(self) || hold.LatestOwnedBy(self):
		return emptyValueOwn
	case hold.ReleasedBySelf(self):
		return emptyValueReleasedBySelf
	}
	return emptyValueTaken
}

// mayReleaseOwnWork は、自分から担当を手放してよいか（`after_run` の `git push` を走らせてよいか）を
// 担当continuo の欄から読み直す（設計 3-27。issue #197 / #369）。
//
// **`verifyHandoff` と問いが違う。**あちらは「走っている run を止めてよいか」で、
// **分からないときは止めない側へ倒す。**こちらは「利用者が書いた `git push` を走らせてよいか」で、
// **分からないときは走らせない側へ倒す。**
//
//	値が自分の選択肢                         手放してよい
//	値が空 ＋ 自分の hold が外れていない       手放してよい（emptyValueTakenFromSelf。verifyHandoff と同じ判定）
//	値が空 ＋ 自分の hold が外れている         手放さない（別の continuo が担当を取った。欄はその continuo が書き戻す前の窓）
//	値が他の continuo の選択肢               手放さない（担当は移っている）
//	値が continuo の選択肢ではない           手放さず、止めもしない（verifyHandoff の case set と同じ側。誰へ移ったかを言えない）
//	値・コメント・立場を読めない             分からない
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: 判定。**releaseVerdictUnknown は「手放してよい」ではなく「分からない」である。**
// 戻り値の2つ目: 担当が移っていたとき（releaseVerdictLost）の、いまの担当continuo の値。
func (o *Orchestrator) mayReleaseOwnWork(ctx context.Context, rs *runState) (releaseVerdict, string) {
	issue := rs.issue()
	if issueNodeID(issue) == "" {
		// **draft issue には担当continuo を書けない。**判定できないものを判定したことにしない。
		return releaseVerdictUnknown, ""
	}
	// **写しを使わず読み直す。**古い値で push 先を決めない。
	value, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return releaseVerdictUnknown, ""
	}
	if o.isOwnValue(value) {
		return releaseVerdictMine, ""
	}
	set, owner := valueOwner(value)
	if !set {
		taken, known := o.emptyValueTakenFromSelf(ctx, issue)
		if !known {
			return releaseVerdictUnknown, ""
		}
		if taken {
			return releaseVerdictLost, describeValue(value)
		}
		return releaseVerdictMine, ""
	}
	if owner == "" {
		// **continuo の選択肢ではない値（FromOtherField を含む）。**
		return releaseVerdictNotContinuo, ""
	}
	return releaseVerdictLost, describeValue(value)
}

// releaseVerdict は mayReleaseOwnWork の判定である（issue #369 実装レビュー3周目で、真偽2つから分けた）。
type releaseVerdict int

const (
	// releaseVerdictUnknown は、値・コメント・立場を読めず、分からないことを表す（手放さない）。
	releaseVerdictUnknown releaseVerdict = iota
	// releaseVerdictMine は、まだ自分の担当なので手放してよいことを表す。
	releaseVerdictMine
	// releaseVerdictLost は、担当が他の continuo へ移った（か取られた）ことを表す（手を離す道へ入る）。
	releaseVerdictLost
	// releaseVerdictNotContinuo は、値が continuo の選択肢ではないことを表す（手放さず、止めもしない）。
	releaseVerdictNotContinuo
)

// logReleasedRecord は、この continuo の担当が外された記録が issue にあればログへ残す
// （RUCM「issueを1件処理する」の代替フロー「担当が移った」の、released のコメントの中身を記録に残す段）。
//
// **これが無いと「担当が移った」としか残らず、いつ・どの continuo が外したのかを辿れない。**
//
// **読めなくても何も止めない。**判定は呼び出し側で既に出ている。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// nodeID: 下敷きの GitHub issue のノード ID。
func (o *Orchestrator) logReleasedRecord(ctx context.Context, issue tracker.Issue, nodeID string) {
	comments, _, err := o.tracker.FetchAllComments(ctx, nodeID, o.cfg.Tracker.Provider.Comments)
	if err != nil {
		o.logger.Warn("担当が外された記録を読めません（判定は済んでいるので、この run は止めたままです）",
			"identifier", issue.Identifier, "error", err)
		return
	}
	r, ok := handoff.LatestReleasedFrom(toCommentViews(comments), o.selfID())
	if !ok {
		return
	}
	o.logger.Info("この continuo の担当が外された記録が issue にあります",
		"identifier", issue.Identifier, "外した continuo", r.Owner,
		"branch", r.Branch, "外した時刻", r.At)
}

// stopHandoffLostClaimed は、終わらせる最中の標識を確保済みの run で担当が移っていたときに、
// 引き継ぎの印を付けて手を離す道へ渡す（issue #197 / #369）。
//
// **呼ぶのは、枠の上限で手放す経路の `!mine` の枝だけである。**そこは既に標識を確保している
// （いったん `endTerminal` で戻すと、その隙に別の goroutine が同じ run を掴める）。
// **direct chat を抜けさせるのは、渡す先の `leaveForHandoffClaimed` が行う**（印が立っていなければ何もしない）。
// **push は頼まない。**枠を使い切った Claude Code は動けない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// newAccount: いまの担当continuo の値（ログに出す）。
func (o *Orchestrator) stopHandoffLostClaimed(ctx context.Context, rs *runState, newAccount string) {
	rs.markHandoffMoved(newAccount)
	o.leaveForHandoffClaimed(ctx, rs)
}

// ownIssueMarginGate は、担当が既にこの機械にある issue に着手する前に、レートリミットのマージンを見る
// （issue #262。設計 3-27a の着手の前）。
//
// **人間の決定は「担当になっているが一度blockedなどになっている状態で、余裕%が0%以下なら、
// In Progressステータスなどに遷移しても新たにrunを開始せず即座にblockedに遷移する」である**（2026-10-05）。
// **当てる期間は、マージンを切った期間と、Claude Code が動けない期間（マージン0の期間を含む）である。**
//
//	行き先が無い（どちらの期間も無い・使用率を読めていない） … 今どおり着手する
//	Blocked                                                … Claude Code を起動せずに Status を戻す
//	担当を外す。Claude Code が動ける                        … いつもどおり着手する（最初の turn で切り上げの文が添わる）
//	担当を外す。Claude Code が動けない                      … run を始めずに担当を外す
//
// **「担当を外す」は、新しい値（`fresh`）でもう1度判定して同じ答えのときだけ当てる。**
// 担当を外すと戻せないためである。新しい値が無いか、答えが違えば、その巡回では着手も手放しもせず、
// `Ready` のまま残して次の巡回で判定し直す。
//
// **Status を戻すか担当を外す前に、issue を ID で取り直し、Status と担当continuo の値がまだそのままかを確かめる。**
// 候補の一覧は反映が遅れ、直前に `Blocked` にした issue が着手待ちのまま返ることがある。
//
// **Status を書かなかったとき（既に `failure_state` だった・人間が動かしていた）は、何も投稿しない。**
// 今の着手が Status を書けなかったときと同じく、静かに見送る。**書けなかったときは、着手しないまま
// 次の巡回で試し直す。**
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 着手しようとしている issue。
// fresh: この巡回で読んだ新しい値。新しくなければ nil。
// usable: 同じ錠で読んだ使える値。読めていなければ nil。
// 戻り値: 着手してよいか。
func (o *Orchestrator) ownIssueMarginGate(
	ctx context.Context, issue tracker.Issue, fresh, usable *ratelimit.Snapshot,
) handoffDecision {
	if o.marginStatusPath == "" {
		// **使用率を読まない設定（`rate_limit.source: none`）では、もともと使用率が無い。**
		return handoffDecision{proceed: true}
	}
	now := o.now()
	dest := handoff.Decide(usable, o.bidMargins(now), o.weeklyWaitLimit(), now, handoff.PhaseBeforeDispatch)
	if dest == handoff.DestNone {
		return handoffDecision{proceed: true}
	}
	cannot := usable.AnySelected(handoff.CannotWork())
	if dest == handoff.DestRelease {
		if handoff.Decide(fresh, o.bidMargins(now), o.weeklyWaitLimit(), now, handoff.PhaseBeforeDispatch) != handoff.DestRelease {
			// **Debug にする。**新しい値が無いあいだ（使える値は最長30分残る）、巡回のたびに issue ごとに出るためである。
			o.logger.Debug("担当が自分の issue ですが、担当を外すかを新しい値で確かめられないので、この巡回では着手しません（次の巡回で判定し直します）",
				"identifier", issue.Identifier)
			return handoffDecision{}
		}
		if !cannot {
			o.logger.Info("担当が自分の issue で、1週間の期間で待つ上限を超えています。着手して、最初の turn で切り上げさせてから担当を外します",
				"identifier", issue.Identifier, "マージンを切った期間", o.marginCutKinds(usable))
			return handoffDecision{proceed: true}
		}
	}
	if !o.ownIssueStillAsCandidate(ctx, issue) {
		return handoffDecision{}
	}
	if dest == handoff.DestRelease {
		// **Claude Code が動けない。**人間の「レートリミットに達していたらもう何もできないので
		// 途中までのものは諦める」（2026-10-05）のとおり、Claude Code も `after_run` も走らせずに外す。
		o.logger.Info("使用率100%で Claude Code を起動できないので、Claude Code も after_run も走らせずに担当を外します",
			"identifier", issue.Identifier)
		o.releaseOwnValue(ctx, issue,
			"使用率100%で担当を外そうとしましたが", handoff.ReleaseReasonWeeklyWaitLimitNotStarted)
		return handoffDecision{}
	}
	moved, err := o.writeFailureState(ctx, issue)
	if err != nil {
		return handoffDecision{}
	}
	if !moved.Wrote {
		o.logger.Info("着手の前に Status を戻そうとしましたが、書きませんでした（既に戻っているか、人間が動かしています）",
			"identifier", issue.Identifier)
		return handoffDecision{}
	}
	o.logger.Info("担当が自分の issue ですが、レートリミットのマージンを切っているので、Claude Code を起動せずに Status を戻しました",
		"identifier", issue.Identifier, "遷移先", o.cfg.Tracker.FailureState)
	o.postFailureNotice(ctx, issue, o.ownIssueBlockedReason(usable), handoffContext{}, moved)
	return handoffDecision{}
}

// ownIssueStillAsCandidate は、issue を ID で取り直し、Status がまだ着手する Status で、
// 担当continuo の値がまだこの continuo の選択肢かを確かめる（issue #262 / #369）。
//
// 戻り値: そのままなら true。取り直せないときも false（次の巡回でやり直す）。
func (o *Orchestrator) ownIssueStillAsCandidate(ctx context.Context, issue tracker.Issue) bool {
	ok, state := o.dispatchStatusAllowed(ctx, issue.ID, issue.Identifier)
	if !ok {
		return false
	}
	value, read := o.freshAssigneeValue(ctx, issue.ID)
	if !read {
		return false
	}
	if !o.isOwnValue(value) {
		o.logger.Info("着手の前に読み直したら担当continuo が変わっていたので、何もしません",
			"identifier", issue.Identifier, "Status", state, "担当continuo", describeValue(value))
		return false
	}
	return true
}

// ownIssueBlockedReason は、着手の前に Status を戻すときの理由を組み立てる（issue #262）。
//
// usable: 判定に使った使える値。
// 戻り値: 人間へ見せる理由。
func (o *Orchestrator) ownIssueBlockedReason(usable *ratelimit.Snapshot) string {
	periods := o.beforeDispatchPeriods(usable)
	return fmt.Sprintf(
		"担当がこの機械の issue ですが、レートリミットのマージンを切っている（または使用率100%%）ので、"+
			"**Claude Code を起動せずに** Status を戻しました。**担当continuo はこの continuo のままです。**%s"+
			"\n【対処】リセットのあとに Status を着手待ちへ戻してください。リセットの前に戻すと、もう1度この Status へ戻ります。%s",
		describeMarginPeriods(periods), o.daysTableReturnNote(periods))
}

// postForeignOptionNotice は、担当continuo の値が continuo の選択肢でないこと（か、同じ名前の欄が2つあること）の案内を、
// まだ書いていなければ1回だけ書く（設計 7 / 7-1）。
//
// **書く前に issue のコメントを読み、前の起動で書いた案内を探す。**メモリの印は再起動で消えるので、
// 探さないと再起動のたびに同じ案内が増える（消す手段が無い）。
// **コメントが上限で切れていたら書かない。**前に書いたかどうかを確かめられないからである。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 案内を書く issue。
// nodeID: 下敷きの GitHub issue のノード ID。
// reason: 案内の理由（GateReasonForeignOption か GateReasonDuplicateField）。
func (o *Orchestrator) postForeignOptionNotice(ctx context.Context, issue tracker.Issue, nodeID string, reason GateReason) {
	if !o.takeHandoffFetch() {
		// 枠が尽きた。案内は次の巡回で書く（書き終えるまで `noteGate` は真を返し続ける）。
		return
	}
	comments, truncated, err := o.tracker.FetchAllComments(ctx, nodeID, o.cfg.Tracker.Provider.Comments)
	if err != nil {
		o.logger.Warn("コメントを読めないので、着手できずに止まっていることの案内はこの巡回では書きません",
			"identifier", issue.Identifier, "error", err)
		return
	}
	viewer, ok := o.viewerIdentity(ctx)
	if !ok {
		// **gh の持ち主のログイン名が分からないと、前に書いた案内を見つけられない**（gateNoticedIn は空の
		// ログイン名で何も見つけない）。書くと案内が2通になるので、この巡回では書かない（実装レビュー2周目）。
		o.logger.Info("gh の持ち主を確かめられないので、着手できずに止まっていることの案内はこの巡回では書きません",
			"identifier", issue.Identifier)
		return
	}
	at, found := gateNoticedIn(comments, viewer.Login, reason)
	switch {
	case found:
		// **前の起動で書いてある。**印だけ立てて、二度と書かない。**`found` を先に見る。**
		o.markGateNoticed(issue.ID, reason, at)
	case truncated:
		o.logger.Warn("コメントが多すぎて、前に案内を書いたかどうかを確かめられないので書きません",
			"identifier", issue.Identifier)
		o.markGateNoticeSkipped(issue.ID, reason, GateNoticeTooManyComments)
	default:
		o.postGateNotice(ctx, issue, nodeID, reason)
	}
}
