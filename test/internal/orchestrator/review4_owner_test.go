// **issue #369 実装レビュー4周目の直しの検査である**（hold の読み取りの控え・書き戻しの再試行・身元の無い worktree の
// released・期限切れの hold での push・direct chat の選択肢でない値・自分で手放したあとの2通目・取り下げの控え）。
//
//	値が空の worktree の hold を、巡回のたびに全部のコメントから読み直さない（1）
//	選択肢が在っても、書き戻しに失敗した item を次の巡回で書き直す（2）
//	身元ファイルを読めない・worktree の場所を持たない run でも released を書く（3）
//	自分の hold が期限切れなら、欄が移っても push を頼まない（4）
//	direct chat の値が continuo の選択肢でなければ手を離さず、WARN を1回だけ出す（5）
//	自分で手放したあと別の continuo が hold を書いて手放しても、自分は2通目を書かない（6）
//	入札に勝って書いた hold を控え、hold を書いた直後に値が移ったら取り下げの released を1件だけ書く（8）
//	turn の動いていない run を、巡回だけで手放す（7）
package orchestrator_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
)

// 目的: 値が空で Status が Blocked の run の無い worktree について、巡回のたびに issue のコメントを全部読み直さないことを
// 確認する（1。HIGH）。コメントが増えたら読み直し、増えなくても10分たてば読み直すことも確かめる。
//
// **読み直すと、worktree 1つにつき巡回ごとに全部のコメントを読む。**数十の worktree を持つ機械では
// GitHub の API の上限を巡回だけで使い切る。
//
// 与える情報: 自分の生きた hold が付いた、値が空の Blocked の issue と worktree。手で進める時計。
// 成功条件: 5回巡回しても FetchAllComments が1回であること。コメントを1件足すと次の巡回で1回増えること。
// 11分進めると次の巡回で1回増えること。
func TestHold_値が空のworktreeのholdを巡回のたびに読み直さない(t *testing.T) {
	clock := newTestClock()
	fx := newFixture(t, fixtureOptions{Now: clock.Now})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	prepareWorktree(t, fx, issue, identityOverride{})
	addSelfHold(fx, 188, clock.Now().Add(-time.Hour))
	ctx := context.Background()

	fx.Tracker.ResetCalls()
	for range 5 {
		fx.Orc.Tick(ctx)
		clock.Advance(time.Second)
	}
	if got := fx.Tracker.CountCall("FetchAllComments"); got != 1 {
		t.Fatalf("5回の巡回で全部のコメントを %d 回読んだ（1回のはず）", got)
	}

	fx.Tracker.AddCommentBy(issueNode(188), rivalLogin, "途中の質問です", clock.Now())
	fx.Orc.Tick(ctx)
	if got := fx.Tracker.CountCall("FetchAllComments"); got != 2 {
		t.Fatalf("コメントが増えたのに読み直していない: %d 回（2回のはず）", got)
	}
	fx.Orc.Tick(ctx)
	if got := fx.Tracker.CountCall("FetchAllComments"); got != 2 {
		t.Fatalf("コメントが増えていないのに読み直した: %d 回（2回のはず）", got)
	}

	clock.Advance(11 * time.Minute)
	fx.Orc.Tick(ctx)
	if got := fx.Tracker.CountCall("FetchAllComments"); got != 3 {
		t.Fatalf("10分たっても読み直していない: %d 回（3回のはず）", got)
	}
}

// 目的: 自分の選択肢を足し直したあと、控えの item へ値を書き戻せなかったら、選択肢が在る次の巡回でも書き直すことを
// 確認する（2。HIGH）。
//
// **選択肢を足し直した巡回でしか書き戻さないと、1度の書き込みの失敗で、その item は空のまま残る。**
// 空のまま残ると、別の continuo が入札して、走っている作業を横から取る。
//
// 与える情報: 自分の値を控えた item（最新の hold は自分のもの）。自分の選択肢を消し、値の書き込みを失敗させて巡回する。
// 成功条件: 1回目の巡回のあと値が空であること。書き込みを直した次の巡回で、値が自分の選択肢へ戻ること。
func TestAssignee_書き戻しに失敗したitemは選択肢が在っても次の巡回で書き直す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当continuo の欄に自分の選択肢が無かったので足し直しました", "書き戻せません", "書き戻せませんでした")
	issue := sampleIssue(188, "In Review")
	fx.Tracker.AddIssue(issue)
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	ctx := context.Background()
	if err := fx.Orc.PrepareAssigneeField(ctx); err != nil {
		t.Fatalf("欄を用意できない: %v", err)
	}
	addSelfHold(fx, 188, time.Now().Add(-time.Hour))
	fx.Tracker.RemoveAssigneeOption(testSelfOption)
	fx.Tracker.SetAssignError(errors.New("一時的に書けない"))

	fx.Orc.Tick(ctx)
	if got := fx.Tracker.AssigneeValueName(issue.ID); got != "" {
		t.Fatalf("書き込みを失敗させたのに値が入っている（検査の前提が崩れている）: %q", got)
	}
	if !containsName(fx.Tracker.AssigneeOptionNames(), testSelfOption) {
		t.Fatalf("自分の選択肢を足し直していない（検査の前提が崩れている）: %v", fx.Tracker.AssigneeOptionNames())
	}

	fx.Tracker.SetAssignError(nil)
	fx.Orc.Tick(ctx)
	if got := fx.Tracker.AssigneeValueName(issue.ID); got != testSelfOption {
		t.Errorf("選択肢が在る巡回で、書き戻せなかった item を書き直していない: %q", got)
	}
}

