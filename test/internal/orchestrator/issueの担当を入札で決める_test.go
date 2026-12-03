// {"RUCM-CFG-SHA256": "17d07831938be0fcaea0624ba453f3c3432ebf948cc4e4afdb835e4eb10b7cc9", "SOURCE": "docs/spec/usecases/particular_case/issueの担当を入札で決める.cfg.json"}
//
// **ユースケース記述「issueの担当を入札で決める」の経路に対応づけたテストである。**
// 関数名の `P001` などは、その記述の経路の番号である。経路の中身は 1行目の SOURCE の CFG に在る。
// **経路の全部には書かない。**同じ経路を別の観点で確かめるテストは、同じ番号を持つ。
// 巡回を何回か回すテストは、最初の巡回が通る経路の番号を持つ。
//
// **このファイルには、経路に対応するテストだけを置く。**経路に対応しないテストと補助関数は、
// 同じディレクトリの別のファイルに在る。
package orchestrator_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/ratelimit"
)

// {"RUCM-PATH": "P001"}
//
// Test_issueの担当を入札で決める_P001_勝ったら担当者になり入札とholdを1件ずつ書く は、基本フローを確かめる。
//
// 目的: 設計 3-77 の「担当continuo が空なら入札し、勝ったら自分の選択肢を担当continuo に書いて hold を書く」
// （issue #369 で担当者から担当continuo の欄へ移した）。
// 与える情報: 担当continuo が空の `Ready` の issue 1件と、ほかの continuo の入札は無い状態。
// 成功条件: 着手されること。入札のコメントと hold のコメントが1件ずつ増え、どちらの JSON にも自分の
// `owner_id` が入り、担当continuo が自分の選択肢になっていること。
func Test_issueの担当を入札で決める_P001_勝ったら担当者になり入札とholdを1件ずつ書く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())

	waitFor(t, 5*time.Second, "dispatch される", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 1
	})

	node := issueNode(188)
	bids := fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffBidMarker)
	if len(bids) != 1 {
		t.Fatalf("入札のコメントが1件ではない: %d 件", len(bids))
	}
	// **入札の JSON は `owner_id` で持ち主を名乗る**（issue #369）。同じアカウントを複数の continuo で
	// 使うことがあるので、投稿者では持ち主を見分けられない。
	if strings.Contains(bids[0].Body, `"host"`) {
		t.Errorf("入札の JSON に機械の名前の欄が残っている:\n%s", bids[0].Body)
	}
	if !strings.Contains(bids[0].Body, `"owner_id":"`+testSelfULID+`"`) {
		t.Errorf("入札の JSON に自分の owner_id が無い:\n%s", bids[0].Body)
	}
	if bids[0].Author != testGHLogin {
		t.Errorf("入札の投稿者が gh の持ち主になっていない: got %q, want %q", bids[0].Author, testGHLogin)
	}

	holds := fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)
	if len(holds) != 1 {
		t.Fatalf("hold のコメントが1件ではない: %d 件", len(holds))
	}
	if !strings.Contains(holds[0].Body, `"branch":"continuo/octocat/hello-world/188"`) {
		t.Errorf("hold に branch の名前が入っていない:\n%s", holds[0].Body)
	}
	if !strings.Contains(holds[0].Body, `"owner_id":"`+testSelfULID+`"`) {
		t.Errorf("hold の JSON に自分の owner_id が無い:\n%s", holds[0].Body)
	}

	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testSelfOption {
		t.Errorf("担当continuo が自分の選択肢になっていない: %q", got)
	}
}

