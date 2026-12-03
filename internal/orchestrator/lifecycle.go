package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/normalize"
	"github.com/maimuzo/continuo/internal/statussignal"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// handleTurnEnd は turn が終わったあとの処理をひとまとめに行う（設計 3-5 の図）。
//
//  1. transcript を読んで表明とトークンを取る（設計 3-15 / 3-25。**1回開いて両方を取る**）
//  2. 表明どおりに Status を動かす（グループの他の issue も動かす。設計 3-26）
//  3. Status を ID 指定で取り直し、その値で分岐する
//     terminal_states           … コメントを確かめてから worktree と branch を片付ける
//     active_states             … max_dispatch_turns に未到達なら次の turn、到達なら failure_state
//     知らない Status（対応表のキー）… 本来の Status へ戻し、**書き込みの結果で判定し直す**（設計 3-54 / 3-56）
//     どちらでもない（引き渡し） … コメントを確かめてから worker を止める。**worktree は消さない**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: この run が終わったら true（turn ループを止める）。
func (o *Orchestrator) handleTurnEnd(ctx context.Context, rs *runState) bool {
	// **人間が引き取っていたら、この turn の表明を1行も読まない**（設計 3-83）。
	//
	// **turn ループの手前の検査と2重になっているが、外してはならない。**すり抜けると
	// `applySignals` が走り、**人間がさっき動かしたカードが `Blocked` へ書き換えられる。**
	// そうなると Status がdirect chat から外れ、次の巡回が pane を閉じにいく。
	if rs.inDirectChatMode() {
		o.logger.Info("人間が引き取っているので、この turn の表明は読みません（pane は閉じません）",
			"identifier", rs.issue().Identifier)
		return true
	}

	// **担当が自分でなくなっていないかを、turn の終わりごとに確かめる**（設計 3-77c。issue #369）。
	// 移っていたら引き継ぎの印を付け、**この turn の表明は読まない**（Status を書かない）。
	// push を頼むか手を離すかは `handoffAtTurnEnd` が決める。push を頼んだ turn の終わりなら、ここで手を離す。
	if done, handled := o.handoffAtTurnEnd(ctx, rs); handled {
		return done
	}

	signals := o.readSignals(ctx, rs)
	rs.setMissingSignal(len(signals) == 0)
	// **取り得る値に無かった表明を控える**（issue #274 の経路2。設計 3-25）。
	// 次の継続の指示が「続けてください」の代わりに、その値と取り得る値の一覧を返す。
	// **`applySignals` と同じ判定（`statussignal.Lookup`）で数える。**別の比べ方をすると、
	// Status を動かした値を「決まり以外」と返すことになる。
	rs.setInvalidSignals(statussignal.FindInvalid(signals, o.cfg.Tracker.StatusSignalMap))
	o.applySignals(ctx, rs, signals)

	// **ここだけは「誰が Status を書いたか」も取る**（設計 3-61）。この写しを `rs.setIssue` で
	// 控え、止めるときの案内（`automatedStateHint` の、対応表に無い Status の側）が読む。
	// **書き戻すかどうかは、この記録では決めない**（設計 3-54。issue #299）。
	current, ok, _ := o.refreshIssue(ctx, rs, true)
	if !ok {
		// 見つからない。continuo は面倒を見ない（設計 3-10 の「いつ手放すか」）。
		o.abandonRun(ctx, rs, "この issue がカンバンから見えなくなりました。"+
			"**turn が終わったので issue を ID 指定で取り直したところ、カンバンから返ってきませんでした。**"+
			"\n【確かめ方】カンバンでこの issue を探してください。archive されているか、"+
			"カンバンから外されているはずです。"+
			"\n【よくある原因】人間がカンバンから外した / issue を archive した。"+
			"\n【対処】続きを進めたいならカンバンへ戻し、Status を着手待ちにしてください。"+
			"worktree は残してあります（下記）。")
		return true
	}
	rs.setIssue(current)
	return o.decideAfterTurn(ctx, rs, current, true)
}

// decideAfterTurn は取り直した Status を見て、turn ループを続けるかどうかを決める
// （設計 3-5 の図）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// current: 取り直した issue。
// mayRewrite: 対応表のキーの Status を書き戻してよいか（書いた主体は問わない）。
// **書き戻したあとの判定し直しでは偽で呼ぶ**（同じ turn で二度書きに行かないため）。
// 戻り値: この run が終わったら true（turn ループを止める）。
func (o *Orchestrator) decideAfterTurn(
	ctx context.Context, rs *runState, current tracker.Issue, mayRewrite bool,
) bool {
	switch {
	case config.IsDirectChatState(o.cfg.Tracker, current.State):
		// **人間が引き取った**（設計 3-83f）。**巡回より先に turn の終わりが来ただけである。**
		//
		// **引き渡しとして扱ってはならない。**`default` へ落とすと `finishRun` が
		// 引き渡しの通知を投稿し、`ensureAgentComment` が人間の pane へ指示を送り、
		// **pane を閉じる。**カードを動かしてから話しかけた利用者が、そのまま踏む。
		//
		// **ここでは direct chat へ入れない**（設計 3-83b）。turn の後始末をせずに戻るだけで、
		// **入れるのは次の巡回の段1 である。**担当continuo の判定（3-83h）を当てる場所を1つに保つためである。
		//
		// **送る印は立てておく。**ここで turn ループは終わるので、次の巡回より先に人間が作業中の Status へ
		// 戻すと、ループも送る印も無い run が残り、戻しても指示が1つも届かない。
		// direct chat へ入れば `wakeRuns` が飛ばし、抜けるときに `updateDirectChatMode` が下ろす
		// （hold と `running_state` を書き終えてから立て直す）。入らずに戻れば次の巡回で送る。
		o.logger.Info("人間が引き取ったので、この turn の後始末をせずに戻ります（次の巡回で direct chat へ入れます）",
			"identifier", current.Identifier, "状態", current.State)
		rs.setNeedsPrompt()
		return true
	case containsFold(o.cfg.Tracker.TerminalStates, current.State):
		o.finishRun(ctx, rs, "", fmt.Sprintf("Status が %s になりました", current.State))
		return true
	case containsFold(o.cfg.Tracker.ActiveStates, current.State):
		// 次の turn へ。打ち切りの判定は turnLoop の先頭で行う。
		// **外から動かされていた記録は消す**（設計 3-50 / 3-74）。表明で戻ったのだから、
		// 猶予の起点も捨てる。
		rs.clearExternalMove()
		// **切り上げの指示を送った turn の終わりなら、行き先を決める**（issue #262。設計 3-27a）。
		// **Status がまだ作業中のときだけ、ここへ来る。**Claude Code の表明で Status が動いていれば
		// （完了や質問）、上の枝の今の流れが先である。
		// **フラグはこの枝で読んで下ろす。**書き戻しのあとの判定し直し（`rewriteAndDecide`）も、
		// 書けたらこの枝へ来るので、入口で下ろすと判定し直しの側で読めなくなる。
		if rs.takeMarginCutSent() {
			return o.decideAfterMarginCut(ctx, rs)
		}
		return false
	case current.State != "" && !o.isKnownState(current.State):
		if mayRewrite {
			if target, claim, ok := o.claimAutomatedRewrite(rs, current); ok {
				return o.rewriteAndDecide(ctx, rs, current, target, claim)
			}
		}
		// **猶予を置いて待った先である**（設計 3-50）。turn の終わりまで待ったが、
		// エージェントは正しい Status への表明を出さなかった。**黙って終えない。**
		o.finishRunUnknownState(ctx, rs, current.State)
		return true
	default:
		// 引き渡し（In Review / Blocked）。**worker は止めるが worktree は残す**（設計 3-5）。
		o.finishRun(ctx, rs, "", fmt.Sprintf("Status が %s になりました（人間へ引き渡します）", current.State))
		return true
	}
}

// decideAfterMarginCut は、切り上げの指示を送った turn の終わりに、行き先を決める
// （issue #262。設計 3-27a の turn の終わりの段1〜5）。
//
// **段1（direct chat）と段2（Status が動いた）は、呼び出し側の `decideAfterTurn` が先に当てている。**
// ここは残りの3つを、上から順に当てる。**使える値はここで1回だけ取る。**切り上げの turn は長くなりうるので、
// 送ったときの値は使わない。
//
//	Claude Code が動けない（5時間の期間か全体の1週間の期間が使用率100%） … 今の動き（次の turn へ。使用率100%の待ちに任せる）
//	マージンを切った期間が在る                                           … 行き先の表（Blocked へ戻すか、「行き先を待つ」印）
//	どれも無い（切り上げのあいだにリセットされたか、使用率を読めていない） … 次の turn へ（「続けてください」）
//
// **Claude Code が動けないときに今の動きへ回すのは、人間の回答「リセットを待つで良い。100%になってるのだから
// リセットまで何もできない」（2026-10-17）のとおりである。**次の turn は、使用率100%のあいだに組み立てるので
// 「続けてください」になり（`marginCutForTurn` は動けないとき偽）、Claude Code が応答しないまま今の使用率100%の
// 待ちに入る。**リセットのあとに切り上げの指示が届くとは限らない。**ほかの期間がまだ切っていれば、Claude Code が
// スキル「reporting-progress」の「レートリミットのマージンを切ったら、切り上げる」で自分で確かめて切り上げるか、その次の turn の終わりの判定が止める。
//
// **「行き先を待つ」印を立てたら、何も送らずに turn ループを抜ける。**担当を外すのは、今の巡回の手放し
// （`releaseQuotaWaitExceeded`）である。印の立った run の扱いは `reconcileAwaitDestination` にある。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: この run の turn ループを止めるなら true。
func (o *Orchestrator) decideAfterMarginCut(ctx context.Context, rs *runState) bool {
	usable := o.readQuota().usable
	if usable != nil && usable.AnySelected(handoff.CannotWork()) {
		o.logger.Info("切り上げの turn が終わりましたが、使用率100%の期間があるので、今どおりリセットを待ちます",
			"identifier", rs.issue().Identifier)
		return false
	}
	now := o.now()
	switch handoff.Decide(usable, o.bidMargins(now), o.weeklyWaitLimit(), now, handoff.PhaseRunning) {
	case handoff.DestBlocked:
		o.finishRun(ctx, rs, o.cfg.Tracker.FailureState, o.marginCutBlockedReason(usable))
		return true
	case handoff.DestAwait:
		if rs.setAwaitDestination() {
			o.logger.Info("切り上げの turn が終わりました。1週間の期間で担当を外しうるので、行き先を巡回に決めさせます（何も送りません）",
				"identifier", rs.issue().Identifier,
				"マージンを切った期間", o.marginCutKinds(usable),
				"待つ上限", o.weeklyWaitLimit())
		}
		return true
	default:
		o.logger.Info("切り上げの turn が終わりましたが、マージンを切った期間がもう無い（または使用率を読めていない）ので、作業を続けさせます",
			"identifier", rs.issue().Identifier)
		return false
	}
}

