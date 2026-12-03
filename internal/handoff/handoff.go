// Package handoff は、同じカンバンを複数の continuo が見張るときに
// 「どの continuo が1件を処理するか」を決める判定を持つ（docs/plans/continuo_design.md 3-77 / 3-77a / 3-77b / 3-77c）。
//
// **参加者を見分ける値は、continuo ごとの ULID（`owner_id`）である**（issue #369）。
// 同じ GitHub アカウントのまま、Claude アカウントごとに continuo を動かすので、
// ログイン名では見分けられない。
//
// **決めるのは3つだけである。**
//
//	余裕値と判定スコア … 枠の使用率から作る。入札してよいかもここで決まる
//	勝者              … 届いた入札のうち判定スコアがいちばん大きいもの。同点なら最初に投稿したもの
//	担当の判定        … 担当continuo の欄の値と、生きた hold（期限の時計を含む）から決める
//
// **外部へは1バイトも書かない。**GitHub を叩くのは呼び出し側（internal/orchestrator）である。
// ここに置くのは「読んだものから答えを出す」部分だけなので、テストから直接呼べる。
//
// **担当は担当continuo の欄で持ち、期限は hold のコメントで持つ**（issue #369）。
// issue の担当者（assignee）は人間の担当者を表し、読みも書きもしない。
package handoff

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/ratelimit"
)

// 枠の種別である（設計 3-77）。
//
// **値の出どころは usage API（Claude の usage API）と Claude Code のステータスラインである**
// （issue #284）。orchestrator の保管値が、usage API の `kind` をそのまま、ステータスラインの
// `rate_limits.five_hour` を session、`rate_limits.seven_day` を weekly_all として写す。
const (
	// LimitKindSession は5時間の枠である。
	LimitKindSession = "session"
	// LimitKindWeeklyAll は1週間全体の枠である。
	LimitKindWeeklyAll = "weekly_all"
	// LimitKindWeeklyScoped は1週間のモデル別の枠である。
	//
	// **usage API だけが運ぶ**（ステータスラインは載せない。issue #284）。`rate_limit.source` が
	// `oauth_usage_api` で usage API が読めたときだけ保管値に入る。
	// **現れるのは最初からである。**「一定量を使うまで現れない」ではない（issue #199）。
	// **使っていなければ `percent: 0` で返り、`resets_at` は `null` である**
	// （2026-08-29 の実測。設計 3-15 のサンプルも同じ形である）。
	// **だから「現れたら判定に入れる」という書き方をしてはならない。**その判定は永久に発火しない。
	// 最大を採れば、使っていない枠は自動的に判定へ効かない。
	LimitKindWeeklyScoped = "weekly_scoped"
)

// fullPercent は「使い切り」を表す使用率である。余裕値はここから引いて作る。
const fullPercent = 100

// ThresholdPercent は「これに達すると余裕値が0以下になる」使用率を返す（設計 3-77j。issue #173）。
//
// **人間へ見せる1行を作るためだけにある。**判定そのものは `Short` が行う。
//
// **この関数が要るのは、100 という数を2つの package が別々に持たないためである。**
// **`Short` は `fullPercent - l.Percent - margin <= 0` で判定する。**
// **同じ 100 を呼ぶ側でもう一度書くと、この定数を変えたときに、
// ログが「90% に達したら止まります」と言い続けたまま、実際の門は別の値で効く。**
//
// margin: その枠のマージン（%）。
// 戻り値: これに達すると入札が止まる使用率（%）。
func ThresholdPercent(margin int) int {
	return fullPercent - margin
}

// Bid は1つの continuo が書いた入札である（設計 3-77a のコメントの形）。
//
// **JSON のキーは issue のコメントに書く形そのものである。**別の continuo とエージェントのスクリプト
// （plugins の check-assignee.sh）が読むので、キー名を変えると読めなくなる。
//
// **誰の入札かは `owner_id`（continuo の ULID）で見分ける**（issue #369）。
// 同じ GitHub アカウントで複数の continuo を動かすので、投稿者のログイン名では見分けられない。
// **本文は第三者にも書けるので、投稿者の立場（`author_association`）で絞ってから数える**
// （呼び出し側の orchestrator が、自分のログイン名以外の印を REST で確かめる）。
type Bid struct {
	// OwnerID は入札した continuo の ULID である。**入札の持ち主・同点の決着・勝者は、全部これで比べる。**
	OwnerID string `json:"owner_id"`
	// Owner は入札した continuo の表示名である（`<呼び名>_<ULID>` か ULID）。人間が読むためだけにある。
	Owner string `json:"owner"`
	// FiveHour は5時間余裕値である（`100 − 5時間の使用率 − 5時間マージン`）。
	FiveHour int `json:"five_hour"`
	// Weekly は1週間余裕値である（`100 − 1週間の使用率 − 1週間マージン`）。
	Weekly int `json:"weekly"`
	// Score は判定スコアである（`5時間余裕値 × 2 + 1週間余裕値`）。
	Score int `json:"score"`
	// At は投稿した時刻である。**その機械のタイムゾーンで書く**（`Z` に直さない。設計 3-77a）。
	At time.Time `json:"at"`

	// ===== ここから下はコメントの JSON に入らない。GitHub 側の値で埋める =====

	// Author は、この入札を書いた GitHub アカウントのログイン名である。
	//
	// **持ち主の判定には使わない**（それは `OwnerID`）。読む側が空のコメントを数えない
	// （削除済みアカウントのコメント）ためだけに残す。
	Author string `json:"-"`

	// PostedAt は、そのコメントが GitHub に作られた時刻である。
	//
	// **同点の決着はこちらで行う**（設計 3-77 の「同点なら、いちばん最初に投稿した入札」）。
	// `At` は投稿した側が自分で書いた値なので、**時計がずれている機械が
	// 過去の時刻を書けば必ず勝ててしまう。**GitHub が付けた時刻は騙れない。
	PostedAt time.Time `json:"-"`
}

// Hold は担当を取ったことを示すコメントである（設計 3-77b）。
//
// **持ち主は `owner_id` で見分ける**（issue #369）。担当は担当continuo の欄で持ち、
// hold は「いつから・どの continuo が手を付けているか」と期限の時計を持つ。
type Hold struct {
	// OwnerID は担当を取った continuo の ULID である。
	OwnerID string `json:"owner_id"`
	// Owner は担当を取った continuo の表示名である（人間が読むためだけにある）。
	Owner string `json:"owner"`
	// Branch はこの issue のために使う branch の名前である。
	Branch string `json:"branch"`
	// At は書いた時刻である。**その機械のタイムゾーンで書く。**
	At time.Time `json:"at"`
}

