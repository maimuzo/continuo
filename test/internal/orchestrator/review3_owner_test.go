// **issue #369 実装レビュー3周目の直しの検査である**（自分で手放したあとの引き継ぎ・取り下げの照らし方・
// 枠の上限での手放し・同じ名前の欄・控えの書き戻し・終わり処理の読み直し・released の控え）。
//
//	自分で手放したあと別の continuo が選ばれたら、handed_over の released を2通目として書いて片付ける（1）
//	残った hold の取り下げは、この着手の関門が今回書いた hold がいちばん新しいときだけ（2）
//	枠の上限で手放すとき、値が continuo の選択肢でなければ手放さず止めもしない（3）
//	同じ名前の欄の、もう1つの欄にしか値が無ければ duplicate_field で止める（9）
//	控えの書き戻しは、最新の hold が自分で released が無いときだけ（T1）
//	他の continuo が外した（released の from が自分）なら、run の無い worktree から手を離す（T2）
//	終わり処理の Status を書く直前と after_run の直前の読み直し（T3）
//	handed over で branch の控えから外す・書き直し待ちの置き換え・direct chat の空の数え直し（T4）
package orchestrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/orchestrator"
	"github.com/maimuzo/continuo/internal/tracker"
)

// addReleasedBy は、login の continuo（ownerID）が from の hold を外した released を issue へ足す。
func addReleasedBy(fx *fixture, number int, login, ownerID, owner, from, reason string, at time.Time) {
	fx.Tracker.AddCommentBy(issueNode(number), login, handoff.FormatReleased(handoff.Released{
		OwnerID: ownerID, Owner: owner, From: from,
		Branch: "continuo/octocat/hello-world/" + itoaTest(number), At: at, Reason: reason,
	}), at)
}

// releasedByReason は、issue に付いた released のうち、本文の reason が reason のものを返す。
func releasedByReason(fx *fixture, number int, reason string) []tracker.Comment {
	var out []tracker.Comment
	for _, c := range fx.Tracker.MarkedHandoffCommentsOf(issueNode(number), config.HandoffReleasedMarker) {
		if strings.Contains(c.Body, `"reason":"`+reason+`"`) {
			out = append(out, c)
		}
	}
	return out
}

// 目的: 自分で手放した（1週間の手放し）issue の値を、あとで人間が別の continuo の選択肢にしたら、
// handed_over の released を2通目として書き、push 済みの worktree を片付けることを確認する（1。HIGH）。
//
// **片付けないと、同じ PC の新しい担当は branch が出ていて着手できない。**自分で手放した控え（released）が
// handOverWorktree を止めていたので、値が他の continuo の選択肢になっても何もしなかった。
//
// 与える情報: Status が Blocked で、変更の無い worktree。自分の値と自分の hold。releaseOwnValue で手放したあと、
// 値を別の continuo の選択肢にする。
// 成功条件: released が2件で、2件目が handed_over であること。worktree が消えること。巡回を回しても3件目を書かないこと。
func TestHandover_自分で手放したあと別のcontinuoが選ばれたらhanded_overのreleasedを書いて片付ける(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	addSelfHold(fx, 188, time.Now().Add(-time.Minute))
	ctx := context.Background()
	if !fx.Orc.ReleaseOwnValueForTest(ctx, issue, handoff.ReleaseReasonWeeklyWaitLimit) {
		t.Fatal("手放せない（検査の前提が崩れている）")
	}
	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Fatalf("値が空のあいだに released を %d 件書いた（1件のはず）", got)
	}

	fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)
	tickTimes(fx, 3)
	fx.WaitRunsDrained(t, 10*time.Second)

	released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
	if len(released) != 2 {
		t.Fatalf("released を %d 件書いた（2件のはず）", len(released))
	}
	if !strings.Contains(released[1].Body, `"reason":"`+handoff.ReleaseReasonHandedOver+`"`) ||
		!strings.Contains(released[1].Body, `"worktree":"removed"`) {
		t.Errorf("2件目が片付けた handed_over の released ではない:\n%s", released[1].Body)
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Errorf("別の continuo が選ばれたのに、push 済みの worktree が残っている: %v", err)
	}

	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 2 {
		t.Errorf("巡回のたびに released を書き直している: %d 件", got)
	}
}