// rewriteAndDecide は、対応表のキーの Status へ動かされた issue を書き戻し、
// **書き込みの結果が示す Status で「終わりかどうか」を判定し直す**（設計 3-56）。
//
// **戻す先が `terminal_states` になることはない。**`tracker.automated_state_rewrite` の
// 戻す先は `active_states` に入っていることを設定の検査が起動前に要求している
// （`validateAutomatedStateRewrite`。設計 3-55）。**書けたときの行き先は必ず「次の turn へ」である。**
// **`"Done": "AI Done"` のような終端への書き戻しは、そもそも起動しない。**
//
// **`UpdateStatus` は書いたあとに読み直さない。**返る `Previous` は
// **書きに行く直前**のカンバンの値である。だから「書いた直後にさらに動かされた値」は、
// この経路のどこにも現れない。**判定し直すのは、書けなかったときのためである。**
//
//	書けた（Wrote）             … カンバンは target になっている。target は active_states なので次の turn へ
//	既に target だった（Reached）… 同上
//	Previous が返って Reached が偽 … **人間が `terminal_states` へ動かしていた**ので書き戻しを断られた。
//	                              **その値で判定し直す**（終わった issue へ次の指示を送らない）
//	Previous も空              … item がもう見えない。次の巡回が拾い直す
//
// **書き込みのあいだだけ `beginRewrite` で書き戻しの印を取る**（設計 3-56）。
// turn の終わりの処理は表明を読む1秒ほどの待ちと2往復の書き込みを含む。
// **その間に巡回が「人間が動かした」と判断して run を手放すと、印が消えたあとに
// 「作業中」の Status がカンバンへ書かれる。**次の巡回はそれを候補として拾い直し、
// **同じ worktree に2本目の Claude Code を立てる。**
// **書き終えたら必ず印を返す**（`endRewrite`）。返さないと、このあと続く
// `decideAfterTurn` の `finishRun` が書き戻しの終わりを永久に待つ。
//
// **書き戻しの印は「終わらせる処理」の印とは別である。**同じ印にすると、
// **巡回からの書き戻しが飛んでいるだけの run を「終わりに向かっている」と読んで、
// turn ループが宙に浮く**（誰も終わらせていないのに turn ループだけが抜ける）。
//
//	別の書き戻しが飛んでいる（rewriteBusy）  … **turn ループは続ける。**着地する書き込みが Status を直す
//	終わりに向かっている（rewriteEnding）    … turn ループを止める
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// current: 書き戻す前の issue。
// target: 戻す先の Status 名。
// claim: 確保した書き戻しの枠。
// 戻り値: この run が終わったら true（turn ループを止める）。
func (o *Orchestrator) rewriteAndDecide(
	ctx context.Context, rs *runState, current tracker.Issue, target string, claim *rewriteClaim,
) bool {
	switch rs.beginRewrite() {
	case rewriteEnding:
		// 既に終わらせる処理が走っている（または run が終わっている）。
		// **確保した枠を返し、turn ループを止める。**
		claim.release()
		o.logger.Info("対応表にある Status を戻しませんでした（この run は既に終わりに向かっています）",
			"identifier", current.Identifier, "動かされた先の Status", current.State, "戻す先", target)
		return true
	case rewriteBusy:
		// **巡回からの書き戻しが既に飛んでいる。**この run は終わっていないので、
		// **turn ループを止めてはならない。**着地する書き込みが Status を直す。
		claim.release()
		o.logger.Info("対応表にある Status は、飛んでいる書き戻しに任せます（turn は続けます）",
			"identifier", current.Identifier, "動かされた先の Status", current.State, "戻す先", target)
		return false
	}
	// **turn ループの goroutine なので、ここは同期で書きに行ってよい。**
	moved, err := o.rewriteAutomatedState(ctx, rs, current, target, claim)
	// **印はここで返す。**このあとの `decideAfterTurn` は `finishRun` を通り、
	// そこで終わらせる処理の印を取る。持ったままだと、その取得が書き戻しの終わりを待って
	// 返らなくなる。
	rs.endRewrite()

	next := target
	switch {
	case err != nil:
		// **書き込みが失敗しても run は続ける。**失敗したのは continuo であって、
		// 人間が引き渡したわけではない。次の巡回が同じ判定でもう一度書きに行く。
		// **「戻せない」が続いたときは `claimAutomatedRewrite` が枠を渡さなくなり、
		// 猶予の時計が始まって人間へ渡る**（設計 3-56）。
		rs.clearExternalMove()
		return false
	case !moved.Reached && moved.Previous == "":
		// item がもう見えない。次の巡回が取り直して判断する。
		rs.clearExternalMove()
		return false
	case !moved.Reached:
		// **書きに行く直前のカンバンは `terminal_states` か `direct_chat_state` に入っていた**（`protectedStates`）。
		// 人間が「終わった」にしたか、引き取ったということなので、**その値で判定し直す。**
		next = moved.Previous
	}

	movedIssue := current
	movedIssue.State = next
	if next == target {
		// **書いたのは continuo である。**自動化が書いたという印を残したままにすると、
		// このあと止める経路が「カンバンの自動化が書きました」という的外れな案内を出す。
		movedIssue.StatusChangedBy = ""
		movedIssue.StatusChangedByAutomation = false
	}
	rs.setIssue(movedIssue)
	rs.clearExternalMove()
	return o.decideAfterTurn(ctx, rs, movedIssue, false)
}

// readSignals は turn が終わったあとに transcript を読んで表明を拾う（設計 3-25）。
//
// **turn が終わってから 0.5 秒待って読む。**`Stop` hook が走る時点では、その turn の
// 最後の text ブロックがまだ JSONL に書かれていない（13件すべてで未書き込み）。
// **見つからなければ 0.1 秒間隔で最大5回読み直す。5回で諦める**
// （待つ合計は 0.5 + 0.5 = 1.0 秒）。それでも無ければ「表明なし」として扱い、次の turn で促す。
//
// **トークンも同じ1回の読み取りで取る**（設計 3-15。2回開かない）。
// **結果はログに出し、あわせて `runState` にも控える**（ダッシュボードが読む。3-15 / 5-2）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値: 拾った表明（対象の識別子 → 値）。
func (o *Orchestrator) readSignals(ctx context.Context, rs *runState) map[string]string {
	snap := rs.snapshot()
	rs.mu.Lock()
	path := rs.TranscriptPath
	promptID := rs.PromptID
	// **セッション UUID を、パスと同じ区間で写し取る**（issue #238）。
	// **別々に読むと、その間に `restartWithNewSession` がセッションを採り直したときに、
	// 別のセッションのパスと UUID の対を台帳へ入れることになる。**
	sessionUUID := rs.SessionUUID
	rs.mu.Unlock()

	if path == "" {
		o.logger.Warn("transcript のパスが分からないので表明を読めません", "identifier", snap.Identifier)
		return nil
	}

	waits := make([]time.Duration, 0, transcriptRetryCount+1)
	waits = append(waits, transcriptFirstWait)
	for i := 0; i < transcriptRetryCount; i++ {
		waits = append(waits, transcriptRetryWait)
	}

	var last *TranscriptReadResult
	for _, d := range waits {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d):
		}

		result, err := ReadTranscript(path, promptID, o.cfg.Tracker.StatusSignalPrefix, snap.Identifier)
		if err != nil {
			o.logger.Warn("transcript を読めません", "identifier", snap.Identifier, "path", path, "error", err)
			continue
		}
		last = result
		if len(result.Signals) > 0 {
			o.logTokens(rs, path, sessionUUID, result.Usage)
			return result.Signals
		}
	}

	if last != nil {
		o.logTokens(rs, path, sessionUUID, last.Usage)
	}
	o.logger.Info("この turn には表明がありませんでした（次の turn で促します）", "identifier", snap.Identifier)
	return nil
}

// logTokens は集計したトークンをログに出し、`runState` と run をまたぐ累計に控える
// （設計 3-15 / issue #238）。
//
// **控えるのはダッシュボード（第9段階）が読むためだけである。**判断には使わない。
// **HTTP の要求ごとに transcript を開き直さない**ので、turn の終わりに1回だけ書く。
//
// **書き込みは `addTokenUsage` が1つの `o.mu` の区間でまとめて行う。**
// 累計と run ごとの値を別々に書くと、その隙間にダッシュボードが両方を読み切ったときに
// **「累計が走行中の run の合計より小さい」写しができる。**
// **ここで順序を守る必要は無い**（`addTokenUsage` の doc コメントを見よ）。
//
// **`addTokenUsage` は `rs.mu` の外で呼ぶ。**中で `o.mu` → `rs.mu` の順に取るので、
// `rs.mu` を持ったまま呼ぶと逆向きの入れ子ができる。
//
// **`path` は、ログに出すためだけに受け取る。**台帳が使うのはセッション UUID である
// （hook の `transcript_path` はエージェントが書き換えられる外部入力なので、鍵にしない）。
//
// rs: 対象の run。
// path: `usage` を読み出した transcript のパス（ログに出す）。
// sessionUUID: そのパスのセッション UUID。**`readSignals` がパスと同じ区間で写し取ったもの。**
// usage: 集計したトークン（その transcript 1ファイルの絶対値）。
func (o *Orchestrator) logTokens(rs *runState, path, sessionUUID string, usage TokenUsage) {
	identifier := rs.issue().Identifier
	clamped := o.addTokenUsage(rs, identifier, sessionUUID, usage, o.now())
	o.logger.Info("トークンを集計しました",
		"identifier", identifier,
		"api_calls", usage.APICalls,
		"input", usage.Input,
		"cache_creation", usage.CacheCreation,
		"cache_read", usage.CacheRead,
		"output", usage.Output,
	)
	if clamped {
		// **黙って丸めない。**累計が実際より小さくなったことを、あとから確かめられるようにする。
		o.logger.Warn("transcript の集計のうち、前回より小さかった項目の差分を0にしました",
			"identifier", identifier, "transcript_path", path)
	}
}