// {"RUCM-PATH": "P002"}
//
// 目的: 入札に勝って担当continuo に自分の選択肢を書けても、hold のコメントを書けなかったら着手せず、
// 書いた値を空にし戻すことを確認する（設計 3-77g）。
//
// **hold を書けないまま着手を許すと、担当continuo は自分だが hold は無い状態が issue に残る。**
// **別の continuo からは生きた hold が見えず、期限の起点も無い。**
//
// 与える情報: 担当continuo が空の `Ready` の issue 1件。hold のコメント（`continuo:hold` で
// 始まるコメント）だけ投稿が失敗するようにした偽のトラッカー。
// 成功条件: 着手しないこと。入札のコメントは1件書かれるが hold は1件も書かれないこと。
// **担当continuo が空に戻り、`from` が自分の ULID の released のコメントが1件書かれる**こと。
func Test_issueの担当を入札で決める_P002_holdを書けなかったら担当者を消し戻して着手しない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.AllowLog("hold のコメントを書けないので、着手を見送って担当continuo の値を空にし戻します")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	fx.Tracker.SetPostErrorForMarker(config.HandoffHoldMarker,
		errors.New("hold のコメントの投稿に失敗しました（テスト用）"))

	fx.Orc.Tick(context.Background())

	if got := len(fx.Orc.RunningIdentifiers()); got != 0 {
		t.Fatalf("hold を書けなかったのに着手した: 実行中 %d 件", got)
	}

	node := issueNode(188)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffBidMarker)); got != 1 {
		t.Fatalf("入札のコメントが1件ではない: %d 件", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)); got != 0 {
		t.Errorf("投稿が失敗したはずの hold が書かれている: %d 件", got)
	}

	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != "" {
		t.Errorf("hold を書けなかったのに担当continuo が残っている（18時間塞がる）: %q", got)
	}

	released := fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffReleasedMarker)
	if len(released) != 1 {
		t.Fatalf("released のコメントが1件ではない: %d 件", len(released))
	}
	if !strings.Contains(released[0].Body, `"from":"`+testSelfULID+`"`) {
		t.Errorf("released の from が自分の ULID になっていない:\n%s", released[0].Body)
	}
}

// {"RUCM-PATH": "P005"}
//
// Test_issueの担当を入札で決める_P005_入札に負けたら担当者にならない は、勝者の決め方を確かめる。
//
// 目的: 設計 3-77 の「判定スコアがいちばん大きい機械が勝つ」。
// 与える情報: 判定スコアがこの continuo より大きい、ほかの continuo（`owner_id` を持つ）の入札が既に1件ある issue。
// 成功条件: 担当continuo に自分を書かず、着手もしないこと。hold のコメントも増えないこと。
func Test_issueの担当を入札で決める_P005_入札に負けたら担当者にならない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	node := issueNode(188)
	// **この機械の判定スコアは 270 である**（枠を読まない設定なので余裕値は 100 − マージン 10）。
	// それより大きい入札を、ほかの機械が先に書いてある状態にする。
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatBid(handoff.Bid{
		OwnerID: testOtherULID, Owner: testOtherOption,
		FiveHour: 100, Weekly: 100, Score: 300, At: time.Now(),
	}, testBidWindow), time.Now().Add(-time.Minute))

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)); got != 0 {
		t.Errorf("負けたのに hold を書いている: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != "" {
		t.Errorf("負けたのに担当continuo を書いている: %q", got)
	}
	if got := len(fx.Orc.RunningIdentifiers()); got != 0 {
		t.Errorf("負けたのに着手している: %d 件", got)
	}
}

// {"RUCM-PATH": "P006"}
//
// Test_issueの担当を入札で決める_P006_締め切りの前は担当者にならない は、締め切りの待ちを確かめる。
//
// 目的: 設計 3-77 の「締め切りは、入札が1件も無い issue への最初の投稿から bid_window_ms」。
// 与える情報: 締め切りを3分にした設定と、担当continuo が空の issue 1件。
// 成功条件: 入札のコメントは1件書かれるが、担当continuo は空のままで、着手もしないこと。
func Test_issueの担当を入札で決める_P006_締め切りの前は担当者にならない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{
		Mutate: func(cfg *config.Config) {
			cfg.Tracker.Provider.Handoff.BidWindowMs = 180000
		},
	})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())

	node := issueNode(188)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffBidMarker)); got != 1 {
		t.Fatalf("入札のコメントが1件ではない: %d 件", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)); got != 0 {
		t.Errorf("締め切り前なのに hold を書いている: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != "" {
		t.Errorf("締め切り前なのに担当continuo を書いている: %q", got)
	}
	if got := len(fx.Orc.RunningIdentifiers()); got != 0 {
		t.Errorf("締め切り前なのに着手している: %d 件", got)
	}
}

