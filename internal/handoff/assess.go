package handoff

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/i18n"
)

// CommentView は判定に要るコメントの中身だけを写したものである。
//
// **`internal/tracker` の型をそのまま受け取らない。**このパッケージは
// GitHub を1バイトも読み書きしないので、トラッカーの型を知る必要が無い。
// **知らなければ、テストは値を並べるだけで書ける。**
type CommentView struct {
	// Author はコメントを書いたアカウントのログイン名である。取れなければ空文字。
	Author string
	// URL はコメントの URL である（投稿者の立場を REST で確かめるときに、ID を取り出す）。
	URL string
	// Body はコメント本文である。**印を剥がさず、そのまま渡すこと。**
	Body string
	// CreatedAt は GitHub がそのコメントに付けた作成時刻である。
	//
	// **投稿の順番を決めるのはこちらである。**入札・hold・released・回の区切りは、
	// **編集で動かせてはならない**ので、全部この時刻で比べる（設計 5-3k）。
	CreatedAt time.Time
	// UpdatedAt は本文が最後に編集された時刻である（設計 5-3k）。**取れなければゼロ値。**
	//
	// **エージェントは進捗の報告を、いちばん下にある自分のコメントへ書き足す**（設計 5-3j）。
	// **本文を編集しても CreatedAt は動かない**ので、これが無いと
	// **書き続けている機械の持ち回りの期限が1秒も進まない。**
	//
	// **これを見るのは `AssessHold`（生きた hold の期限の時計）だけである。**
	UpdatedAt time.Time
}

// LastTouched は、そのコメントが最後に触られた時刻を返す（設計 5-3k）。
//
// **`UpdatedAt` が取れているとは限らない。**GraphQL の応答からフィールドが落ちれば
// ゼロ値になる。**ゼロ値をそのまま返すと、期限がゼロ時刻から数えられて、
// 生きている担当がその場で外れる。**だから新しいほうを返す。
//
// 戻り値: `CreatedAt` と `UpdatedAt` のうち新しいほう。
func (c CommentView) LastTouched() time.Time {
	if c.UpdatedAt.After(c.CreatedAt) {
		return c.UpdatedAt
	}
	return c.CreatedAt
}

// Situation は「いま issue がどう見えているか」である（計画の「担当の判定」の入力）。
type Situation struct {
	// ValueSet は、担当continuo の欄に値が入っているかである。
	ValueSet bool
	// ValueOwnerID は、欄の値の選択肢が指す continuo の ULID である
	// （名前が ULID そのものか `_<ULID>` で終わる選択肢）。**値が continuo の選択肢でなければ空文字。**
	ValueOwnerID string
	// Comments は issue に付いているコメントの全件である。
	//
	// **全件でなければならない**（設計 3-77a）。新しい方から数十件だけを見ると、
	// **入札で押し流された hold のコメントが見えない。**
	// **投稿者の立場で絞ったあとのものを渡すこと**（自分のログイン名以外が書いた印のうち、
	// 立場が OWNER・MEMBER・COLLABORATOR でないものを落としたもの。呼び出し側が REST で確かめる）。
	Comments []CommentView
	// SelfID はこの continuo の ULID である。**空なら担当の判定をしない**（`ActionSkipSelfUnknown`）。
	SelfID string
	// Now はいまの時刻である。
	Now time.Time
	// IdleTimeout は、いちばん新しい hold（とそれより後の進捗報告）からこれだけ経つと期限切れになる長さである。
	IdleTimeout time.Duration
}

// Action は Assess が返す「次に何をするか」である（計画の「担当の判定」「引き継ぎ」の表と1対1）。
type Action int

const (
	// ActionBid は、欄が空で生きた hold も無いので入札することを表す。
	ActionBid Action = iota
	// ActionProceed は自分の担当なので、入札せずに着手・引き継ぎへ進むことを表す。
	//
	// **`Assessment.NeedHold` が真なら、着手の前に hold を書く**（新しい担当・期限切れのあとの担当）。
	ActionProceed
	// ActionRelease は、欄の値がいちばん新しい hold の持ち主の選択肢で、その hold が期限切れなので、
	// 欄を空にし、released を書いてから入札し直すことを表す。
	ActionRelease
	// ActionSkipHeld は、他の continuo の担当なので触らないことを表す。**入札もしない。**
	ActionSkipHeld
	// ActionWaitPrevious は、欄が自分の選択肢でも、生きた hold が他の持ち主のものなので、
	// 前の担当の push と released を待つことを表す（新しい担当。計画の「引き継ぎ」）。
	ActionWaitPrevious
	// ActionSkipForeignValue は、欄の値が continuo の選択肢（ULID を持つ名前）ではないので触らないことを表す。
	ActionSkipForeignValue
	// ActionSkipSelfUnknown は、自分の ULID が分からないので担当の判定をしないことを表す。
	ActionSkipSelfUnknown
)