// Released は担当を外したことを知らせるコメントである（設計 3-77c）。
//
// **どの hold を手放したかは `from`（外された側の ULID）で照らす**（issue #369）。
// 期限切れの released を書くのは他の continuo なので、書いた側の `owner_id` では照らせない。
// 自分から手放したとき（着手の取りやめ・1週間の手放し）は、`owner_id` と `from` が同じ値になる。
//
// **引き継ぐ continuo は書かない。**外すのは入札をやり直す前であり、
// **そのとき勝つ continuo はまだ決まっていない**（外した側が負けることもある）。
type Released struct {
	// OwnerID は released を書いた continuo の ULID である。
	OwnerID string `json:"owner_id"`
	// Owner は released を書いた continuo の表示名である（人間が読むためだけにある）。
	Owner string `json:"owner"`
	// From は担当を外された continuo の ULID である。**どの hold を手放したかは、これで照らす。**
	From string `json:"from"`
	// Branch は担当を外された continuo が使っていた branch の名前である。
	Branch string `json:"branch"`
	// At は外した時刻である。**外した機械のタイムゾーンで書く。**
	At time.Time `json:"at"`
	// Reason は、自分から手放したときにその理由を入れる（issue #197）。
	//
	// **空なら「他の機械に外された」である**（設計 3-77c）。
	// **`ReleaseReasonWeeklyWaitLimit` なら「1週間の枠を待つ上限を超えて自分で手放した」である**
	// （設計 3-27）。**`ReleaseReasonWeeklyWaitLimitNoPush` と `ReleaseReasonWeeklyWaitLimitNotStarted`
	// （Claude Code も `after_run` も走らせずに手放した。issue #262）もあり、値で本文が変わる。**
	// 外された側は「この branch へ push しないでください」だが、
	// **自分から手放した側は、その直前に `workspace_hooks.after_run` を走らせている**（設定していれば。雛形の既定は `null` で、そのときは「確かめられなかった」と書く）。
	// **同じ本文を使うと、push した本人が「push しないでください」と書くことになる。**
	//
	// **`omitempty` を付ける。**外された側の `released` に空の欄を増やさないためである。
	Reason string `json:"reason,omitempty"`
	// Head は、引き継ぎで手を離したときの worktree の先端の短い hash である（issue #369。
	// 計画の「前の担当（run があるとき）」「run の無いとき」）。取れなければ空。
	Head string `json:"head,omitempty"`
	// Pushed は、引き継ぎで手を離したときに、先端が remote に載っていたかである（`PushedYes` など）。
	Pushed string `json:"pushed,omitempty"`
	// Worktree は、引き継ぎで手を離したときに worktree をどうしたかである（`WorktreeRemoved` / `WorktreeKept`）。
	Worktree string `json:"worktree,omitempty"`
	// KeptReason は、worktree を残したときの理由である（人間が読む文）。
	KeptReason string `json:"kept_reason,omitempty"`
	// IssueURL は本文の案内（`continuo abandon <issue の URL>`）に使う issue の URL である。**JSON には書かない。**
	IssueURL string `json:"-"`
	// EmptyValue は、引き継ぎで手を離したとき担当continuo の欄が空だった（別の continuo の hold が新しかった）かである。
	// **本文の1行目を選ぶためだけにある。JSON には書かない**（機械は `from` しか見ない）。
	EmptyValue bool `json:"-"`
	// NotContinuoValue は、引き継ぎで手を離したとき担当continuo の値が continuo の選択肢ではなかった
	// （人間が画面で足した選択肢・同じ名前の別の欄の値）かである（issue #369 実装レビュー3周目）。
	// **本文の1行目を選ぶためだけにある。JSON には書かない。**
	NotContinuoValue bool `json:"-"`
}

// 引き継ぎで手を離したときの `Pushed` の値（issue #369）。
const (
	// PushedYes は、worktree の先端が remote に載っていて、手元に変更が無いことを表す。
	PushedYes = "yes"
	// PushedNo は、push していない commit か、commit していない変更が残っていることを表す。
	PushedNo = "no"
	// PushedUnknown は、git が答えず確かめられなかったことを表す。
	PushedUnknown = "unknown"
	// PushedNotChecked は、direct chat で人間が操作中だったため確かめていないことを表す。
	PushedNotChecked = "not_checked"
)

// 引き継ぎで手を離したときの `Worktree` の値（issue #369）。
const (
	// WorktreeRemoved は worktree を片付けたことを表す。
	WorktreeRemoved = "removed"
	// WorktreeKept は worktree を残したことを表す。
	WorktreeKept = "kept"
)

// ownerIDLength は `owner_id` の文字数（ULID の長さ）である。
const ownerIDLength = 26