// applySignals は拾った表明どおりに Status を動かす（設計 3-25 / 3-26）。
//
// **対象を書かない行は、いま作業している issue を指す。**対象付きの行は
// `FetchIssueByIdentifier` で item を引く（その issue は `Ice Box` にあるので、巡回で
// 読んだ候補には入っていない）。
//
// **カンバンに載っていなかったら、その行を捨て、issue のコメントに
// 「カンバンに無いので動かせなかった」と書く**（人間が気づけるようにする）。
//
// **この機械の別の run が印を持っている issue にも書き込まない**（設計 3-26 の「安全のための制約」）。
// **書き間違えた1行で、別のエージェントが turn の途中で止まる**ためである。
// **守れるのは1台の中だけである。**別の機械が持ち回り（設計 3-77）で担当している issue は
// この機械の印を持たないので、この検査を抜ける。
//
// **`terminal_states` の issue は動かさない**（UpdateStatus が書く前に取り直して弾く）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// signals: 拾った表明。
func (o *Orchestrator) applySignals(ctx context.Context, rs *runState, signals map[string]string) {
	// **カンバンに載っていなかった対象は溜めて、1 turn につき1件のコメントにまとめる。**
	// 対象ごとに投稿すると、表明の行数ぶんだけ issue へコメントを書くことになる。
	var missing []string
	// **別の run が担当している対象も同じように溜める。**理由が違うので別のコメントにする。
	var claimed []string
	defer func() {
		o.noteSignalTargetsMissing(ctx, rs, missing)
		o.noteSignalTargetsClaimed(ctx, rs, claimed)
	}()

	for target, value := range signals {
		next, known := lookupSignalTarget(o.cfg.Tracker.StatusSignalMap, value)
		if !known {
			o.logger.Warn("表明の値が status_signal_map にありません（無視します）",
				"identifier", rs.issue().Identifier, "対象", target, "値", value)
			continue
		}
		if next == nil {
			// null は「その表明では Status を動かさない」である（既定では working）。
			o.logger.Info("表明を受けましたが Status は動かしません",
				"identifier", rs.issue().Identifier, "対象", target, "値", value)
			continue
		}

		itemID := ""
		nodeID := ""
		if strings.EqualFold(target, rs.issue().Identifier) {
			itemID = rs.issue().ID
			nodeID = issueNodeID(rs.issue())
		} else {
			found, ok, err := o.tracker.FetchIssueByIdentifier(ctx, target)
			if err != nil {
				o.logger.Warn("表明が指す issue を引けません",
					"identifier", rs.issue().Identifier, "対象", target, "error", err)
				continue
			}
			if !ok {
				o.logger.Warn("表明が指す issue がカンバンに載っていません（この行を捨てます）",
					"identifier", rs.issue().Identifier, "対象", target)
				missing = append(missing, target)
				continue
			}
			// **別の run が印を持っていたら、書かずに捨てる**（設計 3-26 の「安全のための制約」）。
			// **書き込むと、その run から見て「引き渡しの Status」になり、turn の途中でも
			// 即座に止められる**（reconcile の既定の枝が stopAndReleaseAsync を呼ぶ）。
			// **猶予はカンバンの自動化が書いたときだけ効く**ので、continuo 自身の書き込みは待ってもらえない。
			//
			// **引くのは、このプロセスの印（`o.runs`）だけである。**別の機械が持ち回り（設計 3-77）で
			// 担当している issue は印を持たないので、ここを抜けて Status が動く。
			// **hold のコメントを引けば分かるが、対象1件ごとにコメント全件の取得が要り**
			// （`FetchAllComments` はページを繰る）、**読んだ次の瞬間に別の機械が入札に勝つ余地も残る。**
			// **だから1台の中だけを守る**（設計 3-26 の「担当中の issue へは、表明から書かない」）。
			if other, held := o.lookupRunByID(found.ID); held && other != rs && !other.isFinished() {
				o.logger.Warn("表明が指す issue は別の run が担当中です（この行を捨てます）",
					"identifier", rs.issue().Identifier, "対象", target,
					"担当中の run", other.issue().Identifier, "遷移先", *next)
				claimed = append(claimed, target)
				continue
			}
			itemID = found.ID
			// **記録は動かされた issue へ書く。**代表の issue に何件も並べない（設計 3-26）。
			nodeID = issueNodeID(found)
		}

		// **書く直前に、引き継ぎの印をもう1度見る**（issue #369）。表明を読んでいるあいだに巡回が印を付けたら、
		// 担当でない continuo として Status を書いてしまう。
		if rs.handoffMarked() {
			o.logger.Info("引き継ぎの印が付いたので、表明どおりに Status を動かしません",
				"identifier", rs.issue().Identifier, "対象", target, "遷移先", *next)
			return
		}
		moved, err := o.tracker.UpdateStatus(ctx, itemID, *next, o.protectedStates())
		if err != nil {
			o.logger.Warn("表明どおりに Status を動かせません",
				"identifier", rs.issue().Identifier, "対象", target, "遷移先", *next, "error", err)
			continue
		}
		o.logger.Info("表明どおりに Status を動かしました",
			"identifier", rs.issue().Identifier, "対象", target, "遷移先", *next, "書き込んだか", moved.Wrote)
		if moved.Reached && itemID == rs.IssueID {
			// **いま作業している issue へ書けたときだけ控える**（設計 3-50）。
			// 知らない Status になったときに「元は何だったか」を書くために要る。
			rs.setLastWrittenState(*next)
		}
		o.postStatusMove(ctx, rs.issue().Identifier, nodeID, newStatusMove(moved, *next),
			signalMoveReason(rs.issue().Identifier, target, value, itemID == rs.IssueID))
	}
}

// signalMoveReason は、表明で Status を動かしたときの「なぜ」の文を作る（設計 3-29）。
//
// **表明を書いたのは、いま作業している issue のエージェントである。**対象が別の issue の
// ときは、誰の表明で動いたのかが分かるように、その issue の識別子を添える（設計 3-26）。
//
// identifier: いま作業している issue の識別子。
// target: 表明が指していた対象。
// value: 表明の値（`review` / `blocked` など）。
// self: 対象がいま作業している issue 自身かどうか。
// 戻り値: 「〜ためです」で終わる1文。
func signalMoveReason(identifier, target, value string, self bool) string {
	if self {
		return fmt.Sprintf("担当している Claude Code が `CONTINUO-STATUS: %s` と表明したためです", value)
	}
	return fmt.Sprintf("`%s` を担当している Claude Code が `CONTINUO-STATUS: %s %s` と表明したためです",
		identifier, target, value)
}

// noteSignalTargetsMissing は、表明が指す issue がカンバンに載っていなかったことを
// issue のコメントに残す（設計 3-25）。
//
// **1 turn につき1件にまとめる。**対象ごとに投稿すると、エージェントが印を並べた
// 行数ぶんだけコメントが積まれる。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// targets: 表明が指していた識別子の並び。空なら何もしない。
func (o *Orchestrator) noteSignalTargetsMissing(ctx context.Context, rs *runState, targets []string) {
	if len(targets) == 0 {
		return
	}
	nodeID := issueNodeID(rs.issue())
	if nodeID == "" {
		return
	}
	body := fmt.Sprintf("表明に書かれた %s は、このカンバンに載っていないので Status を動かせませんでした。",
		strings.Join(targets, " / "))
	if err := o.postComment(ctx, nodeID, body); err != nil {
		o.logger.Warn("表明の取りこぼしを投稿できませんでした", "identifier", rs.issue().Identifier, "error", err)
	}
}

// noteSignalTargetsClaimed は、表明が指す issue を別の run が担当していたことを
// issue のコメントに残す（設計 3-26）。
//
// **書き込みを止めただけでは、エージェントも人間も気づけない。**
// 番号を書き間違えたのなら、ここを読んで書き直せる。
//
// **書くのは、いま作業している issue のほうである。**担当中の issue へ書くと、
// 何も起きていない run のコメント欄が、他人の書き間違いで埋まる。
//
// **1 turn につき1件にまとめる**（`noteSignalTargetsMissing` と同じ理由）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// targets: 別の run が担当していた識別子の並び。空なら何もしない。
func (o *Orchestrator) noteSignalTargetsClaimed(ctx context.Context, rs *runState, targets []string) {
	if len(targets) == 0 {
		return
	}
	nodeID := issueNodeID(rs.issue())
	if nodeID == "" {
		return
	}
	body := fmt.Sprintf("表明に書かれた %s は、いま別の Claude Code が担当しているので Status を動かしませんでした。"+
		"\n【なぜ止めたか】担当中の issue の Status を外から動かすと、そのエージェントが turn の途中で止まります。"+
		"\n【対処】番号の書き間違いなら、正しい番号で表明を書き直してください。"+
		"意図して動かしたいのであれば、人間がカンバンから動かしてください。",
		strings.Join(targets, " / "))
	if err := o.postComment(ctx, nodeID, body); err != nil {
		o.logger.Warn("担当中の issue への表明を止めたことを投稿できませんでした",
			"identifier", rs.issue().Identifier, "error", err)
	}
}

// lookupSignalTarget は表明の値から遷移先の Status を引く。
//
// m: `tracker.status_signal_map`。
// value: 表明の値（`review` / `blocked` / `working` など）。
// 戻り値の1つ目: 遷移先の Status。nil なら動かさない。
// 戻り値の2つ目: キーがあれば true。
func lookupSignalTarget(m map[string]*string, value string) (*string, bool) {
	// **実体は `statussignal.Lookup` にある**（issue #274）。`continuo hook` も同じ判定を呼ぶ。
	return statussignal.Lookup(m, value)
}

// refreshIssue は issue を ID 指定で取り直す。
//
// **「いまの Status を書いたのは誰か」を取るかどうかは、呼ぶ側が渡す**（設計 3-61）。
// **関数単位では分けられない。**この1本を、記録を読む `handleTurnEnd` と
// 読まない `finishRunClaimed` の両方が通るからである。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// withTimeline: 記録も取るか。**真で呼ぶのは `handleTurnEnd` だけである。**
// そこだけが取り直した issue を `rs.setIssue` で控え、知らない Status の判定
// （`decideAfterTurn` → `claimAutomatedRewrite` / `finishRunUnknownState`）がそれを読む。
// 戻り値の1つ目: 取り直した issue。**取り直せなかったときは、控えてある古い写しである。**
// 戻り値の2つ目: カンバンから見えていれば true。
// 戻り値の3つ目: **本当に GitHub から取り直せたなら true。**
//
//	**偽のときの1つ目は、着手したときの写しである。**担当continuo もラベルも Status も、そのあと動いている見込みがある。
//	**見るのは `verifyHandoff` だけである。**あそこは「担当が自分から他人へ移ったか」を答えるので、
//	古い写しから答えると、担当を外された run が push まで走り切る（設計 3-77c）。
//	**`handleTurnEnd` と `finishRunClaimed` は、取り直せなくても古い写しで続ける。**
//	止めるほうが害が大きいためである（turn の結果を捨てる／片付けを止める）。
//	**代償は、古い Status からカンバンへ書く場合があることである**（`handleTurnEnd` は
//	`decideAfterTurn` を通って Status を書き直しうる）。**`origin/main` から同じ形である。**
func (o *Orchestrator) refreshIssue(ctx context.Context, rs *runState, withTimeline bool) (tracker.Issue, bool, bool) {
	var (
		issues []tracker.Issue
		err    error
	)
	if withTimeline {
		issues, err = o.tracker.FetchIssuesByIDs(ctx, []string{rs.IssueID})
	} else {
		issues, err = o.tracker.FetchIssuesByIDsWithoutTimeline(ctx, []string{rs.IssueID})
	}
	if err != nil {
		// **ここに1回きりの札を付けてはならない**（issue #173。9周目の6段で削除した）。
		// **この `Warn` は `origin/main` から在る既存のログである。**
		// **`refreshIssue` は4箇所から呼ばれ、枠の経路はそのうち1つでしかない。**
		// 枠の話のために、残る3つの経路のログの出方まで変えることになる。
		// **資料の 4-5 の #4 も、この症状を「直すものが無い」と結論している。**
		o.logger.Warn("issue を取り直せません", "identifier", rs.issue().Identifier, "error", err)
		return rs.issue(), true, false
	}
	if len(issues) == 0 {
		return tracker.Issue{}, false, true
	}
	return issues[0], true, true
}