// {"RUCM-PATH": "P006"}
//
// Test_issueの担当を入札で決める_P006_古い入札が残っていても締め切りをまたいで担当者が決まる は、設計 3-77e を確かめる。
//
// 目的: **前の回の入札は issue に残り続ける**（入札は1回ごとに新しいコメントを書く）。
// それを数え続けると締め切りが常にその古い時刻から数えられ、**次の回が1度も始まらない。**
// **巡回のたびに入札のコメントだけが増え、担当者は永久に決まらない。**
//
// 与える情報: 締め切りを3分にした設定と、30分前に書かれたほかの機械の入札1件
// （判定スコアはこの機械より大きい **300**）。時計は手で進める。
// 成功条件: 巡回を3回行っても、**この機械の入札のコメントは1件だけ**であること。
// 締め切りを過ぎた巡回で担当continuo が自分の選択肢になり、hold が1件書かれ、着手されること。
func Test_issueの担当を入札で決める_P006_古い入札が残っていても締め切りをまたいで担当者が決まる(t *testing.T) {
	clock := newTestClock()
	fx := newFixture(t, fixtureOptions{
		Now: clock.Now,
		Mutate: func(cfg *config.Config) {
			cfg.Tracker.Provider.Handoff.BidWindowMs = 180000
		},
	})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	node := issueNode(188)
	// **終わった回の入札である。**締め切り（3分）にも決着の猶予（さらに3分）にも入らない。
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatBid(handoff.Bid{
		OwnerID: testOtherULID, Owner: testOtherOption,
		FiveHour: 100, Weekly: 100, Score: 300, At: clock.Now().Add(-30 * time.Minute),
	}, testBidWindow), clock.Now().Add(-30*time.Minute))

	// 1回目。**次の回を始める入札を1件書き、締め切りを待つ。**
	fx.Orc.Tick(context.Background())
	if got := len(ownBidsOf(fx, node)); got != 1 {
		t.Fatalf("1回目の巡回でこの continuo の入札が1件ではない: %d 件", got)
	}

	// 2回目（30秒後）。**締め切りの中なので、入札は増えない。**
	clock.Advance(30 * time.Second)
	fx.Orc.Tick(context.Background())
	if got := len(ownBidsOf(fx, node)); got != 1 {
		t.Fatalf("締め切りを待つあいだに入札が増えた: %d 件", got)
	}
	if got := len(fx.Orc.RunningIdentifiers()); got != 0 {
		t.Fatalf("締め切り前なのに着手している: %d 件", got)
	}

	// 3回目（締め切りの後）。**勝って担当者になる。**
	clock.Advance(4 * time.Minute)
	fx.Orc.Tick(context.Background())
	waitFor(t, 5*time.Second, "dispatch される", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 1
	})

	if got := len(ownBidsOf(fx, node)); got != 1 {
		t.Errorf("巡回のたびに入札が増えている: %d 件", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)); got != 1 {
		t.Errorf("hold のコメントが1件ではない: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testSelfOption {
		t.Errorf("担当continuo が自分の選択肢になっていない: %q", got)
	}
}