// String は判定を人間が読める1語で返す（ログに出す）。
//
// 戻り値: 判定を表す語。
func (a Action) String() string {
	switch a {
	case ActionBid:
		return "入札する"
	case ActionProceed:
		return "自分の担当"
	case ActionRelease:
		return "期限切れの担当を外す"
	case ActionSkipHeld:
		return "他の continuo の担当"
	case ActionWaitPrevious:
		return "前の担当の released を待つ"
	case ActionSkipForeignValue:
		return "担当continuo の値が continuo の選択肢ではない"
	case ActionSkipSelfUnknown:
		return "自分の ULID が分からない"
	default:
		return "不明"
	}
}

// Assessment は Assess の答えである。
type Assessment struct {
	// Action は次に何をするかである。
	Action Action
	// OwnerID は、いま担当している continuo の ULID である（分かるときだけ入る）。
	//
	// 欄の値が continuo の選択肢ならその ULID、欄が空で生きた hold があればその持ち主。
	OwnerID string
	// Hold はいちばん新しい hold の状態である（hold が無ければ `Found` が偽）。
	Hold HoldState
	// NeedHold は、`ActionProceed` のとき、着手の前に hold を書く必要があるかである。
	//
	// **生きた hold が自分のものなら書かない。**それ以外（hold が無い・自分の hold に released が付いた・
	// 期限が切れた）なら書く。新しく書くと、期限の時計がそこから数え直しになる。
	NeedHold bool
}

// HoldState は、その issue のいちばん新しい hold の状態である（計画の「生きた hold」）。
type HoldState struct {
	// Found は、`owner_id` を持つ hold が1件でもあるかである。
	Found bool
	// Hold はいちばん新しい hold である（持ち主を問わない）。
	Hold Hold
	// At はその hold のコメントが作られた時刻である。
	At time.Time
	// HoldURL はその hold のコメントの URL である（issue #369）。取れなければ空。
	//
	// **記録のためだけにある。**orchestrator はこれを released.json に控えるが、判定には使わない。
	// 「自分の新しい hold が出るまで released を書き直さない」は、hold を書く道（orchestrator の postHoldWith）が
	// 書けたときに控えを消すことで守っている。
	HoldURL string
	// Released は、その hold より後に、その持ち主を `from` に持つ released があるかである。
	Released bool
	// ReleasedByOwner は、その released のうち1件でも、hold の持ち主自身が書いたもの（`owner_id` も持ち主）かである。
	//
	// **持ち主が自分から手放した（着手の取りやめ・1週間の手放し・取り下げ）のか、期限切れで他の continuo に
	// 外されたのかを分ける**（issue #369 実装レビュー2周目）。前者は「取られた」ではない。
	ReleasedByOwner bool
	// LastActive は、その hold の時刻と、それより後の進捗報告の最新の時刻の遅いほうである（期限の時計の起点）。
	LastActive time.Time
	// Expired は、released が無く、`LastActive` から `IdleTimeout` を過ぎているかである。
	Expired bool
	// Live は、released が無く、期限も過ぎていないかである（生きた hold）。
	Live bool
}

// LiveOwner は、生きた hold があればその持ち主の ULID を返す。
//
// 戻り値: 生きた hold の `owner_id`。生きた hold が無ければ空文字。
func (h HoldState) LiveOwner() string {
	if !h.Live {
		return ""
	}
	return h.Hold.OwnerID
}

// OwnedLiveBy は、生きた hold が ownerID のものかを返す。
//
// ownerID: 比べる continuo の ULID。
// 戻り値: 生きた hold があり、その持ち主が ownerID なら true。
func (h HoldState) OwnedLiveBy(ownerID string) bool {
	return h.Live && ownerID != "" && h.Hold.OwnerID == ownerID
}

// LatestOwnedBy は、いちばん新しい hold が ownerID のもので、それより後に ownerID を `from` に持つ
// released が無いかを返す（期限は問わない）。
//
// **前の担当が push してよいかの判定に使う**（計画の「引き継ぎ」の「いちばん新しい hold が自分のもので、
// それより後に自分の hold への released が無い」）。期限が切れていても、他の continuo が
// 欄を空にして released を書くまでは、自分の hold のままである。
//
// ownerID: 比べる continuo の ULID。
// 戻り値: そうなら true。
func (h HoldState) LatestOwnedBy(ownerID string) bool {
	return h.Found && !h.Released && ownerID != "" && h.Hold.OwnerID == ownerID
}