// 目的: 着手を取りやめた issue に残った自分の hold を終わらせる released（hold_withdrawn）は、
// この着手の関門が今回書いた hold が、いちばん新しい生きた hold のままのときだけ書くことを確認する（2）。
//
// **前から生きていた自分の hold（別の run が使っている・前の起動で書いた）を、今回の取りやめで終わらせない。**
// 終わらせると、その hold で続いている担当まで手放したと読まれる。
//
// 与える情報: 別の continuo の選択肢の値と、自分の生きた hold（時刻 now）。今回書いた hold として
// 何も渡さない・別の時刻を渡す・同じ時刻を渡す、の3通り。
// 成功条件: 同じ時刻のときだけ、hold_withdrawn の released が1件。ほかは0件。
func TestDispatch_取り下げは今回書いたholdがいちばん新しいときだけ書く(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	cases := map[string]struct {
		held handoff.Hold
		want int
	}{
		"今回は書いていない":    {held: handoff.Hold{}, want: 0},
		"今回書いたholdは古い": {held: handoff.Hold{OwnerID: testSelfULID, At: now.Add(-time.Hour)}, want: 0},
		"今回書いたholdが最新": {held: handoff.Hold{OwnerID: testSelfULID, At: now}, want: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{})
			issue := sampleIssue(188, "In Review")
			fx.Tracker.AddIssue(issue)
			addSelfHold(fx, 188, now)
			fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)

			fx.Orc.ReleaseStrayHoldForTest(context.Background(), issue, c.held)

			if got := len(releasedByReason(fx, 188, handoff.ReleaseReasonHoldWithdrawn)); got != c.want {
				t.Errorf("hold_withdrawn の released が %d 件（%d 件のはず）", got, c.want)
			}
		})
	}
}