// {"RUCM-PATH": "P014"}
//
// Test_issueの担当を入札で決める_P014_枠を読めなくても自分が担当のissueには着手する は、巡回を打ち切っていないことを
// 確かめる（設計 3-77j。issue #173）。
//
// 目的: **枠を読めないだけで巡回を打ち切ってはならない。**打ち切ると、
// **この機械が既に担当者になっている issue まで着手されなくなる**（印が無いのでこの経路からしか
// 拾えない）。**期限切れの担当を外す経路も通らない。**
//
// 与える情報: usage API が 500 を返す。**担当continuo がこの continuo の `Ready` の issue が1件。**
// 成功条件: その issue が dispatch されること。
func Test_issueの担当を入札で決める_P014_枠を読めなくても自分が担当のissueには着手する(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	reader := newUsageReader(t, srv.URL, "CONTINUO_TEST_OAUTH_TOKEN_MINE")

	fx := newStubFixture(t, stubFixtureOptions{
		// **ログを溜める。**止めた理由が既定の水準で出ることを検査する（issue #173）。
		Logs:      true,
		RateLimit: reader,
		Mutate: func(cfg *config.Config) {
			cfg.RateLimit.Source = ratelimit.SourceOAuthUsageAPI
			cfg.RateLimit.PollIntervalMs = 1
			cfg.Trust.RequireRepoTrusted = false
		},
	})
	fx.Tracker.AddIssue(sampleIssue(191, "Ready"))
	fx.Tracker.SetAssigneeValueByName("PVTI_item191", testSelfOption)

	fx.Orc.Tick(context.Background())

	for _, v := range fx.Orc.RunViews() {
		if v.Identifier == "octocat/hello-world#191" {
			return
		}
	}
	t.Fatalf("既に自分が担当の issue にまで着手していない（枠を読めないだけで巡回を打ち切っている）:\n%s",
		fx.Logs.String())
}

// {"RUCM-PATH": "P014"}
//
// Test_issueの担当を入札で決める_P014_枠が逼迫していたら担当が自分のissueも起動せずにBlockedへ戻す は、
// 担当が自分の issue の着手の前に、レートリミットのマージンを見ることを確かめる（issue #262。設計 3-27a）。
//
// 目的: **以前は「担当が自分の issue には逼迫していても着手する」を固定していた**（設計 3-27。issue #173）。
// **人間の決定で変わった**（2026-10-05。「担当になっているが一度blockedなどになっている状態で、余裕%が0%以下なら、
// In Progressステータスなどに遷移しても新たにrunを開始せず即座にblockedに遷移する」）。
// **巡回を丸ごと打ち切らないことは変わらない**（同じ P014 の「枠を読めなくても自分が担当のissueには着手する」が固定する）。
// **止めるのは `handoffGate` が issue ごとに行う。**
//
// 与える情報: 1回目は 99% を返し、2回目以降は 500 を返す usage API（5時間の期間。リセットの時刻は null）。
// **担当continuo がこの continuo の `Ready` の issue が1件**（入札を要さない経路）。
// 成功条件: その issue に着手せず、Status が `Blocked` になり、担当continuo がこの continuo のままであること。
// **2回目以降に読めなくなっても、最後に読めてから30分以内なので、99% を使える値として判定に使う**
// （リセットの時刻を読めない期間も含む）。
func Test_issueの担当を入札で決める_P014_枠が逼迫していたら担当が自分のissueも起動せずにBlockedへ戻す(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads.Add(1) > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		body := map[string]any{"limits": []map[string]any{
			{"kind": "session", "percent": 99, "resets_at": nil, "severity": "normal"},
		}}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Errorf("偽の usage API が応答を書けません: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	reader := newUsageReader(t, srv.URL, "CONTINUO_TEST_OAUTH_TOKEN_STALE")

	fx := newStubFixture(t, stubFixtureOptions{
		Logs:      true,
		RateLimit: reader,
		Mutate: func(cfg *config.Config) {
			cfg.RateLimit.Source = ratelimit.SourceOAuthUsageAPI
			cfg.RateLimit.PollIntervalMs = 1
			cfg.Trust.RequireRepoTrusted = false
		},
	})
	fx.Tracker.AddIssue(sampleIssue(192, "Ready"))
	fx.Tracker.SetAssigneeValueByName("PVTI_item192", testSelfOption)

	// 1回目で 99% を読み、2回目からは読めなくなる。
	fx.Orc.Tick(context.Background())
	fx.Orc.Tick(context.Background())

	for _, v := range fx.Orc.RunViews() {
		if v.Identifier == "octocat/hello-world#192" {
			t.Fatalf("マージンを切っているのに、担当が自分の issue に着手しています:\n%s", fx.Logs.String())
		}
	}
	if got := fx.Tracker.StateOf("PVTI_item192"); got != "Blocked" {
		t.Errorf("Status = %q（Blocked を期待）:\n%s", got, fx.Logs.String())
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item192"); got != testSelfOption {
		t.Errorf("担当continuo を残していません: %q", got)
	}
}

// {"RUCM-PATH": "P020"}
//
// Test_issueの担当を入札で決める_P020_期限切れの担当を外してreleasedを書く は、設計 3-77c を確かめる。
//
// 目的: 「担当の hold から idle_timeout_ms を過ぎたら、担当continuo を空にして入札をやり直す」。
// 与える情報: 担当continuo がほかの continuo の選択肢で、その continuo の hold が19時間前にある issue。
// 成功条件: 担当continuo からその continuo が外れ、released のコメントが1件増え、
// **`from` が外した continuo の ULID で、引き継ぐ側は書いていない**こと。
func Test_issueの担当を入札で決める_P020_期限切れの担当を外してreleasedを書く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	valueIssue(fx, 188, "In Progress", testOtherOption)

	node := issueNode(188)
	old := time.Now().Add(-19 * time.Hour)
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption, Branch: "continuo/octocat/hello-world/188", At: old,
	}), old)

	fx.Orc.Tick(context.Background())

	released := fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffReleasedMarker)
	if len(released) != 1 {
		t.Fatalf("released のコメントが1件ではない: %d 件", len(released))
	}
	if !strings.Contains(released[0].Body, `"from":"`+testOtherULID+`"`) {
		t.Errorf("released の from が外した continuo の ULID になっていない:\n%s", released[0].Body)
	}
	if strings.Contains(released[0].Body, `"to":`) {
		t.Errorf("released に引き継ぐアカウントを書いている（この段では決まっていない）:\n%s", released[0].Body)
	}

	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got == testOtherOption {
		t.Errorf("期限切れの担当が外れていない: %q", got)
	}
}