// finishRun は run を正常に終える。
//
//  1. コメントを確かめ、無ければ 3-25 の9段で書かせる（**毎 turn ではない。run が終わるときだけ**）
//  2. workspace_hooks.after_run を1回だけ実行する（設計 3-9 の段0）
//  3. worker を止める（pane.close。設計 3-5）
//  4. Status が cleanup.on_states に入っていれば worktree と branch を片付ける（設計 3-9）
//  5. 印から外す
//
// **`failureState` が空でなければ、先に Status をそこへ落とす**（打ち切り・失敗のとき）。
//
// **終わらせる処理は1本に絞る**（`claimTerminal`）。次の巡回が同じ run を
// もう一度終わらせにかかると、`failure_state` への書き込みと引き渡しコメントの投稿が
// 二重になる。
//
// **書き戻しが飛んでいたら、終わるまで待ってから印を取る**（設計 3-56）。
// **待たずに戻ると、この run を終わらせる者が誰も居なくなる。**turn ループはここを
// 呼んだあと戻ってしまうので、Status も動かず、引き渡しのコメントも出ず、印も外れない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// failureState: 落とす先の Status。空なら落とさない。
// reason: 人間へ見せる理由。
func (o *Orchestrator) finishRun(ctx context.Context, rs *runState, failureState, reason string) {
	if !rs.claimTerminal(ctx) {
		return
	}
	o.finishRunClaimed(ctx, rs, failureState, reason)
}

// finishRunAsync は巡回のループから run を終わらせる（設計 3-8）。
//
// **印だけ同期で確保し、実際の処理は別の goroutine で回す。**`finishRun` は
// 3-25 の9段（`agent.prompt` を待ち受けつきで呼ぶ）を通ることがあり、
// **既定では最大1時間返らない。巡回のループの中で同期的に呼んではならない。**
//
// **書き戻しが飛んでいたら、この巡回では終わらせない**（`claimTerminal` で待たない）。
// 巡回のループを書き込み1回ぶん止めることになるためである。**次の巡回でやり直せばよい。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// failureState: 落とす先の Status。空なら落とさない。
// reason: 人間へ見せる理由。
func (o *Orchestrator) finishRunAsync(ctx context.Context, rs *runState, failureState, reason string) {
	if rs.beginTerminal() != terminalClaimed {
		return
	}
	// **送る印を下ろす**（設計 3-83f）。turn の終わりが direct chat を見て立てたものが残っている
	// ことがある。`wakeRuns` は終わらせている run を起こさないが、残すと打ち切りで run が続いたあとに読まれる。
	rs.takeNeedsPrompt()
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.finishRunClaimed(ctx, rs, failureState, reason)
	}()
}

// finishRunClaimed は `beginTerminal` を通したあとの本体である。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// failureState: 落とす先の Status。空なら落とさない。
// reason: 人間へ見せる理由。
func (o *Orchestrator) finishRunClaimed(ctx context.Context, rs *runState, failureState, reason string) {
	// **引き継ぎの印が付いた run は、Status を書かずに手を離す**（issue #369）。
	if o.divertForHandoff(ctx, rs) {
		return
	}
	// **人間が direct chat へ引き取っていたら、終わらせる処理をやめる**（設計 3-83f）。
	// **入口の1回だけでは足りない。**長い待ち（バックグラウンド処理・`ensureAgentComment`・`after_run`）の
	// あいだに人間がカードを動かすのが、この機能のいちばん普通の使い方である。
	// だから入口・通知の直前・`ensureAgentComment` を抜けた直後・`release` の直前で見る。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	o.logger.Info("run を終えます", "identifier", rs.issue().Identifier, "理由", summaryLine(reason))

	// **pane を閉じる前に、turn の終わりと同じ判定を1度通す**（設計 3-81）。
	// **通知より先に置く。**引き渡しの通知は1つの run につき1件しか出せないので
	// （`takeHandoffPost`）、あとに置くと「何を道連れにしたか」を書く先が残らない。
	//
	// **例外が1つある。**`finishRunUnknownState` は通知を投稿してからここへ来るので、
	// **その道の通知に載る一覧は、待つ前の写しである。**待っている間に終わったものも
	// 「止めた時点で走っていた」として並ぶ。**そちらを直すには通知の投稿を
	// この関数へ移すことになり、知らない Status の道が持っている
	// 「Status を動かした記録を添えない」という決まりと噛み合わない**（設計 3-50）。
	o.waitForBackgroundTasks(ctx, rs)

	if failureState != "" {
		// **Status を書く直前に、担当が他の continuo へ移っていないかを読み直す**（issue #369 実装レビュー2周目）。
		// 入口のあとの長い待ちのあいだに移っていたら、Status を書かずに手を離す。
		if o.divertIfHandedOff(ctx, rs) {
			return
		}
		moved, err := o.tracker.UpdateStatus(ctx, rs.IssueID, failureState, o.protectedStates())
		if err != nil {
			o.logger.Warn("Status を落とせません",
				"identifier", rs.issue().Identifier, "遷移先", failureState, "error", err)
		}
		// **`postHandoffComment` の直前にも見る**（設計 3-83f）。待っている間に人間が引き取っていたら、
		// 事実と違う引き渡しの通知を投稿しない（Status は `protectedStates` が守っている）。
		if o.abortTerminalForHuman(ctx, rs, reason) {
			return
		}
		o.postHandoffComment(ctx, rs, reason, newStatusMove(moved, failureState))
	}

	if o.ensureAgentComment(ctx, rs) || o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	// **after_run の直前にも、担当が他の continuo へ移っていないかを読み直す**（issue #369 実装レビュー2周目）。
	// 移っていたら after_run（利用者の `git push`）を走らせずに手を離す。成果を書かせられなかった道で
	// 担当が移っていたとき（foreignOwnedForFailure が印を付けた）も、ここで止まる。
	if o.divertIfHandedOff(ctx, rs) {
		return
	}
	o.runAfterRun(ctx, rs)
	o.stopWorker(ctx, rs, closedRecordWrite)

	// **最後まで通った run は、過去の失敗の記録を消す。**次に失敗したら0から数え直す。
	o.forgetFailure(rs.IssueID)

	// **「誰が Status を書いたか」は取らない**（設計 3-61）。ここで見るのは `State` だけであり、
	// **`rs.setIssue` でも控えない**ので、記録を読む経路へ空の写しが流れることも無い。
	current, ok, _ := o.refreshIssue(ctx, rs, false)
	// **`release` の直前にも見る**（設計 3-83f）。`after_run` のあいだに引き取られていたら、印を外さない。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	if ok && o.ws.ShouldCleanup(current.State) {
		o.cleanupWorktree(ctx, rs)
	}
	o.release(rs)
}

// protectedStates は「この Status になっていたら Status を書き込まない」一覧を返す
// （`tracker.UpdateStatus` の `blockedStates`）。
//
// **`tracker.terminal_states` に `tracker.direct_chat_state` を足したものである**（設計 3-83）。
//
// **人間が引き取ったカードの上へ書いてはならない。**書くと Status がdirect chat から外れ、
// **次の巡回が pane を閉じにいく。**とくに危ないのは表明の適用（`applySignals`）である。
// 人間と話している最中のエージェントの応答に `CONTINUO-STATUS: blocked` の1行が入るのは
// よくあることで、**それがそのままカードを `Blocked` へ動かしていた。**
// **issue #263 が名指ししている症状そのものである。**
//
// **`tracker.direct_chat_state` が空なら `terminal_states` そのものを返す。**
//
// **`dispatchBlockedStates` は別の一覧である。**あちらは着手の段2 が使う拒否リストで、
// `terminal_states` / `failure_state` / `dispatch_state` / `status_signal_map` の遷移先 /
// **`direct_chat_state`** を集める。**「`active_states` の外を全部」ではない。**
//
// 戻り値: 書き込みを断る Status の一覧。
func (o *Orchestrator) protectedStates() []string {
	directChat := strings.TrimSpace(o.cfg.Tracker.DirectChatState)
	if directChat == "" {
		return o.cfg.Tracker.TerminalStates
	}
	// **元の並びを書き換えない。**呼び出しごとに新しい並びを作る。
	out := make([]string, 0, len(o.cfg.Tracker.TerminalStates)+1)
	out = append(out, o.cfg.Tracker.TerminalStates...)
	if containsFold(o.cfg.Tracker.TerminalStates, directChat) {
		// **設定の検査が起動前に弾いているので、ここへは来ない。**来ても二重に足さない。
		return out
	}
	return append(out, directChat)
}

