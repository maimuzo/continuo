package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/ratelimit"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// percentUnknown は「枠を読めていないので使用率が分からない」ことを表す値である
// （設計 3-77j。issue #173）。
//
// **0 を使ってはならない。**0 は「1バイトも使っていない」という実在の値であり、
// **読めていないことと取り違えると、ダッシュボードが「いちばん暇」と表示する。**
const percentUnknown = -1

// agentStartBusyBudget は agent.start が `agent_pane_busy` を返したときに粘る時間である
// （設計 2-1 / 3-16 の段9）。
//
// **`agent_pane_busy` は「pane がまだシェルのプロンプトに来ていない」という意味である。**
// `worktree.open` が pane を作った直後は、シェルの起動が終わるまでこれが返り続ける。
// **回数（3回 × 500ms = 1.5秒）では足りず、実運用で issue が着手できなかった**
// （2026-08-21、設計 6-2）。シェルの起動はプロファイルの中身とマシンの速さで変わるので、
// 回数ではなく時間で粘る。
const agentStartBusyBudget = 30 * time.Second

// agentStartRetryDelay は agent.start の再試行の間隔である。
const agentStartRetryDelay = 500 * time.Millisecond

// agentStatusPollInterval は段10 で agent_status を見直す間隔である。
const agentStatusPollInterval = 500 * time.Millisecond

// ErrStartupRetryable は「起動に失敗したが、待てば通るかもしれない」ことを表す。
//
// **これを包んだエラーは人間へ渡さず、バックオフして次の巡回で試し直す**（設計 3-16 の段10）。
// herdr の `agent_status` が `unknown` を返すのは「まだ見分けられていない」という意味であり、
// pane を作った直後や Claude Code が起動しきる前の一瞬にも起きる。**ここで人間へ渡すと、
// 待てば通ったはずの issue が毎回 Blocked で止まる**（2026-08-21 に実際に起きた）。
//
// **errors.Is の比較対象なので、この値の identity を変えてはならない。**
// **i18n.Sentinel に替えても identity は変わらない**（比較するのはこの変数そのものである）。
// **それでもまだ替えないのは、この文が入る先が internal/orchestrator の日本語のままの文だからである。**
// ここだけ英語にすると、1つの引き渡しコメントの中で日本語と英語が混ざる。
// **この package の人間向けの文言をまとめて資源へ移すときに、一緒に替えること。**
var ErrStartupRetryable = errors.New("起動に失敗しましたが、待てば通るかもしれません")

// ErrStartupBusy は、**herdr は agent を登録していないが、Claude Code は生きていて
// turn を走らせている**ことを表す（設計 3-80）。
//
// **これは失敗ではない。**復帰した Claude Code が起動直後から作業を始めると、
// herdr が見分ける「入力待ちの画面」が一度も出ないので登録されない。
// **`agent.get` は `agent_not_found` を返し続けるが、hook は届いている。**
//
// **受けた側は、pane を閉じてはならない。**代わりに
// **1回目の turn を送らずに `awaitTurnEnd` を立て、走っている turn の終わりを待つ**
// （設計 3-4 の段5a2 と同じ道。turn ループは hook だけで turn の終わりを見分けられる）。
//
// **`ErrStartupRetryable` とは別のものである。**あちらは「Claude Code が1文字も
// 起動していないので `agent.start` からやり直す」であり、**やり直しても
// `agent_pane_busy` が返り続けるこの場面に当ててはならない。**
//
// **文言は資源から引く**（`i18n.Sentinel`）。`ErrStartupRetryable` が
// `errors.New` のままなのは、**この package の人間向けの文言をまとめて移すまで
// 揃えられないからである。****新しく足すものは資源に載せる**
// （`test/internal/testdesign` の「画面に出す文言を日本語で直に書いていない」）。
var ErrStartupBusy = i18n.Sentinel(i18n.KeyOrchestratorErrStartupBusy)

// ErrStatusNotWritten は、着手の段2 でカンバンの Status を書かなかったことを表す。
//
// **これは失敗ではない。**次のどれかであり、いずれも「いま着手してはいけない」を意味する。
//
//   - item がもう見えない
//   - 取り直した Status が `terminal_states` か `failure_state` に入っていた
//   - 巡回の写しでは担当continuo が自分だったのに、読み直したら自分の選択肢ではなかった
//     （`ownValueLostSinceSnapshot`。設計 3-27。このときも Status は書いていない）
//
// **人間へ渡さず、印だけ静かに外す**（`failure_state` へ落とすと、
// 人間が `Blocked` に置いた issue に continuo が上書きしたことになる）。
// **3つ目の理由は、この誤りの文には出ない。**直前の Info の1行
// 「着手の直前に読み直したら、担当continuo がこの continuo ではないので着手しません」に出る。
//
// **errors.Is の比較対象なので、この値の identity を変えてはならない。**
// **i18n.Sentinel に替えても identity は変わらない**（比較するのはこの変数そのものである）。
// **それでもまだ替えないのは、この文が出る先がログだけだからである**（人間へは渡さない）。
// **ログは運用者が読むものなので、画面に出す文言と同じ資源には載せていない。**
// **この package の人間向けの文言をまとめて資源へ移すときに、一緒に見直すこと。**
var ErrStatusNotWritten = errors.New("カンバンの Status を書かなかったので着手しません")

// statusNotWrittenError は `ErrStatusNotWritten` に、**着手の段2 が取り直した Status** を添えたものである
// （設計 3-83c の門1 の表の下）。
//
// **呼び出し元（`runStartOrFail`）が、書いた担当continuo の値を空にし戻すかを決めるのに使う。**
// バックオフを挟んだやり直しで取り直した Status が `direct_chat_state` なら消し戻さない。
// **`errors.Is(err, ErrStatusNotWritten)` はそのまま真になる**（`Is` を持たせてある）。
type statusNotWrittenError struct {
	// state は段2 が取り直した Status である。item が見えなかったときは空である。
	state string
}

// Error は `ErrStatusNotWritten` と同じ文を返す（ログに出る文を変えない）。
func (e *statusNotWrittenError) Error() string { return ErrStatusNotWritten.Error() }

// Is は `ErrStatusNotWritten` との比較を真にする。
//
// target: 比べる相手。
// 戻り値: `ErrStatusNotWritten` なら true。
func (e *statusNotWrittenError) Is(target error) bool { return target == ErrStatusNotWritten }

// statusNotWrittenState は、着手の段2 が取り直した Status をエラーから取り出す。
//
// err: `startRun` が返したエラー。
// 戻り値: 取り直した Status。添えられていなければ空文字。
func statusNotWrittenState(err error) string {
	var e *statusNotWrittenError
	if errors.As(err, &e) {
		return e.state
	}
	return ""
}

// dispatchBlockedStates は着手の段2 で「この状態なら Status を書かない」一覧を返す。
//
// **これは二重の守りの外側であって、主の守りではない。**主の守りは
// `dispatchStatusAllowed`（許可リスト）である。拒否リストは「設定に名前が出てくる状態」
// しか並べられず、**カンバンにあって設定に出てこない状態（`In Review` など）を1つも
// 拒否できない**ためである。
//
// **並べるのは、設定に名前が出てくるもののうち `active_states` に入っていないもの全部である。**
// `terminal_states`・`failure_state`・`dispatch_state`・`status_signal_map` の遷移先を集める。
//
// 戻り値: 拒否する Status の一覧（**設定のスライスは書き換えない。**新しい配列を返す）。
func (o *Orchestrator) dispatchBlockedStates() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(o.cfg.Tracker.TerminalStates)+2)
	add := func(state string) {
		s := strings.TrimSpace(state)
		if s == "" {
			return
		}
		// **`active_states` に入っているものは拒否しない。**`running_state` 自身も
		// ここに入る（再 dispatch で `In Progress` のまま書き直すことがある）。
		if containsFold(o.cfg.Tracker.ActiveStates, s) {
			return
		}
		key := strings.ToLower(s)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	for _, s := range o.cfg.Tracker.TerminalStates {
		add(s)
	}
	add(o.cfg.Tracker.FailureState)
	add(o.cfg.Tracker.DispatchState)
	// **`direct_chat_state` も入れる**（設計 3-83）。
	// **この一覧は拒否リストであって「`active_states` の外を全部」ではない。**
	// 入れないと、**人間が着手の隙間にカードを direct chat へ動かしたとき、
	// 段2 の最後の砦が素通りして `running_state` で上書きする。**
	add(o.cfg.Tracker.DirectChatState)
	for _, dest := range o.cfg.Tracker.StatusSignalMap {
		if dest != nil {
			add(*dest)
		}
	}
	return out
}

// dispatchStatusAllowed は着手の段2 で「いま Status を書いてよいか」を許可リストで決める。
//
// **言いたいこと。**拒否リストでは守れない。**書いてよいのは `active_states` に
// 入っているときだけ**であり、それ以外は全部やめる。
//
// **なぜ拒否リストでは守れないか。**カンバンの Status は人間が自由に増やせる。
// `In Review` は `active_states` にも `terminal_states` にも `failure_state` にも
// 入らない（設計 3-9 / 3-10。`In Review` を `terminal_states` に入れてはならない）ので、
// **拒否リストに載らず、人間へ引き渡し済みの issue を `In Progress` で上書きしてしまう。**
//
// **なぜここで取り直すか。**候補の一覧は GitHub のサーバ側の検索結果であり、
// 直前に書いた値が索引へ反映される前は古い写しが返る（設計 3-34）。
// **ID 指定の取り直しは索引を通らない**ので、いまのカンバンの値が返る。
// バックオフ明けの再 dispatch でも同じで、印を付けたときの写しは古い。
//
// **1回の追加の問い合わせで済ませる。**これは dispatch の直前にだけ通る経路であり、
// 巡回のたびに全件へ走るものではない。
//
// ctx: 呼び出しに適用するコンテキスト。
// itemID: 着手する project item の ID。
// identifier: ログに出す `<owner>/<repo>#<番号>`。
// 戻り値の1つ目: `active_states` にあれば true。**取り直しに失敗したときも false**
// （分からないなら書かない）。
// 戻り値の2つ目: 取り直した Status（設計 3-83c。取り直せなかったときは空文字）。
func (o *Orchestrator) dispatchStatusAllowed(ctx context.Context, itemID, identifier string) (bool, string) {
	// **「誰が Status を書いたか」は取らない**（設計 3-61）。見るのは `State` が
	// `active_states` に入っているかだけである。
	current, err := o.tracker.FetchIssuesByIDsWithoutTimeline(ctx, []string{itemID})
	if err != nil {
		o.logger.Warn("着手の直前に Status を取り直せないので着手しません（次の巡回でやり直します）",
			"identifier", identifier, "error", err)
		return false, ""
	}
	if len(current) == 0 {
		o.logger.Warn("着手の直前に取り直したら item が見えないので着手しません",
			"identifier", identifier)
		return false, ""
	}
	state := current[0].State
	if containsFold(o.cfg.Tracker.ActiveStates, state) {
		return true, state
	}
	o.logger.Info("着手の直前に取り直した Status が active_states に無いので着手しません（人間が動かした可能性があります）",
		"identifier", identifier, "取り直した Status", state,
		"active_states", strings.Join(o.cfg.Tracker.ActiveStates, ", "))
	return false, state
}

// ownValueLostSinceSnapshot は「この巡回の写しでは担当continuo が自分だったのに、
// 着手の直前に読み直したら自分の選択肢ではない」かを返す（設計 3-27。issue #197 / #369）。
//
// **なぜ要るか。**値の写しは巡回の頭で1回だけ読む。**そのあとで `checkStalls` が
// 手放しを撃ち、その goroutine が値を空にして run の登録まで外すと、
// 同じ巡回の着手の判定は、古い写し（担当は自分）のまま `handoffGate` を通る。**
// **手放したばかりの issue に、同じ continuo がもう1度 Claude Code を起こす。**
//
// **見るのは「写しでは自分が担当だった」ときだけである。**
// この巡回で入札に勝って値を書いた着手は、写しの値が空なので、ここでは見ない。
//
// **読み直せないときは、止めない。**分からないことを理由に着手をやめると、
// `gh` が一時的に答えないだけで、自分が担当の issue が進まなくなる。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 着手する issue。
// 戻り値の1つ目: 写しでは自分が担当で、読み直したら自分の選択肢でなければ true。
// 戻り値の2つ目: 読み直した値（ログに出す）。
func (o *Orchestrator) ownValueLostSinceSnapshot(ctx context.Context, issue tracker.Issue) (bool, string) {
	snap, ok := o.assigneeValueInSnapshot(issue.ID)
	if !ok || !o.isOwnValue(snap) {
		return false, ""
	}
	fresh, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		return false, ""
	}
	if o.isOwnValue(fresh) {
		return false, ""
	}
	return true, describeValue(fresh)
}

// newWorkBlockedWith は「この巡回で入札の要る issue を取らないか」と、その理由を、
// 渡された写しから返す（設計 3-27 / 3-77i / 3-77j。issue #173）。
//
// **「巡回を止める」とは呼ばない。**止まるのは入札の要る issue だけで、
// **巡回そのもの（走っている run の面倒・枠の読み直し・期限切れの担当を外す経路）は続く。**
// **担当が既にこの機械にある issue は、ここでは落とさない。**着手の前に `handoffGate` が
// レートリミットのマージンを見て、切っていれば Claude Code を起こさずに Status を戻す（issue #262。設計 3-27a）。
//
// **判定は1段だけになった**（人間の決定。2026-09-06）。
// **`rate_limit.pause_above_percent` を見る段は消えた。**理由は
// [orchestrator.go](orchestrator.go) の `dispatchPaused` を消した箇所に3つ書いてある。
//
// **この巡回を丸ごとやめる戻り値も消えた。**丸ごとやめると、
// **`handoffGate` の中にある「期限切れの担当を外す」経路まで通らなくなる。**
//
// **写しを取り直す版は置かない。**取り直すと、
// **ログへ出す数字と、止めた理由が別の読み取りから作られる。**
// **「余裕値が0以下」と名乗りながら使用率30%を並べる1行が出る。**
//
// **古い写しを nil にする規則は `quotaForBid` が1箇所で持つ**（設計 3-77i。issue #284）。
// **ここでは持たない。**2箇所に置くと、新しさの幅を直したときに片方だけが残る。
//
// snap: この巡回で `quotaForBid` から1回だけ受けた写し（古ければ nil）。
// 戻り値: 止める理由。`handoff.SkipNone` なら入札の要る issue を取ってよい。
func (o *Orchestrator) newWorkBlockedWith(snap *ratelimit.Snapshot) handoff.SkipReason {
	now := o.now()
	_, skip := handoff.Evaluate(
		snap,
		o.cfg.RateLimit.Source != ratelimit.SourceNone,
		o.bidMargins(now),
		now,
	)
	return skip
}