// {"RUCM-PATH": "P020"}
//
// Test_issueの担当を入札で決める_P020_期限切れの担当を外したあと前の回の入札に負けない は、設計 3-77e を確かめる。
//
// 目的: **担当を外した直後は、前の回に勝った continuo の入札が必ず issue に残っている。**
// それを数えると、担当を外した continuo は毎回その入札に負ける。**担当continuo は誰にも書かれず、
// 巡回のたびに入札のコメントだけが増える。**この機能の主目的である「期限で担当を入れ替える」
// 経路が、そのままこの状態に入る。
//
// 与える情報: 担当continuo がほかの continuo で、その continuo の hold が19時間前、
// **その continuo が前の回に勝ったときの入札（判定スコア 300）がその1分前**にある issue。
// 成功条件: 担当が外れ、担当continuo が自分の選択肢になって着手すること。
func Test_issueの担当を入札で決める_P020_期限切れの担当を外したあと前の回の入札に負けない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	valueIssue(fx, 188, "In Progress", testOtherOption)

	node := issueNode(188)
	old := time.Now().Add(-19 * time.Hour)
	// **前の回の入札。**hold より前にあり、判定スコアはこの機械（270）より大きい。
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatBid(handoff.Bid{
		OwnerID: testOtherULID, Owner: testOtherOption,
		FiveHour: 100, Weekly: 100, Score: 300, At: old.Add(-time.Minute),
	}, testBidWindow), old.Add(-time.Minute))
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption, Branch: "continuo/octocat/hello-world/188", At: old,
	}), old)

	fx.Orc.Tick(context.Background())
	waitFor(t, 5*time.Second, "dispatch される", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 1
	})

	if got := len(ownBidsOf(fx, node)); got != 1 {
		t.Errorf("この continuo の入札が1件ではない: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testSelfOption {
		t.Errorf("前の回の入札に負けて担当continuo になれていない: %q", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffHoldMarker)); got != 2 {
		t.Errorf("hold のコメントが2件（前の回とこの回）ではない: %d 件", got)
	}
}