// ReleasedBySelf は、いちばん新しい hold が ownerID のもので、それより後に ownerID 自身が
// 自分を `from` にして released を書いたか（自分から手放したか）を返す（issue #369 実装レビュー2周目）。
//
// **「取られた」と分ける。**自分から手放した issue は、もう自分のものではないが、別の continuo が取ったのでもない。
// 手放した道が released を書き終えているので、run の無い worktree の道が2通目の released を書いてはならない。
//
// ownerID: 比べる continuo の ULID。
// 戻り値: そうなら true。
func (h HoldState) ReleasedBySelf(ownerID string) bool {
	return h.Found && h.Released && h.ReleasedByOwner && ownerID != "" && h.Hold.OwnerID == ownerID
}

// Assess は、いま見えているものから「次に何をするか」を決める（計画の「担当の判定」と「引き継ぎ」）。
//
//	欄が自分の選択肢 ＋ 生きた hold が他の持ち主のもの          前の担当を待つ（着手しない）
//	欄が自分の選択肢 ＋ それ以外                                着手へ進む（生きた hold が自分のものでなければ hold を書く）
//	欄が空 ＋ 生きた hold が自分のもの                          着手へ進む（選択肢が一瞬消えて値が空になっても担当は移らない）
//	欄が空 ＋ 生きた hold が他の持ち主のもの                    触らない（その持ち主の担当）
//	欄が空 ＋ 生きた hold が無い                                入札する
//	欄が他の continuo の選択肢 ＋ いちばん新しい hold がその持ち主のもので期限切れ
//	                                                            欄を空にし、released を書いてから入札し直す
//	欄が他の continuo の選択肢 ＋ それ以外                      触らない（hold が無い・持ち主が違うときも欄に触らない）
//	欄が continuo の選択肢ではない                              触らない
//
// **assignee は読まない**（issue #369。受け入れ目標の 4）。
//
// s: いま見えているもの（コメントは立場で絞ったあとのもの）。
// 戻り値: 判定と、その判定に使った値。
func Assess(s Situation) Assessment {
	self := strings.TrimSpace(s.SelfID)
	hold := AssessHold(s.Comments, s.Now, s.IdleTimeout)
	if self == "" {
		return Assessment{Action: ActionSkipSelfUnknown, Hold: hold}
	}
	switch {
	case s.ValueSet && s.ValueOwnerID == "":
		return Assessment{Action: ActionSkipForeignValue, Hold: hold}
	case s.ValueSet && s.ValueOwnerID == self:
		if hold.Live && hold.Hold.OwnerID != self {
			return Assessment{Action: ActionWaitPrevious, OwnerID: hold.Hold.OwnerID, Hold: hold}
		}
		return Assessment{Action: ActionProceed, OwnerID: self, Hold: hold, NeedHold: !hold.OwnedLiveBy(self)}
	case s.ValueSet:
		if hold.Found && hold.Hold.OwnerID == s.ValueOwnerID && hold.Expired {
			return Assessment{Action: ActionRelease, OwnerID: s.ValueOwnerID, Hold: hold}
		}
		return Assessment{Action: ActionSkipHeld, OwnerID: s.ValueOwnerID, Hold: hold}
	}
	// **欄が空である。**生きた hold があれば、その持ち主の担当として扱う。
	if hold.Live {
		if hold.Hold.OwnerID == self {
			return Assessment{Action: ActionProceed, OwnerID: self, Hold: hold}
		}
		return Assessment{Action: ActionSkipHeld, OwnerID: hold.Hold.OwnerID, Hold: hold}
	}
	return Assessment{Action: ActionBid, Hold: hold}
}

