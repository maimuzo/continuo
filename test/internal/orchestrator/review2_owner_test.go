// **issue #369 実装レビュー2周目の直しの検査である**（自分で手放した issue の worktree・控えの書き戻し・終わらせる途中の担当の移り）。
//
//	自分で手放した issue の worktree は、次の巡回で released を書き直さず、worktree も消さない（1）
//	いちばん新しい hold が別の continuo のものなら、控えの item へ自分の値を書き戻さない（2）
//	run を終わらせる途中で担当が別の continuo へ移ったら、after_run を走らせない（3）
package orchestrator_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
)

// addSelfHold は、自分（testSelfULID）が書いた hold を issue へ足す。
func addSelfHold(fx *fixture, number int, at time.Time) {
	fx.Tracker.AddCommentBy(issueNode(number), testGHLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testSelfULID, Owner: testSelfOption,
		Branch: "continuo/octocat/hello-world/" + itoaTest(number), At: at,
	}), at)
}

// 目的: 自分から担当を手放した（1週間のレートリミットで手放す・入札を取り消す）issue に worktree が残っていても、
// 次の巡回で「別の continuo が担当を取った」と読み違えず、released を書き直さず、worktree も手放さないことを確認する（1）。
//
// **読み違えると、自分が書いた released の直後に handed_over の released をもう1件書き、未 push の成果を持つ
// worktree を手放す。**値が空で、自分の hold に自分の released が付いているだけなので、担当は誰にも移っていない。
//
// 与える情報: Status が Blocked で worktree の残る issue。自分の値と自分の hold。releaseOwnValue で手放す。
// 成功条件: 手放した直後に released が1件。巡回を3回回しても released が1件のままで、worktree のディレクトリが残ること。
// **この検査は、控え（released.json）と判定（自分の released）の2段の両方を外したときだけ落ちる。**判定の段だけは次の検査が見る。
func TestHandover_自分で手放したissueのworktreeはreleasedを書き直さず手放さない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	addSelfHold(fx, 188, time.Now().Add(-time.Minute))
	ctx := context.Background()

	if !fx.Orc.ReleaseOwnValueForTest(ctx, issue, handoff.ReleaseReasonWeeklyWaitLimit) {
		t.Fatal("自分の値を手放せなかった（検査の前提が崩れている）")
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Fatalf("手放した直後の released が %d 件（1件のはず）", got)
	}

	tickTimes(fx, 3)
	fx.WaitRunsDrained(t, 10*time.Second)

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("自分で手放しただけなのに released を書き直した: %d 件", got)
	}
	if _, err := os.Stat(wt.Path); err != nil {
		t.Errorf("自分で手放しただけなのに worktree を手放した: %v", err)
	}
}

// 目的: released を書いた控え（released.json）が無くても、issue のコメントだけから「自分で手放した」と読み、
// released を書き直さず worktree も手放さないことを確認する（1。控えと判定の2段のうち、判定の段だけを見る）。
//
// **控えはこの機械のファイルにしか無い。**消されたり、控えを書く前の版で手放したりしていると、控えだけでは止まらない。
//
// 与える情報: Status が Blocked で worktree の残る issue。値は空。自分の hold と、そのあとに自分で書いた released
// （owner_id と from が自分）。控えは置かない。
// 成功条件: 巡回を3回回しても released が1件のままで、worktree のディレクトリが残ること。
func TestHandover_控えが無くても自分で手放したreleasedがあればworktreeを手放さない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	fx.Tracker.SetAssigneeValueByName(issue.ID, "")
	now := time.Now()
	addSelfHold(fx, 188, now.Add(-2*time.Minute))
	fx.Tracker.AddCommentBy(issueNode(188), testGHLogin, handoff.FormatReleased(handoff.Released{
		OwnerID: testSelfULID, Owner: testSelfOption, From: testSelfULID,
		Branch: "continuo/octocat/hello-world/188", At: now.Add(-time.Minute),
		Reason: handoff.ReleaseReasonWeeklyWaitLimit,
	}), now.Add(-time.Minute))
	if fx.Orc.ReleasedWrittenForTest(issue.ID) {
		t.Fatal("控えが置かれている（検査の前提が崩れている）")
	}

	tickTimes(fx, 3)
	fx.WaitRunsDrained(t, 10*time.Second)

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("自分で手放しただけなのに released を書き直した: %d 件", got)
	}
	if _, err := os.Stat(wt.Path); err != nil {
		t.Errorf("自分で手放しただけなのに worktree を手放した: %v", err)
	}
}