// observedPercentsOf は、渡された枠の写しから5時間と1週間の使用率を取り出す（設計 3-77j）。
//
// **写しは呼び出し側が1回のロックで取る。**ここで取り直すと、
// **同じ1行の中で違う写しの値が混ざる**（「使用率は最後に読めた値」と、
// 新しい写しから採った「使い切っている枠」が並ぶ、など）。
//
// **読めていなければ percentUnknown を返す。**0 を返すと「1バイトも使っていない」と
// 読めてしまい、**枠を読めない機械が「いちばん暇」に見える。**
//
// snap: 最後に読めた枠。**nil なら読めていない。**
// 戻り値の1つ目: 5時間の枠の使用率。
// 戻り値の2つ目: 1週間の枠の使用率。
func (o *Orchestrator) observedPercentsOf(snap *ratelimit.Snapshot) (int, int) {
	if o.cfg.RateLimit.Source == ratelimit.SourceNone {
		// **枠で判定しないと運用者が決めた状態である**（設計 3-27 の逃げ道）。
		// **読めなかったのではない。**そう見せると、資格情報の直し方を探させることになる。
		//
		// **いまこの枝へは来ない。**呼ぶのは `logNewWorkBlocked` だけで、そこへ来るのは
		// `newWorkBlockedWith` が `SkipNone` 以外を返したときである。
		// `rate_limit.source: none` では `handoff.Evaluate` が使用率0で計算し、
		// **マージンは100未満しか通らない**ので（`internal/config/validate.go`）、
		// **余裕値は必ず1以上になり、`SkipNone` しか返らない。**
		//
		// **それでも残す。**消すと、止める理由が1つ増えたときに
		// **「使用率0」を「1バイトも使っていない」として出す**経路が黙って開く。
		return percentUnknown, percentUnknown
	}
	if snap == nil {
		return percentUnknown, percentUnknown
	}
	// **返ってきた中にその種別が無いのは「使用率0」である。「読めない」ではない。**
	// `handoff.Evaluate` が同じ扱いをしている（「**usage API が将来 kind を増やしても、
	// 知らない kind が1つ欠けただけで黙らないためである**」）。
	// **ここだけ「読めない」と出すと、`weekly_all` しか返さない provider の機械で、
	// 実際には0%の5時間の枠が「使用率を読めていません」と名乗る。**
	session, _ := handoff.SessionPercent(snap)
	weekly, _ := handoff.WeeklyPercent(snap)
	return session, weekly
}

// logNewWorkBlocked は、新しい issue を取らないことと、その理由を1行出す
// （設計 3-77j。issue #173）。
//
// **`Warn` ではなく `Info` にする。**issue #134 で一度 `Warn` へ上げたところ、
// **8本のテストが落ちた**（v0.1.11 で実測）。どれも正常な動作を作っているもので、
// **「異常ではないものを異常として出そうとしている」という信号だった。**
// 枠が戻れば自分で再開するので、人間が手を動かす必要は無い。
// **代わりに、戻し方を同じ行に書く。**
//
// **条件を付けずに、この関数へ来るたびに出す。**巡回は既定30秒なので1時間で120行になる。
// **「巡回のたび」ではない。**この関数は `dispatchCandidates` の中にあり、
// **候補の取得に失敗した巡回では呼ばれない**（その巡回には別の `Warn` が出る）。
// **門にしてよい数と、してはいけない数がある。**混同すると、
// **枠で止まっている機械が永久に黙る**という、issue #173 が直したい症状を作り直す。
//
//	門にしてよい   … `active_states` から返ってきた候補の生の件数（`len(candidates)`）
//	門にしてはだめ … そこから絞り込んだあとの件数
//
// **生の件数が0なら、カンバンに issue が1件も無い。**枠は何も止めていないので、
// **「枠に余裕が無いので着手しません」は嘘になる。**呼び出し側がこれで黙らせている。
//
// **絞り込んだあとの件数を門にしてはならない。**
// **「枠の判定まで届いた候補が1件でもあったか」を門にする**（実装レビュー3周目の MEDIUM で、
// 契約の文を実装に合わせた）。
//
// **呼び出し元は、候補のループの中で、枠が実際に落とした1件目で1回だけ呼ぶ。**
// **枠の判定より手前にも門がある**（走っている・閉じる集合・`active_states`・バックオフ・
// 信頼・必須のラベル・空きスロット）。**数は書かない。**増えたときにここだけ古くなる。
// **手前の門で候補が全部落ちた巡回では、この関数は呼ばれない。それでよい。**
// **手前の門に当たった issue は、枠に余裕があっても着手されない**ので、
// **「枠に余裕が無いので着手しません」は、その巡回の事実ではない。**
//
// **黙ってはいけないのは、枠の判定まで届いた候補がある巡回である。**
// **そこで黙ると、枠で止まっている機械が永久に黙る**という、issue #173 が直したい症状になる。
//
// **届いた候補があるかぎり、この関数は巡回のたびに出す。**
// **同じ行が続くのが困るなら、それは別の issue である。**そのときの直し方は
// 「数える」ではなく「理由が変わったときだけ出す」になる。
//
// skip: 止めた理由。**`handoff.SkipNone` を渡してはならない。**
func (o *Orchestrator) logNewWorkBlocked(
	skip handoff.SkipReason, snap *ratelimit.Snapshot,
) {
	// **マージンは、写しを nil にする前に選ぶ**（issue #324）。1週間のマージンは枠ごとのリセット時刻で変わる。
	// 写しを nil にするのは枠を読めなかったときだけで、そのときはマージンを出さない（下の門）。
	// **ログに出す1週間のマージンは、全体の枠（`weekly_all`）に当てた値である。**モデル別の枠の値は、
	// 「余裕の無い枠」に名前が出たときに、ダッシュボードで読める。
	margins := o.bidMargins(o.now())
	weeklyMargin, weeklyDays := margins.Weekly, 0
	if snap != nil {
		for _, l := range snap.Limits {
			if l.Kind == handoff.LimitKindWeeklyAll {
				weeklyMargin, weeklyDays = margins.WeeklyDaysFor(l)
				break
			}
		}
	}
	args := []any{
		"理由", skip.String(),
	}
	// **観測した使用率を出す。**閾値だけでは、
	// **5時間の枠と1週間の枠のどちらが原因かを人間が読めない。**
	// **読めていない枠は行ごと出さない。**出すと「使用率0」と読めてしまう。
	// **枠を読めなかったときは、数字を1つも出さない**（issue #173）。
	// **最後に読めた写しは残っているが、それを並べると
	// 「枠を読めない」と名乗りながら使用率を出す1行になる。**
	// **読む人は、どちらが本当かを決められない。**
	if skip == handoff.SkipQuotaUnreadable {
		snap = nil
	}
	session, weekly := o.observedPercentsOf(snap)
	if session != percentUnknown {
		args = append(args, "5時間の枠の使用率", session)
	}
	if weekly != percentUnknown {
		args = append(args, "1週間の枠の使用率", weekly)
	}
	// **余裕の無い枠の種別を出す**（設計 3-77j）。
	// **1週間の枠は2つある**（`weekly_all` と `weekly_scoped`）。
	// **使用率は最大を採って1つに畳むので、それだけでは
	// `weekly_scoped`（1週間のモデル別の枠）が原因のときに読めない。**
	// claude.ai の画面に出る週次の全体が30%でも、**よく使っているモデルの枠に余裕が無ければ止まる。**
	if kinds := snap.SelectedKinds(handoff.Short(margins)); len(kinds) > 0 {
		args = append(args, "余裕の無い枠", strings.Join(kinds, ", "))
	}
	// **閾値とマージンも、枠を読めなかったときは出さない**（issue #173）。
	// **下の文面が「マージンを下げても動き出しません」と言っている。**
	// **その隣に2本のマージンの現在値と閾値を並べると、読む人はそこへ手を伸ばす。**
	// **数字を消したのと同じ理由である。**言っていることと、並べている値が食い違う。
	if skip != handoff.SkipQuotaUnreadable {
		// **1週間は、いま効いている値を出す**（issue #324）。`weekly_margin_percent_by_days_until_reset` で
		// 上書きしているときに設定の `weekly_margin_percent` を並べると、効いていない値へ手を伸ばさせる。
		// **表から選んだときは、何日目の値かも出す。**値だけでは、既定値か表の値かを読めない。
		args = append(args,
			"5時間の枠の閾値", o.thresholdText(margins.FiveHour),
			"1週間の枠の閾値", o.thresholdText(weeklyMargin),
			"five_hour_margin_percent", margins.FiveHour,
		)
		if weeklyDays > 0 {
			args = append(args,
				"weekly_margin_percent_by_days_until_reset", weeklyMargin,
				"リセットまでの残り日数", weeklyDays,
			)
		} else {
			args = append(args, "weekly_margin_percent", weeklyMargin)
		}
	}
	// **出すのは1行だけにする**（人間の決定。2026-09-06。issue #173）。
	// **「この巡回では1件も着手しません」は消えた。**丸ごとやめる段が無くなったためである。
	// 人間の言い分は「**自分以外の状況はどちらにしても入札以外の判断材料がない**」であり、
	// **ログで全体を追わせる形にしない。**`Ready` から進まないときに人間が見るのは issue のコメントで、
	// **そこに誰の入札も無ければ「どの機械にも余裕が無い」と読める。**
	//
	// **ただし、直し方は理由で分ける。**枠を読めないのは資格情報の話であって、
	// **マージンをいくら下げても動き出さない。**同じ文面にすると、
	// **人間はマージンを触って、効かないまま原因を探し続ける。**
	msg := "枠に余裕が無いので、入札の要る issue には着手しません" +
		"（担当が既にこの機械にある issue は、マージンを見て着手するかを決めます。走っている run は、マージンを切ったら切り上げさせます）。" +
		"枠が戻れば自分で再開します。すぐ動かしたいときは " +
		"tracker.provider.handoff のマージン（five_hour_margin_percent・weekly_margin_percent・" +
		"weekly_margin_percent_by_days_until_reset）を見てください"
	// **使用率100 の枠があるときは、マージンでは動き出さない**（実装レビュー4周目の MEDIUM）。
	// **マージンは 0〜99 に制限されている**（`internal/config/validate.go` の `validateHandoff`）。
	// **だから余裕値は `100 − 100 − マージン` で、どの値を書いても必ず0以下になる。**
	// **案内どおりマージンを触った人は、効かないまま原因を探し続ける。**
	//
	// **消した `dispatchPaused` のログが、この直し方を持っていた**（`origin/main`）。
	// **`logNewWorkBlocked` へ移し忘れていた。**
	// **issue #173 がまさに読めるようにしようとしている案内である。**
	if snap != nil && snap.AnySelected(handoff.Full()) {
		retake := "（Claude Code のアカウントを替えたなら、" +
			"continuo を止めて quota.json を消し、立て直してください）"
		// **statusline取得で値を取るときだけ、100 の期間が残っていると取り直さない**（issue #284）。
		// **usage API が読めていれば 100 があっても取り直すので、この断りは当たらない。**
		if o.cfg.RateLimit.Source == ratelimit.SourceStatusline || o.apiSwitched() {
			retake = "（使用率が 100 の期間が残っているときは、値を取り直さないので直りません。" +
				"Claude Code のアカウントを替えたなら、continuo を止めて quota.json を消し、立て直してください）"
		}
		msg = "枠を使い切っているので、入札の要る issue には着手しません" +
			"（担当が既にこの機械にある issue は、マージンを見て着手するかを決めます。走っている run は、マージンを切ったら切り上げさせます）。" +
			"枠が戻れば自分で再開します。マージンを下げても動き出しません" + retake
	}
	if skip == handoff.SkipQuotaUnreadable {
		msg = "枠を読めないので、入札の要る issue には着手しません" +
			"（担当が既にこの機械にある issue は、マージンを見て着手するかを決めます。走っている run は、マージンを切ったら切り上げさせます）。" +
			"マージンを下げても動き出しません。読めた値が古くなっただけのこともあります。" +
			"rate_limit.source が oauth_usage_api なら rate_limit.token_source と資格情報を、" +
			"statusline なら statusline取得の WARN が出ていないかを確かめてください"
	}
	o.logger.Info(msg, args...)
}

// thresholdText は閾値をログに出す形にする（設計 3-77j。issue #173）。
//
// **100 は「この設定では止まらない」という意味である。**
// **`100` とだけ出すと「100%で止まる」と読まれる。**
//
// **「止まらない」という文面は持たない。**マージンは0以上100未満しか通らないので
// （`internal/config/validate.go` が弾く）、**閾値は必ず1から100の範囲に入る。**
// **マージン0なら閾値は100で、使用率100に達したときだけ止まる。**それは「止まらない」ではない。
//
// **「これに達したら止まる」まで値の側で作る。**属性の名前に入れると、
// **読む側が名前と値をつなげて読むことになり、閾値の意味が名前へ漏れる。**
//
// margin: その枠のマージン（%）。
// 戻り値: ログに出す値。
func (o *Orchestrator) thresholdText(margin int) string {
	// **「これを超えたら」ではなく「これに達したら」である**（人間の決定。2026-09-06）。
	// 余裕値は `100 − 使用率 − マージン` で、**0 も「余裕が無い」に含める。**
	// 既定のマージン10なら、使用率90で余裕値0なので**止まるのは90からである。**
	//
	// **100 をここで書かない**（issue #173）。**判定を持っている package から引く。**
	// **写しを持つと、`handoff.Short` が使う線と、ここが出す数字が別々に動きうる。**
	return strconv.Itoa(handoff.ThresholdPercent(margin)) + "% に達したら止まります"
}