// failRun は着手やテンプレートの変数展開に失敗した run を失敗として扱う。
//
// **worktree は残す。**次の巡回に委ねられる場合があるためである。
//
// **worker を止める前にコメントを確かめる**（設計 3-25 の「いつ走らせるか」）。
// **まだ1回も turn を送っていない run では何も起きない**（`ensureAgentComment` が
// `StartedAt` のゼロ値で抜ける）。書かせる材料が無いためである。
//
// **書き戻しが飛んでいたら、終わるまで待ってから印を取る**（設計 3-56）。
// **待たずに戻ると、着手に失敗した run が誰にも失敗として扱われないまま残る。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 人間へ見せる理由。
func (o *Orchestrator) failRun(ctx context.Context, rs *runState, reason string) {
	if !rs.claimTerminal(ctx) {
		return
	}
	// **引き継ぎの印が付いた run は、Status を書かずに手を離す**（issue #369）。
	if o.divertForHandoff(ctx, rs) {
		return
	}
	// **人間が direct chat へ引き取っていたら、失敗として扱うのをやめる**（設計 3-83f）。
	// 入口・通知の直前・`ensureAgentComment` を抜けた直後・`release` の直前で見る（`finishRunClaimed` と同じ理由）。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	// **Status を書く直前に、担当が他の continuo へ移っていないかを読み直す**（issue #369 実装レビュー2周目）。
	// 入口のあとの長い待ちのあいだに移っていたら、Status を書かずに手を離す。
	if o.divertIfHandedOff(ctx, rs) {
		return
	}
	moved, err := o.tracker.UpdateStatus(ctx, rs.IssueID, o.cfg.Tracker.FailureState, o.protectedStates())
	if err != nil {
		o.logger.Warn("Status を落とせません",
			"identifier", rs.issue().Identifier, "遷移先", o.cfg.Tracker.FailureState, "error", err)
	}
	// **失敗は issue 単位で数える**（設計 3-16）。印はこのあと release で消えるので、
	// 印の中の RetryCount では次の巡回が0回目として拾い直してしまう。
	o.noteFailure(rs.IssueID, reason, moved.Reached && err == nil)
	// **`postHandoffComment` の直前にも見る**（設計 3-83f。`finishRunClaimed` と同じ理由）。
	// 書き込みを待っている間に人間が引き取っていたら、事実と違う引き渡しの通知を投稿しない
	// （Status は `protectedStates` が守っている）。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	o.postHandoffComment(ctx, rs, reason, newStatusMove(moved, o.cfg.Tracker.FailureState))
	if o.ensureAgentComment(ctx, rs) || o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	// **after_run の直前にも、担当が他の continuo へ移っていないかを読み直す**（issue #369 実装レビュー2周目）。
	if o.divertIfHandedOff(ctx, rs) {
		return
	}
	o.runAfterRun(ctx, rs)
	o.stopWorker(ctx, rs, closedRecordWrite)
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	o.release(rs)
}

// abandonRun は stall や時間切れで run を諦め、リトライを積む（設計 3-21）。
//
// **worker を止め、`max_retry_backoff_ms` の指数バックオフで待ってから再 dispatch する。**
// **リトライの回数が尽きたら `failure_state` へ落として人間へ渡す。**
// **バックオフ中も印には残す**（外すと30秒後の巡回で即座に拾い直され、バックオフが効かない）。
//
// **リトライを使い切って人間へ渡すときは、worker を止める前にコメントを確かめる**
// （設計 3-25 の「いつ走らせるか」の表。`max_dispatch_turns` に達した / stall で打ち切った、は
// 「走らせる」である）。**確かめないと、その run の成果が issue に何も残らない。**
// **リトライがまだ残っている場合は走らせない。**run はこのあと再 dispatch されて続くので、
// 打ち切りではないためである。
//
// **書き戻しが飛んでいたら、終わるまで待ってから印を取る**（設計 3-56）。
// **待たずに戻ると、諦めるべき run にリトライが1つも積まれない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 人間へ見せる理由。
func (o *Orchestrator) abandonRun(ctx context.Context, rs *runState, reason string) {
	if !rs.claimTerminal(ctx) {
		return
	}
	o.abandonRunClaimed(ctx, rs, reason)
}

// abandonRunAsync は巡回のループから run を諦める（設計 3-8）。
//
// **印だけ同期で確保し、実際の処理は別の goroutine で回す。**打ち切りのときは
// 3-25 の9段（`agent.prompt` を待ち受けつきで呼ぶ）を通るので、既定では最大1時間返らない。
//
// **書き戻しが飛んでいたら、この巡回では諦めない**（次の巡回でやり直す）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 人間へ見せる理由。
func (o *Orchestrator) abandonRunAsync(ctx context.Context, rs *runState, reason string) {
	if rs.beginTerminal() != terminalClaimed {
		return
	}
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.abandonRunClaimed(ctx, rs, reason)
	}()
}

// abandonRunClaimed は `beginTerminal` を通したあとの本体である。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 人間へ見せる理由。
func (o *Orchestrator) abandonRunClaimed(ctx context.Context, rs *runState, reason string) {
	// **引き継ぎの印が付いた run は、Status を書かず、リトライも積まずに手を離す**（issue #369）。
	if o.divertForHandoff(ctx, rs) {
		return
	}
	// **人間が direct chat へ引き取っていたら、打ち切るのをやめる**（設計 3-83f）。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	snap := rs.snapshot()
	if snap.RetryCount >= o.cfg.Agent.MaxRetries {
		o.logger.Warn("リトライの回数を使い切りました（人間へ渡します）",
			"identifier", snap.Identifier, "retry_count", snap.RetryCount, "理由", summaryLine(reason))
		// **順番は failRun と同じにする。**引き渡しの通知は1件だけ投稿できる
		// （takeHandoffPost）ので、**本当の理由が先に投稿枠を取らなければならない。**
		// 先に ensureAgentComment を呼ぶと、その中の failCommentRecovery が
		// 「作業を終えたと表明したのに何も書き残さなかった」という別の文面で枠を使い切り、
		// **stall で打ち切ったという本当の理由が issue に1文字も残らない。**
		// **Status を書く直前に、担当が他の continuo へ移っていないかを読み直す**（issue #369 実装レビュー2周目）。
		if o.divertIfHandedOff(ctx, rs) {
			return
		}
		moved, err := o.tracker.UpdateStatus(ctx, rs.IssueID, o.cfg.Tracker.FailureState, o.protectedStates())
		if err != nil {
			o.logger.Warn("Status を落とせません", "identifier", snap.Identifier, "error", err)
		}
		// **打ち切りも issue 単位で数える**（failRun と同じ器に積む）。
		o.noteFailure(rs.IssueID, reason, moved.Reached && err == nil)
		// **`postHandoffComment` の直前にも見る**（設計 3-83f。`finishRunClaimed` と同じ理由）。
		if o.abortTerminalForHuman(ctx, rs, reason) {
			return
		}
		o.postHandoffComment(ctx, rs, reason, newStatusMove(moved, o.cfg.Tracker.FailureState))
		// **打ち切りである。worker を止める前にコメントを確かめる**（設計 3-25）。
		if o.ensureAgentComment(ctx, rs) || o.abortTerminalForHuman(ctx, rs, reason) {
			return
		}
		// **after_run の直前にも読み直す**（finishRunClaimed と同じ理由）。
		if o.divertIfHandedOff(ctx, rs) {
			return
		}
		o.runAfterRun(ctx, rs)
		o.stopWorker(ctx, rs, closedRecordWrite)
		if o.abortTerminalForHuman(ctx, rs, reason) {
			return
		}
		o.release(rs)
		return
	}

	// **after_run の直前に読み直す**（finishRunClaimed と同じ理由）。移っていれば、リトライも積まずに手を離す。
	if o.divertIfHandedOff(ctx, rs) {
		return
	}
	o.runAfterRun(ctx, rs)
	// **リトライが残る枝は `ensureAgentComment` も `release` も通らない**（設計 3-83f）。
	// **`after_run` のあと、`addRetry` の直前に見る。**当たったら、バックオフへ入れずに
	// `PaneID` の判定で終える。生きた pane を持ったままバックオフへ入ると、明けたときの
	// 着手の段2 で印が外れ、誰も管理しない pane が残る。
	if o.abortTerminalForHuman(ctx, rs, reason) {
		return
	}
	o.stopWorker(ctx, rs, closedRecordWrite)

	backoff := retryBackoff(snap.RetryCount, time.Duration(o.cfg.Agent.MaxRetryBackoffMs)*time.Millisecond)
	count := rs.addRetry(o.now(), backoff)
	o.logger.Warn("run を諦めてリトライを積みました（バックオフの間も印には残します）",
		"identifier", snap.Identifier, "retry_count", count, "backoff", backoff, "理由", summaryLine(reason))
	// **run はまだ続く。**印を外しておかないと、次の stall の閾値でリトライが1つも
	// 積まれず、人間へ渡されないまま止まる。
	rs.endTerminal()
}

// stopAndReleaseAsync は worktree を残したまま worker を止め、印から外す
// （`SPEC.md` 8.5 Part B の「workspace を掃除せずに worker を止める」）。
//
// **巡回のループから呼ぶので、印だけ同期で確保して別の goroutine で回す**（設計 3-8）。
// `workspace_hooks.after_run` は利用者が書いた外部コマンドであり、どれだけ時間がかかるか
// continuo には分からない。
//
// **書き戻しが飛んでいたら、この巡回では止めない**（次の巡回でやり直す）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) stopAndReleaseAsync(ctx context.Context, rs *runState) {
	// **人間が引き取っている run は、印からも外さない**（設計 3-83）。
	//
	// **ここへ来る道が1つある。**巡回が「この issue はカンバンから見えなくなった」と
	// 判断したときである（`reconcileRunning` の最後のループ）。**item を archive しただけでも、
	// 取り直しが一時的にその item を返さなかっただけでも同じ形になる。**
	// **印を外すと、issue が戻ってきたときに巡回がこの run を見失い、
	// 同じ worktree にもう1つ Claude Code が立つ。**
	//
	// **`stopWorker` の門だけでは足りない。**あちらは pane を守るが、印は外れる。
	if rs.inDirectChatMode() {
		o.logger.Info("人間が引き取っているので、印からも外しません（pane も worktree も残します）",
			"identifier", rs.issue().Identifier)
		return
	}
	if rs.beginTerminal() != terminalClaimed {
		return
	}
	// **送る印を下ろす**（`finishRunAsync` と同じ理由。設計 3-83f）。
	rs.takeNeedsPrompt()
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		// **後片付けは「止めろ」と言われても最後までやる。**
		//
		// この run は既に終わったものとして扱われている（Status は動かした、
		// コメントも投稿した）。**そこで pane だけ閉じ損ねると、カンバン上は終わった issue の
		// pane が残り続ける。**`Close` は `wg.Wait()` でここを待つので、
		// 終わるまで待たせてよい。
		//
		// **期限は付ける。**herdr が応答しないときに、停止が永久に返らなくなるのを防ぐ。
		// **引き継ぎの印が付いた run は、after_run を走らせずに手を離す**（issue #369）。
		// **印が無くても、after_run の直前に担当continuo を読み直す**（実装レビュー2周目。finishRunClaimed と同じ理由）。
		if o.divertIfHandedOff(ctx, rs) {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(
			context.WithoutCancel(ctx), time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
		defer cancel()
		o.runAfterRun(cleanupCtx, rs)
		o.stopWorker(cleanupCtx, rs, closedRecordWrite)
		// **`release` の直前にも見る**（設計 3-83f）。入口は断るが、入口のあと `after_run` の最中に
		// direct chat へ動かすと、印だけ外れる。
		if o.abortTerminalForHuman(cleanupCtx, rs, "worker を止めて印から外すところでした") {
			return
		}
		o.release(rs)
	}()
}