// containsName は names に name があるかを返す。
func containsName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// 目的: 走っている run の担当が移って手を離すとき、worktree の身元ファイルを読めなくても released を書くことを
// 確認する（3。HIGH）。
//
// **書かないと、巡回の run の無い worktree の道は身元ファイルを読めない worktree を飛ばすので、誰も released を書かず、
// 新しい担当は hold の期限（既定18時間）まで待たされる。**
//
// 与える情報: 1回目の turn の最中に、worktree の身元ファイルを消し、欄を他の continuo の選択肢へ替える。
// 成功条件: run が印から外れ、Status が In Progress のままで、released が1件書かれること。
func TestHandover_身元ファイルを読めないrunでもreleasedを書く(t *testing.T) {
	sc := newHandoffScenario(t, nil)
	fx := sc.fx
	fx.AllowLog("worktree の身元ファイルを読めないので")
	sc.onPrompt = func(n int) {
		if n != 1 {
			return
		}
		removeIdentityFiles(t, fx)
		fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	}

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
	waitFor(t, 15*time.Second, "released が書かれる", func() bool { return sc.releasedComments() >= 1 })
	if got := sc.releasedComments(); got != 1 {
		t.Errorf("released を %d 件書いた（1件のはず）", got)
	}
}

// removeIdentityFiles は、workspace の置き場所の下にある身元ファイルを全部消す。
func removeIdentityFiles(t *testing.T, fx *fixture) {
	t.Helper()
	name := fx.Config.Workspace.IdentityFile
	removed := 0
	err := filepath.WalkDir(fx.Config.Workspace.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == name {
			if err := os.Remove(path); err != nil {
				return err
			}
			removed++
		}
		return nil
	})
	if err != nil || removed == 0 {
		t.Errorf("身元ファイルを消せない（検査の前提が崩れている）: 消した数 %d、%v", removed, err)
	}
}