// 目的: 1週間の枠の上限で担当を手放すとき、担当continuo の値が continuo の選択肢でなければ、
// 手放さず、止めもせず、run ごとに1回だけ WARN を出すことを確認する（3）。
//
// **前は「担当は自分ではない」と読んで pane を閉じ、run を外していた。**人間が付けた値は誰へ移ったかを言えないので、
// verifyHandoff と同じく止めない側へ倒す。手放すと `after_run` を人間の値の issue で走らせる。
//
// 与える情報: 1週間の枠が 100% でリセットは48時間後。上限は10分。担当continuo を人間の選択肢にした run。
// 成功条件: 巡回を回しても run が印に残り、pane を閉じず、値が人間の選択肢のまま、released が0件、
// 見送りの WARN がちょうど1行であること。
func TestQuota_値がcontinuoの選択肢でなければ枠の上限でも手放さず止めない(t *testing.T) {
	resetsAt := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	fx, issue, clock := weeklyWaitFixture(t, []map[string]any{
		{"kind": "weekly_all", "percent": 100, "resets_at": resetsAt, "severity": "normal"},
	}, 10, "CONTINUO_TEST_OAUTH_TOKEN_W_NOT_CONTINUO")
	fx.Tracker.SetAssigneeValueByName(issue.ID, humanOption)

	keepTicking(fx, clock, 30)

	if _, ok := viewOf(fx, issue.Identifier); !ok {
		t.Fatalf("値が continuo の選択肢でない run を印から外した:\n%s", fx.Logs.String())
	}
	if ids := fx.Herdr.ClosedPanes(); len(ids) != 0 {
		t.Fatalf("値が continuo の選択肢でない run の pane を閉じた: %v", ids)
	}
	if got := fx.Tracker.AssigneeValueName(issue.ID); got != humanOption {
		t.Fatalf("人間の値を書き換えた: %q", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 0 {
		t.Fatalf("released を %d 件書いた", got)
	}
	if got := strings.Count(fx.Logs.String(), "担当continuo の値が continuo の選択肢ではないので見送ります"); got != 1 {
		t.Errorf("見送りの WARN が %d 行（run ごとに1行のはず）:\n%s", got, fx.Logs.String())
	}
}

// 目的: 同じ名前の欄が2つあり、この issue の値がもう1つの欄にしか無いとき、関門の理由を duplicate_field に分け、
// 直し方（もう1つの欄を消すか名前を変える）を issue へ1回書くことを確認する（9）。
//
// **foreign_option の案内（担当continuo を空にするか選び直す）では直らない。**使っている欄の値は空なので、
// 人間が画面で見ている欄を選び直しても continuo には届かない。
//
// 与える情報: 使っている欄の値が空で、もう1つの欄にだけ値のある issue。1巡回ごとに20秒進む時計。
// 成功条件: ダッシュボードの理由が duplicate_field であること。60秒たった巡回で、duplicate_field の印の付いた案内が1件
// 書かれること。入札しないこと。
func TestGate_同じ名前の欄のもう1つにしか値が無ければduplicate_fieldで止める(t *testing.T) {
	clock := newTestClock()
	fx := newFixture(t, fixtureOptions{Now: clock.Now})
	holdPrompt(fx)
	issue := valueIssue(fx, 188, "Ready", "")
	fx.Tracker.SetAssigneeFromOtherField(issue.ID)
	fx.AllowLog("担当continuo という名前の欄が2つあり")

	tickN(fx, clock, 4, 20*time.Second)

	v, ok := gateViewOf(fx, "octocat/hello-world#188")
	if !ok {
		t.Fatalf("着手できずに止まっているものに出ていない: %+v", fx.Orc.GateViews())
	}
	if v.Reason != orchestrator.GateReasonDuplicateField {
		t.Errorf("理由が違う: got %q, want %q", v.Reason, orchestrator.GateReasonDuplicateField)
	}
	notices := gatedComments(fx, issueNode(188))
	if len(notices) != 1 || !strings.Contains(notices[0], "<!-- continuo:gated:duplicate_field -->") {
		t.Errorf("duplicate_field の案内が1件ではない: %q", notices)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffBidMarker)); got != 0 {
		t.Errorf("値のある issue に入札した: %d 件", got)
	}
}

// 目的: 自分の選択肢が消えて値が空になった控えの item へ書き戻すのは、いちばん新しい hold が自分のもので
// released が付いていないときだけであることを確認する（T1）。
//
// **自分の hold に released が付いていれば、期限切れで外されたか自分で手放したので、書き戻すと担当を奪い返す。**
//
// 与える情報: 自分の値を控えたあと、自分の選択肢を消した item。いちばん新しい hold は自分のもの。
// 片方はそのあとに自分の released（1週間の手放し）がある。
// 成功条件: released が無ければ自分の値へ書き戻すこと。あれば空のままで、控えから外したログが出ること。
func TestAssignee_控えの書き戻しは自分のholdにreleasedが無いときだけ(t *testing.T) {
	for name, withReleased := range map[string]bool{"releasedなし": false, "releasedあり": true} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{})
			fx.AllowLog("担当continuo の欄に自分の選択肢が無かったので足し直しました")
			issue := sampleIssue(188, "In Review")
			fx.Tracker.AddIssue(issue)
			fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
			ctx := context.Background()
			if err := fx.Orc.PrepareAssigneeField(ctx); err != nil {
				t.Fatalf("欄を用意できない: %v", err)
			}
			addSelfHold(fx, 188, time.Now().Add(-time.Hour))
			if withReleased {
				addReleasedBy(fx, 188, testGHLogin, testSelfULID, testSelfOption, testSelfULID,
					handoff.ReleaseReasonWeeklyWaitLimit, time.Now().Add(-time.Minute))
			}
			fx.Tracker.RemoveAssigneeOption(testSelfOption)

			fx.Orc.Tick(ctx)

			got := fx.Tracker.AssigneeValueName(issue.ID)
			if withReleased {
				if got != "" {
					t.Errorf("released の付いた自分の hold の item へ書き戻した: %q", got)
				}
				if !strings.Contains(fx.Logs.String(), "この item へは書き戻さず控えから外します") {
					t.Errorf("控えから外したログが無い:\n%s", fx.Logs.String())
				}
				return
			}
			if got != testSelfOption {
				t.Errorf("最新の hold が自分の控えの item へ書き戻していない: %q", got)
			}
		})
	}
}