// waitForBackgroundTasks は run を終える前に、バックグラウンド処理の申告を1度見る
// （設計 3-81）。
//
// **turn の終わりでは同じ判定をしている**（設計 3-2。待つ処理が残る `Stop` を受けたら
// turn の終わりとせずに待ち直す。`waitsForTurnEnd`）。**run の終わりでは1度も見ずに pane を閉じていた。**
// 走っていたものは道連れになり、次に同じセッションへ復帰したときに
// 「前のバックグラウンドコマンドに完了の記録が無い」という通知が発火する。
//
// **待つのは「まだ何かが動いていると分かるとき」だけである。**
//
//	待つ処理が無い            … 何もしない（Artifact の監視だけが残るときも。issue #357）
//	確認の画面で止まっている   … **待たない**（新しい `Stop` は二度と来ない）
//	それ以外                  … 待つ処理が無くなるまで poll_wait_ms を上限に待つ
//
// **待たない条件を1つだけ置く理由。**申告が入れ替わるのは新しい `Stop` を受けたときだけである
// （`noteHook`）。**`blocked` で止まった Claude Code は `Stop` を二度と出さない。**
// そこで待つと、直前の `waitForRunningSubagents`（設計 3-11）と合わせて
// `claude.poll_wait_ms` を2回ぶん、人間への引き渡しが遅れるだけになる。
//
// **hook の新しさは条件にしない。**一度は `claude.settle_ms` で切っていたが、
// **その線では1回も待たなかった。**turn の終わりの判定は「空の `Stop` を受けてから
// `settle_ms` を使い切る」ところで `turnEnded` を返すので（`confirmTurnEnd`）、
// **ここへ着く時点で必ず `settle_ms` を超えている。**そのうえ transcript の読み直しと
// カンバンへの問い合わせが挟まる。**「待つ」を足したのに、足した場面で回らなかった。**
//
// **総時間に上限を置く。**turn の終わりの待ちには上限が無いが（設計 3-2）、ここは違う。
// **run は既に終わったものとして扱われている。**何時間も待つと
// `agent.max_concurrent_agents` の枠が空かず、次の issue が着手できない。
//
// **止められたら待つのをやめる。**pane を閉じるほうは `stopWorker` が
// 「止められていても閉じる」と決めているので、そちらは続く。
//
// **何を道連れにしたかを残すのはここではない。**`stopWorker` が pane を閉じる直前に
// 残す。**そちらに置かないと、この関数を通らない道**（`abandonRunClaimed` /
// `stopAndReleaseAsync` / `ensureAgentComment` の段2）**で記録が1行も出ない。**
//
// **新しい設定は足さない。**猶予は `claude.poll_wait_ms`、hook の新しさの線は
// `claude.settle_ms` を使う。
//
// ctx: 待ちを打ち切るコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) waitForBackgroundTasks(ctx context.Context, rs *runState) {
	if rs.waitingBackgroundTaskCount() == 0 {
		return
	}
	running := rs.runningBackgroundTasks()
	identifier := rs.issue().Identifier
	grace := time.Duration(o.cfg.Claude.PollWaitMs) * time.Millisecond
	switch {
	case rs.blockedHandoff():
		o.logger.Info("確認の画面で止まっているので、バックグラウンド処理を待ちません（新しい Stop は来ません）",
			"identifier", identifier, "バックグラウンド処理", running)
	case grace <= 0:
		o.logger.Info("猶予が0なので、バックグラウンド処理を待ちません",
			"identifier", identifier, "バックグラウンド処理", running)
	default:
		o.logger.Info("バックグラウンド処理が残っていると申告されているので、pane を閉じる前に待ちます",
			"identifier", identifier, "バックグラウンド処理", running, "猶予", grace)
		o.awaitBackgroundTasksDone(ctx, rs, grace)
	}
}

// awaitBackgroundTasksDone は待つ処理が無くなるのを猶予いっぱいまで待つ（設計 3-81）。
// **Artifact の監視は数えない**（`waitsForTurnEnd`。issue #357）。
//
// **覗くだけにする。**受け口（`hookCh`）から読むと、turn の終わりの判定に使う hook を
// 横取りしてしまう（設計 3-2 の `isTurnBoundaryHook`）。**この時点では turn ループが
// まだ待ち受けに居ることがある。**
//
// ctx: 待ちを打ち切るコンテキスト。
// rs: 対象の run。
// grace: 待つ長さの上限。
func (o *Orchestrator) awaitBackgroundTasksDone(ctx context.Context, rs *runState, grace time.Duration) {
	deadline := time.NewTimer(grace)
	defer deadline.Stop()
	tick := time.NewTicker(subagentPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
			if rs.waitingBackgroundTaskCount() == 0 {
				o.logger.Info("バックグラウンド処理が終わったので pane を閉じます",
					"identifier", rs.issue().Identifier)
				return
			}
		}
	}
}

// retryBackoff は指数バックオフの待ち時間を求める（設計 3-21）。
//
// retryCount: これまでのリトライ回数。
// max: `agent.max_retry_backoff_ms` の上限。
// 戻り値: 待つ長さ。
func retryBackoff(retryCount int, max time.Duration) time.Duration {
	d := baseRetryBackoff
	for i := 0; i < retryCount; i++ {
		d *= 2
		if max > 0 && d >= max {
			return max
		}
	}
	if max > 0 && d > max {
		return max
	}
	return d
}

// stopWorker は worker を止める（設計 3-5 の「worker を止める」の1段目）。
//
// **`pane.close` が唯一の手段である。**agent だけを止めるメソッドは herdr に無い。
//
// **止めたことを記録する。**turn ループはこれを見て、既に諦められた run を
// もう一度諦めないようにする（設計 3-21。`runState.currentWorker`）。
//
// **pane を閉じる前に turn ループへ「待つのをやめろ」と伝える**（設計 3-51）。
// 伝えずに閉じると、待ち受けの中にいた turn ループが
// `turn を送れませんでした（agent is no longer running）` を WARN で印字する。
// **それは外の障害ではなく、continuo が1秒前に自分で pane を閉じた結果である。**
//
// **閉じたら、閉じた記録を issue へ書く**（設計 3-85。issue #246。`settleClosedRecord`）。
// 書くのは、閉じた pane でその run の `agent.start` が済んでいたときか、保留が立っているとき
// （閉じる pane が無くても書く）である。**閉じ損ねたら書かない。**`mode` で書かない・保留するを指定する。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// mode: 閉じた記録の扱い（ふつうは closedRecordWrite）。
// 戻り値: pane が残っていないなら true（閉じられた・その pane は既に無かった・閉じる pane が無かった）。
// **direct chat の門で閉じずに戻ったときと、閉じ損ねたときは false。**要らない呼び出し側は捨ててよい。
func (o *Orchestrator) stopWorker(ctx context.Context, rs *runState, mode closedRecordMode) bool {
	// **人間が引き取っている run の pane は、どの経路から呼ばれても閉じない**（設計 3-83）。
	//
	// **経路ごとに検査を置く形にしてはならない。**`stopWorker` の呼び出しは14箇所あり、
	// そのうち3つは巡回の分岐の外にある（`ensureAgentComment` が `agent.prompt` を
	// 最大 `claude.turn_timeout_ms`（既定1時間）待っている間 / 「issue がカンバンから
	// 見えなくなった」ループ / 担当が別の機械へ移ったとき）。**1箇所でも漏らすと、
	// 人間が話している画面が予告なく消える。**だから門をここに1つ置く。
	//
	// **印（`o.runs`）を外すことまでは止めない。**外れても、Status が
	// `tracker.direct_chat_state` のあいだは巡回も dispatch もその issue を触らないので、
	// pane はそのまま残る。
	if rs.inDirectChatMode() {
		// **閉じた記録は書かない。保留も残す**（設計 3-85）。direct chat を抜けて閉じるときに書く。
		o.logger.Info("人間が引き取っているので pane を閉じません（direct chat のままです）",
			"identifier", rs.issue().Identifier)
		return false
	}
	rs.mu.Lock()
	paneID := rs.PaneID
	rs.PaneID = ""
	rs.mu.Unlock()
	// **閉じる前に伝える。**順番を入れ替えてはならない。
	rs.markWorkerStopped()
	if paneID == "" {
		// **保留が立っていれば、閉じる pane が無くても書く**（設計 3-85）。
		// 報告の書かせ直しの段2 で閉じたあと、段3 以降で抜けた道がここへ来る。
		o.settleClosedRecord(ctx, rs, "", false, mode)
		return true
	}
	// **何を道連れにしたかを残す**（設計 3-81）。**残さないと、次に同じセッションへ
	// 復帰したときに発火する「前のバックグラウンドコマンドに完了の記録が無い」という
	// 通知の出どころを、人間が辿れない。**
	//
	// **`waitForBackgroundTasks` ではなくここに置く。**`stopWorker` の呼び出しは
	// **14箇所・12関数**である（`git grep -n 'o\.stopWorker(' -- internal/` で実測）。
	// `finishRunClaimed` / `failRun` / `abandonRunClaimed` / `stopAndReleaseAsync` /
	// `ensureAgentComment` の段2 / `failCommentRecovery` / `failCommentRecoveryBusy` /
	// コメントが書けたので閉じる道 / 知らない Status / 担当が移った（`leaveForHandoffClaimed`）/
	// direct chat の担当continuo が替わった（`letGoOfDirectChatAsync`）/
	// 枠の上限で担当を手放した（`releaseBecauseQuotaWaitClaimed`。設計 3-27）/ 着手をやめた）。
	// **direct chat の用意に失敗した道は、ここを通らない**（`closeDirectChatSetupPane` が
	// pane ID を直接閉じる。設計 3-83）。
	// **待つのは1つだけだが、道連れにするのは全部だからである。**
	// **Artifact の監視だけが残るときは WARN にしない**（issue #357）。Artifact を publish した
	// run が正常に終わるたびに出て、本当に道連れが起きた WARN を埋もれさせるためである。
	if left := rs.runningBackgroundTasks(); len(left) > 0 {
		if rs.waitingBackgroundTaskCount() > 0 {
			o.logger.Warn("バックグラウンド処理が残ったまま pane を閉じます（走っていたものは途中で終わります）",
				"identifier", rs.issue().Identifier, "バックグラウンド処理", left)
		} else {
			o.logger.Info("Artifact の監視を止めて pane を閉じます",
				"identifier", rs.issue().Identifier, "バックグラウンド処理", left)
		}
	}
	// **止められていても pane は閉じる。**
	//
	// ここへ来た run は既に終わったものとして扱われている（Status を動かし、
	// コメントも投稿した）。**そこで閉じ損ねると、カンバン上は終わった issue の pane が
	// 残り続ける。**`Close` は `wg.Wait()` でここを待つので、終わるまで待たせてよい。
	//
	// **期限は付ける。**herdr が応答しないときに停止が永久に返らなくなるのを防ぐ。
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx),
			time.Duration(o.cfg.Herdr.ReadTimeoutMs)*time.Millisecond)
		defer cancel()
	}
	if _, err := o.herdr.PaneClose(ctx, herdr.PaneCloseParams{PaneID: paneID}); err != nil {
		if paneAlreadyGone(err) {
			// **その pane はもう無い。**Claude Code は動いていないので、閉じたとみなす（設計 3-85）。
			o.logger.Info("閉じようとした pane はもうありませんでした", "identifier", rs.issue().Identifier, "pane_id", paneID)
			o.settleClosedRecord(ctx, rs, paneID, true, mode)
			return true
		}
		o.logger.Warn("pane を閉じられませんでした", "identifier", rs.issue().Identifier, "pane_id", paneID, "error", err)
		// **閉じ損ねたら記録を書かない。保留も捨てる**（設計 3-85）。Claude Code が生きたまま記録を付けない。
		o.settleClosedRecord(ctx, rs, paneID, false, mode)
		return false
	}
	o.logger.Info("pane を閉じました", "identifier", rs.issue().Identifier, "pane_id", paneID)
	o.settleClosedRecord(ctx, rs, paneID, true, mode)
	return true
}