// bidMargins は入札の余裕値を作るときに引くマージンを返す（設計 3-77。issue #173）。
//
// **1箇所にまとめてある。**同じキーを各所で組み立てると、
// **入札の線と、枠待ちの線と、1週間の枠を待つ上限の線がずれる。**
//
// **1週間のマージンは、その枠のリセットまでの残り日数で変わる**（issue #324）。
// 返した `Margins` は表と時刻を持ち、1週間の枠ごとに `WeeklyFor` で値を選ぶ
// （`weekly_margin_percent_by_days_until_reset` にその枠の日の値があればそれ、無ければ `weekly_margin_percent`）。
// 残り日数は、判定する枠そのものの `resets_at` から数える（写しは仮の期限を nil にして渡す）。
//
// **判定に使っている時刻を渡すこと。**判定と表示（理由のコメント・ログ）が別々に時計を引くと、
// 日の境目の数秒だけ、表示のマージンが判定と食い違いうる（表示だけで、次の巡回で揃う）。
//
// now: その判定に使っている時刻。
// 戻り値: 5時間と1週間のマージン（%）と、1週間の残り日数の表。
func (o *Orchestrator) bidMargins(now time.Time) handoff.Margins {
	h := o.cfg.Tracker.Provider.Handoff
	return handoff.Margins{
		FiveHour:               h.FiveHourMarginPercent,
		Weekly:                 h.WeeklyMarginPercent,
		WeeklyByDaysUntilReset: map[int]int(h.WeeklyMarginPercentByDaysUntilReset),
		At:                     now,
	}
}

// dispatchCandidates は候補を並び順のまま、空きスロットが尽きるまで dispatch する
// （設計 4-2 / 3-16 の段-1）。
//
// **返ってきた配列の順序をそのまま使う。**自前で並べ替えない（並び順を決めるのは人間である。
// 設計 3-30）。
//
// **巡回のループはここでブロックしない**（設計 3-8）。同期で行うのは段-1（空きスロットの
// 検査）・段0（dispatch 直前の検査）・段1（印を付ける）までである。**段2以降は別の
// goroutine で回す。**段3〜段10 は git の worktree 作成・利用者が書いた workspace_hooks
// （既定60秒）・起動の待ち（既定60秒）を順に通るので、既定値と max_concurrent_agents=2 では
// 1回の巡回が数分返らず、その間 stall 検知も statusline取得の要否の判定も止まる。
//
// **同じ巡回で印を付けた run は、印を付けた順に1本の goroutine で処理する。**
// 並行に走らせると、カンバンの並び順どおりに着手したことを外から確かめられなくなる。
//
// ctx: 呼び出しに適用するコンテキスト。
// candidates: `active_states` で取った候補（カンバンの並び順）。
func (o *Orchestrator) dispatchCandidates(ctx context.Context, candidates []tracker.Issue) {
	// **止めた理由を、既定のログの水準で1行出す**（設計 3-77j。issue #173）。
	// **ここが `Debug` の1行だけだったので、1台で動かしている人には
	// 「ボードが何時間も進まない」としか見えなかった。**
	// **理由とログの数字を、同じ1回の読み取りから作る**（設計 3-77j）。
	// **判定とログがそれぞれロックを取ると、
	// 「枠を読めない」と名乗りながら使用率を並べる1行が出る。**
	// **だから写しは、ここで1回だけ取って両方へ渡す。**
	// **3つの写しを1回の錠で取る**（issue #262）。`fresh` は今の `quotaForBid` と同じもので、
	// 新しい着手を止めるかと入札は今どおりこれを使う。`usable` は、担当が自分の issue の着手の前の判定が使う。
	reads := o.readQuota()
	blockedSnap := reads.fresh
	blocked := o.newWorkBlockedWith(blockedSnap)
	// **「入札の要る候補」が1件も無いときは出さない**（issue #173）。
	// **候補が0件のときだけでは足りない。**候補が全部
	// 「既に走っている」か「担当が自分」なら、**枠は何も止めていない。**
	// **そこで出すと嘘になり、しかも巡回のたびに1行出し続ける**
	// （既定の30秒間隔で1時間に120行）。**issue #173 が読めるようにしたいログを、そこで埋める。**
	//
	// **判定は下の門と同じにする**（`o.assigneeValueEmptyInSnapshot(issue.ID)` で落とすもの）。
	// **ずれると、落とした issue と数えた issue が別物になる。**
	// **数える前置きは置かない**（issue #173）。
	//
	// **2周目に「候補が0件なら出さない」、4周目に「走っている／担当continuo に値がある／
	// `Dispatchable` が偽／失敗のバックオフ中を除く」と足したが、どちらも足りなかった。**
	// **必須のラベルが無い issue も、`active_states` の外の issue も、
	// 枠とは関係なく落ちる。**数え直すたびに、下の門の写しが1つ増える。
	// **そのうえ `skipByFailure` は純粋な判定ではない**（失敗の記録を消し、
	// 一度きりの `Warn` を使い切る）**ので、数えるだけの繰り返しから呼んではならない。**
	//
	// **だから数えない。**下の門が実際に落とした最初の1件で、その場で1回だけ出す。
	// **落とした issue が1件も無ければ、枠は何も止めていないので出ない。**
	blockedLogged := false
	// **ここで巡回を打ち切ってはならない**（人間の決定。2026-09-06。issue #173）。
	//
	// **以前は `rate_limit.pause_above_percent` を超えると `return` していた。**
	// **打ち切ると、この continuo が既に担当になっている issue まで着手されなくなる**（印が無いので
	// この経路からしか拾えない）。**`handoffGate` の中にある「期限切れの担当を外す」経路も
	// 通らなくなる**ので、詰まったカンバンを誰も解けない。
	//
	// **止めるのは `handoffGate` が issue ごとに行う。**
	// **担当continuo が空の issue は入札が要るので落ちる。担当が既にこの機械にある issue は通る**
	// （そのあと `handoffGate` がレートリミットのマージンを見る。issue #262）。

	// **持ち回りの判定でコメントを読む枠を、巡回1回ぶんに戻す**（設計 3-77a）。
	o.resetHandoffFetchBudget()

	var claimed []claimedRun
	for _, issue := range candidates {
		if ctx.Err() != nil {
			break
		}
		// 既に印を持っている issue は dispatch しない（設計 3-10 / 4-2）。
		if _, taken := o.lookupRunByID(issue.ID); taken {
			// **関門より前で飛ばした**（設計 6-1）。止めているのは担当の関門ではないので、
			// 古い理由と誤った直し方をダッシュボードに出し続けない。
			o.clearGate(issue.ID)
			continue
		}
		// **閉じる集合にある issue は飛ばす**（設計 3-83f）。同じ巡回の着手が、閉じる前の pane へ
		// `agent.start` を投げないためである。**閉じ終えれば `reconcileWorktrees` が集合から外す。**
		if o.inCloseSet(issue.ID) {
			o.logger.Info("この issue の worktree の pane をまだ閉じ終えていないので、この巡回では着手しません",
				"identifier", issue.Identifier)
			o.clearGate(issue.ID)
			continue
		}
		// **候補の Status が active_states に入っていることを自分で確かめる。**
		// 一覧は GitHub のサーバ側の検索結果であり、直前に書いた値が索引へ反映される
		// 前に取り直すと、`Blocked` にした issue がそのまま返ってくる（設計 3-34）。
		// **候補に載っていること自体は「いま着手してよい」の根拠にならない。**
		if !containsFold(o.cfg.Tracker.ActiveStates, issue.State) {
			o.logger.Warn("頼んだ Status に無い候補が返ったので飛ばします（絞り込みの反映待ちの可能性があります）",
				"identifier", issue.Identifier, "返ってきた Status", issue.State,
				"頼んだ Status", strings.Join(o.cfg.Tracker.ActiveStates, ", "))
			// **ここも関門より前である**（設計 6-1）。人間が Status を動かした直後は
			// この分岐へ落ち続けるので、消さないと「担当continuo を選び直してください」という
			// **いまは効かない直し方**をダッシュボードが出し続ける。
			// **案内を書いた事実は `clearGate` が残す**ので、数え直しで2件目が書かれることはない。
			o.clearGate(issue.ID)
			continue
		}
		// 同じ理由で失敗し続けている issue は、人間が Status を動かすまで拾わない。
		if o.skipByFailure(issue) {
			o.clearGate(issue.ID)
			continue
		}
		if !issue.Dispatchable {
			// **ここで捨てると preflight を通らないので、直し方が人間へ届かない**（設計 3-33）。
			// preflight が自分で信頼を検査し、未信頼なら issue へコメントを1回だけ残す。
			// **draft issue は owner も repo も持たない**ので、信頼の検査には掛けない。
			// **通知を出したあとは検査し直さない。**呼ぶたびに git を1プロセス起こす。
			// 信頼が付けば Dispatchable が真になってここへ来なくなるので、取りこぼさない。
			if issue.Owner != "" && !o.alreadyNotified(issue.Owner, issue.Repo) {
				o.preflight(ctx, issue)
			}
			o.clearGate(issue.ID)
			continue
		}
		if missing := missingRequiredLabels(issue, o.cfg.Tracker.RequiredLabels); len(missing) > 0 {
			// **黙って飛ばさない**（issue #134）。ここは v0.1.10 まで1行も出さなかった。
			// **設定した本人でも、どの issue がどのラベル待ちなのかを知る手立てが無かった。**
			//
			// **Debug ではなく Info にする。**Status が着手待ちのまま動かないので、
			// 人間から見ると「止まっている」ようにしか見えない。
			//
			// **1つの issue につき1回だけ出す**（`noteUntrusted` と同じ形）。
			// `required_labels` は大量の対象外を除けるための道具なので、
			// **無制限に出すと、この節が読ませたい残り2つの行が流れて埋まる。**
			// **印は「issue と、足りているラベルの組み合わせ」で持つ。**
			// issue の ID だけで持つと、1つ足した人が「まだ足りない」を知る手立てを失う。
			joined := strings.Join(missing, ", ")
			if o.noteLabelSkip(issue.ID + "\x00" + joined) {
				o.logger.Info("必須のラベルが揃っていないので飛ばします（この組み合わせでは1回だけ出します）",
					"identifier", issue.Identifier,
					"足りないラベル", joined,
					"required_labels", strings.Join(normalizedLabels(o.cfg.Tracker.RequiredLabels), ", "),
					"この issue のラベル", strings.Join(issue.Labels, ", "))
			} else {
				o.logger.Debug("必須のラベルが揃っていないので飛ばしました（通知は済んでいます）",
					"identifier", issue.Identifier, "足りないラベル", joined)
			}
			o.clearGate(issue.ID)
			continue
		}

		// 段-1: 空きスロットを数える。**印を付ける前に行う**（付けてから弾くと印が残る）。
		if free, blocker, limit := o.freeSlotBlocker(); !free {
			// **INFO のままにする**（issue #134。`logNewWorkBlocked` と同じ理由）。
			// **同時に動かす数の上限に達しただけで、異常ではない。**
			//
			// **どちらの上限で止まったかを名乗る。**上限は2つあり、
			// 効かないほうを上げても何も変わらない。
			o.logger.Info("空きスロットが尽きたので、この巡回ではこれ以上 dispatch しません。"+
				"走っているものが終われば順に着手します。同時に動かす数を増やすには "+
				blocker+" を上げてください",
				"上限に達した設定", blocker,
				"その上限", limit,
				"ここで打ち切った issue", issue.Identifier)
			break
		}

		// **枠に余裕が無いなら、担当continuo が空の issue はここで落とす**（issue #173）。
		// **`preflight` より前に置く。**あちらは issue ごとに git を2プロセス起こす。
		// **どうせ下の `handoffGate` が入札しないと答えるので、その全部が捨てられる。**
		//
		// **節約できるのは、担当continuo が空の issue のぶんだけである。**
		// **担当continuo に値がある issue は通す**ので、そこでは `preflight` が走り続ける。
		// **通す理由は下にある**（期限切れの担当を外す経路が `handoffGate` の中にある）。
		//
		// **担当continuo に値がある issue は落とさない。**入札が要らないためである。
		//
		// **「走っている run の面倒を見る経路がここしかない」ではない**（issue #173）。
		// **走っている run は、このループの入口の `lookupRunByID` が既に飛ばしている。**
		// **行の距離で指さない**（実装レビュー5周目の LOW。実測で8行ずれていた）。
		// **ここへ来る「担当continuo に値がある issue」は、この機械に run が無いものだけである。**
		//
		// **落とせない理由は2つある。**
		//
		//	1. **`handoffGate` の中の「期限切れの担当を外す」経路は、担当continuo に値がある issue しか通らない。**
		//	   落とすと、他機械が握ったまま放置した issue を誰も解けなくなる
		//	2. **再起動のあとの拾い直し**（`restart.orphan_running_action: redispatch`）**が、この経路である。**
		//	   落とすと、自分が `In Progress` にした issue を自分で拾い直せない
		//
		// **ここで落とさない代わりに、`handoffGate` がマージンを見る**（issue #262。設計 3-27a）。
		// 担当が自分の issue でマージンを切っていれば（マージン0の機械では使用率100%なら）、
		// **Claude Code を起こさずに Status を戻すか、担当を外す。**以前は、枠に余裕が無いまま2の経路を通ると
		// 動けない Claude Code を1つ起こし、`claude.turn_timeout_ms`（既定1時間）でリトライを1つ焼いていた。
		// **それでも、ここでは落とさない。**落とすほうは issue が誰にも解かれずに残る。
		if blocked != handoff.SkipNone && o.assigneeValueEmptyInSnapshot(issue.ID) {
			// **枠が実際に落とした1件目で、この巡回の理由を1回だけ出す**（issue #173）。
			if !blockedLogged {
				blockedLogged = true
				o.logNewWorkBlocked(blocked, blockedSnap)
			}
			o.clearGate(issue.ID)
			continue
		}

		// 段0: dispatch の直前の検査（設計 3-6 の「issue ごと」の表）。
		// **持ち回りの判定より先に行う**（設計 3-77b）。**担当continuo の値を書いてから落とすと、
		// 着手しなかった issue に担当continuo の値と hold だけが残り、ほかの機械は
		// `idle_timeout_ms`（既定18時間）触らない。**この機械では信頼していないが
		// 別の機械では信頼しているリポジトリが、そのあいだ塞がる。
		if !o.preflight(ctx, issue) {
			o.clearGate(issue.ID)
			continue
		}

		// 段-0: 担当の持ち回りを決める（設計 3-77）。**空きスロットを数えたあとに行う。**
		// 入札に勝つのは「いま着手できる機械」でなければならず、
		// **枠が空いていない機械が勝つと、issue は誰にも着手されないまま止まる。**
		// **入札の判定にも、この巡回で1回だけ読んだ写しを渡す**（issue #173）。
		// **`handoffGate` の中で取り直すと、上の `blocked` と別の読み取りになる。**
		decision := o.handoffGate(ctx, issue, blockedSnap, reads.usable)
		if decision.stop {
			// **コメントを読む枠を使い切った。**候補はカンバンの並び順で来るので、
			// 上から順に見ることは保たれる。**続きは次の巡回で見る。**
			break
		}
		if !decision.proceed {
			continue
		}

		rs, ok := o.claimForDispatch(ctx, issue)
		if !ok {
			if decision.acquired {
				// **この巡回で書いた担当continuo の値を空にし戻す**（設計 3-77g）。
				o.undoHandoffAcquire(ctx, issue)
			}
			continue
		}
		// **担当を確かめた直後なので、確かめた印を付けておく**（設計 3-77c）。
		// 付けないと、再開の確かめ（`handoffLostOnResume`）が1度も確かめていない run として読み直す。
		rs.markHandoffChecked(o.now())
		rs.setHandoffAcquired(decision.acquired)
		rs.setGateHold(decision.heldHere)
		claimed = append(claimed, claimedRun{rs: rs, issue: issue})
	}
	if len(claimed) == 0 {
		return
	}

	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		for _, c := range claimed {
			if ctx.Err() != nil {
				return
			}
			o.runStartOrFail(ctx, c.rs, c.issue, false)
		}
	}()
}

