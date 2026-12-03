// **持ち回りで担当を見分ける値の検査である**（設計 3-77b。issue #369）。
//
// **見張っているのは次の点である。**
//
//	担当は担当continuo の欄の値（ULID）で決める      … assignee もログイン名も読まない
//	印は `owner_id` を持つものだけを数える            … 前の版の continuo が書いた印は数えない
//	生きた hold は issue に多くて1つ                  … いちばん新しい hold だけを見る
//	立場を確かめるのは自分のログイン名以外の印だけ    … 同じアカウントの別の continuo の印は確かめずに数える
package handoff_test

import (
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
)

// 目的: 欄が自分の選択肢なら、自分の生きた hold があるときは hold を書き直さずに着手へ進むことを確認する
// （設計 3-77b）。
//
// **書き直すと、巡回のたびに hold のコメントが1件ずつ増える。**
//
// 与える情報: 欄は自分。hold は自分のものとして1時間前に書かれている。
// 成功条件: ActionProceed で、NeedHold が偽であること。
func TestAssess_自分の生きたholdがあればholdを書き直さない(t *testing.T) {
	now := at()

	got := handoff.Assess(handoff.Situation{
		ValueSet: true, ValueOwnerID: selfID,
		Comments:    []handoff.CommentView{holdComment(selfID, now.Add(-time.Hour))},
		SelfID:      selfID,
		Now:         now,
		IdleTimeout: idleTimeout,
	})
	if got.Action != handoff.ActionProceed {
		t.Fatalf("判定が違う: got %v, want %v", got.Action, handoff.ActionProceed)
	}
	if got.NeedHold {
		t.Error("自分の生きた hold があるのに、hold を書き直そうとしている")
	}
	if got.OwnerID != selfID {
		t.Errorf("担当の ULID が違う: got %q, want %q", got.OwnerID, selfID)
	}
}

// 目的: 欄が自分の選択肢なら、自分の hold が期限を過ぎていても自分から担当を奪わず、
// hold を書き直して着手へ進むことを確認する（設計 3-77b）。
//
// **ここが効かないと、進捗報告を18時間書かなかった自分の run を、自分で外しにいく。**
// **書き直した hold から期限の時計が数え直しになる。**
//
// 与える情報: 欄は自分。自分の hold は19時間前で、進捗報告も1件も無い。
// 成功条件: ActionProceed で、NeedHold が真であること（**ActionRelease になってはならない**）。
func TestAssess_自分の担当は期限を過ぎても外さずholdを書き直す(t *testing.T) {
	now := at()
	stale := now.Add(-idleTimeout - time.Minute)

	got := handoff.Assess(handoff.Situation{
		ValueSet: true, ValueOwnerID: selfID,
		Comments:    []handoff.CommentView{holdComment(selfID, stale)},
		SelfID:      selfID,
		Now:         now,
		IdleTimeout: idleTimeout,
	})
	if got.Action != handoff.ActionProceed {
		t.Fatalf("自分の担当を自分で外そうとしている: got %v, want %v", got.Action, handoff.ActionProceed)
	}
	if !got.NeedHold {
		t.Error("期限の切れた自分の hold のまま着手しようとしている（hold を書き直さない）")
	}
}