// runAfterRun は workspace_hooks.after_run を実行する（設計 3-9 の段0）。
//
// **run が終わったとき（worker を止める直前）に1回だけ。**turn ごとではない。
// **失敗しても記録して続ける。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) runAfterRun(ctx context.Context, rs *runState) {
	o.runAfterRunOK(ctx, rs)
}

// afterRunSkip は `workspace_hooks.after_run` を走らせなかった理由である（issue #197）。
//
// **`released` のコメントは「`after_run` で push できたことを確かめられませんでした
// （理由はログに出ています）」と書く。****本文では理由を並べない**（理由は下の4つあり、
// 並べると、当たらない理由で来た利用者が存在しないものを探す）。
// **黙って偽を返すと、その約束が果たされない**（実装レビュー2周目の MEDIUM）。
// **既定の `WORKFLOW.md` は `after_run` を持たないので、未設定のほうが普通の状態である。**
// 利用者は存在しないログを探すことになる。
//
// **判定そのものは `internal/workspace` に置いたままにする。**ここが返すのは語だけである。
// **判定を写すと、あちらが「設定されている」の規則を変えたときに、この1行だけが古い規則で答え続ける。**
const (
	// afterRunSkipNone は、走らせて成功した（か、既に走らせてあった）ことを表す。
	afterRunSkipNone = ""
	// afterRunSkipNoWorktree は、走らせる相手が無かった（worktree のパスが空）ことを表す。
	afterRunSkipNoWorktree = "worktree のパスを持っていません"
	// afterRunSkipNotConfigured は、`workspace_hooks.after_run` が書かれていないことを表す。
	afterRunSkipNotConfigured = "workspace_hooks.after_run が設定されていません"
	// afterRunSkipFailed は、走ったが失敗したことを表す。**その詳細は別の WARN に出ている。**
	afterRunSkipFailed = "workspace_hooks.after_run が失敗しました"
	// afterRunSkipAlreadyRan は、**この worktree で既に走っていた**ことを表す。
	//
	// **成功したとは言えない。**印を立てるのは実行の前なので、
	// **前に走った回が失敗していても印は残る。**だから偽を返す。
	afterRunSkipAlreadyRan = "workspace_hooks.after_run は、この worktree で既に走っていました"
)

// runAfterRunOK は `workspace_hooks.after_run` を走らせ、**成功したかどうかを返す。**
//
// **`released` のコメントは「`after_run` は実行済みです」と断言する**（設計 3-27）。
// **失敗したのに断言すると、次に拾う機械が「remote の続きから始めてください」に従い、
// 入っていない commit の続きから始める。**手元の作業が黙って取り残される。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// 戻り値の1つ目: `after_run` が走って成功したら true。
// **走らせる相手が無かったとき（worktree のパスが空）も false である。**
// 戻り値の2つ目: 走らせなかった理由（`afterRunSkip…` のどれか）。**成功したときは空である。**
func (o *Orchestrator) runAfterRunOK(ctx context.Context, rs *runState) (bool, string) {
	snap := rs.snapshot()
	if snap.WorktreePath == "" {
		return false, afterRunSkipNoWorktree
	}
	// **設定されていないときは、走らせたと言ってはならない**（issue #197）。
	// **`RunAfterRunOnce` は「この worktree で初めて呼ばれたか」を返すだけで、
	// コマンドが空でも真を返す**（`RunHook` は設定が無ければ nil を返して終わる）。
	// **既定の `WORKFLOW.md` は `after_run` を持たない。**
	// **そのまま真として扱うと、1バイトも push していないのに
	// 「実行済みです。remote の続きから始めてください」と issue へ書く。**
	// **次に拾う機械は remote から worktree を作り直すので、push していない commit がその機械に見えない**
	// （この機械の worktree には残る）。
	// **判定は `internal/workspace` に持たせる**（issue #173）。
	// **ここへ写すと、あちらが「設定されている」の規則を変えたときに、
	// この1行だけが古い規則で答え続ける。**
	if !o.ws.HookConfigured(workspace.HookAfterRun) {
		return false, afterRunSkipNotConfigured
	}
	// **1つ目の戻り値を捨ててはならない。**あれは「この worktree でまだ走らせていないので、
	// いま走らせた」を表す。**偽になるのは、既に走らせたときである。**
	// **走らせ切ったことを run が覚えている**（issue #197）。
	// **やり直しのために要る。**担当を外すのに失敗して次の巡回でやり直すと、
	// `RunAfterRunOnce` は「走らせていない」を返すので、
	// **既に push してあるのに「remote に続きが入っていないことがあります」と issue へ書く。**
	//
	// **この段を2つ書いてはならない**（issue #173）。
	// **6周目のレビューが「`ran` をそのまま返している」と挙げたので同じ段を足したが、
	// この段が既にそれを塞いでいた**（`2a2e60d` から在る）。**2つ目は到達しない。**
	if rs.afterRunDone() {
		return true, afterRunSkipNone
	}
	// **`ran` は「この worktree で初めて呼ばれたか」であって、成否ではない。**
	// **走って失敗したときも真が返る。**
	ran, err := o.ws.RunAfterRunOnce(ctx, snap.WorktreePath)
	if err != nil {
		// **走ったが失敗した。**偽を返す。**remote に続きが入っていない恐れがあるためである。**
		//
		// **「issue のコメントにこう出ます」とは書かない**（issue #173）。
		// **この関数は2つの経路から呼ばれる。**枠の上限で手放す経路はコメントを書くが、
		// **ふつうの完了の経路（`finishRun`）は書かない。**
		// **書いてあると、利用者が存在しない文字列を issue の中で探すことになる。**
		o.logger.Warn("workspace_hooks.after_run は走りましたが失敗しました"+
			"（remote の中身を確かめてください）",
			"identifier", snap.Identifier, "error", err)
		return false, afterRunSkipFailed
	}
	if ran {
		rs.markAfterRunDone()
		return true, afterRunSkipNone
	}
	// **`ran` が偽になるのは「既に走らせてあった」ときだけである。**
	// 上の `rs.afterRunDone()` が先に受けるので、ここへ来るのは、前の回の `after_run` が失敗して印だけが残った run である（印は `workspace.Manager` のメモリにあり、再起動で消える）。
	return false, afterRunSkipAlreadyRan
}

// cleanupWorktree は worktree と branch と設定ファイルを片付ける（設計 3-9）。
//
// **片付けられなかったことは、ここからは issue へ書かない**（issue #359）。
// 次の巡回が同じ worktree を拾い、続けて片付かなければ知らせて Status を動かす（設計 3-9 の手順2c）。
//
// **実際に消えたときだけ、トークンの台帳からもこの issue を落とす**（issue #238）。
// **worktree が残っているうちは落とせない。**残っていると、人間が Status を戻したときに
// 同じセッションへ `--resume` で復帰し、**同じ transcript が最初から全部足される。**
// **消えなかったとき（`cleanupPath` が false）は落とさない**ので、見送りでも二重に数えない。
//
// **`cleanupPath` を呼ぶ場所は他にも2つある**（`SweepOnStartup` と復元の `cleanupInto`）。
// **そちらは台帳を落としていない。**どちらも起動時にしか走らず、その時点で台帳は空だからである。
// **巡回の最中に走る片付けを新しく足すなら、そこでも `forgetTokenLedger` を呼ぶこと。**
//
// **`reconcileWorktrees` も巡回の最中に worktree を消すが、台帳を落としていない。**
// **これは欠陥ではない。**理由と、そこへ足すときの注意は
// docs/plans/impl/09_dashboard.md の「いつ台帳を消すか」にある（**そちらが正である**）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) cleanupWorktree(ctx context.Context, rs *runState) {
	snap := rs.snapshot()
	if snap.WorktreePath == "" {
		return
	}
	if o.cleanupPath(ctx, snap.Identifier, snap.WorktreePath, snap.Base) {
		o.forgetTokenLedger(snap.Identifier)
	}
}

// cleanupPath は worktree と branch と設定ファイルを、パスを指定して片付ける（設計 3-9）。
//
// **印を持っていない worktree も片付けられるようにするために、runState から切り離してある**
// （復元の段5a と段8 が、印に入っていない worktree をここへ渡す。設計 3-4）。
//
// ctx: 呼び出しに適用するコンテキスト。
// identifier: ログとコメントに出す issue の識別子。
// worktreePath: 片付ける worktree の絶対パス。
// base: worktree を作ったときの base（3-9 の手順2b）。**分からなければ空でよい。**
// その場合、upstream が無い branch は「判定できない」として見送られる（消さない側に倒す）。
// 戻り値: worktree と branch を実際に消したら true。
func (o *Orchestrator) cleanupPath(
	ctx context.Context,
	identifier, worktreePath string,
	base normalize.SafeName,
) bool {
	result, err := o.ws.Cleanup(ctx, workspace.CleanupRequest{
		WorktreePath: worktreePath,
		Base:         base,
	})
	if err != nil {
		o.logger.Warn("worktree を片付けられません", "identifier", identifier, "error", err)
		// **知らせるのは巡回である。**直接の原因を失わないように、ここでは控えるだけにする。
		o.noteCleanupError(worktreePath, err)
		return false
	}
	if result.Removed {
		// **消えていない branch を「片付けた」と書かない**（CleanupResult.BranchDeleted の規則）。
		// **元から無かった branch を「残しました」とも書かない**（issue #27）。
		switch {
		case result.BranchDeleted:
			o.logger.Info("worktree と branch を片付けました", "identifier", identifier, "path", worktreePath)
		case result.BranchAbsent:
			o.logger.Info("worktree を片付けました（branch は元からありませんでした）",
				"identifier", identifier, "path", worktreePath)
		default:
			o.logger.Info("worktree を片付けました（branch は残しました）",
				"identifier", identifier, "path", worktreePath)
		}
		return true
	}
	o.logger.Warn("worktree を片付けずに残しました",
		"identifier", identifier, "path", worktreePath, "理由", strings.Join(result.Reasons, " / "))
	// **理由だけでは、読んだ人間は次に何をすればよいか分からない**（設計 3-49）。
	// git が1つも答えられなかったなら（NextSteps はそのときだけ入る）、その worktree は壊れており、
	// **continuo は二度と自分では片付けられない。**巡回のたびに同じ理由が出続けるので、
	// **人間が手で始末するための3行をその場に出す。**
	for _, step := range result.NextSteps {
		o.logger.Warn("壊れた worktree です。次にこれをしてください",
			"identifier", identifier, "path", worktreePath, "手順", step)
	}

	// **issue へは書かない。**次の巡回が同じ worktree を拾い、続けて片付かなければ知らせる（設計 3-9 の手順2c）。
	return false
}