// claimedRun は印を付け終えて、着手の段2以降を待っている run である。
type claimedRun struct {
	// rs は印を付けた run である。
	rs *runState
	// issue は着手する issue のスナップショットである。
	issue tracker.Issue
}

// hasFreeSlot は空きスロットがあるかを返す（設計 3-16 の段-1）。
//
//	available_slots = max(agent.max_concurrent_agents - 実行中の一覧の件数, 0)
//
// **数えるのは印の集合の全件である**（設計 3-25）。走行中の run も、バックオフ待ちの run も、
// 枠待ちの run も数える（いずれも worktree か pane を掴んだままである）。
//
// **状態ごとの上限（`agent.max_concurrent_agents_by_state`）も同じ式で評価する。**
// **これから dispatch する候補は `tracker.running_state`（既定 In Progress）の枠を
// 消費するものとして数える**（候補は取得した時点ではまだ Ready だが、dispatch すれば
// 段2 で running_state へ書く。Ready のバケツで数えると上限を越えて dispatch できてしまう）。
//
// 戻り値: 空きがあれば true。
func (o *Orchestrator) hasFreeSlot() bool {
	free, _, _ := o.freeSlotBlocker()
	return free
}

// freeSlotBlocker は空きがあるかを返し、無いときは**どちらの上限で止まったか**を添える
// （issue #134）。
//
// **上限は2つある。**全体（`agent.max_concurrent_agents`）と、Status ごと
// （`agent.max_concurrent_agents_by_state`）である。
// **どちらで止まったかを言わないと、人間は効かないほうの設定を上げる。**
//
// 戻り値の1つ目: 空きがあるか。
// 戻り値の2つ目: 空きが無いときに上限へ達した設定のキー名（空きがあるときは空文字）。
// 戻り値の3つ目: そのキーに設定されている値（空きがあるときは0）。
func (o *Orchestrator) freeSlotBlocker() (bool, string, int) {
	runs := o.snapshotRuns()
	// **上限の2つは1組で、どちらも走行中に読み直せる**（設計 3-24）。
	// **1回だけ読んで、この判定の中で世代がずれないようにする。**
	rc := o.reloadableConfig()
	if len(runs) >= rc.MaxConcurrentAgents {
		return false, "agent.max_concurrent_agents", rc.MaxConcurrentAgents
	}

	limits := rc.MaxConcurrentAgentsByState
	if len(limits) == 0 {
		return true, "", 0
	}
	limit, ok := lookupFolded(limits, o.cfg.Tracker.RunningState)
	if !ok {
		// 該当するキーが無ければ、その Status には全体の上限だけを適用する。
		return true, "", 0
	}

	inRunningState := 0
	for _, rs := range runs {
		if strings.EqualFold(strings.TrimSpace(rs.snapshot().State), strings.TrimSpace(o.cfg.Tracker.RunningState)) {
			inRunningState++
		}
	}
	if inRunningState >= limit {
		return false, "agent.max_concurrent_agents_by_state", limit
	}
	return true, "", 0
}

// globalFreeSlot は、全体の上限（`agent.max_concurrent_agents`）だけで空きがあるかを返す
// （設計 3-83c の門5）。
//
// **direct chat の pane を用意する門だけが使う。**Status ごとの上限
// （`agent.max_concurrent_agents_by_state`）は当てない。用意する pane は `running_state` の枠を
// 消費しないので、当てると、Status ごとの上限を書いた人に、全体が空いていても pane が来ない。
//
// 戻り値の1つ目: 空きがあるか。
// 戻り値の2つ目: `agent.max_concurrent_agents` の値。
func (o *Orchestrator) globalFreeSlot() (bool, int) {
	limit := o.reloadableConfig().MaxConcurrentAgents
	return len(o.snapshotRuns()) < limit, limit
}

// lookupFolded は Status 名をキーにした写像を、大文字小文字を無視して引く（設計 3-13）。
//
// m: 引く写像。
// key: 引く Status 名。
// 戻り値の1つ目: 見つかった値。
// 戻り値の2つ目: 見つかれば true。
func lookupFolded(m map[string]int, key string) (int, bool) {
	target := strings.TrimSpace(key)
	for k, v := range m {
		if strings.EqualFold(strings.TrimSpace(k), target) {
			return v, true
		}
	}
	return 0, false
}

// hasRequiredLabels は `tracker.required_labels` をすべて持っているかを返す。
//
// **ラベルはアダプタが正規化済みである**（前後の空白を落として小文字。設計 3-13）。
//
// issue: 判定する issue。
// required: 必須ラベルの一覧。空なら制約なし。
// 戻り値: すべて持っていれば true。
func hasRequiredLabels(issue tracker.Issue, required []string) bool {
	return len(missingRequiredLabels(issue, required)) == 0
}

// missingRequiredLabels は、必須のラベルのうち**足りないものを全部**返す（issue #134）。
//
// **名前を添える理由。**2つの一覧（required_labels と、その issue のラベル）を
// 並べるだけだと、差分は人が目で取ることになる。
//
// **最初の1つだけ返してはならない。**この関数の結果は「1つの issue につき1回だけ」
// 出すログに載る。1つ目だけを出すと、それを付けた人が
// **「言われたラベルを付けたのに、まだ動かず、ログに何も出ない」**という状態に落ちる。
//
// issue: 検査する issue。
// required: 設定の `tracker.required_labels`。
// 戻り値: 足りないラベル（**照合に使う正規化済みの形**。揃っていれば長さ0）。
func missingRequiredLabels(issue tracker.Issue, required []string) []string {
	var missing []string
	for _, want := range required {
		w := strings.ToLower(strings.TrimSpace(want))
		if w == "" {
			continue
		}
		found := false
		for _, got := range issue.Labels {
			if got == w {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, w)
		}
	}
	return missing
}

// normalizedLabels は、設定に書かれたラベルを**照合に使う形**（小文字・前後の空白なし）へ揃える。
//
// **ログに出すために要る。**issue 側のラベルは取り込みのときに小文字化されているので
// （`internal/tracker/query.go` の `normalizeLabels`）、設定側を生のまま並べると
// **照合は通っているのにログだけが不一致に見え、原因を取り違える。**
//
// labels: 設定に書かれたラベル。
// 戻り値: 正規化したもの（空の要素は落とす）。
func normalizedLabels(labels []string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if w := strings.ToLower(strings.TrimSpace(l)); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// dispatchOne は1件の issue に着手する（設計 3-16 の13段を、その順で実行する）。
//
//	段-1 空きスロットを数える            … 呼び出し側（dispatchCandidates）が済ませている
//	段0  dispatch 直前の検査             … 信頼済みか / 置き場所が設定の内側か
//	段1  「自分が取った」印を付ける        ← メモリの上での最初の段
//	段2  Status を tracker.running_state へ書く   ← 外部に残る最初の段
//	段3  worktree を用意し、herdr workspace として開く
//	段4  workspace_hooks.after_create（新しく作ったときだけ）
//	段5  Claude Code の設定ファイルを worktree の外に作る
//	段6  worktree の中に身元ファイルを書く
//	段7  workspace_hooks.before_run
//	段8  worktree.open が開いた workspace の pane を pane.list で引き、label を書く
//	段9  agent.start で Claude Code を起動する
//	段10 agent_status が idle か done であることを確かめる
//	段11 1回目の turn を送る（run ごとの goroutine で）
//
// **段0 を段2 より前に置く。**Status を書いてから検査に落ちて飛ばすと、`In Progress` は
// active_states なので毎巡回で候補に上がり続け、30秒ごとにコメントが積まれる。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 着手する issue。
func (o *Orchestrator) claimForDispatch(ctx context.Context, issue tracker.Issue) (*runState, bool) {
	// **段0（dispatch の直前の検査）は呼び出し側が済ませている。**
	// **持ち回りの判定より先に通しておく必要がある**（設計 3-77b）。ここで呼ぶと、
	// 担当continuo の値を書いたあとで落ちることになり、着手しなかった issue が18時間塞がる。

	// 段1: 印を付け、実行中の一覧へ入れる。
	rs, ok := o.claim(issue.ID, issue)
	if !ok {
		return nil, false
	}
	// **状態ごとの上限は running_state のバケツで数える**（設計 3-16 の段-1）。
	// **印を付けた時点で書き換える。**段2 は別の goroutine で走るので、そこまで待つと
	// 同じ巡回の次の候補を数えるときに dispatch 前の Status（Ready）のまま数えてしまい、
	// 上限を越えて dispatch できてしまう。
	rs.setIssueState(o.cfg.Tracker.RunningState)
	return rs, true
}

// runStartOrFail は着手の段2〜11 を実行し、失敗したらその run を失敗として扱う。
//
// **巡回のループから同期で呼んではならない**（設計 3-8）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 印を付けた run。
// issue: 着手する issue。
// reuse: 再 dispatch かどうか。
func (o *Orchestrator) runStartOrFail(ctx context.Context, rs *runState, issue tracker.Issue, reuse bool) {
	err := o.startRun(ctx, rs, issue, reuse)
	if err == nil {
		return
	}
	label := "着手"
	if reuse {
		label = "再 dispatch"
	}
	// **Status を書かなかったときは、人間へ渡さず静かに印を外す。**
	// カンバンは continuo が触る前の状態のままなので、伝えるべきことが1つも無い。
	// **ここで failure_state へ落とすと、人間が Blocked に置いた issue を上書きする。**
	if errors.Is(err, ErrStatusNotWritten) {
		o.logger.Info(label+"を取りやめました（カンバンの Status を書かなかったため）",
			"identifier", issue.Identifier, "理由", summaryLine(err.Error()))
		// **書き戻しが飛んでいたら、終わるまで待ってから印を取る**（設計 3-56）。
		// 待たずに戻ると、着手を取りやめた run の印が外れないまま残る。
		if rs.claimTerminal(ctx) {
			o.stopWorker(ctx, rs, closedRecordWrite)
			o.release(rs)
		}
		// **この着手で書いた担当continuo の値を空にし戻す**（設計 3-77c）。カンバンは continuo が
		// 触る前の状態のままなので、issue の担当continuo の値も元へ戻す。**残すと、着手しなかった
		// issue をほかの機械が18時間触らない。**
		//
		// **例外が1つある**（設計 3-83c の門1 の表の下・3-77g）。**バックオフを挟んだやり直し
		// （`reuse`）で、取り直した Status が `direct_chat_state` なら消し戻さない。**
		// 人間がこの機械の担当のまま引き取ったので、次の巡回で direct chat の1パスが pane を用意する。
		// **空にすると、次の巡回で direct chat の担当continuo が空と読まれ、2巡回続けば `failure_state` へ落ちる。**
		// **消さないときは released も書かない**（`undoHandoffAcquire` を呼ばない。判断票6周目）。
		// **入札した直後の着手（`reuse` が偽）では消し戻す。**入札の窓のあいだに人間が担当continuo を
		// 選ばずに動かしたなら、値が空として 3-83h の順1 に乗るのが人間の決定どおりである。
		if rs.handoffAcquired() {
			if reuse && config.IsDirectChatState(o.cfg.Tracker, statusNotWrittenState(err)) {
				o.logger.Info("人間が direct chat へ引き取ったので、書いた担当continuo の値は空にし戻しません"+
					"（次の巡回で pane を用意します）",
					"identifier", issue.Identifier, "取り直した Status", statusNotWrittenState(err))
			} else {
				o.undoHandoffAcquire(ctx, issue)
			}
		}
		return
	}
	// **待てば通るかもしれない失敗は、人間へ渡さずバックオフして試し直す**（設計 3-16 の段10）。
	// **リトライを使い切ったら abandonRun が自分で failure_state へ落とす**ので、
	// 直らない失敗が永久に回り続けることはない。
	if errors.Is(err, ErrStartupRetryable) {
		o.logger.Warn(label+"に失敗しました（待って試し直します）", "identifier", issue.Identifier, "error", err)
		o.abandonRun(ctx, rs, fmt.Sprintf("%sに失敗しました: %v", label, err))
		return
	}
	o.logger.Warn(label+"に失敗しました", "identifier", issue.Identifier, "error", err)
	// **起動直後に確認の画面で止まったなら、閉じる前に読んだ画面を足す**（設計 3-11。issue #347）。
	// **【補足】は出さない。**起動直後は保留中のツール操作が無いことが多く、会話も新しい。
	// ツールの権限の確認なら、規則を足す先と再起動の1文を添える（`permissionRemedyText` を続けないため）。
	// フォルダの信頼の直し方は、もとの文言の【対処】が持っているので重ねない。
	reason := fmt.Sprintf("%sに失敗しました: %v", label, err)
	var blocked *blockedStartupError
	if errors.As(err, &blocked) {
		reason += blockedScreenSection(blocked.screen, blockedScreenOptions{
			StandaloneToolRemedy: true,
			OmitTrustRemedy:      true,
		})
	}
	o.failRun(ctx, rs, reason)
}

// redispatch はバックオフが明けた run を再 dispatch する（設計 3-25 の「明けたらどう再開するか」）。
//
//	段0 から入り直す（検査をやり直す。信頼が外れているかもしれない）
//	段1 は飛ばす（既に印がある）
//	段2 の Status の書き込みは行う（取り直して terminal_states でなければ書く）
//	段3 の worktree は再利用する（身元ファイルの takeover_count を1つ増やす）
//	段5 の設定ファイルは作り直す（socket のパスが変わっているかもしれない）
//	**セッションは身元ファイルの UUID へ `--resume` で復帰する**（設計 3-3b）
//	RetryCount はそのまま。BackoffUntil はゼロ値へ戻す
//
// **送るのは1回目の本文（5-3）である。**復帰して会話履歴があっても変えない。
// 継続の指示（5-4）には「issue を読むこと」「紐づく PR も読むこと」が無いので、
// **差し戻しで新しく付いたレビューを読まないまま進むことになる**（設計 3-3b）。
// **`.attempt` には `RetryCount + 1` が入る**（5-3 の「この作業は n 回目の試行です」）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 再 dispatch する run。
func (o *Orchestrator) redispatch(ctx context.Context, rs *runState) {
	issue := rs.issue()
	// **ここに direct chat の検査を置いてはならない**（設計 3-83b）。
	// **守るものが1つも無く、置くと1つ壊れる。**バックオフ待ちの run では pane が既に閉じている。
	// **置くと `clearBackoff` の手前で戻り、着手の段2 へ二度と進まない。**
	// 設計 3-83c の門1 の表は、まさにその段2 で印が外れることを
	// 「最大5分半で pane ができる」という約束の根拠にしている。
	if !o.preflight(ctx, issue) {
		// 検査に落ちたら、拾い直さずに戻る。次の巡回でまた見る。
		//
		// **「何も起きない」わけではない**（設計 3-21 の限界。実装レビュー3周目の MEDIUM。直さないと決めた）。
		// **バックオフの時刻は過去の値のまま残り、時計も agent 名も前の attempt のままである。**
		// 同じ巡回の打ち切りの判定は、明けたバックオフを飛ばさないので、閉じた pane の agent を引いて
		// 誤りを受け、**この run をもう1度打ち切る。**検査に落ち続けると、リトライを使い切って
		// `failure_state` へ落ちる（`origin/main` から在る動き。信頼の検査に落ち続ける run で、
		// バックオフが明けたあと巡回を3回まわすと、打ち切りは最初の1回と合わせて3回出た。2026-10-02 に測った）。
		// **打ち切りの判定で飛ばす形にはしない。**飛ばすと、検査に落ち続ける run が
		// スロットを握ったまま、人間が直すまで残る。どちらを取るかは設計の判断である。
		return
	}
	// **印は同期で更新する。**次の巡回が同じ run をもう一度拾わないようにする。
	rs.clearBackoff()
	// **打ち切りの時計を、いまから数え直させる**（設計 3-21。2026-10-02 に実測して足した）。
	//
	// **バックオフが明けた run は、前の attempt の `LastSeenAt` を持ったままである。**
	// 打ち切りで積んだバックオフなら、その時刻は既に `claude.turn_timeout_ms` より古い。
	// **巡回は、この拾い直しのあと、同じ巡回の中で `checkStalls` を回す**（`Tick`）。
	// 数え直さないと、**拾い直したばかりの run を「閾値を超えて止まっている」と読み、
	// 閉じた pane の agent へ `agent.get` を投げて誤りを受け、もう1度打ち切る。**
	// **1回の停止でリトライが2つ減り、起こし直している最中の run を畳む**
	// （実測: `TestResumeBackoff_バックオフが明けた巡回で同じrunをもう1度打ち切らない`。
	// この行が無いと、拾い直した巡回のログに `retry_count=2` の打ち切りが出る）。
	//
	// **`clearBackoff` と同じく、同期で行う。**着手の本体は goroutine で走るので、
	// そちらに任せると `checkStalls` が先に読む。
	rs.resetStallClock(o.now())
	// **段2以降は別の goroutine で回す**（設計 3-8。巡回のループをブロックしない）。
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.runStartOrFail(ctx, rs, issue, true)
	}()
}