// 目的: 欄が自分の選択肢でも、生きた hold が他の持ち主のものなら着手しないことを確認する
// （設計 3-77b の表の1行目・3-77c の引き継ぎ）。
//
// **引き継ぎの途中である。**前の担当の push を待ってから remote の branch を取り込まないと、
// 前の担当の最後の commit が失われる。
//
// **released が書かれるか、期限を過ぎれば着手する。**前の担当の機械が落ちていても、いつかは進む。
//
// 与える情報: 欄は自分。他の持ち主の hold が1時間前に書かれている状況と、
// それに released（from=その持ち主）が付いた状況と、その hold が期限切れの状況。
// 成功条件: 1つ目は ActionWaitPrevious で OwnerID が前の持ち主。
// 2つ目と3つ目は ActionProceed で NeedHold が真。
func TestAssess_欄が自分でも前の担当の生きたholdがあれば待つ(t *testing.T) {
	now := at()
	fresh := now.Add(-time.Hour)
	stale := now.Add(-idleTimeout - time.Minute)

	waiting := handoff.Assess(handoff.Situation{
		ValueSet: true, ValueOwnerID: selfID,
		Comments:    []handoff.CommentView{holdComment(otherID, fresh)},
		SelfID:      selfID,
		Now:         now,
		IdleTimeout: idleTimeout,
	})
	if waiting.Action != handoff.ActionWaitPrevious {
		t.Fatalf("前の担当の生きた hold があるのに待たない: got %v, want %v",
			waiting.Action, handoff.ActionWaitPrevious)
	}
	if waiting.OwnerID != otherID {
		t.Errorf("待っている相手の ULID が違う: got %q, want %q", waiting.OwnerID, otherID)
	}

	for _, c := range []struct {
		name     string
		comments []handoff.CommentView
	}{
		{
			name: "前の担当がreleasedを書いた",
			comments: []handoff.CommentView{
				holdComment(otherID, fresh),
				releasedCommentBy(otherID, otherID, fresh.Add(time.Minute)),
			},
		},
		{
			name:     "前の担当のholdが期限切れ",
			comments: []handoff.CommentView{holdComment(otherID, stale)},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := handoff.Assess(handoff.Situation{
				ValueSet: true, ValueOwnerID: selfID,
				Comments:    c.comments,
				SelfID:      selfID,
				Now:         now,
				IdleTimeout: idleTimeout,
			})
			if got.Action != handoff.ActionProceed {
				t.Fatalf("判定が違う: got %v, want %v", got.Action, handoff.ActionProceed)
			}
			if !got.NeedHold {
				t.Error("前の担当から引き継ぐのに hold を書かない")
			}
		})
	}
}

// 目的: 欄が空でも、自分の生きた hold があれば担当を続けることを確認する（設計 3-77b の表の3行目）。
//
// **選択肢が一瞬消えて欄が空になっても、担当は移らない。**ここが効かないと、
// 動いている自分の run を残したまま入札をやり直し、別の continuo が同じ issue を始める。
//
// 与える情報: 欄は空。自分の hold が1時間前に書かれている。
// 成功条件: ActionProceed で、NeedHold が偽であること。
func TestAssess_欄が空でも自分の生きたholdがあれば続ける(t *testing.T) {
	now := at()
	got := handoff.Assess(handoff.Situation{
		Comments:    []handoff.CommentView{holdComment(selfID, now.Add(-time.Hour))},
		SelfID:      selfID,
		Now:         now,
		IdleTimeout: idleTimeout,
	})
	if got.Action != handoff.ActionProceed {
		t.Fatalf("判定が違う: got %v, want %v", got.Action, handoff.ActionProceed)
	}
	if got.NeedHold {
		t.Error("自分の生きた hold があるのに、hold を書き直そうとしている")
	}
}

// 目的: 生きた hold が「いちばん新しい hold（持ち主を問わない）」だけであることを確認する（設計 3-77b）。
//
// **古い hold の持ち主は、新しい hold が書かれた時点で担当ではなくなる。**
// 持ち主ごとに最新の hold を探すと、1つの issue に生きた hold が2つでき、2台が同時に着手する。
//
// 与える情報: 自分の hold（2時間前）のあとに、他の持ち主の hold（1時間前）がある状況。欄は空。
// 成功条件: ActionSkipHeld で OwnerID が他の持ち主。自分の hold は生きていないこと。
func TestAssessHold_いちばん新しいholdだけが生きる(t *testing.T) {
	now := at()
	comments := []handoff.CommentView{
		holdComment(selfID, now.Add(-2*time.Hour)),
		holdComment(otherID, now.Add(-time.Hour)),
	}

	got := handoff.Assess(handoff.Situation{
		Comments: comments, SelfID: selfID, Now: now, IdleTimeout: idleTimeout,
	})
	if got.Action != handoff.ActionSkipHeld || got.OwnerID != otherID {
		t.Fatalf("いちばん新しい hold の持ち主の担当になっていない: got %v / %q", got.Action, got.OwnerID)
	}

	st := handoff.AssessHold(comments, now, idleTimeout)
	if st.OwnedLiveBy(selfID) {
		t.Error("古い hold の持ち主を、生きた hold の持ち主と読んでいる")
	}
	if st.LiveOwner() != otherID {
		t.Errorf("生きた hold の持ち主が違う: got %q, want %q", st.LiveOwner(), otherID)
	}
	if st.LatestOwnedBy(selfID) {
		t.Error("古い hold の持ち主を、いちばん新しい hold の持ち主と読んでいる")
	}
}