// 目的: 自分の選択肢が消えて値が空になった控えの item へ、自分の値を書き戻すかを hold で決めることを確認する（2）。
//
// **いちばん新しい hold が別の continuo のものなら、書き戻すと担当を奪い返す。**hold が1件も無いときは、
// 選択肢が一瞬消えただけと見て従来どおり書き戻す。
//
// 与える情報: 自分の値が入った item を控えたあと、自分の選択肢を消す。片方は別の continuo の hold が新しく、
// もう片方は hold が無い。
// 成功条件: 別の continuo の hold があれば値が空のまま。無ければ自分の値へ書き戻すこと。
func TestAssignee_控えの書き戻しはいちばん新しいholdが別のcontinuoなら行わない(t *testing.T) {
	for name, withRival := range map[string]bool{"別のcontinuoのholdあり": true, "holdなし": false} {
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
			if withRival {
				addSelfHold(fx, 188, time.Now().Add(-time.Hour))
				addRivalHold(fx, 188, time.Now())
			}
			fx.Tracker.RemoveAssigneeOption(testSelfOption)

			fx.Orc.Tick(ctx)

			got := fx.Tracker.AssigneeValueName(issue.ID)
			if withRival && got != "" {
				t.Errorf("別の continuo が担当を取った item へ自分の値を書き戻した: %q", got)
			}
			if !withRival && got != testSelfOption {
				t.Errorf("hold の無い控えの item へ自分の値を書き戻していない: %q", got)
			}
		})
	}
}

// 目的: run を終わらせる途中（turn の終わりの確かめのあと）で担当continuo が別の continuo の選択肢になったら、
// after_run（利用者の `git push` など）を走らせずに手を離すことを確認する（3）。
//
// **走らせると、新しい担当が使い始めた branch へ古い担当が push する。**turn の終わりの確かめは値が自分のままの
// 時点で通るので、そのあとの長い処理（Status の書き込み・コメントの確かめ）のあいだに移ると、入口の確かめでは拾えない。
//
// 与える情報: 成果のコメントを書いて review を表明するエージェント。Status の書き込みを関門で止め、
// そのあいだに値を別の continuo の選択肢へ替える。after_run は走ると目印のファイルを作る。
// 成功条件: run が終わったあと、目印のファイルが無いこと。値が別の continuo の選択肢のままであること。
// **止めているのは finishRunClaimed の after_run の直前の divertIfHandedOff である**（review の表明は failure_state を
// 持たないので、Status を書く直前の読み直しは通らない）。担当が移らなければ after_run が走ることは、
// review3_owner_test.go の TestLifecycle_担当が移らなければafter_runを走らせる が対照として確かめる。
func TestLifecycle_終わらせる途中で担当が移ったらafter_runを走らせない(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "after_run_ran")
	script := "touch '" + marker + "'"
	fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) { cfg.WorkspaceHooks.AfterRun = &script }})
	fx.AllowLog("担当が移ったので、この issue から手を離します")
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

	// **turn の終わりの確かめは値が自分のままで通し、review の Status を書く最中に担当を移す。**
	release, entered := fx.Tracker.HoldUpdate()
	fx.Tracker.AddComment(issueNode(188), "成果です。", true, time.Now().Add(time.Second))
	fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		release()
		t.Fatal("review の Status を書きに来ない（検査の前提が崩れている）")
	}
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	release()
	fx.WaitRunsDrained(t, 30*time.Second)

	if _, err := os.Stat(marker); err == nil {
		t.Errorf("担当が別の continuo へ移ったのに after_run を走らせた")
	}
	if got := fx.Tracker.AssigneeValueName("PVTI_item188"); got != testOtherOption {
		t.Errorf("別の continuo の値を書き換えた: %q", got)
	}
}