// {"RUCM-PATH": "P036"}
//
// Test_issueの担当を入札で決める_P036_期限内の他人の担当には入札もしない は、設計 3-77b の表の1行を確かめる。
//
// 目的: 「担当continuo が他の continuo ＋ その hold あり ＋ 期限内」は触らない（入札もしない）。
// 与える情報: 担当continuo がほかの continuo で、その continuo の hold が1時間前にある issue。
// 成功条件: 入札も hold も1件も増えず、担当continuo が変わらないこと。
func Test_issueの担当を入札で決める_P036_期限内の他人の担当には入札もしない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	valueIssue(fx, 188, "In Progress", testOtherOption)

	node := issueNode(188)
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption, Branch: "continuo/octocat/hello-world/188", At: time.Now(),
	}), time.Now().Add(-time.Hour))

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffBidMarker)); got != 0 {
		t.Errorf("期限内の他人の担当に入札している: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testOtherOption {
		t.Errorf("担当continuo が変わっている: %q", got)
	}
}

// {"RUCM-PATH": "P038"}
//
// Test_issueの担当を入札で決める_P038_holdの無い担当は奪わない は、設計 3-77b の表の
// 「担当continuo が他の continuo で hold が無い」を確かめる。
//
// 目的: **期限切れで外すのは、担当continuo の持ち主の hold が期限を過ぎたときだけである。**
// hold が無ければ期限の起点が無いので、continuo は取り上げない（人間が選択肢を選んだ直後もこの形になる）。
// 与える情報: 担当continuo がほかの continuo で、hold のコメントが1件も無い issue
// （**進捗のコメントは1年前**。期限だけで判定していれば奪ってしまう）。
// 成功条件: 入札も hold も released も増えず、担当continuo が変わらないこと。
func Test_issueの担当を入札で決める_P038_holdの無い担当は奪わない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	valueIssue(fx, 188, "In Progress", testOtherOption)

	node := issueNode(188)
	fx.Tracker.AddCommentBy(node, rivalLogin, "去年書いた進捗", time.Now().Add(-365*24*time.Hour))

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, "")); got != 0 {
		t.Errorf("hold の無い担当の issue へ持ち回りのコメントを書いている: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testOtherOption {
		t.Errorf("hold の無い担当を取り上げている: %q", got)
	}
}

// {"RUCM-PATH": "P038"}
//
// 目的: 人間が担当continuo を別の continuo へ付け替えた issue を、前の担当の古い hold を根拠に
// 取り上げないことを確認する（設計 3-77b の「期限切れ」）。
//
// **hold のコメントは、担当が移っても入札の回が変わっても消えない。**
// **期限切れで外してよいのは、いちばん新しい hold の持ち主が担当continuo の持ち主と同じときだけである。**
// 持ち主で絞らないと、issue のどこかに期限切れの hold が1件あるだけで、付け替えたばかりの担当が外される。
//
// 与える情報: いまの担当continuo は3つ目の continuo。issue には、別の continuo（testOtherULID）
// が20時間前に書いた hold が1件残っている。人間の最後のコメントは19時間前。
// 成功条件: released のコメントが1件も書かれず、担当continuo が変わらないこと。
func Test_issueの担当を入札で決める_P038_別のcontinuoの古いholdでは付け替えた担当を外さない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	valueIssue(fx, 188, "Ready", testThirdOption)

	node := issueNode(188)
	older := time.Now().Add(-20 * time.Hour)
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption,
		Branch: "continuo/octocat/hello-world/188", At: older,
	}), older)
	old := time.Now().Add(-19 * time.Hour)
	fx.Tracker.AddCommentBy(node, humanLogin, "私が引き取ります", old)

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(node, config.HandoffReleasedMarker)); got != 0 {
		t.Errorf("付け替えた担当を前の担当の hold で外している: released が %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testThirdOption {
		t.Errorf("付け替えた担当が外れている: %q", got)
	}
}