// 目的: 同じ秒に書かれた hold が2件あれば、コメントの並びで後のものを新しいとすることを確認する
// （設計 3-77b。GitHub の時刻は秒どまり）。
//
// **機械ごとに違う hold を選ぶと、2台が「自分の担当」と読む。**
//
// 与える情報: 作成時刻が同じ hold 2件（先が自分、後が他の持ち主）。
// 成功条件: 後に並んだ他の持ち主の hold が生きた hold になること。
func TestAssessHold_同じ時刻なら後に並んだholdを採る(t *testing.T) {
	now := at()
	same := now.Add(-time.Hour)

	st := handoff.AssessHold([]handoff.CommentView{
		holdComment(selfID, same),
		holdComment(otherID, same),
	}, now, idleTimeout)
	if st.LiveOwner() != otherID {
		t.Errorf("同じ時刻の hold で、後に並んだものを採っていない: got %q, want %q", st.LiveOwner(), otherID)
	}
}

// 目的: 生きた hold を終わらせる released が「hold より後に書かれ、`from` がその持ち主」のものだけで
// あることを確認する（設計 3-77b の「生きた hold」）。
//
// **`from` で照らす。**期限切れの released を書くのは他の continuo なので、書いた側の `owner_id` では照らせない。
// **hold より前の released を数えると、引き継いだ直後の新しい担当がその場で外れる。**
//
// 与える情報: 他の持ち主の hold（1時間前）と、次の released のどれか1件。
// 成功条件: 「後に書かれ from が持ち主」のものだけが hold を終わらせ（Released が真・Live が偽）、
// ほかは hold を生かしたままであること。
func TestAssessHold_releasedはholdより後でfromが持ち主のものだけ数える(t *testing.T) {
	now := at()
	held := now.Add(-time.Hour)

	for _, c := range []struct {
		name     string
		released handoff.CommentView
		before   bool
		want     bool
	}{
		{"後に書かれfromが持ち主で書いたのは他のcontinuo", releasedCommentBy(thirdID, otherID, held.Add(time.Minute)), false, true},
		{"後に書かれfromが持ち主で書いたのも持ち主", releasedCommentBy(otherID, otherID, held.Add(time.Minute)), false, true},
		{"同じ秒に後に並んだ", releasedCommentBy(thirdID, otherID, held), false, true},
		{"後に書かれたがfromが別のcontinuo", releasedCommentBy(otherID, thirdID, held.Add(time.Minute)), false, false},
		{"fromが持ち主だがholdより前", releasedCommentBy(thirdID, otherID, held.Add(-time.Minute)), true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			comments := []handoff.CommentView{holdComment(otherID, held), c.released}
			if c.before {
				comments = []handoff.CommentView{c.released, holdComment(otherID, held)}
			}
			st := handoff.AssessHold(comments, now, idleTimeout)
			if st.Released != c.want {
				t.Errorf("released の照らし方が違う: got Released=%v, want %v", st.Released, c.want)
			}
			if st.Live == c.want {
				t.Errorf("生きた hold の判定が違う: got Live=%v, want %v", st.Live, !c.want)
			}
			if st.LatestOwnedBy(otherID) == c.want {
				t.Errorf("LatestOwnedBy の判定が違う: got %v, want %v", st.LatestOwnedBy(otherID), !c.want)
			}
		})
	}
}

// 目的: 期限の時計が、いちばん新しい hold の後の進捗報告で進むことと、
// 期限が切れても LatestOwnedBy は真のままであることを確認する（設計 3-77b の「期限」と 3-77c）。
//
// **LatestOwnedBy は、前の担当が push してよいかの判定に使う。**期限が切れても、
// 他の continuo が released を書くまでは自分の hold のままである。
//
// 与える情報: 自分の hold が30時間前、進捗報告が20時間前（期限切れ）の状況と、
// 進捗報告が1時間前（期限内）の状況。
// 成功条件: 前者は Expired で Live が偽、LatestOwnedBy が真。後者は Live。
// どちらも LastActive が進捗報告の時刻であること。
func TestAssessHold_進捗報告で期限の時計が進む(t *testing.T) {
	now := at()
	held := now.Add(-30 * time.Hour)

	for _, c := range []struct {
		name     string
		progress time.Time
		live     bool
	}{
		{"進捗報告も古い", now.Add(-20 * time.Hour), false},
		{"進捗報告が新しい", now.Add(-time.Hour), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := handoff.AssessHold([]handoff.CommentView{
				holdComment(selfID, held),
				progressComment(selfLogin, c.progress, time.Time{}),
			}, now, idleTimeout)
			if !st.LastActive.Equal(c.progress) {
				t.Errorf("期限の起点が進捗報告の時刻になっていない: got %v, want %v", st.LastActive, c.progress)
			}
			if st.Live != c.live || st.Expired == c.live {
				t.Errorf("生きた hold の判定が違う: Live=%v Expired=%v, want Live=%v", st.Live, st.Expired, c.live)
			}
			if !st.LatestOwnedBy(selfID) {
				t.Error("released の無い自分の hold を、自分のものと読んでいない")
			}
		})
	}
}