// AssessHold は、その issue のいちばん新しい hold の状態を返す（計画の「生きた hold」「期限の時計」）。
//
// **いちばん新しい hold は持ち主を問わない。**古い hold の持ち主は、新しい hold が書かれた時点で担当ではなくなる。
// **新しいかは作成時刻で見る。**同じ時刻なら、コメントの並びで後にあるものを新しいとする。
// 更新時刻は使わない（設計 5-3k。古い hold を1文字直すだけで最新の hold に化けるため）。
//
// **期限の時計は、hold の時刻と、それより後の進捗報告の最新の時刻の遅いほうから数える。**
// 進捗報告はエージェントが書くので持ち主の名前が無い。最新の hold だけに当てるので、
// 引き継いだ側の進捗報告が前の担当の hold を生かし続けない。
//
// comments: issue に付いているコメントの全件（立場で絞ったあとのもの）。
// now: いまの時刻。
// idle: 期限の長さ。
// 戻り値: いちばん新しい hold の状態。
func AssessHold(comments []CommentView, now time.Time, idle time.Duration) HoldState {
	idx := -1
	var st HoldState
	for i, c := range comments {
		h, ok := ParseHold(c.Body)
		if !ok {
			continue
		}
		if idx < 0 || !c.CreatedAt.Before(st.At) {
			idx = i
			st.Hold = h
			st.At = c.CreatedAt
			st.HoldURL = c.URL
		}
	}
	if idx < 0 {
		return HoldState{}
	}
	st.Found = true
	st.Released, st.ReleasedByOwner = releasedAfter(comments, idx, st.At, st.Hold.OwnerID)
	st.LastActive = st.At
	for i, c := range comments {
		if !commentAfter(c, i, st.At, idx) || !IsProgressReport(c.Body) {
			continue
		}
		if t := c.LastTouched(); t.After(st.LastActive) {
			st.LastActive = t
		}
	}
	if st.Released {
		return st
	}
	if st.LastActive.IsZero() {
		// **期限を数える起点が無い。**触らない側へ倒す（奪ってよい証拠が無い）。
		st.Live = true
		return st
	}
	if now.Sub(st.LastActive) > idle {
		st.Expired = true
		return st
	}
	st.Live = true
	return st
}

// commentAfter は、コメント c（並びの i 番目）が、基準のコメント（並びの base 番目、作成時刻 at）より後かを返す。
//
// **作成時刻で比べ、同じ時刻なら並びの順で比べる。**GitHub の時刻は秒どまりなので、
// 続けて書いた2件が同じ秒に入ることがある。
func commentAfter(c CommentView, i int, at time.Time, base int) bool {
	if c.CreatedAt.After(at) {
		return true
	}
	return c.CreatedAt.Equal(at) && i > base
}

// releasedAfter は、基準のコメントより後に、ownerID を `from` に持つ released があるかを返す。
//
// **released の照らし方はこの1つにまとめる**（issue #369。7周目のレビューの残り）。
// 照らすのは `from`（外された側）である。期限切れの released を書くのは他の continuo なので、
// 書いた側の `owner_id` では照らせない。
//
// comments: issue に付いているコメントの全件（立場で絞ったあとのもの）。
// base: 基準のコメント（hold）の並びの位置。
// at: 基準のコメントの作成時刻。
// ownerID: 照らす持ち主の ULID。
// 戻り値の1つ目: そういう released があれば true。
// 戻り値の2つ目: そのうち1件でも、持ち主自身（`owner_id` も ownerID）が書いたものなら true（自分から手放した）。
func releasedAfter(comments []CommentView, base int, at time.Time, ownerID string) (bool, bool) {
	if ownerID == "" {
		return false, false
	}
	found, byOwner := false, false
	for i, c := range comments {
		if !commentAfter(c, i, at, base) {
			continue
		}
		if r, ok := ParseReleased(c.Body); ok && r.From == ownerID {
			found = true
			if r.OwnerID == ownerID {
				byOwner = true
			}
		}
	}
	return found, byOwner
}

// NeedsTrustCheck は、そのコメントの投稿者の立場を確かめてから数えるべきかを返す（計画の「投稿者の立場」）。
//
// **確かめるのは、入札・hold・released・進捗報告のうち、自分のログイン名以外が書いたものだけである。**
// 同じログイン名で書かれた印（同じ GitHub アカウントの別の continuo・エージェント・人間）は確かめずに数える。
//
// c: コメント。
// selfLogin: この continuo が使っている gh の持ち主のログイン名。**空ならすべての印を確かめる。**
// 戻り値: 確かめるべきなら true。
func NeedsTrustCheck(c CommentView, selfLogin string) bool {
	if !IsMarked(c.Body) && !IsProgressReport(c.Body) {
		return false
	}
	self := strings.TrimSpace(selfLogin)
	return self == "" || !strings.EqualFold(strings.TrimSpace(c.Author), self)
}