// 目的: 欄が別の continuo へ移った run で、いちばん新しい hold が自分のものでも、期限が切れていれば push を頼まず、
// 手を離して released を1件書くことを確認する（4。MEDIUM）。
//
// **期限切れの hold は、新しい担当が既に続きを始めていてよい状態である。**push を頼むと、新しい担当が載せた
// remote の続きへ、古い担当の作業を重ねて載せうる。
//
// 与える情報: 手で進める時計。1回目の turn の最中に、時計を hold の期限（既定18時間）より先へ進め、
// 欄を他の continuo の選択肢へ替える。released は誰も書いていない。
// 成功条件: push の頼みが0回で、run が印から外れ、Status が In Progress のままで、released が1件書かれること。
func TestHandover_自分のholdが期限切れならpushを頼まない(t *testing.T) {
	clock := newTestClock()
	sc := newHandoffScenarioOpts(t, fixtureOptions{Now: clock.Now})
	fx := sc.fx
	sc.onPrompt = func(n int) {
		if n != 1 {
			return
		}
		clock.Advance(19 * time.Hour)
		fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	}

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := sc.pushRequests(); got != 0 {
		t.Errorf("期限切れの hold なのに push を頼んだ: %d 回", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
	waitFor(t, 15*time.Second, "released が書かれる", func() bool { return sc.releasedComments() >= 1 })
	if got := sc.releasedComments(); got != 1 {
		t.Errorf("released を %d 件書いた（1件のはず）", got)
	}
}

// 目的: direct chat に入った run の担当continuo が continuo の選択肢でない値（人間が足した選択肢）になっても、
// 手を離さず（pane を閉じず、released も Status も書かず）、WARN を issue ごとに1回だけ出すことを確認する（5。MEDIUM）。
//
// **選択肢でない値は、どの continuo の担当でもない。**手を離すと、人間が話している最中の pane が閉じ、
// 引き取る continuo も居ないので、チャットがそのまま切れる。
//
// 与える情報: 担当continuo が自分の、direct chat に入った run。値を continuo の選択肢でない値へ替えて3回巡回する。
// 成功条件: pane が閉じず、印に残り、Status もコメントも書かず、WARN が1行だけであること。
func TestDirectChat_値がcontinuoの選択肢でなければ手を離さずWARNを1回だけ出す(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fx := newStubFixture(t, stubFixtureOptions{
			AgentStatus: herdr.AgentStatusWorking,
			Logs:        true,
			Mutate: func(cfg *config.Config) {
				cfg.Tracker.DirectChatState = humanState
				cfg.Claude.TurnTimeoutMs = int(stallTimeout / time.Millisecond)
			},
		})
		fx.Tracker.SetStatusOptions(directChatBoardOptions...)
		issue := adoptOwnRun(fx, 307)
		fx.Tracker.SetState(issue.ID, humanState)
		fx.Orc.Tick(context.Background())
		synctest.Wait()

		fx.Tracker.ResetCalls()
		fx.Tracker.SetAssigneeValueByName(issue.ID, humanOption)
		for range 3 {
			fx.Orc.Tick(context.Background())
			synctest.Wait()
		}

		if ids := fx.Herdr.ClosedPanes(); len(ids) != 0 {
			t.Fatalf("選択肢でない値で pane を閉じた: %v", ids)
		}
		if _, ok := viewOf(fx, issue.Identifier); !ok {
			t.Fatal("選択肢でない値で印から外した")
		}
		if n := fx.Tracker.CountCall("UpdateStatus"); n != 0 {
			t.Fatalf("選択肢でない値で Status を書いた: %d 回", n)
		}
		if n := len(fx.Tracker.CommentsOf("I_node307")); n != 0 {
			t.Fatalf("選択肢でない値でコメントを書いた: %d 件", n)
		}
		if n := fx.countLog("direct chat のカードの担当continuo の値が continuo の選択肢ではないので"); n != 1 {
			t.Fatalf("WARN が %d 行（1行のはず）:\n%s", n, fx.Logs.String())
		}
	})
}

// 目的: 自分から担当を手放した（released を自分で書いた）issue に worktree が残っているとき、別の continuo が hold を書いて
// その continuo も自分で手放した（値は空）なら、2通目の released を書かないことを確認する（6。MEDIUM）。
//
// **いちばん新しい hold は別の continuo のもので、その continuo が自分で手放している。**この continuo が「取られた」と読んで
// handed_over を書くと、事実と違う2通目が issue に残る。手を離すのは、別の continuo の生きた hold があるときだけである。
//
// 与える情報: Blocked の worktree。自分の hold のあと、自分で手放した（released を書いた）。そのあと別の continuo の hold と、
// その continuo が自分で書いた released。値は空。
// 成功条件: 巡回を回したあと、released が2件（自分の1件と別の continuo の1件）で、自分の handed_over が0件であること。
func TestHandover_自分で手放したあと別のcontinuoも手放したら2通目を書かない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	prepareWorktree(t, fx, issue, identityOverride{})
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	addSelfHold(fx, 188, time.Now().Add(-10*time.Minute))
	ctx := context.Background()
	if !fx.Orc.ReleaseOwnValueForTest(ctx, issue, handoff.ReleaseReasonWeeklyWaitLimit) {
		t.Fatal("手放せない（検査の前提が崩れている）")
	}
	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Fatalf("自分で手放した released が %d 件（1件のはず。検査の前提が崩れている）", got)
	}
	at := time.Now().Add(-2 * time.Minute)
	fx.Tracker.AddCommentBy(issueNode(188), rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption, Branch: "continuo/octocat/hello-world/188", At: at,
	}), at)
	addReleasedBy(fx, 188, rivalLogin, testOtherULID, testOtherOption, testOtherULID,
		handoff.ReleaseReasonWeeklyWaitLimit, time.Now().Add(-time.Minute))

	tickTimes(fx, 3)
	fx.WaitRunsDrained(t, 10*time.Second)

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 2 {
		t.Errorf("released が %d 件（自分の1件と別の continuo の1件で2件のはず）", got)
	}
	if got := len(releasedByReason(fx, 188, handoff.ReleaseReasonHandedOver)); got != 0 {
		t.Errorf("自分で手放した issue へ handed_over を %d 件書いた", got)
	}
}