// 目的: 値が空の run の無い worktree で、自分の hold を他の continuo が外していれば（released の from が自分）、
// 取られたと読んで手を離すことを確認する（T2）。
//
// **自分で手放したとき（自分が書いた released）と取り違えない。**取り違えると、新しい担当が欄を書き戻す前の窓で
// worktree を残し続け、同じ PC の新しい担当が着手できない。
//
// 与える情報: Status が Blocked で、変更の無い worktree。値は空。自分の hold のあとに、別の continuo が書いた
// released（owner_id は別の continuo、from は自分）。
// 成功条件: 自分が handed_over の released を1件書き、worktree を片付けること。
func TestHandover_他のcontinuoが外した自分のholdは値が空でも取られたとして手を離す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	addSelfHold(fx, 188, time.Now().Add(-time.Hour))
	addReleasedBy(fx, 188, rivalLogin, testOtherULID, testOtherOption, testSelfULID, "", time.Now().Add(-time.Minute))

	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)

	var mine []tracker.Comment
	for _, c := range releasedByReason(fx, 188, handoff.ReleaseReasonHandedOver) {
		if strings.Contains(c.Body, `"owner_id":"`+testSelfULID+`"`) {
			mine = append(mine, c)
		}
	}
	if len(mine) != 1 {
		t.Fatalf("自分の handed_over の released が %d 件（1件のはず）", len(mine))
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Errorf("取られた issue の worktree が残っている: %v", err)
	}
}

// 目的: TestLifecycle_終わらせる途中で担当が移ったらafter_runを走らせない の対照である（T3）。
// 担当が移らなければ、同じ道で after_run を走らせることを確認する。
//
// **対照が無いと、after_run がそもそも走らない組み立てでも、あちらは緑になる。**
// あちらが止めているのは、finishRunClaimed の after_run の直前の divertIfHandedOff である
// （review を表明した run は failure_state を持たないので、Status を書く直前の読み直しは通らない）。
//
// 与える情報: 成果のコメントを書いて review を表明するエージェント。値は自分の選択肢のまま。after_run は走ると目印のファイルを作る。
// 成功条件: run が終わったあと、目印のファイルがあること。
func TestLifecycle_担当が移らなければafter_runを走らせる(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "after_run_ran")
	script := "touch '" + marker + "'"
	fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) { cfg.WorkspaceHooks.AfterRun = &script }})
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	transcriptDir := t.TempDir()
	path := writeTranscript(t, transcriptDir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "終わりました。\nCONTINUO-STATUS: review", false),
	})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})

	ctx := context.Background()
	fx.Orc.Tick(ctx)
	waitFor(t, 10*time.Second, "1回目の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 1
	})
	fx.Tracker.AddComment(issueNode(188), "成果です。", true, time.Now().Add(time.Second))
	fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
	fx.WaitRunsDrained(t, 30*time.Second)

	if _, err := os.Stat(marker); err != nil {
		t.Errorf("担当が移っていないのに after_run を走らせていない: %v", err)
	}
}