// IsProgressReport は、そのコメントがエージェントの進捗報告かを返す（設計 5-3j / 5-3l）。
//
// **持ち回りの期限を進めてよいのは、これが真になるコメントだけである。**
//
// **投稿者は見ない。**呼ぶ側（`AssessHold`）が「いちばん新しい hold より後に書かれたもの」で絞る。
//
// **印が本文のどこかに在れば真とする。****組み込みのプロンプトが
// エージェント自身に使わせている見つけ方（`.body | contains("<!-- continuo:progress -->")`）と
// 揃えるためである。**Go 側だけを厳しくすると、**エージェントは自分の進捗報告だと思って
// 書き足し続けているのに continuo が数えず、生きている担当が18時間で外れる。**
//
// **人間がこの印を書いても構わない**（2026-09-03 に人間が判断した）。
// そのコメントのぶん死活確認が効かなくなるだけであり、
// **印で絞らずに投稿者だけで数えて死活確認そのものを失うほうが重い。**
//
// body: コメント本文。
// 戻り値: 進捗報告の印を含んでいれば true。
func IsProgressReport(body string) bool {
	return strings.Contains(body, config.ProgressMarker)
}

// StartsAsProgressReport は、そのコメントが途中経過の報告として書き出されたかを返す
// （issue #178）。
//
// **見るのは本文の先頭にある印の並びだけである。**組み込みのプロンプトは
// `<!-- continuo:agent -->` の次の行に進捗報告の印を書かせており（設計 5-3j の段2b）、
// **エージェント自身の見つけ方（`.body | startswith(…)`）と同じ位置を見る。**
//
// **`IsProgressReport` と使い分ける。**あちらは印が本文のどこかに在れば真であり、
// **持ち回りの死活の判定はそれでよい**（設計 5-3l。厳しくすると生きている担当が外れる）。
// **こちらを緩くしてはならない。**
//
// **緩くすると何が起きるか。****成果の報告が印を引用しただけで、途中経過として捨てられる。**
// continuo は「書かれていない」と判定してセッションを復元し、
// **2度目も引用されれば `failure_state` へ落として人間へ渡す。**
// **書いてあるのに、書かなかったことにされる。**
// **印について説明する報告ほど起きやすい**（この判定を足した issue #178 の作業で実際に起きた）。
//
// body: コメント本文。
// 戻り値: 先頭の印の並びに進捗報告の印があれば true。
func StartsAsProgressReport(body string) bool {
	return leadingMarkersInclude(body, config.ProgressMarker)
}

// StartsAsPlan は、そのコメントが計画として書き出されたかを返す（設計 5-3q）。
//
// **見るのは本文の先頭にある印の並びだけである**（`StartsAsProgressReport` と同じ）。
// 手順のスキル「writing-plan」は、計画のコメントの2行目に計画の印を書かせている（issue #288 の前は組み込みの指示書の「計画を書き、レビューを受ける」）。
//
// **本文のどこかに印が在るかで見てはならない。**成果の報告が計画の印について書いただけで
// 「成果の報告ではない」とされ、continuo はセッションを復元して書かせ直し、
// **2度目も同じなら `failure_state` へ落とす。**書いてあるのに、書かなかったことにされる。
//
// body: コメント本文。
// 戻り値: 先頭の印の並びに計画の印があれば true。
func StartsAsPlan(body string) bool {
	return leadingMarkersInclude(body, config.PlanMarker)
}

// leadingMarkersInclude は、本文の先頭にある印の並びに marker があるかを返す。
//
// body: コメント本文。
// marker: 探す印（行頭がこの文字列で始まる行を、その印の行とみなす）。
// 戻り値: 先頭の印の並びに marker の行があれば true。
func leadingMarkersInclude(body, marker string) bool {
	// **本文全体の先頭の空白だけを落とす。**`Comment.IsAgent` は
	// `strings.TrimSpace(body)` してから印を見るので（internal/tracker の `FetchComments`）、
	// **落とさないと2つの判定がずれる。**本文の先頭に空白が1つあるだけで、
	// **進捗報告が「この run の成果の報告」として数えられ、issue #178 がその形で直らない。**
	//
	// **落とす文字は `unicode.IsSpace` で揃える。**`strings.TrimLeft(body, " \t\r\n")` では狭い。
	// **`TrimSpace` は全角空白（U+3000）や NBSP（U+00A0）も落とす**ので、
	// **日本語で書く利用者がいちばん踏みやすい全角空白で、2つの判定がずれる。**
	//
	// **行ごとの字下げは落とさない。**落とすと、4桁字下げしたコード片での引用が
	// また「印の行」として通る（下の HasPrefix を見よ）。
	body = strings.TrimLeftFunc(body, unicode.IsSpace)
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			// **空行では止めない。**印と印のあいだに空行を挟む書き方がありうる。
			continue
		}
		// **字下げした行は、名乗りではない。**行頭ちょうどの `<!--` だけを見る。
		// **4桁の字下げは、組み込みのプロンプトが囲みの外で印を「見せる」ときの書き方である**
		// （internal/prompt の stripComments が、その形と囲みの中の行を落とさずに残している）。
		// **字下げを許すと、印について説明する成果の報告が、いちばん起きやすい形で捨てられる。**
		if !strings.HasPrefix(line, commentOpen) {
			// **本文が始まった。**ここから先の印は、引用であって名乗りではない。
			return false
		}
		// **行そのものが印で始まっていること。**行の途中に現れる印は名乗りではない。
		// **`Contains` では、印を引用した HTML のコメントの行が真になる。**
		// 例: `<!-- この報告に <!-- continuo:progress --> は付けていません -->` は、
		// 行頭が `<!--` で、印を文字列として含む。**書いてあるのに「書かれていない」と
		// 判定され、復元が走り、2度目も同じなら `failure_state` へ落ちる**（issue #178 の再発）。
		if strings.HasPrefix(line, marker) {
			return true
		}
	}
	return false
}