// {"RUCM-PATH": "P038"}
//
// 目的: 案内を issue へ書くのは、3巡回目かつ最初に止めてから60秒たったあとの1回だけであることを
// 確かめる（#140（着手できないことを、issue のコメントとして1回だけ書く）。issue #369 で担当continuo の欄へ移した）。
//
// **1回目では書かない。**人間が担当continuo を選び直している最中の1巡回で書くと、
// 数秒で解消する状態に永久に残るコメントを1件足すことになる。
//
// 与える情報: 担当continuo が continuo の選択肢でない issue 1件と、1巡回ごとに30秒進む時計。
// 成功条件: 1巡回目と2巡回目では0件、3巡回目で1件、そのあと何度まわしても1件のままであること。
func Test_issueの担当を入札で決める_P038_案内は3巡回目に1回だけ書く(t *testing.T) {
	clock := newTestClock()
	fx := newFixture(t, fixtureOptions{Now: clock.Now})
	holdPrompt(fx)
	valueIssue(fx, 188, "In Progress", humanOption)
	fx.AllowLog(foreignValueLog)
	node := issueNode(188)

	tickN(fx, clock, 2, 30*time.Second)
	if got := len(gatedComments(fx, node)); got != 0 {
		t.Fatalf("2巡回目までに書いている: %d 件", got)
	}

	tickN(fx, clock, 1, 30*time.Second)
	bodies := gatedComments(fx, node)
	if len(bodies) != 1 {
		t.Fatalf("3巡回目で1件書いていない: %d 件", len(bodies))
	}
	if !strings.Contains(bodies[0], "<!-- continuo:gated:foreign_option -->") {
		t.Errorf("理由の印が入っていない: %q", bodies[0])
	}
	if strings.Contains(bodies[0], `"`+humanOption+`"`) || strings.Contains(bodies[0], "「"+humanOption+"」") {
		t.Errorf("値の名前を書いている（設計 8-1 が禁じている）: %q", bodies[0])
	}

	tickN(fx, clock, 5, 30*time.Second)
	if got := len(gatedComments(fx, node)); got != 1 {
		t.Errorf("巡回のたびに積んでいる: %d 件", got)
	}

	v, ok := gateViewOf(fx, "octocat/hello-world#188")
	if !ok {
		t.Fatal("記録が消えている")
	}
	if !v.Noticed {
		t.Error("書いたのに「まだ書いていない」ことになっている")
	}
}

// {"RUCM-PATH": "P043"}
//
// Test_issueの担当を入札で決める_P043_continuoの選択肢でない値なら触らない は、設計 3-77b の表の
// 「担当continuo が continuo の選択肢でない」を確かめる。
//
// 目的: **担当者が2人以上という状態は、担当continuo の欄（単一選択）には無い**（issue #369）。
// 代わりに、continuo の選択肢でない値（人間が足した選択肢）は、どの continuo の担当でもないので触らず WARN を出す。
// **GitHub の担当者（assignee）は判定に使わない**（continuo は読みも書きもせず、tracker.Issue にも担当者を持たせない。
// だからこの検査は担当者を付けた issue を作れない。担当者の付け外しで判定が変わらないことは、実機の確認で見る）。
// 与える情報: 担当continuo が continuo の選択肢でない issue。
// 成功条件: 持ち回りのコメントが1件も増えず、担当continuo が変わらないこと。
func Test_issueの担当を入札で決める_P043_continuoの選択肢でない値なら触らない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog(foreignValueLog)
	holdPrompt(fx)
	fx.Tracker.AddIssue(assignedIssue(188, "In Progress"))
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", humanOption)

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), "")); got != 0 {
		t.Errorf("continuo の選択肢でない値の issue へ書き込んでいる: %d 件", got)
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != humanOption {
		t.Errorf("担当continuo が変わっている: %q", got)
	}
}