// 目的: failure_state へ落とす終わり処理で、入口のあと Status を書く直前に担当が別の continuo へ移っていたら、
// Status を書かずに手を離すことを確認する（T3。finishRunClaimed の Status を書く直前の divertIfHandedOff）。
//
// **入口の確かめ（divertForHandoff）は印しか見ない。**印の無いまま Status を書くと、新しい担当の issue を
// 横から Blocked へ落とす。
//
// 与える情報: `agent.max_dispatch_turns` が1で、1回目の turn を working で終えるエージェント
// （2回目の手前で上限に達して failure_state へ落ちる）。終わり処理の最初の担当continuo の読み直しの直前に、
// 値を別の continuo の選択肢へ替える（読む回数は、巡回を回さない組み立てで数えてある: turn の終わりの確かめ・
// Status を書く直前の読み直し、の順）。
// 成功条件: Status が In Progress のままであること。released を1件書くこと。
func TestLifecycle_failure_stateを書く直前に担当が移ったらStatusを書かない(t *testing.T) {
	sc := newHandoffScenario(t, func(cfg *config.Config) { cfg.Agent.MaxDispatchTurns = 1 }, "working")
	fx := sc.fx
	sc.onPrompt = func(n int) {
		if n == 1 {
			// 1回目の turn の終わりの確かめが +1、Status を書く直前の読み直しが +2 である。
			fx.Tracker.ArmValueChangeOnFetch("PVTI_item188", testOtherOption, fx.Tracker.FetchByIDCount()+2)
		}
	}

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)

	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testOtherOption {
		t.Fatalf("値が別の continuo の選択肢になっていない（検査の前提が崩れている）: %q", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当が移ったのに Status を書いた: %q", got)
	}
	waitFor(t, 15*time.Second, "released が書かれる", func() bool { return sc.releasedComments() >= 1 })
	if got := sc.releasedComments(); got != 1 {
		t.Errorf("released を %d 件書いた（1件のはず）", got)
	}
}

// 目的: run の無い worktree から手を離して released を書けたら、worktree を残すときも、その branch を
// この continuo の branch の控え（branches.json）から外すことを確認する（T4 (a)。7）。
//
// **外さないと、新しい担当が同じ PC で同じ branch を使い始めたあと、孤児の掃除や abandon が
// 自分の branch として消しうる。**
//
// 与える情報: branch の控えを持つ Manager。Status が Blocked で、未追跡のファイルが残った worktree と、
// 他の continuo の選択肢の値。
// 成功条件: 手を離す前は控えに在り、released（worktree は kept）を書いたあとは控えに無いこと。
func TestHandover_手を離したらworktreeを残してもbranchを控えから外す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{TrackBranches: true})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	if err := os.WriteFile(filepath.Join(wt.Path, "作りかけ.md"), []byte("途中\n"), 0o600); err != nil {
		t.Fatalf("未追跡のファイルを書けない: %v", err)
	}
	clone, err := fx.Workspace.TrustedClonePath(issue.Owner, issue.Repo)
	if err != nil {
		t.Fatalf("clone の場所を引けない: %v", err)
	}
	if ok, err := fx.Workspace.IsRecordedBranch(clone, wt.Branch); err != nil || !ok {
		t.Fatalf("着手で branch を控えていない（検査の前提が崩れている）: %v %v", ok, err)
	}
	fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)

	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)

	released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
	if len(released) != 1 || !strings.Contains(released[0].Body, `"worktree":"kept"`) {
		t.Fatalf("worktree を残した released が1件ではない: %+v", released)
	}
	if ok, err := fx.Workspace.IsRecordedBranch(clone, wt.Branch); err != nil || ok {
		t.Errorf("手を離したのに branch が控えに残っている: %v %v", ok, err)
	}
}