// commentOpen は HTML のコメントの開きである。
//
// **この判定は「印が HTML のコメントである」ことを前提にしている。**
// 進捗報告の印（`config.ProgressMarker`）は固定なので前提は崩れないが、
// **エージェントの印（`tracker.comments.marker`）は設定で変えられ、形を縛る検査が無い。**
// `marker: "[continuo-agent]"` のような値にすると、成果の報告の1行目が `<!--` で始まらず、
// `StartsAsProgressReport` は必ず偽を返す。**その利用者では issue #178 の直しが効かない。**
//
// **ただし、その利用者は既に別のところで壊れている。**システムプロンプトと手順のスキルは
// `<!-- continuo:agent -->` を文字列で埋め込んでおり、設定した marker を使っていない。
// **設定した marker を組み込みへ届ける道ができたときに、ここも見直すこと。**
//
// **同じ前提に立つ定数が、他に2つある。**印の形を変えるときは3つとも動かすこと。
//
//	[internal/prompt/prompt.go](../prompt/prompt.go) の commentOpen / commentClose
//	[internal/orchestrator/prompt.go](../orchestrator/prompt.go) の commentOpenMarker / commentCloseMarker
const commentOpen = "<!--"

// CollectBids は、コメントの全件から入札を拾う（設計 3-77a）。
//
// **`Bid.Author` には投稿者を渡す**（設計 3-77-0）。**持ち回りで参加者を見分ける値である。**
// **本文の JSON からは取らない。**本文は第三者にも書けるので、
// **他の continuo のログイン名を騙られると、騙られたほうは `HasBidBy` が真になって
// その回は入札しない。**GitHub が付ける投稿者は騙れない。
//
// **`Bid.PostedAt` には作成時刻を渡す。更新時刻は使わない**（設計 5-3k）。
// **入札の締め切りと勝敗は、この時刻で決まる。**編集で動かせるようにすると、
// **負けた continuo が、あとから自分の入札を「新しく」できる。**
//
// comments: issue に付いているコメントの全件。
// 戻り値: 読めた入札（コメントの並び順のまま）。**投稿者の分からないものは1件も入らない。**
func CollectBids(comments []CommentView) []Bid {
	out := make([]Bid, 0, len(comments))
	for _, c := range comments {
		if b, ok := ParseBid(c.Body, c.Author, c.CreatedAt); ok {
			out = append(out, b)
		}
	}
	return out
}

// ParseReleased はコメント本文から released を読む（設計 3-77c）。
//
// **`owner_id` と `from` の無い released は数えない**（issue #369。前の版の continuo が書いたもの）。
//
// body: コメント本文。
// 戻り値の1つ目: 読み取った released。
// 戻り値の2つ目: released として読めれば true。
func ParseReleased(body string) (Released, bool) {
	payload, ok := payloadAfterMarker(body, config.HandoffReleasedMarker)
	if !ok {
		return Released{}, false
	}
	var r Released
	if err := json.Unmarshal([]byte(payload), &r); err != nil {
		return Released{}, false
	}
	if !IsOwnerID(r.OwnerID) || !IsOwnerID(r.From) {
		return Released{}, false
	}
	return r, true
}