// preflight は dispatch の直前の検査を行う（着手の段0。設計 3-6 の「issue ごと」の表）。
//
// **ここで失敗しても continuo は止まらない。**その issue だけ飛ばす。
//
//	対象リポジトリが Claude Code に信頼登録されているか  → 飛ばす（trust.on_untrusted に従う）
//	worktree の置き場所が設定の内側に収まるか            → その issue を失敗として扱う（3-20）
//	目的のパスの worktree をそのまま使えるか            → 飛ばす（3-16b。判断は 3-22 の段2・段3 と同じ）
//	その branch を別の場所の worktree が使っていないか  → 飛ばす（3-16b。目的のパスが空でも落ちる）
//
// **後ろ2つをここで見るのは、Status を書く前に落とすためである。**着手が確定して
// 失敗する issue でも段2 で `In Progress` を書いてしまうと、`In Progress` は
// active_states なので次の巡回でまた候補に上がり、`In Progress` と `Blocked` の
// 往復が永久に続く。**この検査は1バイトも書かない**（CheckWorktreeUsable が両方を見る）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 検査する issue。
// 戻り値: 検査を通ったら true。
func (o *Orchestrator) preflight(ctx context.Context, issue tracker.Issue) bool {
	if o.cfg.Trust.RequireRepoTrusted {
		trusted, reason, err := o.ws.CheckTrust(issue.Owner, issue.Repo)
		if err != nil {
			o.logger.Warn("リポジトリの信頼を検査できません（この issue を飛ばします）",
				"identifier", issue.Identifier, "error", err)
			return false
		}
		if !trusted {
			o.noteUntrusted(ctx, issue, reason)
			return false
		}
		o.clearUntrusted(issue.Owner, issue.Repo)
	}

	loc, warnings, err := workspace.Locate(o.ws.ResolvedRoot(), o.cfg.Herdr.Worktree.BranchTemplate, toIssueRef(issue))
	if err != nil {
		o.logger.Warn("worktree の置き場所を決められません（この issue を飛ばします）",
			"identifier", issue.Identifier, "error", err)
		return false
	}
	for _, w := range warnings {
		o.logger.Warn("識別子の正規化で情報が落ちました", "identifier", issue.Identifier, "message", w.Message)
	}
	if err := workspace.CheckContainment(o.ws.ResolvedRoot(), loc.Path); err != nil {
		o.logger.Warn("worktree の置き場所が設定の内側に収まりません（この issue を飛ばします）",
			"identifier", issue.Identifier, "error", err)
		return false
	}
	if err := o.ws.CheckWorktreeUsable(ctx, toIssueRef(issue)); err != nil {
		// **Status を1バイトも書かずに飛ばす。**直し方はエラー文が持っている。
		o.logger.Warn("目的の worktree をそのまま使えません（Status を書かずにこの issue を飛ばします）",
			"identifier", issue.Identifier, "error", err)
		return false
	}
	return true
}

// noteUntrusted は未信頼のリポジトリを人間へ知らせる（設計 3-6）。
//
// **issue へのコメントは、そのリポジトリにつき1回だけである。**キーは `<owner>/<repo>` で
// あり、issue ごとではない。未信頼の issue は `Ready` のまま候補に残り続けるので、
// 素朴に実装すると30秒ごとに永久にコメントが積まれる。
//
// **draft issue はノード ID を持たないので、コメントせずログだけにする。**
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: そのリポジトリで最初に候補に上がった issue。
// reason: 信頼の検査が返した理由。
func (o *Orchestrator) noteUntrusted(ctx context.Context, issue tracker.Issue, reason string) {
	key := issue.Owner + "/" + issue.Repo

	o.mu.Lock()
	_, already := o.notified[key]
	if !already {
		o.notified[key] = o.now()
	}
	o.mu.Unlock()

	if already {
		o.logger.Debug("未信頼のリポジトリの issue を飛ばしました（通知は済んでいます）",
			"identifier", issue.Identifier, "repo", key)
		return
	}

	o.logger.Warn("リポジトリが Claude Code に信頼登録されていません（この issue を飛ばします）",
		"identifier", issue.Identifier, "repo", key, "理由", summaryLine(reason))

	if o.cfg.Trust.OnUntrusted != "skip_and_comment" {
		return
	}
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		o.logger.Warn("draft issue にはコメントできないのでログだけにします", "identifier", issue.Identifier)
		return
	}
	if err := o.postComment(ctx, nodeID,
		buildUntrustedComment(issue.Owner, issue.Repo, reason)); err != nil {
		o.logger.Warn("未信頼のリポジトリの通知を投稿できませんでした",
			"identifier", issue.Identifier, "error", err)
	}
}

// clearUntrusted は信頼が付いたリポジトリの記録を消す（設計 3-6）。
//
// **また外れたときにもう一度知らせるためである。**
//
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// alreadyNotified は、そのリポジトリへ未信頼の通知を既に出したかを返す。
//
// **巡回のたびに信頼を検査し直すのを避けるために使う。**`CheckTrust` は
// `git rev-parse` を1プロセス起こし、`~/.claude.json` を読む。どちらもキャッシュを通らない。
//
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// 戻り値: 既に通知を出していれば真。
func (o *Orchestrator) alreadyNotified(owner, repo string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.notified[owner+"/"+repo]
	return ok
}

// noteLabelSkip は、必須のラベルが足りないことを「まだ知らせていない」かを返し、
// 初回なら印を付ける（issue #134）。
//
// **`required_labels` は大量の対象外を除けるための道具である。**
// 巡回のたびに INFO を出すと、同じ節が読ませたい残り2つの行が流れて埋まる。
// **`alreadyNotified` と同じ考え方で、1回だけにする。**
//
// **鍵は issue の ID だけにしない。**足りないラベルの並びも混ぜる。
// **issue の ID だけで持つと、1つ足した人が「まだ足りない」を知る手立てを失う。**
//
// **消す仕組みは持たない。**足りないラベルが変わるたびに新しい鍵になり、そのとき1回出る。
// 全部揃えば候補に入り、この分岐そのものを通らなくなる。
//
// key: project item の ID と、足りないラベルの並びを繋いだもの。
// 戻り値: 初回なら真。既に知らせていれば偽。
func (o *Orchestrator) noteLabelSkip(key string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.labelSkipped[key]; ok {
		return false
	}
	if o.labelSkipped == nil {
		o.labelSkipped = make(map[string]struct{})
	}
	o.labelSkipped[key] = struct{}{}
	return true
}

func (o *Orchestrator) clearUntrusted(owner, repo string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.notified, owner+"/"+repo)
}

// startRun は着手の段2〜11 を実行する（設計 3-16）。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 印を付けた run。
// issue: 着手する issue。
// reuse: 再 dispatch かどうか（真なら身元ファイルの takeover_count を1つ増やす）。
// 戻り値: いずれかの段で失敗した場合のエラー。
func (o *Orchestrator) startRun(ctx context.Context, rs *runState, issue tracker.Issue, reuse bool) error {
	// 段2: カンバンの Status を tracker.running_state へ書く。**ハードコードしない。**
	//
	// **書く前に ID 指定で取り直し、`active_states` にあるときだけ書く**（許可リスト）。
	// 拒否リストだけでは `In Review` のような「設定に名前が出てこない状態」を守れず、
	// 人間へ引き渡し済みの issue を上書きしてしまう。
	// **取り直した Status はエラーへ添えて返す**（設計 3-83c）。呼び出し元が
	// 書いた担当continuo の値を空にし戻すかをこれで決める。
	allowed, state := o.dispatchStatusAllowed(ctx, issue.ID, issue.Identifier)
	if !allowed {
		return &statusNotWrittenError{state: state}
	}
	// **巡回の写しでは自分が担当だったのに、読み直したら担当continuo が自分でないなら、着手しない**
	// （設計 3-27。issue #197）。理由は `ownValueLostSinceSnapshot` の doc にある。
	//
	// **バックオフを挟んだやり直し（`reuse`）には当てない。**止めたあとの後始末が違うためである。
	// やり直しでここから戻ると、呼び出し元は `undoHandoffAcquire` を通り、
	// **入札で取った担当だったときは `released` のコメントを issue へ書く。**
	// 担当が既に別の機械へ移っている issue へ、こちらが「手放した」と書くことになる。
	// **だから、人間が担当を外した run のやり直しは、この1段では止まらない。**
	// そちらは走り出したあとの `reconcileRunning` が、担当が自分に無いことを見て止める。
	// **reuse なら読み直さない**（関数を呼ばない。読み直しの問い合わせを1本減らす）。
	if !reuse {
		if lost, now := o.ownValueLostSinceSnapshot(ctx, issue); lost {
			o.logger.Info("着手の直前に読み直したら、担当continuo がこの continuo ではないので着手しません"+
				"（候補を取ったあとで担当が外れました。次の巡回で、いまの担当continuo で判定し直します）",
				"identifier", issue.Identifier, "読み直した担当continuo", now)
			if o.releaseStrayHold(ctx, issue, rs.gateHold()) {
				// **hold_withdrawn の released を書いた（か書き直し待ちに控えた）。**呼び出し元の undoHandoffAcquire に
				// 2通目（理由の無い「担当continuo は空になりました」）を書かせない（issue #369 実装レビュー4周目）。
				// 値は別の continuo の選択肢なので、undoHandoffAcquire は欄にも触らない。
				rs.setHandoffAcquired(false)
			}
			return &statusNotWrittenError{state: state}
		}
	}
	// **拒否リストも渡し続ける。**UpdateStatus はこのあともう一度 ID 指定で取り直すので、
	// 上の取り直しとの隙間に人間が動かした場合は、そちらが最後の砦になる。
	moved, err := o.tracker.UpdateStatus(ctx, issue.ID, o.cfg.Tracker.RunningState, o.dispatchBlockedStates())
	if err != nil {
		return i18n.Errorf(i18n.KeyOrchestratorStartRunStatusUpdateFailed, o.cfg.Tracker.RunningState, err)
	}
	if !moved.Reached {
		// **書かなかったのに段3 へ進んではならない。**item がもう見えないか、
		// 取り直した結果 terminal_states / failure_state に入っていたということである。
		// どちらも「いま着手してはいけない」を意味する。
		// **`Previous` は `UpdateStatus` が書く直前に取り直した値である**（設計 3-83c）。
		return &statusNotWrittenError{state: moved.Previous}
	}
	// **動かしたなら、その記録を issue に残す**（設計 3-29）。
	// **既に running_state だった場合は書き込みが起きないので、コメントも出ない。**
	o.postStatusMove(ctx, issue.Identifier, issueNodeID(issue),
		newStatusMove(moved, o.cfg.Tracker.RunningState),
		"この issue に着手し、Claude Code の pane を立てたためです")
	// **段-1 の状態ごとの上限は running_state のバケツで数える**（設計 3-16）。
	// 手元のスナップショットを書き換えておかないと、次の巡回で取り直すまで
	// dispatch 前の Status（Ready）のまま数えてしまう。
	rs.setIssueState(o.cfg.Tracker.RunningState)
	// **書けたことを控える**（設計 3-50）。知らない Status になったときに
	// 「元は何だったか」を書くために要る。
	rs.setLastWrittenState(o.cfg.Tracker.RunningState)

	return o.startRunFromWorktree(ctx, rs, issue, reuse, false)
}