// 目的: 前の版の continuo が書いた `owner_id` の無い印を、1つも数えないことを確認する（issue #369）。
//
// **数えると、持ち主の分からない hold が生きた hold として残り、欄が空の issue へ誰も入札しなくなる。**
// **持ち主の分からない入札が勝つと、どの continuo も着手しない。**
//
// 与える情報: 前の版の形（`assignee` や `host` だけを持つ）の hold・入札・released と、
// `owner_id` が ULID の形でない hold。
// 成功条件: どれも読めず、Assess は入札へ進み、RoundStart は区切りを返さないこと。
func TestParse_owner_idの無い古い印は数えない(t *testing.T) {
	now := at()
	oldHold := config.HandoffHoldMarker + "\n" +
		`{"host":"mac-studio","assignee":"` + selfLogin + `","branch":"continuo/octocat/hello-world/188",` +
		`"at":"2026-08-29T18:45:00+09:00"}`
	oldBid := config.HandoffBidMarker + "\n" +
		`{"host":"mac-studio","five_hour":87,"weekly":16,"score":190,"at":"2026-08-29T16:45:00+09:00"}`
	oldReleased := config.HandoffReleasedMarker + "\n" +
		`{"from":"` + otherLogin + `","branch":"continuo/octocat/hello-world/188","at":"2026-08-29T18:45:00+09:00"}`
	badIDHold := config.HandoffHoldMarker + "\n" +
		`{"owner_id":"01j9zk3m5n7p8q2r4s6t0v1w2x","branch":"x","at":"2026-08-29T18:45:00+09:00"}`

	if _, ok := handoff.ParseHold(oldHold); ok {
		t.Error("owner_id の無い hold を読んでいる")
	}
	if _, ok := handoff.ParseHold(badIDHold); ok {
		t.Error("owner_id が ULID の形でない hold を読んでいる")
	}
	if _, ok := handoff.ParseBid(oldBid, selfLogin, now); ok {
		t.Error("owner_id の無い入札を読んでいる")
	}
	if _, ok := handoff.ParseReleased(oldReleased); ok {
		t.Error("owner_id の無い released を読んでいる")
	}

	comments := []handoff.CommentView{
		{Author: selfLogin, Body: oldBid, CreatedAt: now.Add(-3 * time.Hour)},
		{Author: selfLogin, Body: oldHold, CreatedAt: now.Add(-2 * time.Hour)},
		{Author: selfLogin, Body: oldReleased, CreatedAt: now.Add(-time.Hour)},
		{Author: selfLogin, Body: badIDHold, CreatedAt: now.Add(-time.Minute)},
	}
	if got := handoff.Assess(handoff.Situation{
		Comments: comments, SelfID: selfID, Now: now, IdleTimeout: idleTimeout,
	}); got.Action != handoff.ActionBid || got.Hold.Found {
		t.Errorf("古い印を担当の根拠にしている: got %v（Hold.Found=%v）", got.Action, got.Hold.Found)
	}
	if bids := handoff.CollectBids(comments); len(bids) != 0 {
		t.Errorf("古い入札を数えている: %d 件", len(bids))
	}
	if _, ok := handoff.RoundStart(comments); ok {
		t.Error("古い hold と released を回の区切りに数えている")
	}
}