// 目的: 入札に勝って書いた hold を、run の「着手の関門が書いた hold」として控えることを確認する（8。LOW）。
//
// **控えないと、着手の直前に担当が移って取りやめるとき、取り下げる hold が無いことになり、hold_withdrawn を書かない。**
//
// 与える情報: 担当continuo が空の Ready の issue。入札に勝って着手する。
// 成功条件: run に控えた hold の持ち主が自分で、時刻が issue に書いた hold と同じであること。
func TestBid_入札に勝って書いたholdを着手の関門のholdとして控える(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	fx.Orc.Tick(context.Background())
	waitFor(t, 5*time.Second, "dispatch される", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 1
	})

	holds := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffHoldMarker)
	if len(holds) != 1 {
		t.Fatalf("hold が %d 件（1件のはず。検査の前提が崩れている）", len(holds))
	}
	written, ok := handoff.ParseHold(holds[0].Body)
	if !ok {
		t.Fatalf("書いた hold を読めない:\n%s", holds[0].Body)
	}
	got, ok := fx.Orc.GateHoldOfRunForTest("PVTI_item188")
	if !ok {
		t.Fatal("run が登録に無い")
	}
	if got.OwnerID != testSelfULID || !got.At.Equal(written.At) {
		t.Errorf("入札に勝って書いた hold を控えていない: 控え %+v、書いた hold %+v", got, written)
	}
}

// 目的: 担当continuo が自分で hold の無い issue に hold を書いて着手する道で、Status を書く直前の読み直しで
// 担当が別の continuo へ移っていたら、hold_withdrawn の released を1件だけ書くことを確認する（8 の「NeedHold の道」）。
//
// 与える情報: 担当continuo が自分の選択肢で、hold の無い Ready の issue。hold を書いた直後に値を別の continuo へ替える。
// 成功条件: Status が Ready のままで、released が1件、その理由が hold_withdrawn であること。
func TestDispatch_holdを書いた直後に担当が移ったらreleasedを1件だけ書く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testSelfOption)
	fx.Tracker.SetAfterPost(config.HandoffHoldMarker, func() {
		fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	})

	fx.Orc.Tick(context.Background())
	fx.WaitRunsDrained(t, 10*time.Second)

	if got := fx.Tracker.StateOf("PVTI_item188"); got != "Ready" {
		t.Errorf("担当が移ったのに Status を書いた: %q", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("released が %d 件（1件のはず）", got)
	}
	if got := len(releasedByReason(fx, 188, handoff.ReleaseReasonHoldWithdrawn)); got != 1 {
		t.Errorf("hold_withdrawn の released が %d 件（1件のはず）", got)
	}
}

// 目的: turn が動いていない run（「行き先を待つ」印が立った run）で担当continuo が別の continuo へ移ったら、
// turn の終わりを待たずに巡回だけで手を離すことを確認する（7。MEDIUM）。
//
// **巡回で印を付ける道が無いと、turn を送らない run は turn の終わりが来ないので、担当が移ったことに永久に気づかない。**
// 新しい担当は、前の担当が pane を閉じるまで同じ branch を使えない。
// 行き先待ちの run は切り上げの turn で push を済ませているので、push は頼まずに手を離す（observeRunAssignees の表）。
//
// 与える情報: 1週間の期間のマージンを切って「行き先を待つ」印が立った run。担当continuo を別の continuo の選択肢へ替えて巡回する。
// 成功条件: turn を1つも送らずに run が印から外れ、pane を閉じ、Status が In Progress のままで、released が1件書かれること。
func TestHandover_turnの動いていないrunは巡回だけで手を離す(t *testing.T) {
	fx, texts, _, _ := awaitScenario(t, 195)
	fx.AllowLog("担当が移ったので")
	before := len(texts())
	fx.Tracker.SetAssigneeValueByName("PVTI_item195", testOtherOption)

	left := false
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		fx.Orc.Tick(context.Background())
		if len(fx.Orc.RunningIdentifiers()) == 0 {
			left = true
			break
		}
	}
	if !left {
		t.Fatalf("巡回だけで手を離していない:\n%s", fx.Logs.String())
	}
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := len(texts()); got != before {
		t.Errorf("手を離すあいだに turn を %d 回送った（送らないはず）", got-before)
	}
	if n := fx.Herdr.CountMethod(herdr.MethodPaneClose); n == 0 {
		t.Error("手を離したのに pane を閉じていない")
	}
	if got := fx.Tracker.StateOf("PVTI_item195"); got != "In Progress" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
	// **released は手を離す処理の続きで書くので、印から外れた時点ではまだ書いていないことがある。**
	waitFor(t, 15*time.Second, "released が書かれる", func() bool {
		return len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(195), config.HandoffReleasedMarker)) >= 1
	})
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(195), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("released を %d 件書いた（1件のはず）", got)
	}
}