// startRunFromWorktree は着手の段3〜段11 を実行する（設計 3-16）。
//
// **段2（Status の書き込み）は呼び出し側が済ませている。**direct chat では踏まない。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 印を付けた run。
// issue: 着手する issue。
// reuse: 再 dispatch かどうか（真なら身元ファイルの takeover_count を1つ増やす）。
// directChat: direct chat の用意（設計 3-83d の用意の段2）かどうか。**真なら段11 を踏まない。**
// **この引数だけは残す**（設計 3-83b）。印は着手の goroutine が非同期に立てるので、印で判定し直すと
// この設計が消したかった隙間が復活する。
// 戻り値: いずれかの段で失敗した場合のエラー。**direct chat の用意で「Claude Code は既に動いている」
// （`ErrStartupBusy`）に着地したときは、失敗ではないが `ErrStartupBusy` をそのまま返す**
// （用意の段3 が、戻された run に1回目の本文を送る前に turn の終わりを待つかをこれで決める）。
func (o *Orchestrator) startRunFromWorktree(
	ctx context.Context, rs *runState, issue tracker.Issue, reuse bool, directChat bool,
) error {
	// 段3: worktree を用意し、herdr workspace として開く。
	prepared, err := o.ws.Prepare(ctx, toIssueRef(issue))
	if err != nil {
		failed := i18n.Errorf(i18n.KeyOrchestratorStartRunWorktreePrepareFailed, err)
		// **workspace が「待てば通るかもしれない」と言った失敗は、人間へ渡さない**
		// （設計 3-22d）。リンクされた branch の fetch が回線で落ちただけの issue を
		// `failure_state` へ置くと、`tracker.active_states` から外れるので
		// **人間がカンバンで戻すまで continuo は二度と拾わない。**
		// **やり直しは `agent.max_retries` で頭打ちになる**ので、
		// 直らない失敗が永久に回り続けることはない（abandonRun）。
		if errors.Is(err, workspace.ErrRetryable) {
			return fmt.Errorf("%w: %w", ErrStartupRetryable, failed)
		}
		return failed
	}
	rs.setWorkspaceInfo(prepared.Path, prepared.Base, prepared.HerdrWorkspaceID)
	// **着手したので、片付けを見送った通知を試みた集合から外す**（設計 3-9 の手順2c）。
	// 再着手は新しい run であり、下の段6 の `MergeForReuse` が身元ファイルの見送った時刻も消す。
	// やり直した issue の次の見送りでは、巡回がもう一度コメントする。
	o.forgetDeferNotice(prepared.Path)
	// **片付かなかった続きと、控えたエラーも捨てる。**残すと、新しい run の成果を片付けの残りと案内する。
	o.forgetUncleanable(prepared.Path)
	// **`worktree.open` が新しく開いた pane を、ここで控える**（設計 3-83d の用意の段2 と、ふつうの着手の両方）。
	// 段8 まで控えないと、段4〜段8 で落ちたときに後始末が閉じる相手を知らず、**シェルの pane が残る。**
	// 後始末は、ふつうの着手では `failRun` / `abandonRun` の `stopWorker`、direct chat の用意では
	// `closeDirectChatSetupPane` である。direct chat の用意で残った pane は門4 に当たり続けるので、
	// 用意し直されず、上限の書く経路にも届かない。
	// **新しく開いた workspace のときだけ控える。**既に開いていた workspace の pane は人間のものでありうる
	// （門4 がそもそも止めるが、閉じる側へ倒す理由にはしない）。段8 は `resolvePane` の値で上書きする（同じ pane）。
	// **`herdr.worktree.create_via_herdr` が偽のときは pane の ID が返らないので、控えない。**
	if prepared.HerdrPaneID != "" && !prepared.AlreadyOpen {
		rs.setPaneID(prepared.HerdrPaneID)
	}

	// 段4: worktree を新しく作ったときだけ after_create を走らせる（仕様 5.3.4）。
	if prepared.Created {
		if err := o.ws.RunHook(ctx, workspace.HookAfterCreate, prepared.Path); err != nil {
			return i18n.Errorf(i18n.KeyOrchestratorStartRunAfterCreateHookFailed, err)
		}
	}

	// 段5: Claude Code の設定ファイルを worktree の外に作る（再 dispatch でも作り直す）。
	settingsPath, err := o.writeSettingsFile(issue, prepared.Path)
	if err != nil {
		return err
	}
	rs.setSettingsPath(settingsPath)

	// 段5b: どのセッションで起動するかを決める（設計 3-3b）。
	//
	// **既存の worktree を再利用していて、身元ファイルにセッション UUID があるなら、
	// そのセッションへ `--resume` で復帰する。**前回の会話が残るので、エージェントは
	// 「前回どこまでやったか」を自分で分かったうえで続きに入れる。
	// **新規の着手は新しく採番する。**一度使った UUID を `--session-id` に渡すと
	// `Session ID ... is already in use.` で起動に失敗する（設計 3-3）。
	//
	// **`--resume` は session_id を変えない**（実測: 2026-08-26。復帰の前後で hook が
	// 名乗る `session_id` と `transcript_path` が一致した）。**だから復帰した run も、
	// この UUID のままで hook を引ける。**
	resumeUUID := ""
	if prepared.ExistingIdentity != nil {
		resumeUUID = prepared.ExistingIdentity.SessionUUID
	}
	// **会話の記録が無い UUID へ `--resume` を投げない**（設計 3-3c）。
	//
	// **着手が段6 より先で落ちると、身元ファイルには会話が1度も作られていない UUID が残る。**
	// 段6 で UUID を書いたあと、段7（before_run）・段8（pane を引く・pane の rename）・
	// 段9（`agent.start`）のどこで落ちても同じ状態になる。`restartWithNewSession` が
	// 採り直した UUID を書いたあとで立て直しの `agent.start` も失敗した場合も、その1つである。
	// **そのまま復帰しにいくと、`confirmStartupWithRestart` が `herdr.startup_timeout_ms` を
	// 使い切るまで `agent.start` をやり直し続ける**（利用者の実測で18回・約60秒）。
	//
	// **最後は自力で新しいセッションへ倒れるので壊れはしないが、空回りしている間、
	// その枠は他の issue に使えない。**
	//
	// **ここでは書かない。**下の3通りと合わせて1行だけ書く（設計 3-3c の「ログは4通り」）。
	// **2行出すと、運用者が「新しいセッションを立てて着手します」を数えて新規の着手を
	// 数えるときに、この経路を二重に数える。**
	skippedResume := ""
	if resumeUUID != "" && !o.mayResumeSession(resumeUUID) {
		skippedResume = resumeUUID
		resumeUUID = ""
	}
	sessionUUID := resumeUUID
	if resumeUUID == "" {
		sessionUUID, err = o.newSessionUUID()
		if err != nil {
			return err
		}
	}
	rs.setSessionUUID(sessionUUID)
	o.bindSession(rs, sessionUUID)
	// **「走っている証拠」を数え始める時刻は、ここで控える**（設計 3-80）。
	// **`agent.start` の直前ではない。**段6〜段9（身元ファイル・`before_run`・`pane.list`・
	// `pane.rename`）は数秒かかることがあり、**その間に届いた hook を捨てると、
	// 生きている Claude Code の証拠を自分で消すことになる。**
	// **この時刻より前の hook は数えない。**`bindSession` より前に届いたものは、
	// 前の run が残したものでありうる（`--resume` はセッション UUID を変えない。設計 3-3b）。
	busySince := o.now()
	// **worker の世代を1つ進め、次の turn で1回目の本文（5-3）を送るようにする。**
	// **復帰した場合もそうする**（設計 3-3b）。継続の指示（5-4）には
	// 「issue を読むこと」「紐づく PR も読むこと」が入っていないので、それだけを送ると
	// **`In Review` から差し戻された issue で、新しく付いたレビューを読まないまま進む。**
	//
	// **復帰した場合はトークンの集計の基準を作り直さない。**transcript のファイルが
	// 同じままなので、作り直すと同じファイルを2回数える（設計 3-15）。
	rs.beginAttempt(resumeUUID != "")
	switch {
	case resumeUUID != "":
		o.logger.Info("前回のセッションに復帰して再着手します（会話履歴を引き継ぎます）",
			"identifier", issue.Identifier, "session_uuid", resumeUUID, "worktree", prepared.Path)
	case skippedResume != "":
		// **下の「新しいセッションを立てて着手します」と混ぜない**（設計 3-3c の「ログは4通り」）。
		// **身元ファイルに UUID が入っていた再着手であって、新規の着手ではない。**
		//
		// **`記録の置き場所` を落とさない。**この検査が黙って無効になる筋道
		// （Claude Code が置き場所の形を変えた・利用者が別の場所へ向けている）に気づけるのは、
		// **この行が出ることと、そこに探した場所が載っていることの2つだけである。**
		// **`session_uuid` の項目名を、他の3通りと揃える。**揃えないと、
		// **その項目で絞り込んでいる運用者から、この経路だけが見えなくなる。**
		// **身元ファイルの値をそのままログへ出さない。**この分岐へ来る理由の1つが
		// 「UUID がパスに使えない形である」で、**そこはエージェントが書いた値である**
		// （設計 3-2 / 3-23）。長さに上限が無いので、切ってから出す。
		o.logger.Info("身元ファイルのセッションへ復帰しないで、新しいセッションで始めます",
			"identifier", issue.Identifier, "session_uuid", sessionUUID,
			"復帰しなかったセッション", truncateForLog(skippedResume),
			"記録の置き場所", o.transcriptRoot, "worktree", prepared.Path)
	default:
		o.logger.Info("新しいセッションを立てて着手します（会話履歴はありません）",
			"identifier", issue.Identifier, "session_uuid", sessionUUID, "worktree", prepared.Path)
	}

	// 段6: worktree の中に身元ファイルを書く。ここまで来れば、落ちても身元が分かる。
	identity := workspace.Identity{
		IssueURL:         issueURL(issue),
		IssueIdentifier:  issue.Identifier,
		ProjectItemID:    issue.ID,
		Branch:           prepared.Branch.String(),
		Base:             prepared.Base.String(),
		HerdrWorkspaceID: prepared.HerdrWorkspaceID,
		// **continuo が開かせたリポジトリの親 workspace を控える**（issue #19）。
		// ここに書かないと、片付けが閉じる相手を知らないまま終わる。
		HerdrRepoWorkspaceID: prepared.HerdrRepoWorkspaceID,
		SocketPath:           o.socketPath,
		SettingsPath:         settingsPath,
		SessionUUID:          sessionUUID,
		CreatedAt:            o.now(),
	}
	identity = workspace.MergeForReuse(identity, prepared.ExistingIdentity)
	if err := o.ws.WriteIdentity(ctx, prepared.Path, identity); err != nil {
		return i18n.Errorf(i18n.KeyOrchestratorStartRunIdentityWriteFailed, err)
	}
	if reuse {
		// 再 dispatch のときも引き継いだ回数を数える（設計 3-18）。
		if _, err := o.ws.IncrementTakeover(ctx, prepared.Path); err != nil {
			o.logger.Warn("引き継いだ回数を増やせませんでした", "identifier", issue.Identifier, "error", err)
		}
	}

	// 段7: before_run（失敗したら致命）。
	if err := o.ws.RunHook(ctx, workspace.HookBeforeRun, prepared.Path); err != nil {
		return i18n.Errorf(i18n.KeyOrchestratorStartRunBeforeRunHookFailed, err)
	}

	// 段8: worktree.open が開いた workspace の pane を pane.list で引く。
	// **pane を新しく作らない**（pane.split も tab.create も呼ばない。設計 4-5）。
	paneID, err := o.resolvePane(ctx, prepared)
	if err != nil {
		return err
	}
	rs.setPaneID(paneID)
	// **label は `owner/repo/issues/N` の形である**（設計 3-3）。
	// 組み立ては herdr.IssueLabel に寄せてある（workspace 側と形がずれないため）。
	if _, err := o.herdr.PaneRename(ctx, herdr.PaneRenameParams{
		PaneID: paneID,
		Label:  herdr.IssueLabel(issue.Owner, issue.Repo, issue.Number),
	}); err != nil {
		return i18n.Errorf(i18n.KeyOrchestratorStartRunPaneRenameFailed, err)
	}

	// 段9: その pane で Claude Code を起動する。
	// **環境変数は設定ファイルの env に書く。**pane にも agent.start にも渡さない（設計 3-12）。
	agentName, err := o.resolveAgentName(ctx, issue.Repo, issue.Number)
	if err != nil {
		return err
	}
	// **起動の前に毎回、plugin とシステムプロンプトを用意する**（issue #288）。
	// 着手・再着手・direct chat の用意のどれもここを通る。**用意できなければ起動しない。**
	// `--append-system-prompt-file` に無いファイルを渡すと、Claude Code は起動に失敗する。
	if err := o.prepareClaudeLaunch(issue); err != nil {
		return err
	}
	startErr := o.launchClaude(ctx, rs, prepared.Path, herdr.AgentStartParams{
		Name:   agentName,
		Kind:   o.cfg.Claude.Kind,
		PaneID: paneID,
		Args:   o.claudeStartArgs(issue.Identifier, settingsPath, sessionUUID, resumeUUID),
	}, busySince)
	// **pane へ `CLAUDE_CONFIG_DIR` を渡せなかったときも、ここへ入れない**（issue #369。isPaneEnvFailed）。
	// `agent.start` を叩いておらず、復帰の失敗ではない。そのまま着手を失敗にする。
	if startErr != nil && !errors.Is(startErr, ErrStartupBusy) && !isPaneEnvFailed(startErr) && resumeUUID != "" {
		// **`ErrStartupBusy` はここへ入れてはならない**（設計 3-80）。
		// **復帰そのものは成功していて、Claude Code はもう作業を始めている。**
		// ここへ入れると `restartWithNewSession` が hook の宛先を新しい UUID へ張り替え、
		// **動いている本人の hook が「知らない session_id」として捨てられる。**
		// **実際にそれで殺した**（2026-09-05 に2件）。
		//
		// **復帰に失敗した。新しいセッションで始め直す**（設計 3-3b）。
		//
		// **身元ファイルの UUID のセッションは消えていることがある。**
		// `~/.claude/projects/` の中身は利用者が消せるためである。実測（2026-08-26）:
		//
		//	claude --resume <無い UUID>
		//	→ 終了コード 1、標準エラーに `No conversation found with session ID: <UUID>`
		//	→ herdr 経由だと agent.start が `timeout: timed out waiting for agent startup` を返し、
		//	  pane はシェルのプロンプトへ戻る（同じ pane で、そのまま起動し直せる）
		//
		// **ここで諦めてはならない。**利用者が履歴を消しただけで issue が
		// `failure_state` へ落ちることになる。
		if newErr := o.restartWithNewSession(ctx, rs, prepared.Path, settingsPath, issue, resumeUUID, startErr); newErr != nil {
			return newErr
		}
		startErr = o.launchClaude(ctx, rs, prepared.Path, herdr.AgentStartParams{
			Name:   agentName,
			Kind:   o.cfg.Claude.Kind,
			PaneID: paneID,
			// **plugin とシステムプロンプトは、上で用意したものをそのまま使う**（同じ起動の続きである）。
			Args: o.claudeStartArgs(issue.Identifier, settingsPath, rs.sessionUUID(), ""),
		}, o.now())
	}
	if errors.Is(startErr, ErrStartupBusy) {
		// **herdr は登録していないが、Claude Code は走っている**（設計 3-80）。
		//
		// **1回目の turn を送らない。**走っている turn へ投げると turn が混ざり、
		// 投げた本文が消える（設計 3-27 と同じ構造）。そもそも herdr が登録していないので
		// `agent.prompt` は `agent_not_found` で弾かれる。
		//
		// **待つのはここではない。**着手の goroutine は、印を付けた他の issue の
		// 段2以降も順に回すので（`dispatchCandidates`）、**ここで待つと、
		// 同じ巡回で印を付けた issue が1つも着手されないまま止まる。**
		// **`awaitTurnEnd` を立てて返り、次の巡回で turn ループに待たせる**
		// （設計 3-4 の段5a2 と同じ道。turn ループは hook だけで turn の終わりを見分けられる）。
		//
		// **1回目の本文は捨てない。**`awaitFirst` の周は `beginTurn` を通らないので
		// `SendFirstPrompt` は真のまま残り、走っている turn が終わった次の周で送られる。
		if directChat {
			// **direct chat の用意では、これが正常な着地である**（設計 3-83d の用意の段2）。
			// herdr が登録していないだけで Claude Code は生きているので、人間はもう話しかけられる。
			// **turn の終わりを待つ印は立てない。**入れるか戻すかは用意の段3 が決める。
			// **`ErrStartupBusy` をそのまま返す。**戻された run へ1回目の本文を送るなら、走っている turn の
			// 終わりを待ってからにしなければならない（通常の着手のこの道と同じ）。それを決めるのは用意の段3 である。
			rs.markStartedIfZero(o.now())
			return ErrStartupBusy
		}
		o.logger.Info("Claude Code は走っているので、1回目の指示を送らずに turn の終わりを待ちます",
			"identifier", issue.Identifier)
		// **働き始めた時刻を入れる**（設計 3-80）。**この道は `beginTurn` を通らない。**
		// 入れないと、`ensureAgentComment` が「1回も turn を送っていないので書かせる材料が無い」
		// として抜け、**成果のコメントを確かめる網が黙って外れる**（設計 3-25）。
		rs.markStartedIfZero(o.now())
		rs.setAwaitTurnEnd()
		return nil
	}
	if startErr != nil {
		return startErr
	}

	if directChat {
		// **段11 は踏まない**（設計 3-83d の用意の段2）。`SendFirstPrompt` は立ったままだが、
		// 用意中のあいだは `wakeRuns` が送らない。**下ろすか送るかは用意の段3 が決める。**
		rs.markStartedIfZero(o.now())
		return nil
	}

	// 段11: 1回目の turn を送る。**巡回のループはここでブロックしない。**
	if !o.startTurnLoop(ctx, rs, false) {
		// **黙って捨ててはならない。**古い turn ループが `agent.prompt` の待ち受けから
		// 戻っていないと2本目は立てられない。印を立てて次の巡回で起こし直す（設計 3-8）。
		o.logger.Warn("前の turn ループがまだ走っているので、次の巡回で turn を送り直します",
			"identifier", issue.Identifier)
		rs.setNeedsPrompt()
	}
	return nil
}

