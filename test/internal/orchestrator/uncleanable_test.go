package orchestrator_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/tracker"
)

// 目的: 動かしてはいけない issue を動かさないことを確認する（issue #359）。
// 与える情報: 他人が担当の issue・番号の違う issue を指す身元ファイル・
// failure_state が cleanup.on_states に入った設定・片付けを無効にした設定。
// 成功条件: どれも Status が動かず、巡回を重ねてもコメントは高々1件であること。
func TestUncleanable_動かしてはいけないissueは動かさない(t *testing.T) {
	t.Run("他人が担当", func(t *testing.T) {
		fx := newFixture(t, fixtureOptions{})
		issue, _ := leftoverOrphan(t, fx, 188)
		issue.Assignees = []tracker.Assignee{{ID: "U_other", Login: "someone-else"}}
		issue.AssigneeCount = 1
		fx.Tracker.AddIssue(issue)
		tickTimes(fx, 6)
		if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
			t.Errorf("他人が担当の issue を動かしている: %q", got)
		}
		notices := deferredNoticesOf(fx, "I_node188")
		if len(notices) != 1 || !strings.Contains(notices[0].Body, "Status は動かしていません") {
			t.Errorf("動かさない側の知らせが1件ではない: %+v", notices)
		}
	})
	t.Run("番号が違う", func(t *testing.T) {
		fx := newFixture(t, fixtureOptions{})
		_, wt := leftoverOrphan(t, fx, 188)
		other := sampleIssue(300, "Done")
		fx.Tracker.AddIssue(other)
		rewriteIdentityItemID(t, fx, wt.Path, other.ID, other.Identifier)
		tickTimes(fx, 6)
		if got := fx.Tracker.StateOf(other.ID); got != "Done" {
			t.Errorf("番号の違う issue を動かしている: %q", got)
		}
		for _, c := range deferredNoticesOf(fx, "I_node300") {
			if strings.Contains(c.Body, "continuo abandon") {
				t.Errorf("番号の違う issue に消す手順を出している:\n%s", c.Body)
			}
		}
	})
	t.Run("failure_state が on_states にある", func(t *testing.T) {
		fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) {
			cfg.Cleanup.OnStates = []string{"Done", "Blocked"}
		}})
		issue, _ := leftoverOrphan(t, fx, 188)
		tickTimes(fx, 6)
		if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
			t.Errorf("動かすと往復する設定で動かしている: %q", got)
		}
		if n := len(deferredNoticesOf(fx, "I_node188")); n != 1 {
			t.Errorf("知らせが1件ではない: %d 件", n)
		}
	})
	t.Run("片付けが無効", func(t *testing.T) {
		fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) { cfg.Cleanup.Enabled = false }})
		issue, _ := leftoverOrphan(t, fx, 188)
		tickTimes(fx, 6)
		if got := fx.Tracker.StateOf(issue.ID); got != "Done" || fx.Tracker.CountCall("PostComment") != 0 {
			t.Errorf("片付けが無効なのに知らせている: Status %q", got)
		}
	})
}

// 目的: Status を書けなかったとき、知らせを増やさずに間を空けてやり直すことを確認する。
// 与える情報: 書き込みが失敗するトラッカー。巡回を3回、9回、書き込みを通してからもう2回。
// 成功条件: 失敗している間は試みが1回だけで、通るようになったあと `Blocked` になり、知らせは1件であること。
func TestUncleanable_Statusを書けなければ間を空けてやり直す(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	fx.AllowLog("片付けられない worktree の issue の Status を動かせません")
	fx.Tracker.SetUpdateError(errors.New("テストが書き込みを失敗させる"))
	tickTimes(fx, 12)
	if got := fx.Tracker.CountCall("UpdateStatus"); got != 1 {
		t.Fatalf("間を空けずにやり直している: %d 回", got)
	}
	fx.Tracker.SetUpdateError(nil)
	tickTimes(fx, 2)
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("やり直していない: %q", got)
	}
	if n := len(deferredNoticesOf(fx, "I_node188")); n != 1 {
		t.Errorf("知らせが1件ではない: %d 件", n)
	}
}

// 目的: 途中で片付くようになった worktree を動かさず、on_states を離れたら数え直すことを確認する。
// 与える情報: 2回片付かなかった worktree。`In Review` へ動かして1回、`Done` へ戻して2回。残りを消して1回。
// 成功条件: 一度も動かず、最後に片付くこと。
func TestUncleanable_数え直しと自動の片付け(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, wt := leftoverOrphan(t, fx, 188)
	tickTimes(fx, 2)
	fx.Tracker.SetState(issue.ID, "In Review")
	tickTimes(fx, 1)
	fx.Tracker.SetState(issue.ID, "Done")
	tickTimes(fx, 2)
	if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
		t.Fatalf("数え直していない: %q", got)
	}
	if err := os.Remove(filepath.Join(wt.Path, "作りかけ.md")); err != nil {
		t.Fatal(err)
	}
	tickTimes(fx, 1)
	if got := fx.Tracker.StateOf(issue.ID); got != "Done" || fx.Tracker.CountCall("PostComment") != 0 {
		t.Errorf("片付くようになったのに知らせている: %q", got)
	}
}