// LatestReleasedFrom は、コメントの全件から、ownerID を `from` に持ついちばん新しい released を拾う（設計 3-77c）。
//
// **担当を外された continuo が「何が起きたか」を記録に残すために読む。**
// **新しいかどうかは作成時刻で見る。更新時刻は使わない**（設計 5-3k）。
//
// comments: issue に付いているコメントの全件。
// ownerID: 外された continuo の ULID。
// 戻り値の1つ目: いちばん新しい released。
// 戻り値の2つ目: 1件でもあれば true。
func LatestReleasedFrom(comments []CommentView, ownerID string) (Released, bool) {
	var latest Released
	var latestAt time.Time
	found := false
	for _, c := range comments {
		r, ok := ParseReleased(c.Body)
		if !ok || ownerID == "" || r.From != ownerID {
			continue
		}
		if !found || !c.CreatedAt.Before(latestAt) {
			latest = r
			latestAt = c.CreatedAt
			found = true
		}
	}
	return latest, found
}

// RoundStart は、いまの回が始まりうるいちばん早い時刻を返す（設計 3-77e）。
//
// **前の回は hold か released で終わっている。**hold は勝った機械が担当continuo になったときに、
// released は期限の切れた担当を外したときに書かれる。
// **どちらかが現れた時点で、それより前の入札は前の回のものである。**
//
// **これが無いと、次の回が始まらない。**入札は1回ごとに新しいコメントを書くので、
// **前の回の入札は issue に残り続ける。**締め切りをその古い入札から数え続けると、
// 締め切りは常に過ぎたことになり、**担当が永久に決まらない。**
//
// **時刻はコメントの作成時刻で見る。**入札の JSON の `at` は投稿者が自分で書いた値なので、
// **時計を戻せば回の区切りを跨げてしまう。**
//
// **更新時刻も使わない**（設計 5-3k）。使うと、**古い hold を1文字編集するだけで区切りが未来へ動き、
// 締め切りが永久に来ず、担当が決まらなくなる。**
//
// comments: issue に付いているコメントの全件。
// 戻り値の1つ目: いちばん新しい hold か released の作成時刻。
// 戻り値の2つ目: どちらかが1件でもあれば true。
func RoundStart(comments []CommentView) (time.Time, bool) {
	var latest time.Time
	found := false
	for _, c := range comments {
		if !endsRound(c.Body) {
			continue
		}
		if !found || c.CreatedAt.After(latest) {
			latest = c.CreatedAt
			found = true
		}
	}
	return latest, found
}

// endsRound は、そのコメントが入札の回を閉じるものかを返す。
//
// **入札の印は数えない。**入札は回を閉じない（回を開くものである）。
// **`owner_id` の無い hold と released も数えない**（`ParseHold` と `ParseReleased` が落とす）。
//
// body: コメント本文。
// 戻り値: hold か released として読めれば true。
func endsRound(body string) bool {
	if _, ok := ParseHold(body); ok {
		return true
	}
	_, ok := ParseReleased(body)
	return ok
}

// HasBidBy は、その continuo が既に入札を書いているかを返す。
//
// **書いていれば、締め切りまで待つだけである。**入札のたびに新しいコメントを書くので、
// **これを見ないと巡回のたびに入札が1件ずつ増える。**
//
// bids: その issue に付いている入札。
// ownerID: 調べる continuo の ULID（issue #369）。
// 戻り値の1つ目: その continuo が最後に書いた入札。
// 戻り値の2つ目: 1件でもあれば true。
func HasBidBy(bids []Bid, ownerID string) (Bid, bool) {
	var latest Bid
	found := false
	for _, b := range bids {
		if ownerID == "" || b.OwnerID != ownerID {
			continue
		}
		if !found || b.PostedAt.After(latest.PostedAt) {
			latest = b
			found = true
		}
	}
	return latest, found
}