// 目的: released が `owner_id` と `from` の両方を ULID の形で持つときだけ読めることを確認する（issue #369）。
//
// **`from` が無いと、どの hold を終わらせる released なのかが分からない。**
// **`owner_id` が無いものは、前の版の continuo か人間が印だけ真似て書いたものである。**
//
// 与える情報: 両方ある・`from` だけ無い・`owner_id` だけ無い・`from` がログイン名の released。
// 成功条件: 両方あるものだけが読め、値が取れること。
func TestParseReleased_owner_idとfromが要る(t *testing.T) {
	for _, c := range []struct {
		name string
		json string
		want bool
	}{
		{"両方ある", `{"owner_id":"` + selfID + `","owner":"octocat-mac","from":"` + otherID + `","branch":"b","at":"2026-08-29T18:45:00+09:00"}`, true},
		{"fromが無い", `{"owner_id":"` + selfID + `","branch":"b","at":"2026-08-29T18:45:00+09:00"}`, false},
		{"owner_idが無い", `{"from":"` + otherID + `","branch":"b","at":"2026-08-29T18:45:00+09:00"}`, false},
		{"fromがログイン名", `{"owner_id":"` + selfID + `","from":"` + otherLogin + `","branch":"b","at":"2026-08-29T18:45:00+09:00"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, ok := handoff.ParseReleased(config.HandoffReleasedMarker + "\n" + c.json)
			if ok != c.want {
				t.Fatalf("読めるかが違う: got %v, want %v", ok, c.want)
			}
			if ok && (r.OwnerID != selfID || r.From != otherID || r.Owner != "octocat-mac") {
				t.Errorf("読んだ値が違う: got %+v", r)
			}
		})
	}
}

// 目的: FormatReleased が書いたものを ParseReleased で読み戻せることと、自分から手放したときだけ
// 人間が読む文に表示名を出すことを確認する（設計 3-77c）。
//
// **他の continuo が外したときは、外した側は相手の呼び名を知らないので ULID を出す。**
//
// 与える情報: 自分から手放した released（`owner_id` と `from` が同じ）と、他の continuo が外した released。
// 成功条件: どちらも読み戻せ、前者の文には表示名、後者の文には外された側の ULID が出ること。
func TestFormatReleased_読み戻しと人間が読む名前(t *testing.T) {
	self := handoff.Released{
		OwnerID: selfID, Owner: "octocat-mac", From: selfID, Branch: "b", At: at(),
		Reason: handoff.ReleaseReasonWeeklyWaitLimit,
	}
	other := handoff.Released{OwnerID: selfID, Owner: "octocat-mac", From: otherID, Branch: "b", At: at()}

	selfBody := handoff.FormatReleased(self)
	otherBody := handoff.FormatReleased(other)

	for _, c := range []struct {
		body string
		want handoff.Released
	}{{selfBody, self}, {otherBody, other}} {
		got, ok := handoff.ParseReleased(c.body)
		if !ok {
			t.Fatalf("書いた released を読み戻せない:\n%s", c.body)
		}
		if got.OwnerID != c.want.OwnerID || got.From != c.want.From || got.Reason != c.want.Reason {
			t.Errorf("読み戻した released が違う: got %+v, want %+v", got, c.want)
		}
	}
	prose := func(body string) string {
		if i := strings.Index(body, "\n\n"); i >= 0 {
			return body[i:]
		}
		return body
	}
	if !strings.Contains(prose(selfBody), "octocat-mac") {
		t.Errorf("自分から手放した文に表示名が出ていない:\n%s", selfBody)
	}
	if !strings.Contains(prose(otherBody), otherID) || strings.Contains(prose(otherBody), "octocat-mac") {
		t.Errorf("他の continuo が外した文に、外された側の ULID ではなく別の名前が出ている:\n%s", otherBody)
	}
}

// 目的: LatestReleasedFrom が `from` で絞り、作成時刻でいちばん新しいものを返すことを確認する（設計 3-77c）。
//
// 与える情報: from が自分の released 2件と、from が他の continuo の released 1件（いちばん新しい）。
// 成功条件: 自分で引くと、自分の2件のうち新しいほうが返ること。空の ULID では返らないこと。
func TestLatestReleasedFrom_fromで絞る(t *testing.T) {
	now := at()
	older := releasedCommentBy(otherID, selfID, now.Add(-3*time.Hour))
	newer := handoff.CommentView{
		Author: selfLogin,
		Body: handoff.FormatReleased(handoff.Released{
			OwnerID: thirdID, From: selfID, Branch: "newer", At: now.Add(-2 * time.Hour),
		}),
		CreatedAt: now.Add(-2 * time.Hour),
	}
	foreign := releasedCommentBy(selfID, otherID, now.Add(-time.Hour))

	got, ok := handoff.LatestReleasedFrom([]handoff.CommentView{older, newer, foreign}, selfID)
	if !ok {
		t.Fatal("自分を from に持つ released を見つけられない")
	}
	if got.Branch != "newer" || got.OwnerID != thirdID {
		t.Errorf("いちばん新しい自分の released を返していない: got %+v", got)
	}
	if _, ok := handoff.LatestReleasedFrom([]handoff.CommentView{older, newer, foreign}, ""); ok {
		t.Error("空の ULID で released を返している")
	}
}

// 目的: 入札の持ち主は JSON の `owner_id`、投稿者は GitHub が付けた投稿者から取ることを確認する（issue #369）。
//
// **同じ GitHub アカウントを複数の continuo が使ってよいので、投稿者では continuo を見分けられない。**
// 投稿者は立場の確かめ（`NeedsTrustCheck`）にだけ使う。
//
// 与える情報: 投稿者が同じで `owner_id` の違う入札2件と、投稿者の分からない入札1件。
// 成功条件: 投稿者の分かる2件が読め、それぞれの `owner_id` で見つかること。
func TestCollectBids_持ち主はowner_idから取る(t *testing.T) {
	created := at()
	body := func(id string) string {
		return config.HandoffBidMarker + "\n" +
			`{"owner_id":"` + id + `","five_hour":100,"weekly":100,"score":300,"at":"2026-08-29T16:45:00+09:00"}`
	}

	bids := handoff.CollectBids([]handoff.CommentView{
		{Author: selfLogin, Body: body(selfID), CreatedAt: created},
		{Author: selfLogin, Body: body(otherID), CreatedAt: created.Add(time.Minute)},
		{Author: "", Body: body(thirdID), CreatedAt: created.Add(2 * time.Minute)},
	})
	if len(bids) != 2 {
		t.Fatalf("入札の数が違う: got %d 件, want 2 件（投稿者の分からない1件は落とす）", len(bids))
	}
	for _, id := range []string{selfID, otherID} {
		b, ok := handoff.HasBidBy(bids, id)
		if !ok {
			t.Errorf("%s の入札が見つからない", id)
			continue
		}
		if b.Author != selfLogin {
			t.Errorf("投稿者が入っていない: got %q, want %q", b.Author, selfLogin)
		}
	}
	if _, ok := handoff.HasBidBy(bids, thirdID); ok {
		t.Error("投稿者の分からない入札を数えている")
	}
}

// 目的: 立場を確かめる対象が「印か進捗報告で、自分のログイン名以外が書いたもの」だけであることを確認する
// （設計 3-77-0 の「投稿者の立場」）。
//
// **同じログイン名の印を確かめに行くと、1台で動かしているだけで API を余計に叩く。**
// **自分のログイン名が分からないときは、全部の印を確かめる**（確かめずに数えると、第三者の印で担当が動く）。
//
// 与える情報: 印・進捗報告・ふつうのコメントを、自分・自分の大文字小文字違い・他人の投稿者で。
// 成功条件: 印か進捗報告で、投稿者が自分以外のものだけが真。自分のログイン名が空なら印は全部真。
func TestNeedsTrustCheck_自分以外が書いた印だけを確かめる(t *testing.T) {
	now := at()
	hold := holdComment(otherID, now).Body
	progress := progressComment(selfLogin, now, time.Time{}).Body

	for _, c := range []struct {
		name   string
		author string
		body   string
		self   string
		want   bool
	}{
		{"自分が書いたhold", selfLogin, hold, selfLogin, false},
		{"大文字の違う自分が書いたhold", strings.ToUpper(selfLogin), hold, selfLogin, false},
		{"他人が書いたhold", otherLogin, hold, selfLogin, true},
		{"他人が書いた進捗報告", otherLogin, progress, selfLogin, true},
		{"自分が書いた進捗報告", selfLogin, progress, selfLogin, false},
		{"他人が書いたふつうのコメント", otherLogin, "ここはどうなっていますか", selfLogin, false},
		{"自分のログイン名が分からない", selfLogin, hold, "", true},
		{"自分のログイン名が分からないふつうのコメント", selfLogin, "ふつうの文", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := handoff.NeedsTrustCheck(handoff.CommentView{Author: c.author, Body: c.body}, c.self)
			if got != c.want {
				t.Errorf("判定が違う: got %v, want %v", got, c.want)
			}
		})
	}
}