// postCleanupDeferred は、片付けを見送った理由を issue へ1件書き、成功したら身元ファイルへ
// 見送った時刻を書く（設計 3-9 の手順2c）。
//
// **巡回（`noteUncleaned`）が、Status を動かさないと決めた worktree にだけ呼ぶ**（issue #359）。
//
// **投稿を試みた時点で、その worktree を「試みた集合」へ入れる**（`deferNoticeTried`）。
// **投稿に失敗しても集合に残す。**エラーが返っても、書かれなかったとは限らない（設計 3-85）。
//
// **投稿は `o.mu` の外で行う。**
//
// ctx: 呼び出しに適用するコンテキスト。
// identifier: ログに出す issue の識別子。
// worktreePath: 残した worktree の絶対パス。
// nodeID: 下敷きの GitHub issue のノード ID。
// body: コメントの本文。
func (o *Orchestrator) postCleanupDeferred(
	ctx context.Context, identifier, worktreePath, nodeID, body string,
) {
	o.markDeferNoticeTried(worktreePath)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closedRecordWriteTimeout)
	defer cancel()
	if err := o.postComment(ctx, nodeID, body); err != nil {
		// **issue へ知らせられなかった。**この process のあいだ、巡回からはやり直さない。
		// 次に試みるのは、その worktree に再着手したあとの見送りか、再起動のあとである。
		o.logger.Warn("片付けを見送った通知を投稿できませんでした"+
			"（issue へ知らせられていません。巡回からはやり直しません）",
			"identifier", identifier, "path", worktreePath, "error", err)
		return
	}
	// **投稿に成功したあとで印を書く。**投稿の前に書くと、投稿が失敗したときに
	// コメントが永久に出なくなる（設計 3-9 の手順2c）。
	if err := o.ws.MarkCleanupDeferred(worktreePath, o.now()); err != nil {
		o.logger.Warn("片付けを見送った印を書けませんでした", "identifier", identifier, "error", err)
	}
}

// markDeferNoticeTried は、片付けを見送った通知の投稿を試みた worktree を控える（設計 3-9 の手順2c）。
//
// worktreePath: worktree の絶対パス。
func (o *Orchestrator) markDeferNoticeTried(worktreePath string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.deferNoticeTried[worktreePath] = struct{}{}
}

// deferNoticeWasTried は、その worktree で片付けを見送った通知の投稿を、この process が試みたかを返す。
//
// worktreePath: worktree の絶対パス。
// 戻り値: 試みていれば true。
func (o *Orchestrator) deferNoticeWasTried(worktreePath string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.deferNoticeTried[worktreePath]
	return ok
}

// forgetDeferNotice は、その worktree を「試みた集合」から外す（設計 3-9 の手順2c）。
//
// **着手したときに呼ぶ。**再着手は新しい run であり、`MergeForReuse` が身元ファイルの
// 見送った時刻も消すので、やり直した issue の次の見送りでは、もう一度コメントが付く。
//
// worktreePath: worktree の絶対パス。
func (o *Orchestrator) forgetDeferNotice(worktreePath string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.deferNoticeTried, worktreePath)
}

// pruneDeferNotices は、走査に出てこなくなった worktree を「試みた集合」から外す（設計 3-9 の手順2c）。
//
// **鍵は worktree のパスである。**閉じる集合（`pruneCloseSet`）の鍵は project item の ID なので、流用しない。
// **run が握っているだけの worktree は外さない**（走査には出てくる）。run の終わりの投稿の最中に
// 巡回が入っても、集合から外れない。
//
// present: 走査が返した全部の worktree のパス（身元ファイルを読めなかったものも含む）。
func (o *Orchestrator) pruneDeferNotices(present map[string]struct{}) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for path := range o.deferNoticeTried {
		if _, ok := present[path]; !ok {
			delete(o.deferNoticeTried, path)
		}
	}
}

// handoffSubagentLimit は引き渡しの通知に載せる subagent の記録の件数の上限である。
//
// **全部は載せない。**1回の run で subagent を何十本も立てることがあり、
// 全件を並べるとコメントが読めなくなる。**新しい順に上から数件あれば、
// 止まった直前に何が動いていたかは辿れる。**
const handoffSubagentLimit = 3

// handoffBackgroundTaskLimit は引き渡しの通知に載せるバックグラウンド処理の件数の上限である
// （設計 3-81）。
//
// **申告は hook から来る外部入力である**（設計 3-2 / 3-23）。控えのほうは
// `maxTrackedSubagents`（64件）で切っているが、**64件をコメントへ並べると読めなくなる。**
// **何が道連れになったかを人間が当たれる件数だけ載せる。**
const handoffBackgroundTaskLimit = 5

// limitStrings は並びの先頭から n 件までを返す。
//
// **元の並びを書き換えない。**呼び出し側が控えをそのまま渡すことがある。
//
// in: 元の並び。
// n: 上限。0以下なら空を返す。
// 戻り値: 先頭から n 件まで。
func limitStrings(in []string, n int) []string {
	if n <= 0 || len(in) == 0 {
		return nil
	}
	if len(in) <= n {
		return in
	}
	return in[:n]
}

// postHandoffComment は人間へ引き渡すときの通知を issue へ書く。
//
// **成果の要約は書かない**（設計 3-29）。**continuo が書くコメントは、self_marker（空でないとき）か
// `<!-- continuo:` の印で始まる**（この通知・Status を動かした記録（`postStatusMove`）・
// direct chat の案内・関門の案内・入札・Claude Code を閉じた記録（設計 3-85）など）。
//
// **1つの run について1件だけ投稿する。**2件目以降は理由をログに残して捨てる。
//
// **Status を動かした記録もこの通知の中に入れる**（設計 3-29）。この経路では
// `postStatusMove` を呼ばない。呼ぶと、同じことを書いたコメントが2件並ぶ。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// reason: 引き渡す理由。
// move: Status を動かした記録。書き込みが起きていなければ1行も出さない。
func (o *Orchestrator) postHandoffComment(ctx context.Context, rs *runState, reason string, move statusMove) {
	nodeID := issueNodeID(rs.issue())
	if nodeID == "" {
		return
	}
	if !rs.takeHandoffPost() {
		// **1つの run について1件だけにする。**failure_state へ落としたあとに
		// コメントを書かせられなかった場合、理由の違う通知が2件並んでしまう。
		o.logger.Info("引き渡しの通知は投稿済みなので重ねて書きません",
			"identifier", rs.issue().Identifier, "理由", summaryLine(reason))
		return
	}
	snap := rs.snapshot()
	// **ファイルの走査はロックの外で行う。**`snapshot` で `rs.mu` は既に外れている。
	//
	// **まず走っている subagent の `agent_id` から組み立てる**（設計 3-11）。
	// `SubagentStart` が `agent_id` を持っているので、置き場所は推測せずに決まる。
	// **1件も走っていない・記録がまだ書かれていないなら、glob に落ちる。**
	// `SubagentStart` を取りこぼした場合と、前の turn の subagent の記録を見たい場合が
	// あるので、**glob の側は消さない。**
	//
	// **`blocked` の道では、esc を送る直前に凍結した集合を使う**（`handoffSubagentIDs`）。
	// **理由の文面と同じ時点で数えるためである。**通知を書くのは esc の数百ミリ秒あとであり、
	// いま走っているものを数え直すと、**「N 件を止めました」と書きながら記録は
	// 1件も載らない**が起きる。
	subagentRunning := false
	subagentDir, subagentTranscripts := SubagentTranscriptsFor(
		snap.TranscriptPath, o.transcriptRoot, rs.handoffSubagentIDs(), handoffSubagentLimit)
	if len(subagentTranscripts) > 0 {
		subagentRunning = true
	} else {
		subagentDir, subagentTranscripts = ListSubagentTranscripts(
			snap.TranscriptPath, o.transcriptRoot, handoffSubagentLimit)
	}
	if subagentDir != "" {
		// **Debug より上で出してはならない。**subagent を1つも使わなかった turn では
		// ディレクトリが作られず、それは正常な並びである。
		o.logger.Debug("引き渡しの通知に subagent の記録を載せます",
			"identifier", rs.issue().Identifier, "置き場所", subagentDir,
			"件数", len(subagentTranscripts), "走行中のものか", subagentRunning)
	}
	// **切り捨てた件数も渡す**（設計 3-81b）。**黙って上から数件だけ出すと、
	// 読んだ人は「道連れになったのはこれで全部だ」と読む。**
	runningBackgroundTasks := rs.runningBackgroundTasks()
	shownBackgroundTasks := limitStrings(runningBackgroundTasks, handoffBackgroundTaskLimit)
	if err := o.postComment(ctx, nodeID,
		buildHandoffComment(rs.issue().Identifier, reason, handoffContext{
			WorktreePath:        snap.WorktreePath,
			TranscriptPath:      snap.TranscriptPath,
			SubagentDir:         subagentDir,
			SubagentTranscripts: subagentTranscripts,
			SubagentRunning:     subagentRunning,
			SettingsPath:        snap.SettingsPath,
			// **止めた時点で走っていたバックグラウンド処理を載せる**（設計 3-81）。
			// **凍結しない。**`blocked` の道の subagent と違い、こちらは
			// `finishRunClaimed` の先頭で待ち終えた直後のものを載せたい。
			BackgroundTasks:        shownBackgroundTasks,
			BackgroundTasksOmitted: len(runningBackgroundTasks) - len(shownBackgroundTasks),
		}, move)); err != nil {
		o.logger.Warn("引き渡しの通知を投稿できませんでした", "identifier", rs.issue().Identifier, "error", err)
	}
}

// containsFold は states に target が（大文字小文字を無視して）含まれるかを返す。
//
// **比較は大文字小文字を無視する**（表示はカンバンの綴りをそのまま保つ。設計 3-13）。
//
// states: 照合する Status 名の一覧。
// target: 探す Status 名。
// 戻り値: 含まれていれば true。
func containsFold(states []string, target string) bool {
	t := strings.TrimSpace(target)
	for _, s := range states {
		if strings.EqualFold(strings.TrimSpace(s), t) {
			return true
		}
	}
	return false
}
