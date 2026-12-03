// **issue #369 実装レビュー1周目の直しの検査である**（担当continuo の値の読み直し・released の書き直し待ち）。
//
//	released を書けなければ控え、控えのあいだは着手せず、巡回ごとに書き直す（2）
//	残った自分の hold を終わらせる released も同じ道で控える（13）
//	direct chat から戻した hold を書いたら、released を書いた控えを消す（8）
//	値が空でも別の continuo の生きた hold があれば、片付けで Status を動かさない（7）
//	run の無い worktree は、値が空でも別の continuo の hold が新しければ手を離す（9・12）
//	成果を書かせられなかった run は、担当が別の continuo へ移っていれば Status を落とさない（10）
package orchestrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
)

// addRivalHold は、別の continuo（testOtherULID）が書いた hold を issue へ足す。
func addRivalHold(fx *fixture, number int, at time.Time) {
	fx.Tracker.AddCommentBy(issueNode(number), rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption,
		Branch: "continuo/octocat/hello-world/" + itoaTest(number), At: at,
	}), at)
}

// itoaTest は小さな正の整数を文字列にする。
func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// 目的: 担当continuo の値を空にしたあとで released を書けなかったとき、控えに残し、控えのあいだは
// その issue に着手せず、巡回の頭で書き直すことを確認する（2）。
//
// **控えないと、自分の生きた hold が残ったまま値が空になる。**自分は「空の値＋自分の hold」で再着手し、
// 他の continuo は idle_timeout のあいだ待たされる。
//
// 与える情報: 自分の選択肢が入った Ready の issue と、released だけを書けなくした偽 tracker。
// 成功条件: 手放したあと値が空で released が0件・控えがあること。書けないあいだの巡回で入札が0件であること。
// 書けるようにした次の巡回で released が1件になり、控えが消えること。
func TestReleased_書けなければ控えて着手せず巡回ごとに書き直す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	fx.AllowLog("担当を手放したことを issue へ書けませんでした", "released を、まだ書けません")
	issue := sampleIssue(188, "Ready")
	fx.Tracker.AddIssue(issue)
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	fx.Tracker.SetPostErrorForMarker(config.HandoffReleasedMarker, errors.New("一時的に書けない"))
	ctx := context.Background()

	if !fx.Orc.ReleaseOwnValueForTest(ctx, issue, "") {
		t.Fatal("値を空にできたのに手放せなかったと返した")
	}
	if got := fx.Tracker.AssigneeValueName(issue.ID); got != "" {
		t.Fatalf("担当continuo の値が空になっていない: %q", got)
	}
	if !fx.Orc.ReleasePendingForTest(issue.ID) {
		t.Fatal("released を書けなかったのに控えていない")
	}

	fx.Orc.Tick(ctx)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffBidMarker)); got != 0 {
		t.Errorf("released を書けていない issue に入札した: %d 件", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 0 {
		t.Fatalf("書けないはずの released が %d 件ある", got)
	}
	if !fx.Orc.ReleasePendingForTest(issue.ID) {
		t.Fatal("書けないままなのに控えが消えた")
	}

	fx.Tracker.SetPostErrorForMarker("", nil)
	fx.Orc.Tick(ctx)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)); got != 1 {
		t.Errorf("書けるようになった巡回で released を書き直していない: %d 件", got)
	}
	if fx.Orc.ReleasePendingForTest(issue.ID) {
		t.Error("書き直せたのに控えが残っている")
	}
}