// launchClaude は着手の段9（`agent.start`）と段10（起動の確認）を1回通す（設計 3-16）。
//
// **環境変数は設定ファイルの env に書く。**`agent.start` には渡さない（設計 3-12）。
// **ただし `claude.config_dir` を書いた continuo では、`agent.start` の前に pane のシェルへ
// `CLAUDE_CONFIG_DIR` を送る**（issue #369。設定ファイルの env は Claude Code が設定を読んだあとにしか効かず、
// アカウントを選べない）。
//
// **段10 で通らなければ `agent.start` からやり直す**（2026-08-21 に E2E で確定）。
// **herdr が pane を「使える」と判断しても、シェルのプロンプトが出ていないことがある。**
// そのとき `agent.start` はエラーを返さずに登録だけを済ませ、Claude Code は起動しない。
// **あとから `agent.prompt` を投げると `agent_not_ready` になる**ので、ここで見切る。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 起動する run。
// worktreePath: 身元ファイルへ agent 名を書き足す先。
// params: `agent.start` の引数。
// 戻り値: 起動できなかった場合のエラー。
func (o *Orchestrator) launchClaude(
	ctx context.Context, rs *runState, worktreePath string, params herdr.AgentStartParams, since time.Time,
) error {
	// **`claude.config_dir` を書いた continuo だけ、`agent.start` の直前に pane のシェルへ `CLAUDE_CONFIG_DIR` を渡す**
	// （issue #369。passClaudeConfigDir）。初回の起動と、復帰に失敗したあとの起動のやり直しの両方がここを通る。
	// **渡せなければ `agent.start` を叩かずに着手を失敗にする。**既定のアカウントで黙って動かさない。
	if err := o.passClaudeConfigDir(ctx, params.PaneID); err != nil {
		return err
	}
	// **`agent.start` そのものが失敗したときは、`ErrStartupBusy` にしない**（設計 3-80）。
	// **一度そうしたが、取り下げた。**`AgentStartWithRetry` が `agent_pane_busy` を
	// 30秒返され続けて戻ったなら、**herdr はその名前の agent を1つも登録していない。**
	// そこで `awaitTurnEnd` を立てても、走っていた turn が終わったあとの `agent.prompt` が
	// `agent_not_found` で落ち、**その場で殺すのを、1 turn ぶん遅らせるだけになる。**
	// **issue #235 の時系列が名指しした経路は、`confirmStartup` の側で塞いである**
	// （19:41:55 の時点で `ErrStartupBusy` に倒れるので、19:42:24 のやり直しへ進まない）。
	if _, err := o.herdr.AgentStartWithRetry(ctx, params, agentStartBusyBudget, agentStartRetryDelay); err != nil {
		return i18n.Errorf(i18n.KeyOrchestratorStartRunAgentStartFailed, err)
	}
	rs.setAgentName(params.Name)
	// **この pane で Claude Code が起動済みであることを控える**（設計 3-83f。判断票6周目）。
	// 打ち切りの終え方（印を残すか、自分で開いた pane を閉じて印を外すか）をこれで決める。
	rs.setStartedPane(params.PaneID)
	// **画面の版を種にする段は消えた**（issue #173。実装レビュー1周目の MEDIUM）。
	// **打ち切りの時計は run を作った時点で現在時刻が入る**（`newRunState` の `LastSeenAt`）ので、
	// ここで種を入れ直す必要が無い。**版そのものは、どの判定も読んでいなかった。**
	if err := o.ws.SetAgentName(ctx, worktreePath, params.Name.String()); err != nil {
		o.logger.Warn("身元ファイルへ agent 名を書けませんでした",
			"identifier", rs.issue().Identifier, "error", err)
	}
	return o.confirmStartupWithRestart(ctx, rs, params, since)
}

// restartWithNewSession は、復帰に失敗した run を新しいセッションで始め直せる状態にする
// （設計 3-3b）。
//
// **`agent.start` はここでは呼ばない。**呼び出し側が新しい起動フラグで `launchClaude` を
// もう一度通す。ここでやるのは次の4つである。
//
//  1. セッション UUID を採り直し、hook の索引を張り替える
//  2. トークンの集計の基準を作り直す（新しいセッションの transcript は別のファイルである）
//  3. 身元ファイルの `session_uuid` を書き直す
//     → 書き直さないと、**次の再着手も同じ死んだ UUID へ復帰しにいく**
//  4. 何が起きたかをログに残す
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
// worktreePath: 身元ファイルのある worktree の絶対パス。
// settingsPath: issue ごとの設定ファイルの絶対パス（ログに出す）。
// issue: 対象の issue。
// deadUUID: 復帰しようとして失敗したセッションの UUID。
// cause: 復帰に失敗した理由。
// 戻り値: UUID を採り直せなかった場合のエラー。
func (o *Orchestrator) restartWithNewSession(
	ctx context.Context, rs *runState, worktreePath, settingsPath string,
	issue tracker.Issue, deadUUID string, cause error,
) error {
	fresh, err := o.newSessionUUID()
	if err != nil {
		return err
	}
	rs.setSessionUUID(fresh)
	o.bindSession(rs, fresh)
	// **ここで初めて transcript のファイルが別物になる**（設計 3-15）。
	rs.foldTokensBase()
	if err := o.ws.SetSessionUUID(ctx, worktreePath, fresh); err != nil {
		o.logger.Warn("身元ファイルのセッション UUID を書き直せませんでした（次の再着手もまた復帰を試みます）",
			"identifier", issue.Identifier, "session_uuid", fresh, "error", err)
	}
	o.logger.Warn("前回のセッションへ復帰できなかったので、新しいセッションで始め直します",
		"identifier", issue.Identifier,
		"復帰しようとしたセッション", deadUUID,
		"新しいセッション", fresh,
		"設定ファイル", settingsPath,
		"error", cause)
	return nil
}

// resolvePane は worktree.open が作った workspace の中の pane を引く（着手の段8。設計 3-16）。
//
// **返る pane が1つでなければ、その issue を失敗として扱う**（人間が触った workspace かもしれない）。
//
// ctx: 呼び出しに適用するコンテキスト。
// prepared: worktree を用意した結果。
// 戻り値の1つ目: 使う pane の ID。
// 戻り値の2つ目: pane.list に失敗した場合、または pane が1つでない場合のエラー。
func (o *Orchestrator) resolvePane(ctx context.Context, prepared *workspace.PrepareResult) (string, error) {
	if prepared.HerdrWorkspaceID == "" {
		return "", i18n.Errorf(i18n.KeyOrchestratorResolvePaneWorkspaceIDEmpty)
	}
	list, err := o.herdr.PaneList(ctx, herdr.PaneListParams{WorkspaceID: prepared.HerdrWorkspaceID})
	if err != nil {
		return "", i18n.Errorf(i18n.KeyOrchestratorResolvePanePaneListFailed, err)
	}
	if len(list.Panes) != 1 {
		return "", i18n.Errorf(
			i18n.KeyOrchestratorResolvePanePaneCountUnexpected,
			prepared.HerdrWorkspaceID, len(list.Panes))
	}
	return list.Panes[0].PaneID, nil
}