// IsOwnerID は s が印の `owner_id` として数えてよい形（26文字の数字と英大文字）かを返す。
//
// **エージェント側のスクリプト（check-assignee.sh の `^[0-9A-Z]{26}$`）と同じ形で見る。**
// 2か所で数える印がずれないようにするため、Crockford の base32 には絞らない。
//
// s: 調べる文字列。
// 戻り値: 26文字で、全部が `0-9` か `A-Z` なら true。
func IsOwnerID(s string) bool {
	if len(s) != ownerIDLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// 自分から手放したときの理由である（issue #197。設計 3-27）。
//
// **これは人間が issue のコメントを grep するための目印である。**
// **機械はこの値で振る舞いを変えない。**読むのは `FormatReleased` が本文を選ぶときだけで、
// **released を照らす読み手は `From` しか見ない。**
// [docs/FAQ.md](../../docs/FAQ.md) が、この文字列を載せた JSON を見本として出している。
const (
	// ReleaseReasonWeeklyWaitLimit は、1週間の枠を待つ上限を超えて自分で手放したことを表す。
	//
	// **`workspace_hooks.after_run` が成功したときだけ使う。**
	ReleaseReasonWeeklyWaitLimit = "weekly_wait_limit"
	// ReleaseReasonWeeklyWaitLimitNoPush は、同じ理由で手放したが
	// **`workspace_hooks.after_run` が走らなかった／失敗したことを表す。**
	//
	// **本文を分ける。**「実行済みです。remote の続きから始めてください」と断言すると、
	// **次に拾う機械が、入っていない commit の続きから始める。**
	ReleaseReasonWeeklyWaitLimitNoPush = "weekly_wait_limit_no_push"
	// ReleaseReasonWeeklyWaitLimitNotStarted は、担当が自分の issue に着手する前に、1週間の枠を待つ上限を
	// 超えていて、しかも Claude Code が動けない（使用率100%）ので、**Claude Code も
	// `workspace_hooks.after_run` も走らせずに**手放したことを表す（issue #262）。
	//
	// **`ReleaseReasonWeeklyWaitLimitNoPush` と分ける。**あちらは `after_run` を走らせて失敗した（か、
	// 設定していない）ことを表すので、同じ本文だと、issue を読む人が「走って失敗した」のか
	// 「走らせていない」のかを見分けられない。
	ReleaseReasonWeeklyWaitLimitNotStarted = "weekly_wait_limit_not_started"
	// ReleaseReasonHandedOver は、担当continuo の欄が別の continuo の選択肢になったので、
	// 前の担当が自分で手を離したことを表す（issue #369。計画の「引き継ぎ」）。
	//
	// **`Head`・`Pushed`・`Worktree` を一緒に書く。**新しい担当と人間が、push 済みかを本文から読める。
	ReleaseReasonHandedOver = "handed_over"
	// ReleaseReasonHandedOverDirectChat は、direct chat のあいだに担当continuo の欄が別の continuo の選択肢に
	// なったので、手を離す経路（設計 3-83h）で手を離したことを表す（issue #369）。
	//
	// **push したかは確かめていない**（人間が操作中だった）。`Pushed` は `PushedNotChecked` である。
	ReleaseReasonHandedOverDirectChat = "handed_over_direct_chat"
	// ReleaseReasonHoldWithdrawn は、hold を書いたあと着手する前に担当continuo の値が別の continuo へ移ったので、
	// その hold を取り下げたことを表す（issue #369。orchestrator の releaseStrayHold）。
	//
	// **欄には触っていない。**値はもう別の continuo のものである。作業もしていないので、
	// 「この branch へ push しないでください」（理由が空のとき）とは書かない。
	ReleaseReasonHoldWithdrawn = "hold_withdrawn"
)

// Margins は余裕値を作るときに引くマージンである（単位は %）。
type Margins struct {
	// FiveHour は5時間の枠から引く割合である。
	FiveHour int
	// Weekly は1週間の枠から引く割合である（`weekly_margin_percent`）。
	//
	// **1週間の枠に当てるときは、直に読まず `WeeklyFor` を通す**（issue #324）。
	// 下の表にその枠の残り日数の値があれば、そちらが効く。
	Weekly int
	// WeeklyByDaysUntilReset は、1週間の枠のリセットまでの残り日数ごとに `Weekly` を上書きする表である
	// （`weekly_margin_percent_by_days_until_reset`。issue #324）。nil なら `Weekly` だけを使う。
	WeeklyByDaysUntilReset map[int]int
	// At は残り日数を数える時刻である。**判定に使っている時刻を入れる**（`bidMargins` が入れる）。
	At time.Time
}

// SkipReason は「入札しない」と決めた理由である（設計 3-77 の表）。
type SkipReason int

const (
	// SkipNone は入札してよいことを表す。
	SkipNone SkipReason = iota
	// SkipQuotaUnreadable は枠を読めなかったことを表す。
	//
	// **読めないと使用率0（＝いちばん暇）に見え、必ず勝ってしまう。**だから黙る。
	SkipQuotaUnreadable
	// SkipNoHeadroom は5時間余裕値と1週間余裕値のどちらかが0以下であることを表す。
	//
	// **`rate_limit.pause_above_percent` を見る段は、ここから消えた**
	// （人間の決定。2026-09-06。issue #173）。**余裕値と同じことを2つの閾値で言っていて、
	// 使い分けができていなかった。**
	// **既定（マージン10）では、担当者のいない issue には余裕値が先に効くので、95%のこちらが効いていたのは、担当が自分の issue の着手だけだった（96%以上で、その巡回の着手を全部やめていた）。キーを消したので、96%以上でも担当が自分の issue は着手する。**（その後 issue #262 で、担当が自分の issue も、着手の前にレートリミットのマージンを見るようになった。設計 3-27a）
	// **キーごと消えた。**statusline取得を開くかの判定も同じ余裕値の線を使う
	// （`internal/orchestrator/statuslinefetch.go` の `statuslineFetchPointless`）。
	// **別の閾値をもう1本置いてはならない。**置くと、入札が黙る使用率と
	// statusline取得をやめる使用率がずれる。
	SkipNoHeadroom
)

// String は理由を人間が読める1語で返す（ログに出す）。
//
// 戻り値: 理由を表す語。
func (r SkipReason) String() string {
	switch r {
	case SkipNone:
		return "入札してよい"
	case SkipQuotaUnreadable:
		return "枠を読めない"
	case SkipNoHeadroom:
		return "余裕値が0以下"
	default:
		return "不明"
	}
}

// Short は「その枠に余裕が無いか」を判定する関数を作る（設計 3-27 / 3-77。issue #173 / #197）。
//
// **「人間のための取り置きへ食い込むか」を問う線である。**次の2箇所で使う。
//
//	入札するかどうか              … Evaluate（余裕値が0以下なら入札しない）
//	1週間の枠を待つ上限を超えたか … Orchestrator.weeklyWaitExceededWith
//
// **枠待ちの印には使わない。**あちらは `Full`（使用率100）である。
// **問いが違う。**印は「Claude Code が本当に応答できないか」を問うもので、
// **使用率90%では普通に応答する。**そこで打ち切りの時計を止めると、
// **本当に固まった run が、5時間の枠が90%を割るまで殺されない。**
// **既定では最大で6時間、スロットと pane を握り続ける**（2026-09-06 の6段の段4）。
//
//	その枠の余裕値 = 100 − その枠の使用率 − その種別のマージン
//	余裕が無い枠   = 余裕値 <= 0
//
// **マージンは種別ごとに引く。**5時間の枠には `five_hour_margin_percent`、
// 1週間の枠（`weekly_all` と `weekly_scoped`）には `weekly_margin_percent` を引く
// （残り日数ごとの表に、その枠のリセットまでの日の値があればそちら。`Margins.WeeklyFor`。issue #324）。
//
// **知らない種別は数えない。**`Evaluate` は `SessionPercent` と `WeeklyPercent` から
// 余裕値を作るので、**その2つが見ない種別をここで数えると、線がまた2本に割れる。**
// usage API が種別を増やしたとき、**この関数だけが真を返して理由のログと手放しが動き、
// 入札の側は素通しで新しい issue を取り続ける**という食い違いが起きる。
// **種別を増やすときは、`SessionPercent` か `WeeklyPercent` のどちらかへ足すこと。**
//
// margins: 引くマージン（%）。
// 戻り値: その枠に余裕が無ければ true を返す関数。**`Snapshot` の選別に渡す。**
func Short(margins Margins) func(l ratelimit.Limit) bool {
	return func(l ratelimit.Limit) bool {
		switch {
		case IsWeeklyKind(l.Kind):
			return fullPercent-l.Percent-margins.WeeklyFor(l) <= 0
		case matchesKind(l.Kind, sessionKinds):
			return fullPercent-l.Percent-margins.FiveHour <= 0
		default:
			// **知らない種別は数えない。**
			//
			// **4周目に「数える」へ変えたが、5周目に戻した。**効かなかったためである。
			// **入札の可否を決める `Evaluate` は、この関数を1度も呼ばない。**
			// あちらは `SessionPercent` と `WeeklyPercent` から余裕値を出しており、
			// **どちらも `session` / `weekly_all` / `weekly_scoped` しか見ない。**
			// **だからここで数えても、入札は1ミリも変わらない。**
			// **変わるのはログの「余裕の無い枠」の一覧だけで、
			// 判定に加わっていない枠を並べることになる。**読む人を別の枠へ走らせる。
			//
			// **「使用量 API が種別を増やしたら入札が止まらない」は、いまも残っている。**
			// **塞ぐなら `Evaluate` の側である。**この関数ではない。
			return false
		}
	}
}

// Full は「その枠を使い切っているか」を判定する関数を作る（設計 3-27）。
//
// **枠待ちの印を立てる／外す判定は、こちらを使う。**「余裕が無い」ではない。
//
// **線を2つ持つ理由。**この2つは違う問いだからである。
//
//	使い切っている（100） … **Claude Code が本当に応答できない。**打ち切りの時計を止めてよい
//	余裕が無い（0以下）   … **人間のための取り置きへ食い込む。**新しい仕事を取らない
//
// **枠待ちの印に「余裕が無い」を使ってはならない**（人間の決定を広げすぎた。2026-09-06 に取り下げた）。
// **使用率90%では Claude Code は普通に応答する。**そこで打ち切りの時計を止めると、
// **本当に固まった run が、5時間の枠が90%を割るまで殺されない。**
// 印が外れたあと `LastSeenAt` が現在時刻へ進むので、**さらに `claude.turn_timeout_ms` を待つ。**
// **既定では最大で6時間、スロットと pane を握り続ける。**
//
// **`>=` で比べる。**API が 100 を超える値を返しても取りこぼさない。
//
// 戻り値: その枠を使い切っていれば true を返す関数。**`Snapshot` の選別に渡す。**
func Full() func(l ratelimit.Limit) bool {
	return func(l ratelimit.Limit) bool {
		// **知らない種別は数えない**（issue #173）。**`Short` と同じ集合である。**
		//
		// **4つの判定を1つの集合に揃える。**`Full` / `Short` / `ShortWeekly` /
		// `Evaluate`（`SessionPercent` と `WeeklyPercent`）の4つで、
		// **見る種別が違うと、どれかが立てた状態をどれかが外せなくなる。**
		//
		// **広げていた時期がある。**「100% の未知の枠で本当に止まっている run を
		// 打ち切ってしまう」を避けるためだったが、**そちらのほうが重い状態を作っていた。**
		//
		//	広い … 印が立ち、`Short` が偽なので手放しも起きず、`resets_at` が `null` なら
		//	       時刻でも外れない。**その run は再起動まで凍り、スロットと pane を握り続ける。**
		//	       しかも `Evaluate` はその枠を見ないので、**機械は新しい issue を取り続ける**
		//	狭い … 印が立たず、`claude.turn_timeout_ms` で打ち切られてリトライを積む。
		//	       **`agent.max_retries` で `failure_state` へ落ち、人間が Status を戻せば復帰する**
		//
		// **狭いほうの害は上限があり、人の目に見え、戻せる。**広いほうの害は上限が無い。
		//
		// **使用量 API が種別を増やしたときに入札を止めるのは、`Evaluate` の仕事である。**
		// この関数ではない（`Short` の既定の枝も同じことを書いている）。
		if !matchesKind(l.Kind, weeklyKinds) && !matchesKind(l.Kind, sessionKinds) {
			return false
		}
		// **`>=` で比べる。**API が 100 を超える値を返しても取りこぼさない。
		return l.Percent >= fullPercent
	}
}

// ShortWeekly は「1週間の枠のうち、余裕が無いもの」を判定する関数を作る
// （設計 3-27。issue #197）。
//
// **`Short` と種別の判定を掛け合わせただけである。**
// **呼び出し側で毎回組み立てさせない。**組み立て方が2通りになると、
// **1週間の枠を待つ上限の判定と、その待ち先の時刻を引く判定がずれる。**
//
// margins: 引くマージン（%）。
// 戻り値: 1週間の枠で、かつ余裕が無ければ true を返す関数。
func ShortWeekly(margins Margins) func(l ratelimit.Limit) bool {
	short := Short(margins)
	return func(l ratelimit.Limit) bool {
		return IsWeeklyKind(l.Kind) && short(l)
	}
}

// WeeklyPercent は1週間の使用率を返す（設計 3-77）。
//
// **1週間全体の枠とモデル別の枠のうち、いちばん大きいものを採る。**
// モデル別の枠は usage API だけが運ぶ（issue #284）。**現れるのは最初からで、
// 使っていなければ `percent: 0` である**（issue #199）。
// **だから最大を採れば、使っていない枠は自動的に判定へ効かない。**
//
// snap: 読み取った枠の一覧。
// 戻り値の1つ目: いちばん大きい1週間の使用率。
// 戻り値の2つ目: 1週間の枠が1件でもあれば true。
func WeeklyPercent(snap *ratelimit.Snapshot) (int, bool) {
	return maxPercentOfKinds(snap, LimitKindWeeklyAll, LimitKindWeeklyScoped)
}

// SessionPercent は5時間の使用率を返す（設計 3-77）。
//
// snap: 読み取った枠の一覧。
// 戻り値の1つ目: 5時間の枠の使用率（複数あればいちばん大きいもの）。
// 戻り値の2つ目: 5時間の枠が1件でもあれば true。
func SessionPercent(snap *ratelimit.Snapshot) (int, bool) {
	return maxPercentOfKinds(snap, LimitKindSession)
}

// IsWeeklyKind は、その枠の種別が1週間の枠かどうかを返す（issue #197）。
//
// **どの `kind` が1週間の枠かを知っているのは、この package だけである。**
// `internal/ratelimit` へ置くと、あちらが `kind` の意味を持つことになり、
// **同じ知識が2箇所に散る。**
//
// **大文字小文字を無視して比べる**（`matchesKind` と同じ扱い）。
//
// kind: 枠の種別。
// 戻り値: `weekly_all` か `weekly_scoped` なら true。
func IsWeeklyKind(kind string) bool {
	return matchesKind(kind, weeklyKinds)
}

// weeklyKinds は1週間の枠の種別である。
//
// **その場で組み立てない。**`IsWeeklyKind` は使い切っている枠の数だけ呼ばれるので、
// **呼ぶたびに slice を作ると、判定1回につき確保が1つ増える。**
var weeklyKinds = []string{LimitKindWeeklyAll, LimitKindWeeklyScoped}

// sessionKinds は5時間の枠の種別である。
//
// **1件しか無くても、その場で組み立てない。**理由は `weeklyKinds` と同じである。
// **`Short` は枠1件につき1回呼ばれ、`Short` 自身が run ごと・巡回ごとに何度も回る。**
var sessionKinds = []string{LimitKindSession}

// maxPercentOfKinds は、指定した種別の枠のうちいちばん大きい使用率を返す。
//
// snap: 読み取った枠の一覧。
// kinds: 数える種別。
// 戻り値の1つ目: いちばん大きい使用率。
// 戻り値の2つ目: 該当する枠が1件でもあれば true。
func maxPercentOfKinds(snap *ratelimit.Snapshot, kinds ...string) (int, bool) {
	if snap == nil {
		return 0, false
	}
	best := 0
	found := false
	for _, l := range snap.Limits {
		if !matchesKind(l.Kind, kinds) {
			continue
		}
		if !found || l.Percent > best {
			best = l.Percent
			found = true
		}
	}
	return best, found
}

// matchesKind は枠の種別が一覧のどれかと一致するかを返す。
//
// **大文字小文字を無視して比べる。**provider が綴りを変えても判定が落ちないようにする。
//
// kind: 枠の種別。
// kinds: 探す種別の一覧。
// 戻り値: 一致すれば true。
func matchesKind(kind string, kinds []string) bool {
	for _, k := range kinds {
		if strings.EqualFold(strings.TrimSpace(kind), k) {
			return true
		}
	}
	return false
}

// Evaluate は枠から入札の中身を作る（設計 3-77 の式と、投稿しない条件）。
//
//	5時間余裕値 = 100 − 5時間の使用率 − 5時間マージン
//	1週間余裕値 = 100 − 1週間の使用率 − 1週間マージン
//	判定スコア  = 5時間余裕値 × 2 + 1週間余裕値
//
// **投稿しない条件は2つある。**枠を読めなかった・どちらかの余裕値が0以下。
// **どちらも「黙る」だけで、ほかの機械はこの機械を待たない。**
//
// **`rate_limit.pause_above_percent` の判定は消えた**（人間の決定。2026-09-06。issue #173）。
// **余裕値と同じことを2つの閾値で言っていて、使い分けができていなかった。**
//
// **「読めなかった」は「枠が1件も返ってこなかった」である。**返ってきた中に
// 特定の種別が無いのは、**その期間の保管値が無い**という意味なので、使用率0として扱う。
// 保管値が無いのは、その期間の値がまだ届いていないか、`resets_at` を過ぎて消えたかである
// （期間が切れたなら使用率は0から始まる。issue #284）。
// **usage API が将来 kind を増やしても、知らない kind が1つ欠けただけで黙らないためである。**
//
// snap: 読み取った枠の一覧。**nil なら「枠を読めなかった」である。**
// quotaEnabled: 枠を読む設定になっているか（`rate_limit.source` が `none` でないか）。
// **偽なら使用率を0として扱い、閾値の判定も行わない。**
// **「読めなかった」と言い分ける。**`none` は運用者が「枠で判定しない」と決めた状態であり、
// **そこで黙ると、その機械は1件も処理しなくなる**（枠の判定を切る逃げ道が塞がる）。
// margins: 引くマージン（%）。
// at: 入札に書く時刻。**その機械のタイムゾーンのまま渡すこと。**
// 戻り値の1つ目: 組み立てた入札（入札しないときの中身は使わない）。**`OwnerID` と `Owner` は空である。**
// **書く直前に `bidForIssue` が自分の ULID と表示名で埋める**（issue #369）。
// 戻り値の2つ目: 入札しないと決めた理由。SkipNone なら入札してよい。
func Evaluate(
	snap *ratelimit.Snapshot,
	quotaEnabled bool,
	margins Margins,
	at time.Time,
) (Bid, SkipReason) {
	sessionPercent := 0
	// **1週間余裕値は、1週間の枠ごとの `100 − 使用率 − その枠のマージン` の最小である**（issue #324）。
	// マージンは枠ごとに、その枠のリセットまでの残り日数で変わりうる（`Margins.WeeklyFor`）。
	// 表が無ければ、どの枠も `Weekly` なので、今までの `100 − いちばん大きい使用率 − Weekly` と同じ値になる。
	// **`Short` と同じ選び方にする。**1点でもずれると、入札が黙る線と手放しの線が割れる。
	weekly := fullPercent - margins.Weekly
	if quotaEnabled {
		// **1件も読めていない（写しが無い）なら「読めなかった」である。**
		// **読めないと使用率0（＝いちばん暇）に見え、必ず勝ってしまう。**
		//
		// **写しがあって特定の種別が載っていないのは、別の話である。**
		// その期間の保管値が無い（まだ届いていないか、`resets_at` を過ぎて消えた）だけである。
		// **現れないものは「まだ使っていない」であって「読めなかった」ではない。**
		// **usage API が将来 kind を増やしたとき、知らない kind が1つ欠けただけで
		// 黙る機械が出ると、その issue は誰にも進まない。**
		if snap == nil || len(snap.Limits) == 0 {
			return Bid{}, SkipQuotaUnreadable
		}
		sessionPercent, _ = SessionPercent(snap)
		// **1週間の枠が1つも無ければ、使用率0として `100 − Weekly` のまま**（今までと同じ）。
		found := false
		for _, l := range snap.Limits {
			if !IsWeeklyKind(l.Kind) {
				continue
			}
			if h := fullPercent - l.Percent - margins.WeeklyFor(l); !found || h < weekly {
				weekly = h
				found = true
			}
		}
	}

	fiveHour := fullPercent - sessionPercent - margins.FiveHour
	// **0 も「余裕が無い」に含める**（人間の決定。2026-09-06。issue #173）。
	// **余裕値0 は、マージンをちょうど食い潰した状態である。**そこから着手すると、
	// **人間のために取り置いた分へ食い込む。**
	//
	// **`Short` と同じ線にしてある。**1週間の枠を待つ上限の線（`ShortWeekly`）と
	// **1点でもずれると、同じ帯で run の扱いが2通りに分かれる。**
	//
	// **枠待ちの印の線は、ここへ数えない**（実装レビュー2周目の MEDIUM）。
	// **あちらは `Full`（使用率100）である。**印に「余裕が無い」を使う版は
	// **2026-09-06 に取り下げた**（使用率90%では Claude Code は普通に応答するので、
	// 本当に固まった run が最大6時間 pane とスロットを握り続ける）。理由は `Full` の doc にある。
	if fiveHour <= 0 || weekly <= 0 {
		return Bid{}, SkipNoHeadroom
	}
	return Bid{
		FiveHour: fiveHour,
		Weekly:   weekly,
		Score:    Score(fiveHour, weekly),
		At:       at,
	}, SkipNone
}

// Score は判定スコアを返す（設計 3-77）。
//
//	判定スコア = 5時間余裕値 × 2 + 1週間余裕値
//
// **5時間の枠に重みを置く。**先に尽きるのは5時間の枠であり、
// そこに余裕がある機械のほうが「いま」動かせる。
//
// fiveHour: 5時間余裕値。
// weekly: 1週間余裕値。
// 戻り値: 判定スコア。
func Score(fiveHour, weekly int) int {
	return fiveHour*2 + weekly
}

// Winner は届いた入札から勝者を選ぶ（設計 3-77）。
//
// **判定スコアがいちばん大きい入札。同点なら、いちばん最初に投稿した入札。**
// **同じコメントの列を読んだ continuo は同じ勝者に行き着く**ので、担当continuo の値を書く前に
// もう一度値を読み直す段は置かない。
//
// **投稿の時刻は GitHub が付けた `PostedAt` で比べる**（`At` は投稿者が自分で書いた値であり、
// 時計を戻せば必ず勝ててしまう）。**それも同じなら、`owner_id`（ULID）の小さい順で決める。**
// 決め手を最後まで用意しないと、continuo ごとに違う勝者を選び、2つが同じ issue を掴む。
//
// bids: 届いた入札（順不同）。
// 戻り値の1つ目: 勝った入札。
// 戻り値の2つ目: 入札が1件でもあれば true。
func Winner(bids []Bid) (Bid, bool) {
	if len(bids) == 0 {
		return Bid{}, false
	}
	best := bids[0]
	for _, b := range bids[1:] {
		if beats(b, best) {
			best = b
		}
	}
	return best, true
}

// beats は入札 a が入札 b より強いかを返す。
//
// **3段目は `owner_id`（ULID）の小さい順である**（設計 3-77d。issue #369）。
// ULID は英大文字と数字だけなので、畳まずに比べてよい。
//
// **ここで決めるのは順序だけである。**「同じ continuo か」の判定は `owner_id` の一致で行う
// （`HasBidBy` と勝者と自分の突き合わせ）。
//
// **空の `owner_id` はどの ULID よりも小さいので、ここへ空が来てはならない。**
// 読んだものは `ParseBid` が `owner_id` の無い入札を1件も通さない。
// **書いたばかりのものは `bidForIssue` が自分の ULID で埋める。**
//
// a: 比べる入札。
// b: 比べられる入札。
// 戻り値: a のほうが強ければ true。
func beats(a, b Bid) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if !a.PostedAt.Equal(b.PostedAt) {
		return a.PostedAt.Before(b.PostedAt)
	}
	return a.OwnerID < b.OwnerID
}