// FormatReleased は released のコメントの本文を組み立てる（設計 3-77c）。
//
// **JSON の下に、人間が読む2行を置く。**issue を開いた人が、何が起きたのかと
// 「その branch へ push してはならない」ことを、issue の上だけで読めるようにする。
//
// **引き継ぐ continuo は書かない。**外すのは入札をやり直す前なので、
// そのとき勝つ continuo はまだ決まっていない（設計 3-77c）。
// **散文には外された側の表示名ではなく `from`（ULID）を出す。**外した側は相手の呼び名を知らない。
//
// r: 書く released。
// 戻り値: 印を先頭に置いたコメント本文。
func FormatReleased(r Released) string {
	// **自分から手放したとき（`owner_id` と `from` が同じ）は、表示名で書く。**
	// 他の continuo が外したときは、外した側は相手の呼び名を知らないので ULID のまま書く。
	from := r.From
	if r.OwnerID == r.From && strings.TrimSpace(r.Owner) != "" {
		from = r.Owner
	}
	switch r.Reason {
	case ReleaseReasonHandedOver, ReleaseReasonHandedOverDirectChat:
		// **担当continuo は空ではなく、別の continuo に移っている**（issue #369）。1行目から変える。
		// **欄が空のまま別の continuo の hold が新しいときは、そう書く**（「別の continuo の選択肢」とは書かない）。
		// **値が continuo の選択肢でないときも、そう書く**（issue #369 実装レビュー3周目。手を離すと決めたあと、
		// released を書くまでに人間が選択肢でない値へ書き換えたとき）。
		head := i18n.T(i18n.KeyHandoffReleasedHandedOverHead, from)
		switch {
		case r.EmptyValue:
			head = i18n.T(i18n.KeyHandoffReleasedHandedOverEmptyHead, from)
		case r.NotContinuoValue:
			head = i18n.T(i18n.KeyHandoffReleasedHandedOverNotContinuoHead, from)
		}
		return config.HandoffReleasedMarker + "\n" + marshalLine(r) + "\n\n" +
			head + "\n" + handedOverDetail(r) + "\n"
	case ReleaseReasonHoldWithdrawn:
		// **着手していない。欄にも触っていない**（issue #369）。hold を書いた直後に担当continuo の値が
		// 別の continuo へ移った。「担当continuo は空になりました」も「push しないでください」も当たらない。
		return config.HandoffReleasedMarker + "\n" + marshalLine(r) + "\n\n" +
			i18n.T(i18n.KeyHandoffReleasedHoldWithdrawn, from) + "\n"
	}
	var second string
	switch r.Reason {
	case ReleaseReasonWeeklyWaitLimit:
		// **自分から手放した側は、その直前に `workspace_hooks.after_run` を走らせている**
		// （設計 3-27 の段1）。**そこに `git push` を書いている人は、もう push が済んでいる。**
		// **「push しないでください」を出すと、push した本人がそう書くことになる。**
		second = i18n.T(i18n.KeyHandoffReleasedWeeklyWaitLimit, from)
	case ReleaseReasonWeeklyWaitLimitNoPush:
		// **`after_run` が走らなかった。**remote に続きが入っていない可能性がある。
		second = i18n.T(i18n.KeyHandoffReleasedWeeklyWaitLimitNoPush, from)
	case ReleaseReasonWeeklyWaitLimitNotStarted:
		// **Claude Code も `after_run` も走らせていない**（issue #262）。使用率100%で起動できなかった。
		// **この case を落とすと `default` の「push しないでください」になり、手放した本人がそう書くことになる。**
		second = i18n.T(i18n.KeyHandoffReleasedWeeklyWaitLimitNotStarted, from)
	default:
		// **理由が空なら、他の機械に外された側である**（設計 3-77c）。
		second = i18n.T(i18n.KeyHandoffReleasedDoNotPush, from)
	}
	return config.HandoffReleasedMarker + "\n" + marshalLine(r) + "\n\n" +
		i18n.T(i18n.KeyHandoffReleasedReassign) + "\n" + second + "\n"
}

// handedOverDetail は、引き継ぎで手を離した released の2行目を作る（issue #369）。
//
//	direct chat                … push したかは確かめていない。worktree は残した
//	片付けた                   … 先端は push 済み。worktree は片付けた
//	残した（push 済み）         … 先端は push 済み。worktree は残した（理由）
//	残した（push していない）   … branch と短い hash、worktree を残したこと、前の担当のディレクトリで abandon を叩くこと
//	worktree が分からない       … worktree には触らず、push したかも確かめていない
func handedOverDetail(r Released) string {
	head := r.Head
	if head == "" {
		head = "-"
	}
	switch {
	case r.Reason == ReleaseReasonHandedOverDirectChat:
		return i18n.T(i18n.KeyHandoffReleasedHandedOverDirectChat, r.Branch)
	case r.Worktree == "":
		// **worktree のパスが分からない run から手を離した**（issue #369 実装レビュー4周目）。worktree には触っていない。
		return i18n.T(i18n.KeyHandoffReleasedHandedOverNoWorktree, r.Branch)
	case r.Worktree == WorktreeRemoved:
		return i18n.T(i18n.KeyHandoffReleasedHandedOverRemoved, r.Branch, head)
	case r.Pushed == PushedYes:
		return i18n.T(i18n.KeyHandoffReleasedHandedOverKeptPushed, r.Branch, head, r.KeptReason)
	default:
		return i18n.T(i18n.KeyHandoffReleasedHandedOverKept, r.Branch, head, r.KeptReason, r.IssueURL)
	}
}