// 目的: 書き直し待ちの released を書けたら控えを「書いた」へ置き換えること、
// 投稿の直前に控えが消えていれば（自分の新しい hold を書いた）書かないことを確認する（T4 (b)）。
//
// **置き換えずに消すと、次の巡回で run の無い worktree の道が自分の released を「取られた」と読み、2通目を書く。**
// **投稿の直前に読み直さないと、新しい hold のあとに古い hold を手放す released を書き、新しい hold まで手放したと読まれる。**
//
// 与える情報: released を書けずに書き直し待ちになった2件の issue。書けるようにした巡回で、1件目の released を書いた直後に
// もう1件へ direct chat の hold を書く（その控えが消える）。
// 成功条件: 先に書いた issue は released が1件で、控えが「書いた」になっていること（書き直し待ちではない）。
// もう1件は released が0件で、書き直し待ちも残っていないこと。
func TestReleased_書き直したら控えを置き換え投稿の直前に控えが無ければ書かない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当を手放したことを issue へ書けませんでした", "released を、まだ書けません")
	a := sampleIssue(188, "In Review")
	b := sampleIssue(189, "In Review")
	ctx := context.Background()
	for _, issue := range []tracker.Issue{a, b} {
		fx.Tracker.AddIssue(issue)
		fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	}
	fx.Tracker.SetPostErrorForMarker(config.HandoffReleasedMarker, errors.New("一時的に書けない"))
	for _, issue := range []tracker.Issue{a, b} {
		if !fx.Orc.ReleaseOwnValueForTest(ctx, issue, "") {
			t.Fatalf("%s を手放せない", issue.Identifier)
		}
		if !fx.Orc.ReleasePendingForTest(issue.ID) {
			t.Fatalf("%s の書き直し待ちが無い（検査の前提が崩れている）", issue.Identifier)
		}
	}
	fx.Tracker.SetPostErrorForMarker("", nil)
	issues := map[int]tracker.Issue{188: a, 189: b}
	var first, second tracker.Issue
	fx.Tracker.SetAfterPost(config.HandoffReleasedMarker, func() {
		// 書き直しの順は決まっていない。先に書けたほうを first、もう片方を second とする。
		for n, issue := range issues {
			if len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(n), config.HandoffReleasedMarker)) == 1 {
				first = issue
			} else {
				second = issue
			}
		}
		fx.Orc.PostDirectChatHoldForTest(ctx, second)
	})

	fx.Orc.Tick(ctx)

	if first.ID == "" || second.ID == "" {
		t.Fatal("書き直しの released を1件も書いていない")
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(nodeIDOfIssue(first), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("%s の released が %d 件", first.Identifier, got)
	}
	if fx.Orc.ReleasePendingForTest(first.ID) || !fx.Orc.ReleasedWrittenForTest(first.ID) {
		t.Errorf("%s の控えが「書いた」へ置き換わっていない", first.Identifier)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(nodeIDOfIssue(second), config.HandoffReleasedMarker)); got != 0 {
		t.Errorf("新しい hold を書いた %s へ、古い hold を手放す released を書いた: %d 件", second.Identifier, got)
	}
	if fx.Orc.ReleasePendingForTest(second.ID) {
		t.Errorf("%s の書き直し待ちが残っている", second.Identifier)
	}
}

// 目的: direct chat のカードの担当continuo が、空 → 空でない → 空 と動いたとき、空を「巡回2回続けて」と数えず、
// failure_state へ落とさないことを確認する（T4 (c)。設計 3-83h）。
//
// **数え直さないと、別の continuo が古い一覧で選択肢を書いて一瞬空になっただけで、人間の direct chat が切れる。**
//
// 与える情報: 担当continuo が空の direct chat のカード。巡回1回目は空、2回目は自分の選択肢、3回目は空。
// 成功条件: 3回目のあとも Status が direct chat のままで、「担当continuo を1つ選んで」が0件であること。
// もう1回空のまま巡回すると failure_state へ落ちること（2回続いたので）。
func TestDirectChat_空のあいだに値が入ったら空の数を数え直す(t *testing.T) {
	fx := newDirectChatFixture(t, nil)
	fx.AllowLog("巡回2回続けて空なので")
	issue := sampleIssue(360, humanState)
	fx.Tracker.AddIssue(issue)
	node := nodeIDOfIssue(issue)
	ctx := context.Background()

	fx.Orc.Tick(ctx)
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	fx.Orc.Tick(ctx)
	fx.Tracker.SetAssigneeValueByName(issue.ID, "")
	fx.Orc.Tick(ctx)
	// 落とす書き込みは別の goroutine で走るので、走っていれば終わるだけの時間を置く。
	time.Sleep(1 * time.Second)

	if got := fx.Tracker.StateOf(issue.ID); got != humanState {
		t.Fatalf("空が2回続いていないのに落とした: %q", got)
	}
	if got := commentsContaining(fx.Tracker, node, assigneesInvalidMarker); got != 0 {
		t.Fatalf("空が2回続いていないのに担当continuo を選ぶよう書いた: %d 件", got)
	}

	fx.Orc.Tick(ctx)
	waitFor(t, 15*time.Second, "2回続けて空なので failure_state へ落とす", func() bool {
		return fx.Tracker.StateOf(issue.ID) == fx.Config.Tracker.FailureState
	})
}