// 目的: 着手を取りやめた issue に残った自分の hold を終わらせる released（理由 hold_withdrawn）も、
// 書けなければ同じ控えに残すことを確認する（13）。
//
// 与える情報: 別の continuo の選択肢の値と、自分の生きた hold。released だけを書けなくした偽 tracker。
// 成功条件: 書けないとき控えがあること。書けるようにしたあとの巡回で、hold_withdrawn の released が1件になること。
func TestReleased_残ったholdの取り下げも書けなければ控える(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("残った自分の hold を終わらせる released を書けませんでした", "released を、まだ書けません")
	issue := sampleIssue(188, "In Review")
	fx.Tracker.AddIssue(issue)
	now := time.Now()
	fx.Tracker.AddCommentBy(issueNode(188), testGHLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testSelfULID, Owner: testSelfOption, Branch: "continuo/octocat/hello-world/188", At: now,
	}), now)
	fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)
	fx.Tracker.SetPostErrorForMarker(config.HandoffReleasedMarker, errors.New("一時的に書けない"))
	ctx := context.Background()

	fx.Orc.ReleaseStrayHoldForTest(ctx, issue, handoff.Hold{OwnerID: testSelfULID, At: now})
	if !fx.Orc.ReleasePendingForTest(issue.ID) {
		t.Fatal("取り下げの released を書けなかったのに控えていない")
	}

	fx.Tracker.SetPostErrorForMarker("", nil)
	fx.Orc.Tick(ctx)
	released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
	if len(released) != 1 {
		t.Fatalf("取り下げの released を書き直していない: %d 件", len(released))
	}
	if !strings.Contains(released[0].Body, `"reason":"`+handoff.ReleaseReasonHoldWithdrawn+`"`) {
		t.Errorf("取り下げの理由で書いていない:\n%s", released[0].Body)
	}
	if fx.Orc.ReleasePendingForTest(issue.ID) {
		t.Error("書き直せたのに控えが残っている")
	}
}

// 目的: direct chat から戻したときの hold を書いたら、released を書いた控え（released.json）を消すことを確認する（8）。
//
// **消さないと、あとで担当が移ったとき、run の無い worktree の道が「もう書いた」と読んで released を書かない。**
//
// 与える情報: released を書いた控えのある issue。
// 成功条件: direct chat の hold を書いたあと、控えが無いこと。
func TestDirectChatHold_書いたらreleasedの控えを消す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Direct Chat")
	fx.Tracker.AddIssue(issue)
	fx.Orc.NoteReleasedWrittenForTest(issue.ID)
	if !fx.Orc.ReleasedWrittenForTest(issue.ID) {
		t.Fatal("前提の控えを置けない")
	}

	fx.Orc.PostDirectChatHoldForTest(context.Background(), issue)
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffHoldMarker)); got != 1 {
		t.Fatalf("direct chat の hold を書いていない: %d 件", got)
	}
	if fx.Orc.ReleasedWrittenForTest(issue.ID) {
		t.Error("hold を書いたのに released の控えが残っている")
	}
}

// 目的: 片付けで Status を動かすかの判定で、値が空でも別の continuo の生きた hold があれば動かさないことを確認する（7）。
//
// **値が空の一瞬は、別の continuo が担当を取った直後でもある**（hold を書いて値を書く前）。
// そこで Blocked へ動かすと、新しい担当の issue を横から書き換える。
//
// 与える情報: 片付けられない worktree の残る Done の issue。値は空で、別の continuo の hold が新しい。
// 成功条件: 巡回を回しても Status が Done のままであること。
func TestUncleanable_値が空でも別のcontinuoのholdがあれば動かさない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	fx.Tracker.SetAssigneeValueByName(issue.ID, "")
	addRivalHold(fx, 188, time.Now())
	tickTimes(fx, 4)
	if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
		t.Errorf("別の continuo が担当を取った issue の Status を動かした: %q", got)
	}
}

// 目的: run の無い worktree は、値が空でも別の continuo の hold が新しければ手を離し、
// released の1行目に「欄が空になり、別の continuo が担当を取りました」を書くことを確認する（9・12）。
// 別の continuo の hold が無ければ手を離さない（値が空なのは自分の値が一瞬消えただけのことがある）。
//
// 与える情報: Status が Blocked で、未追跡のファイルが残った worktree。値は空。hold があるときと無いとき。
// 成功条件: hold があれば released が1件で、JSON に理由 handed_over を持つこと。無ければ0件であること。
func TestHandover_runの無いworktreeは値が空でも別のcontinuoのholdがあれば手を離す(t *testing.T) {
	for name, withHold := range map[string]bool{"holdあり": true, "holdなし": false} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{})
			issue := sampleIssue(188, "Blocked")
			fx.Tracker.AddIssue(issue)
			wt := prepareWorktree(t, fx, issue, identityOverride{})
			if err := os.WriteFile(filepath.Join(wt.Path, "作りかけ.md"), []byte("途中\n"), 0o600); err != nil {
				t.Fatalf("未追跡のファイルを書けない: %v", err)
			}
			fx.Tracker.SetAssigneeValueByName(issue.ID, "")
			if withHold {
				addRivalHold(fx, 188, time.Now())
			}
			tickTimes(fx, 3)
			fx.WaitRunsDrained(t, 10*time.Second)

			released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
			if !withHold {
				if len(released) != 0 {
					t.Errorf("別の continuo の hold が無いのに手を離した: %d 件", len(released))
				}
				return
			}
			if len(released) != 1 {
				t.Fatalf("released を %d 件書いた（1件のはず）", len(released))
			}
			if !strings.Contains(released[0].Body, `"reason":"`+handoff.ReleaseReasonHandedOver+`"`) {
				t.Errorf("引き継ぎの理由で書いていない:\n%s", released[0].Body)
			}
			if !strings.Contains(released[0].Body, "became empty and another continuo took over") &&
				!strings.Contains(released[0].Body, "担当continuo の欄が空になり") {
				t.Errorf("値が空のまま引き継いだことを1行目に書いていない:\n%s", released[0].Body)
			}
			if strings.Contains(released[0].Body, "now names another continuo") ||
				strings.Contains(released[0].Body, "別の continuo の選択肢になっています") {
				t.Errorf("値が空なのに「別の continuo の選択肢」と書いた:\n%s", released[0].Body)
			}
		})
	}
}