// confirmStartup は agent_status が idle か done になっていることを確かめる
// （着手の段10。設計 3-16 / 3-80）。
//
//	idle / done  … 合格。**done も合格である**（continuo は tab をフォーカスしないため
//	               実運用ではほぼ常に done 側になる）
//	blocked      … 確認の画面が出ている。**このまま turn を送ると本文が画面に食われて消える**ので、
//	               agent.send_keys で ["esc"] を送ってから失敗として扱う（設計 3-11）
//	working      … herdr.startup_timeout_ms まで待つ。超えたら起動失敗
//	unknown      … **`agent.start` が返った直後は必ずこれである**（socket API は起動完了を
//	               待たない。2026-08-21 に実測）。`working` と同じく herdr.startup_timeout_ms
//	               まで待ち、超えたら ErrStartupRetryable を包んで返す（設計 3-16 の段10）
//
// **`agent_not_found` の間も、hook が届いていれば諦める時計を進めない**（設計 3-80）。
// 詳しくは `startupBusyByHook` を見よ。
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 起動した run。
// since: この確認を始めた時刻。**これより後に届いた hook だけを「生きている証拠」に使う**
// （設計 3-80）。前の run が残した `LastHookAt` を証拠にしないためである。
// 戻り値: 合格なら nil。それ以外はエラー。
func (o *Orchestrator) confirmStartup(ctx context.Context, rs *runState, since time.Time) error {
	deadline := o.now().Add(time.Duration(o.cfg.Herdr.StartupTimeoutMs) * time.Millisecond)
	for {
		got, err := o.herdr.AgentGet(ctx, herdr.AgentGetParams{Target: rs.agentName()})
		switch {
		case err != nil && herdr.IsCode(err, herdr.ErrCodeAgentNotFound):
			// **`agent_not_found` は、herdr がその名前の agent を登録していないことしか
			// 意味しない**（設計 3-80）。**「Claude Code が起動していない」とは限らない。**
			// herdr が登録するのは入力待ちの画面を見分けたときなので、**復帰した
			// Claude Code が起動直後から作業を始めると、その画面が一度も出ずに登録されない。**
			//
			// **作業中にしか出ない hook が届いているなら、Claude Code は生きていて、
			// しかも turn を走らせている。**そのときは `ErrStartupBusy` で戻る。
			// **待たない。**ここで待つと、着手の goroutine が返らなくなり、
			// **同じ巡回で印を付けた他の issue が1つも着手されないまま止まる**
			// （`dispatchCandidates` は印を付けた run を1本の goroutine で順に処理する）。
			// **待つのは turn ループの仕事である**（設計 3-80 の「待ちは turn ループへ渡す」）。
			//
			// **hook が来ていないときの振る舞いは変えない。**期限を待たずにその場で戻り、
			// `confirmStartupWithRestart` が `agent.start` をやり直す（設計 3-16 の段10）。
			// **そこが「pane のシェルが準備できていなかった」からの唯一の復帰の道である。**
			if hookAt, busy := o.startupBusyByHook(rs, since); busy {
				// **細かいところはログへ出す。**戻り値は番兵1つにして、
				// 呼び出し側が `errors.Is` で見分けられる形を保つ。
				o.logger.Info("herdr は agent を登録していませんが、作業中の hook が届いています（Claude Code は走っています）",
					"identifier", rs.issue().Identifier, "agent", rs.agentName(),
					"最後に作業中の hook を受けた時刻", hookAt)
				return ErrStartupBusy
			}
			return fmt.Errorf("%w: %s", ErrStartupRetryable, i18n.T(
				i18n.KeyOrchestratorConfirmStartupAgentGetFailed,
				rs.agentName(), rs.agentName(), err))
		case err != nil:
			return i18n.Errorf(
				i18n.KeyOrchestratorConfirmStartupAgentGetFailed,
				rs.agentName(), rs.agentName(), err)
		default:
			switch got.Agent.AgentStatus {
			case herdr.AgentStatusIdle, herdr.AgentStatusDone:
				// **`interactive_ready` が偽なら、まだ入力を受け付けられない。**
				//
				// herdr 自身が `agent start` の説明でこう書いている（原文）:
				// "Success means the expected agent was detected in the same terminal and
				// is ready for input."（訳: 成功とは、同じ端末で目当ての agent が検知され、
				// **入力を受け付けられる状態になったことである**）。
				// **状態だけを見て進むと、`agent.prompt` が `agent_not_ready` で弾かれる**
				// （2026-08-21 に E2E で観測。設計 6-2）。
				if !got.Agent.InteractiveReady {
					if o.now().After(deadline) {
						return fmt.Errorf("%w: %s", ErrStartupRetryable, i18n.T(
							i18n.KeyOrchestratorConfirmStartupNotInteractive,
							rs.agentName(), got.Agent.AgentStatus))
					}
					break
				}
				return nil
			case herdr.AgentStatusBlocked:
				// **esc を送る前に画面を1回読む**（設計 3-11。issue #347）。読むだけで入力は送らない。
				// **読み直しはしない。**起動の確認は `blocked` を見た直後なので、待ちを挟んでいない。
				// 読んだ画面は誤りに持たせて返し、載せられる出口（着手の引き渡し・コメントを書かせるための復元）が
				// `errors.As` で取り出す。**`Error()` はもとの文のまま**なので、取り出さない出口の文は変わらない。
				screen := o.readBlockedScreen(ctx, rs, false)
				o.sendEscape(ctx, rs)
				// **起動直後の文言は、issue のコメントに書く許可の文を持たない**（設計 3-11。issue #259）。
				// この文言は、公開かどうかを見ずに issue のコメントとして投稿される。
				// 案内するのは、よくある原因（フォルダの信頼登録）の直し方だけにする。
				// 画面からツールの権限の確認だと分かったときの直し方は、画面の部分（`blockedScreenSection`）が足す。
				return &blockedStartupError{
					screen: screen,
					err: i18n.Errorf(
						i18n.KeyOrchestratorConfirmStartupBlocked,
						rs.agentName()),
				}
			case herdr.AgentStatusWorking:
				if o.now().After(deadline) {
					return i18n.Errorf(
						i18n.KeyOrchestratorConfirmStartupWorkingTimeout,
						o.cfg.Herdr.StartupTimeoutMs, rs.agentName(), o.cfg.Herdr.StartupTimeoutMs)
				}
			default:
				// **`unknown` は「まだ見分けられていない」であって「壊れている」ではない。**
				//
				// **herdr の socket API の `agent.start` は、起動が終わるのを待たずに返る**
				// （`herdr agent start` の CLI にある `--timeout`（既定30秒。原文:
				// "Wait for interactive readiness"）は socket 経由では効かない。2026-08-21 に実測）。
				// **返った直後は必ず `unknown` である。**Claude Code はそのあと数秒かけて立ち上がり、
				// `idle` になる。**ここで即座に諦めると、正常な起動を毎回「失敗」と呼ぶことになる。**
				//
				// したがって `working` と同じ扱いにし、`herdr.startup_timeout_ms` まで待つ。
				if o.now().After(deadline) {
					return fmt.Errorf("%w: %s", ErrStartupRetryable, i18n.T(
						i18n.KeyOrchestratorConfirmStartupUnknownStatus,
						rs.agentName(), got.Agent.AgentStatus))
				}
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(agentStatusPollInterval):
		}
	}
}

// startupBusyByHook は「起動の確認をしている間に、その run から**作業中にしか出ない**
// hook が届いたか」を返す（設計 3-80）。
//
// **届いたことは、Claude Code が生きていて turn を走らせている証拠である。**hook を
// 起こすのは Claude Code 自身であり、continuo は `session_id` でしか run を引けないが
// （設計 3-2）、その対応は着手の段5b の `bindSession` で**段9（`agent.start`）より前に**
// 作ってある。**だから段9 のあとに届いた hook は、必ずこの run のものである。**
//
// **`SessionStart` は数えない**（`runState.LastBusyHookAt` が最初から外している）。
// **あれは起動しただけで出るので、「turn が走っている」の証拠にならない。**
// 数えると、**起動して入力待ちのまま止まった Claude Code まで「走っている」と読み、
// 来ない `Stop` を `claude.turn_timeout_ms`（既定1時間）待つことになる。**
// **`agent.start` のやり直しも、そのあいだ1回も起きない。**
//
// **`since` より後のものだけを数える。**復帰の道は前回のセッション UUID をそのまま使うので
// （設計 3-3b。`--resume` は `session_id` を変えない）、**切らないと前の run が残した
// 時刻を今回の起動の証拠として読んでしまう。**
//
// **入れるのは受け取った時刻であって、hook が生まれた時刻ではない。**逃がし先から
// 読み戻した古い hook でも進む（`hookserver.Server.ReplayPending`）。**読み戻しは起動時の
// 復元で走るので着手より前だが、「`since` より後に生まれた」ことまでは保証しない。**
//
// rs: 対象の run。
// since: 起動の確認を始めた時刻。
// 戻り値の1つ目: 最後に作業中の hook を受けた時刻。
// 戻り値の2つ目: `since` より後に受けていれば true。
func (o *Orchestrator) startupBusyByHook(rs *runState, since time.Time) (time.Time, bool) {
	at := rs.lastBusyHookAt()
	return at, at.After(since)
}

// sendEscape は権限の確認で止まった agent に `["esc"]` を送る（設計 3-11）。
//
// **これは安全に関わる。**`blocked` のまま次のプロンプトを投げると、保留中の権限要求が
// 承認されて実行される（3/3 で再現）。**投げた本文のほうは消える。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 対象の run。
func (o *Orchestrator) sendEscape(ctx context.Context, rs *runState) {
	// **直接フィールドを読まない。**再 dispatch の `setAgentName` と、古い turn ループの
	// この呼び出しが同時に走りうる（設計 3-25 の「すべてのフィールドを排他で守る」）。
	if rs.agentName() == "" {
		return
	}
	if err := o.herdr.AgentSendKeys(ctx, herdr.AgentSendKeysParams{
		Target: rs.agentName(),
		Keys:   []string{"esc"},
	}); err != nil {
		o.logger.Warn("blocked の agent へ esc を送れませんでした（保留中の権限要求が残ります）",
			"identifier", rs.issue().Identifier, "error", err)
		return
	}
	o.logger.Info("blocked の agent へ esc を送りました", "identifier", rs.issue().Identifier)
}

// toIssueRef は tracker.Issue を workspace.IssueRef へ写す。
//
// **workspace はトラッカーを知らない**ので、必要な項目だけを写した値で渡す。
//
// issue: 元の issue。
// 戻り値: worktree の用意に要る情報。
func toIssueRef(issue tracker.Issue) workspace.IssueRef {
	linkedBranch := ""
	if issue.BranchName != nil {
		linkedBranch = *issue.BranchName
	}
	return workspace.IssueRef{
		URL:           issueURL(issue),
		Identifier:    issue.Identifier,
		ProjectItemID: issue.ID,
		Owner:         issue.Owner,
		Repo:          issue.Repo,
		Number:        issue.Number,
		LinkedBranch:  linkedBranch,
		NativeRef:     issue.NativeRef,
	}
}

// issueURL は issue の URL を返す。draft issue は URL を持たないので空文字になる。
//
// issue: 対象の issue。
// 戻り値: issue の URL。
func issueURL(issue tracker.Issue) string {
	if issue.URL == nil {
		return ""
	}
	return *issue.URL
}

// issueNodeID は下敷きの GitHub issue のノード ID を返す（コメントの投稿先）。
//
// **draft issue はノード ID を持たない**ので空文字になる（設計 3-6）。
//
// issue: 対象の issue。
// 戻り値: ノード ID。取れなければ空文字。
func issueNodeID(issue tracker.Issue) string {
	if issue.NativeRef == nil {
		return ""
	}
	v, ok := issue.NativeRef["issue_node_id"].(string)
	if !ok {
		return ""
	}
	return v
}

// confirmStartupWithRestart は段10 を通し、通らなければ `agent.start` からやり直す。
//
// **なぜやり直すのか。**`worktree.open` が作った pane は、シェルの起動（プロファイルの
// 読み込みなど）が終わるまで、コマンドを受け取れない。**herdr はそれを `agent_pane_busy` で
// 教えてくれることもあれば、教えずに `agent.start` を受け付けてしまうこともある**
// （2026-08-21 に E2E で観測）。後者では Claude Code が1文字も起動せず、
// `agent.get` も `agent.prompt` も `agent_not_found` を返す。
//
// **1回の `agent.start` に賭けない。**`herdr.startup_timeout_ms` の中で、
// 「起動して確かめる」を繰り返す。
//
// **ただし hook が届いていたら、やり直さない**（設計 3-80）。**pane は Claude Code が
// 埋めているので、`agent.start` は `agent_pane_busy` を返し続ける。**そちらは
// 「pane がまだシェルのプロンプトに来ていない」という意味なので（設計 2-1）、
// **シェルではない別のものが居るこの場面では、`agentStartBusyBudget`（30秒）を
// 使い切るだけである。**
//
// ctx: 呼び出しに適用するコンテキスト。
// rs: 起動した run。
// params: やり直すときに使う `agent.start` の引数（初回と同じものを渡すこと）。
// 戻り値: 合格なら nil。期限まで通らなければ ErrStartupRetryable を包んだエラー。
func (o *Orchestrator) confirmStartupWithRestart(
	ctx context.Context, rs *runState, params herdr.AgentStartParams, since time.Time,
) error {
	deadline := o.now().Add(time.Duration(o.cfg.Herdr.StartupTimeoutMs) * time.Millisecond)
	var lastErr error
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			o.logger.Info("Claude Code が起動していないので agent.start をやり直します",
				"identifier", rs.issue().Identifier, "回数", attempt, "前回の理由", summaryLine(lastErr.Error()))
			if _, err := o.herdr.AgentStartWithRetry(ctx, params, agentStartBusyBudget, agentStartRetryDelay); err != nil {
				// **やり直しの失敗で run を捨てない。**期限まではもう一度試す。
				// （既に登録されている場合も、ここへ来て次の確認で拾える。）
				o.logger.Warn("agent.start のやり直しに失敗しました",
					"identifier", rs.issue().Identifier, "error", err)
			}
		}

		// **`since` は最初の1回だけ控えたものを使い回す**（設計 3-80）。
		// **やり直しのたびに取り直すと、hook が届いた直後に取り直した回で証拠が消える。**
		// 見たいのは「この起動の確認を始めてから、作業中の hook が来たか」である。
		err := o.confirmStartup(ctx, rs, since)
		if err == nil {
			return nil
		}
		lastErr = err
		// **`blocked` は待っても直らない**（人間が確認の画面に答えるまで進まない）。
		// `confirmStartup` が esc を送り終えているので、そのまま返す。
		if !errors.Is(err, ErrStartupRetryable) {
			return err
		}
		if !o.now().Before(deadline) {
			return err
		}

		timer := time.NewTimer(agentStatusPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// releaseStrayHold は、着手を取りやめた issue の担当continuo が別の continuo に替わっていて、
// **この着手の関門が書いた hold** がいちばん新しい生きた hold のままなら、released を書いて終わらせる
// （設計 3-77b）。
//
// **関門は着手の前に hold を書くことがある**（NeedHold）。そのあと読み直しで担当が外れていたと分かって
// 取りやめると、hold だけが残る。**残すと、新しい担当の continuo は「前の担当の生きた hold」を見て、
// idle_timeout のあいだ待たされる。**欄の値はもう自分ではないので触らない。
//
// **取り下げるのは、今回書いた hold だけである**（issue #369 実装レビュー3周目）。以前から生きている
// 自分の hold（worktree があり作業していた issue）を「作業していません」で取り下げると、事実と違ううえ、
// 控えが handOverWorktree の released（branch・hash・push していない変更）を止める。そちらは次の巡回の
// run の無い worktree の道が書く。今回書いていなければ（heldHere がゼロ値）何もしない。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 取りやめた issue。
// heldHere: この着手の関門が書いた hold（書いていなければゼロ値）。
// 戻り値: hold_withdrawn の released を書いたか、書き直し待ちに控えたなら true。
func (o *Orchestrator) releaseStrayHold(ctx context.Context, issue tracker.Issue, heldHere handoff.Hold) bool {
	nodeID := issueNodeID(issue)
	if nodeID == "" || heldHere.OwnerID == "" || heldHere.At.IsZero() {
		return false
	}
	// **新しい担当が別の continuo のときだけ終わらせる。**空のときは、別の continuo が古い一覧で選択肢を書いて
	// 自分の選択肢が一瞬消えただけのことがある（3-77b）。そこで hold を終わらせると、次の巡回で
	// 値を書き戻したときに担当が途切れる。
	value, ok := o.assigneeValueOf(ctx, issue.ID)
	if !ok {
		return false
	}
	if set, owner := valueOwner(value); !set || owner == "" || owner == o.selfID() {
		return false
	}
	hold, ok := o.holdStateOf(ctx, issue)
	if !ok || !hold.OwnedLiveBy(o.selfID()) || !hold.Hold.At.Equal(heldHere.At) {
		// **いちばん新しい生きた hold が今回書いたものでなければ触らない。**
		return false
	}
	branch := o.branchNameFor(issue)
	if err := o.postReleased(ctx, nodeID, o.selfID(), branch, handoff.ReleaseReasonHoldWithdrawn); err != nil {
		// **書き直し待ちに控える**（releaseOwnValue と同じ）。控えのあいだは着手せず、巡回ごとに書き直す。
		o.logger.Warn("着手を取りやめた issue に残った自分の hold を終わらせる released を書けませんでした"+
			"（巡回ごとに書き直します。書けるまで、新しい担当は idle_timeout のあいだ待たされます）",
			"identifier", issue.Identifier, "error", err)
		o.notePendingReleased(issue, nodeID, branch, handoff.ReleaseReasonHoldWithdrawn)
		return true
	}
	// **書いたことを控える**（releaseOwnValue と同じ。issue #369 実装レビュー2周目）。
	o.noteReleasedWritten(issue.ID, hold.HoldURL, releasedKindReleased)
	return true
}