// Deadline は入札の締め切りを返す（設計 3-77）。
//
// **数えはじめるのは「入札が1件も無い issue への最初の投稿」である。**
// 自分が書いた時刻ではない。**同じコメントの列を読んだ機械は同じ締め切りに行き着く。**
//
// bids: その issue に付いている入札。
// window: `tracker.provider.handoff.bid_window_ms` の長さ。
// 戻り値の1つ目: 締め切りの時刻。
// 戻り値の2つ目: 入札が1件でもあれば true。
func Deadline(bids []Bid, window time.Duration) (time.Time, bool) {
	if len(bids) == 0 {
		return time.Time{}, false
	}
	first := bids[0].PostedAt
	for _, b := range bids[1:] {
		if b.PostedAt.Before(first) {
			first = b.PostedAt
		}
	}
	return first.Add(window), true
}

// BidsBefore は締め切りまでに届いた入札だけを返す（設計 3-77 の「届いた入札だけで決まる」）。
//
// **締め切りちょうどの投稿は含める。**境界で機械ごとに答えが割れないよう、
// 「`deadline` より後のものだけを捨てる」に固定する。
//
// bids: その issue に付いている入札。
// deadline: 締め切りの時刻。
// 戻り値: 締め切りまでに届いた入札（**渡された配列は書き換えない**）。
func BidsBefore(bids []Bid, deadline time.Time) []Bid {
	out := make([]Bid, 0, len(bids))
	for _, b := range bids {
		if b.PostedAt.After(deadline) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// RoundBids は、いまの回の入札だけを返す（設計 3-77e）。
//
// **入札のコメントは消えない。**1回ごとに新しいコメントを書くので、**古い回の入札は
// issue に残り続ける。**締め切りは「いちばん古い入札 + window」なので、
// **古い入札を数に入れたままにすると、締め切りは永久にその古い時刻から数えられる。**
// 締め切りは常に過ぎたことになり、**次の回が1度も始まらない。**
//
// **回の区切りは2つある。どちらも issue のコメントから読める。**
//
//	前の回を閉じたコメント … hold か released が現れた時刻。それより前の入札は前の回のものである
//	決着の猶予切れ         … 締め切りからさらに window。勝った continuo が担当continuo の値を書けずに消えた回である
//
// **どちらも記憶に持たない。**同じコメントの列を読んだ機械は同じ答えに行き着く。
//
// **回が終わっていたら、その回の入札は1件も返さない。**呼び出し側は新しい入札を書き、
// そこから次の回が始まる。
//
// **`window` が 0 以下なら、猶予切れでは区切らない。**締め切りを待たない設定に決着の猶予は無い。
// **前の回を閉じたコメントによる区切りは、そのときも効く。**
//
// comments: issue に付いているコメントの全件。
// now: いまの時刻。
// window: `tracker.provider.handoff.bid_window_ms` の長さ。
// 戻り値: いまの回の入札（**コメントの並び順のまま。1件も無ければ空**）。
func RoundBids(comments []CommentView, now time.Time, window time.Duration) []Bid {
	bids := CollectBids(comments)
	cut, _ := RoundStart(comments)
	for {
		bids = bidsFrom(bids, cut)
		if len(bids) == 0 || window <= 0 {
			return bids
		}
		deadline, ok := Deadline(bids, window)
		if !ok {
			return bids
		}
		// **締め切りからさらに window。**勝った continuo が担当continuo の値を書くまでの猶予である。
		expiry := deadline.Add(window)
		if !now.After(expiry) {
			return bids
		}
		// **この回は終わっている。**猶予までに届いた入札を落として、残りで数え直す。
		// **1回で切り上げない。**終わった回が2つ以上積まれている issue があるので、
		// 残った入札の中でいちばん古いものから、もう一度同じ判定を行う。
		cut = expiry
	}
}

// bidsFrom は、その時刻より前に投稿された入札を落とす。
//
// **同じ時刻の入札は残す。**GitHub がコメントに付ける時刻は秒どまりで、
// **担当を外した直後に書く入札は released のコメントと同じ秒に入る。**
// そこで落とすと、その機械は入札を書くそばから自分で捨てることになり、
// **巡回のたびに issue のコメントが1件ずつ増え続ける。**
//
// bids: 絞り込む入札。
// cut: この時刻より前のものを落とす。ゼロ値なら1件も落とさない。
// 戻り値: 残った入札（**渡された配列は書き換えない**）。
func bidsFrom(bids []Bid, cut time.Time) []Bid {
	if cut.IsZero() {
		return bids
	}
	out := make([]Bid, 0, len(bids))
	for _, b := range bids {
		if b.PostedAt.Before(cut) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// IsMarked は、コメント本文が持ち回りの印のどれかで始まっているかを返す（設計 3-77a）。
//
// **投稿者は問わない。**この印が付いたコメントは、誰が書いたものでも
// エージェントへ渡す入力から外す。
//
// body: コメント本文。
// 戻り値: 入札・hold・released のどれかの印で始まっていれば true。
func IsMarked(body string) bool {
	trimmed := strings.TrimSpace(body)
	return strings.HasPrefix(trimmed, config.HandoffBidMarker) ||
		strings.HasPrefix(trimmed, config.HandoffHoldMarker) ||
		strings.HasPrefix(trimmed, config.HandoffReleasedMarker)
}

// FormatBid は入札のコメントの本文を組み立てる（設計 3-77a）。
//
// **時刻はその機械のタイムゾーンで書く。**`Z`（協定世界時）に直さない。
// 人間がログと突き合わせるとき、手元の時計と合っているほうが読みやすい。
//
// **JSON の下に、人間が読む2行を置く**（released と同じ形。設計 3-77c）。
// **このコメントは1台で動かしていても必ず出る。**JSON だけだと、issue を開いた人には
// `five_hour` が何の値なのかも、次に何が起きるのかも読めない。
//
// **足す文に `}` を入れてはならない。**payloadAfterMarker が最初の `{` と
// **最後の `}`** の間を切り出すので、あとから現れる `}` は JSON の終わりとして読まれる。
//
// **散文には continuo の表示名を出す**（issue #369）。continuo はこの散文を識別子として読まない。
// ただし `payloadAfterMarker` は**本文の末尾まで走査する**ので、上の `}` の決まりが効く。
//
// b: 書く入札。**`OwnerID` と `Owner` を埋めてから渡すこと**（散文に表示名を差し込む）。
// window: 入札の締め切りまでの長さ（`tracker.provider.handoff.bid_window_ms`）。
// **0 以下なら「締め切りを待たない」と書く**（そういう設定にできる）。
// 戻り値: 印を先頭に置いたコメント本文。
func FormatBid(b Bid, window time.Duration) string {
	return config.HandoffBidMarker + "\n" + marshalLine(b) + "\n\n" +
		i18n.T(i18n.KeyHandoffBidCandidacy, b.Owner) + "\n" +
		bidDeadlineLine(window) + "\n"
}

// bidDeadlineLine は「担当がいつ決まるか」の1行を返す。
//
// **分に丸めて、切り上げる。**既定の 180000 ミリ秒はちょうど3分になる。
// **切り捨てにすると、30秒の設定が「約0分後」になる。**読む人が待てばよい長さを
// 読み取れなくなるので、1分未満は「約1分後」へ寄せる。
//
// **1分のときだけ別の文言を引く。**英語には複数形があり、分数を差し込む文言に 1 を渡すと
// **"in about 1 minutes" と出る。**英語は DefaultLang なので、**言語を選んでいない利用者には
// これが出る。**日本語には複数形が無いので、どちらの文言でも同じ形になる。
//
// window: 入札の締め切りまでの長さ。
// 戻り値: 人間が読む1行。
func bidDeadlineLine(window time.Duration) string {
	if window <= 0 {
		return i18n.T(i18n.KeyHandoffBidNoDeadline)
	}
	minutes := int((window + time.Minute - 1) / time.Minute)
	if minutes == 1 {
		return i18n.T(i18n.KeyHandoffBidDeadlineOne)
	}
	return i18n.T(i18n.KeyHandoffBidDeadline, minutes)
}

// FormatHold は、入札を経ない hold のコメントの本文を組み立てる（設計 3-77b）。
//
// **JSON の下に、人間が読む2行を置く**（released と同じ形。設計 3-77c）。
// 誰が担当になったのか・これから何が始まるのかを、issue の上だけで読めるようにする。
//
// **入札の説明は書かない**（issue #369 実装レビュー3周目）。人間が担当continuo を選んだ issue に着手するとき・
// 欄が自分へ戻って書き直すときは、入札をしていない。入札に勝ったときは FormatBidHold を使う。
//
// **足す文に `}` を入れてはならない**（FormatBid と同じ理由）。
//
// h: 書く hold。
// 戻り値: 印を先頭に置いたコメント本文。
func FormatHold(h Hold) string {
	return config.HandoffHoldMarker + "\n" + marshalLine(h) + "\n\n" +
		i18n.T(i18n.KeyHandoffHoldAssigned, h.Owner) + "\n" +
		holdStartingLine(h.Branch) + "\n"
}

// FormatBidHold は、入札に勝ったときの hold のコメントの本文を組み立てる（設計 3-77b）。
//
// **先頭の印と JSON は FormatHold と同じである。**1行目のあとに、なぜその continuo なのか（入札で決まった）を足す。
//
// h: 書く hold。
// 戻り値: 印を先頭に置いたコメント本文。
func FormatBidHold(h Hold) string {
	return config.HandoffHoldMarker + "\n" + marshalLine(h) + "\n\n" +
		i18n.T(i18n.KeyHandoffHoldAssigned, h.Owner) + i18n.T(i18n.KeyHandoffHoldBidWon) + "\n" +
		holdStartingLine(h.Branch) + "\n"
}

// FormatDirectChatHold は、direct chat から作業中の Status へ戻したときの hold のコメントの本文を組み立てる
// （設計 3-83h の「戻したときに hold を書く」）。
//
// **先頭の印と JSON は `FormatHold` と同じである。**`ParseHold` は JSON の `owner_id` を読めないと
// hold として数えず、期限切れで外すときは `branch` を使うので、**JSON を落とすと hold が無いのと同じになる。**
// **人間向けの1行目だけが違う。**入札で担当が決まったのではなく、人間が direct chat から戻したためである。
//
// **足す文に `}` を入れてはならない**（FormatBid と同じ理由）。
//
// h: 書く hold。
// 戻り値: 印を先頭に置いたコメント本文。
func FormatDirectChatHold(h Hold) string {
	return config.HandoffHoldMarker + "\n" + marshalLine(h) + "\n\n" +
		i18n.T(i18n.KeyHandoffHoldDirectChatReturned, h.Owner) + "\n" +
		holdStartingLine(h.Branch) + "\n"
}

// holdStartingLine は「これから何が始まるか」の1行を返す。
//
// **branch の名前が空のときは、名前を出さない文へ落とす。**呼び出し側は
// branch 名を組み立てられなかったときに空文字を渡してくる（`branchNameFor`）ので、
// **そのまま差し込むと「これから branch  で作業を始めます」と出る。**
//
// branch: hold に書いた branch の名前。
// 戻り値: 人間が読む1行。
func holdStartingLine(branch string) string {
	if strings.TrimSpace(branch) == "" {
		return i18n.T(i18n.KeyHandoffHoldStartingNoBranch)
	}
	return i18n.T(i18n.KeyHandoffHoldStarting, branch)
}

// marshalLine は JSON を1行にして返す。
//
// **失敗しない形しか渡さない**（どの型も文字列・整数・時刻だけを持つ）。
// **それでも失敗したら空の JSON を返す。**印だけのコメントになるが、
// **投稿そのものを止めない**（止めると、その機械は永久に入札できない）。
//
// v: 書き出す値。
// 戻り値: 1行の JSON。
func marshalLine(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// ParseBid はコメント本文から入札を読む（設計 3-77a）。
//
// **印で始まっていないコメントは入札ではない。**
// **JSON を読めないコメントも入札として数えない**（人間が印だけ真似て書いたときに、
// 使用率0の入札が生まれて必ず勝ってしまう）。
//
// **`owner_id` の無い入札は数えない**（issue #369）。前の版の continuo が書いたものと、
// 人間が印だけ真似て書いたものである。持ち主の分からない入札が勝つと、どの continuo も着手しない。
//
// **投稿者の分からないコメントも数えない。**GitHub は削除済みアカウントのコメントに
// 投稿者を付けない（[internal/tracker/tracker.go](../tracker/tracker.go) の `Comment.Author`）。
// 立場（`author_association`）を確かめる相手がいないためである。
//
// **時刻の入っていないコメントも数えない。**continuo は入札に必ず `at` を書くので、
// **入っていないものは continuo が書いたものではない。**`{}` だけの本文が判定スコア0の入札として通ると、
// `Deadline` はいちばん古い投稿時刻を起点にするので、その回の締め切りが早まる。
//
// body: コメント本文。
// author: GitHub がそのコメントに付けた投稿者のログイン名。**空なら入札として読まない。**
// postedAt: GitHub がそのコメントに付けた作成時刻（同点の決着と締め切りに使う）。
// 戻り値の1つ目: 読み取った入札。
// 戻り値の2つ目: 入札として読めれば true。
func ParseBid(body, author string, postedAt time.Time) (Bid, bool) {
	login := strings.TrimSpace(author)
	if login == "" {
		return Bid{}, false
	}
	payload, ok := payloadAfterMarker(body, config.HandoffBidMarker)
	if !ok {
		return Bid{}, false
	}
	var b Bid
	if err := json.Unmarshal([]byte(payload), &b); err != nil {
		return Bid{}, false
	}
	if b.At.IsZero() || !IsOwnerID(b.OwnerID) {
		return Bid{}, false
	}
	b.Author = login
	b.PostedAt = postedAt
	return b, true
}

// ParseHold はコメント本文から hold を読む（設計 3-77b）。
//
// **`owner_id` の無い hold は数えない**（issue #369。前の版の continuo が書いたもの）。
//
// body: コメント本文。
// 戻り値の1つ目: 読み取った hold。
// 戻り値の2つ目: hold として読めれば true。
func ParseHold(body string) (Hold, bool) {
	payload, ok := payloadAfterMarker(body, config.HandoffHoldMarker)
	if !ok {
		return Hold{}, false
	}
	var h Hold
	if err := json.Unmarshal([]byte(payload), &h); err != nil {
		return Hold{}, false
	}
	if !IsOwnerID(h.OwnerID) {
		return Hold{}, false
	}
	return h, true
}

// payloadAfterMarker は、印で始まるコメントから JSON の部分を切り出す。
//
// **印の直後の1行だけを読むのではない。**`{` から最後の `}` までを取る。
// 人間が読む文を JSON の下へ足しても壊れないようにするためである（released のコメントがそう）。
//
// body: コメント本文。
// marker: 探す印。
// 戻り値の1つ目: JSON の部分。
// 戻り値の2つ目: 印で始まっていて、JSON らしき部分があれば true。
func payloadAfterMarker(body, marker string) (string, bool) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, marker) {
		return "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, marker))
	start := strings.Index(rest, "{")
	end := strings.LastIndex(rest, "}")
	if start < 0 || end < start {
		return "", false
	}
	return rest[start : end+1], true
}