// 目的: 成果を書かせられなかった run を failure_state へ落とす直前に担当continuo を読み直し、
// 別の continuo の選択肢なら Status も通知も書かないことを確認する（10）。
//
// 与える情報: コメントを書かないまま turn を終えるエージェント。コメントを書かせる指示を送る時点で、
// 値を別の continuo の選択肢へ替える。
// 成功条件: run が終わったあと Status が failure_state（Blocked）ではなく、引き渡しの通知が0件であること。
func TestComment_担当が移っていれば成果を書かせられなくてもStatusを落とさない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当が移ったので")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	transcriptDir := t.TempDir()
	path := writeTranscript(t, transcriptDir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "終わりました。\nCONTINUO-STATUS: review", false),
	})
	var mu sync.Mutex
	prompts := 0
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		mu.Lock()
		prompts++
		n := prompts
		mu.Unlock()
		if n == 1 {
			fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
		} else {
			// **コメントを書かせる指示を送る時点で、担当が別の continuo へ移る。**
			fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
		}
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})
	fx.AllowLog("コメントを書かせる", "セッションを復元できません", "Status を落とせません")

	fx.Orc.Tick(context.Background())
	fx.WaitRunsDrained(t, 30*time.Second)

	if !strings.Contains(fx.Logs.String(), "成果を書かせられなかった run の Status を failure_state へ落とさず") {
		t.Fatalf("成果を書かせられなかった道を通っていない（検査の前提が崩れている）:\n%s", fx.Logs.String())
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got == fx.Config.Tracker.FailureState {
		t.Errorf("担当が別の continuo へ移ったのに failure_state を書いた: %q", got)
	}
	if got := len(fx.Tracker.HandoffCommentsOf("I_node188")); got != 0 {
		t.Errorf("担当が別の continuo へ移ったのに引き渡しの通知を書いた: %d 件", got)
	}
}

// 目的: 入札に勝ったあと、担当continuo に自分を書く直前に値を読み直し、別の continuo の値が入っていれば
// 書かずに見送ることを確認する（3）。
//
// **読み直さないと、締め切りを待つあいだに入った人間か別の continuo の値を上書きし、担当を奪う。**
//
// 与える情報: 値の空の Ready の issue。入札を書いた直後に、値を別の continuo の選択肢へ替える。
// 成功条件: 値が別の continuo の選択肢のままで、自分の hold が0件・run が起きないこと。
func TestHandoff_入札に勝っても書く直前に別の値が入っていれば書かない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	holdPrompt(fx)
	issue := sampleIssue(188, "Ready")
	fx.Tracker.AddIssue(issue)
	fx.Tracker.SetValueOnPost(config.HandoffBidMarker, issue.ID, testOtherOption)

	fx.Orc.Tick(context.Background())

	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffBidMarker)); got != 1 {
		t.Fatalf("入札を %d 件書いた（検査の前提が崩れている）", got)
	}
	if got := fx.Tracker.AssigneeValueName(issue.ID); got != testOtherOption {
		t.Errorf("別の continuo の値を上書きした: %q", got)
	}
	if got := len(fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffHoldMarker)); got != 0 {
		t.Errorf("担当を取れていないのに hold を書いた: %d 件", got)
	}
	if got := len(fx.Orc.RunningIdentifiers()); got != 0 {
		t.Errorf("担当を取れていないのに着手した: %d 件", got)
	}
}
