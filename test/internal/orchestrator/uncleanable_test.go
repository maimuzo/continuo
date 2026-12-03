package orchestrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/tracker"
)

// 目的: 動かしてはいけない issue を動かさないことを確認する（issue #359）。
// 与える情報: 担当continuo が別の continuo の issue・番号の違う issue を指す身元ファイル・
// failure_state が cleanup.on_states に入った設定・片付けを無効にした設定。
// 成功条件: どれも Status が動かず、巡回を重ねてもコメントは高々1件であること。
func TestUncleanable_動かしてはいけないissueは動かさない(t *testing.T) {
	t.Run("他人が担当", func(t *testing.T) {
		fx := newFixture(t, fixtureOptions{})
		issue, _ := leftoverOrphan(t, fx, 188)
		fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)
		tickTimes(fx, 6)
		if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
			t.Errorf("別の continuo が担当の issue を動かしている: %q", got)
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
		notices := deferredNoticesOf(fx, "I_node300")
		if len(notices) != 1 || !strings.Contains(notices[0].Body, "branch_template") {
			t.Fatalf("動かさない側の知らせが1件ではない: %+v", notices)
		}
		for _, c := range notices {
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

// 目的: 担当continuo の値ごとに、動かすかどうかが決めのとおりになることを確認する（issue #369）。
// **動かすのは、読み直した値が空か自分の選択肢のときだけである。**別の continuo の選択肢や、
// continuo の選択肢でない値（人間が足した選択肢など）なら、その issue は他の誰かのものとして触らない。
// 与える情報: 自分の選択肢・空・別の continuo の選択肢・continuo の選択肢でない値。
// 成功条件: 空か自分のときだけ動くこと。
func TestUncleanable_担当continuoが空か自分のときだけ動かす(t *testing.T) {
	for name, c := range map[string]struct {
		value string
		want  string
	}{
		"自分":               {testSelfOption, "Blocked"},
		"空":                {"", "Blocked"},
		"別のcontinuo":       {testOtherOption, "Done"},
		"continuoの選択肢でない値": {"octocat", "Done"},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{})
			issue, _ := leftoverOrphan(t, fx, 188)
			fx.Tracker.SetAssigneeValueByName(issue.ID, c.value)
			tickTimes(fx, 4)
			if got := fx.Tracker.StateOf(issue.ID); got != c.want {
				t.Errorf("Status が違う: got %q, want %q", got, c.want)
			}
		})
	}
}

// 目的: 一時的に分からないときは、動かしもコメントもせず、分かってから動かすことを確認する。
// 与える情報: 選択肢の写しが空の巡回と、担当continuo の欄を読めない巡回。
// 成功条件: その間はコメントが無く、分かるようになると動くこと。
func TestUncleanable_一時的に分からないときは待つ(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	fx.Tracker.SetStatusOptions()
	tickTimes(fx, 5)
	if fx.Tracker.CountCall("PostComment") != 0 || fx.Tracker.StateOf(issue.ID) != "Done" {
		t.Fatalf("選択肢が分からないのに書いている: %q", fx.Tracker.StateOf(issue.ID))
	}
	fx.Tracker.SetStatusOptions("Ready", "In Progress", "Blocked", "In Review", "Done", "Direct Chat")
	tickTimes(fx, 1)
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("分かったあとに動かしていない: %q", got)
	}

	fx = newFixture(t, fixtureOptions{})
	issue, _ = leftoverOrphan(t, fx, 188)
	fx.Tracker.SetAssigneeValueByName(issue.ID, testSelfOption)
	fx.Tracker.SetAssigneeReadError(errors.New("取れない"))
	fx.AllowLog("担当continuo")
	tickTimes(fx, 4)
	if fx.Tracker.CountCall("PostComment") != 0 || fx.Tracker.StateOf(issue.ID) != "Done" {
		t.Errorf("担当continuo を読めないのに書いている: %q", fx.Tracker.StateOf(issue.ID))
	}
	fx.Tracker.SetAssigneeReadError(nil)
	tickTimes(fx, 1)
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("読めるようになったあとに動かしていない: %q", got)
	}
}

// 目的: 1回の巡回で動かすのが3件までで、残りが次の巡回で動くことを確認する。
// 与える情報: 片付かない worktree が5件。
// 成功条件: 3回目の巡回で3件、4回目で全部が `Blocked` になること。
func TestUncleanable_1回の巡回で動かすのは3件まで(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	var ids []string
	for n := 188; n < 193; n++ {
		issue, _ := leftoverOrphan(t, fx, n)
		ids = append(ids, issue.ID)
	}
	blocked := func() int {
		n := 0
		for _, id := range ids {
			if fx.Tracker.StateOf(id) == "Blocked" {
				n++
			}
		}
		return n
	}
	tickTimes(fx, 3)
	if got := blocked(); got != 3 {
		t.Fatalf("3回目の巡回で動いた件数が違う: %d", got)
	}
	tickTimes(fx, 1)
	if got := blocked(); got != 5 {
		t.Errorf("4回目の巡回で残りが動いていない: %d", got)
	}
}

// 目的: 消している途中で落ちた worktree の知らせに、**直接の原因**が入ることを確認する（受け入れ目標2）。
// 控えないと、2回目からの「git が答えない」という結果の症状しか残らない。
// 与える情報: `.git` を消してから失敗する、実体を消す関数。herdr の削除も失敗する。
// 成功条件: 3回目の巡回で `Blocked` になり、知らせと動かした記録に最初のエラーがあり、`git status` を案内しないこと。
func TestUncleanable_途中で落ちたら直接の原因を知らせる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{RemoveAll: func(path string) error {
		_ = os.Remove(filepath.Join(path, ".git"))
		return &os.PathError{Op: "unlinkat", Path: filepath.Join(path, "container_backup"), Err: os.ErrPermission}
	}})
	issue := sampleIssue(188, "Done")
	fx.Tracker.AddIssue(issue)
	fx.Tracker.SetStatusOptions("Ready", "In Progress", "Blocked", "In Review", "Done", "Direct Chat")
	prepareWorktree(t, fx, issue, identityOverride{})
	fx.Herdr.Handle(herdr.MethodWorktreeRemove, func(map[string]any) (any, *rpcErr) {
		return nil, &rpcErr{Code: "internal_error", Message: "テストが断る"}
	})
	for _, line := range []string{
		"通常の経路で worktree を消せなかった", "worktree を消せなかったので、もう一度だけ試します",
		"取り残された worktree を片付けられません", "worktree を消さずに残しました", "リポジトリを検算できない",
		"worktree を片付けられません", "clone のほうからリポジトリを決めました",
	} {
		fx.AllowLog(line)
	}
	tickTimes(fx, 3)
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Fatalf("動かしていない: %q\n%s", got, fx.Logs.String())
	}
	var all []string
	for _, c := range fx.Tracker.CommentsOf("I_node188") {
		if !strings.Contains(c.Body, "unlinkat") {
			t.Errorf("直接の原因が無い:\n%s", c.Body)
		}
		all = append(all, c.Body)
	}
	if s := strings.Join(all, "\n"); len(all) != 2 || !strings.Contains(s, "途中で落ちた残り") || strings.Contains(s, "\ngit -C") {
		t.Errorf("知らせが違う（%d 件）:\n%s", len(all), s)
	}
}

// 目的: 動かさない側で知らせたあとでも、条件がそろえば動くことを確認する。
// 与える情報: 他人が担当の issue。知らせたあとで担当を外す。
// 成功条件: 担当が外れた次の巡回で `Blocked` になること。
func TestUncleanable_条件がそろえばあとから動かす(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	issue.Assignees, issue.AssigneeCount = []tracker.Assignee{{ID: "U_other", Login: "someone-else"}}, 1
	fx.Tracker.AddIssue(issue)
	tickTimes(fx, 4)
	issue.Assignees, issue.AssigneeCount = nil, 0
	fx.Tracker.AddIssue(issue)
	tickTimes(fx, 1)
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("条件がそろっても動かない: %q", got)
	}
}

// 目的: 停止の途中の失敗を数えないことを確認する。
// 与える情報: 取り消し済みの ctx で5回回す巡回。
// 成功条件: Status もコメントも変わらず、そのあと通常の巡回2回でも動かないこと（数え始めは0から）。
func TestUncleanable_停止の途中は数えない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, line := range []string{"取り残された worktree を片付けられません", "検算できない", "gh", "取れません"} {
		fx.AllowLog(line)
	}
	for range 5 {
		fx.Orc.Tick(ctx)
	}
	tickTimes(fx, 2)
	if got := fx.Tracker.StateOf(issue.ID); got != "Done" || fx.Tracker.CountCall("PostComment") != 0 {
		t.Errorf("停止の途中を数えている: %q", got)
	}
}

// 目的: コメントの本文が上限に収まることを確認する。
// 与える情報: 名前の長い未コミットのファイルが多数ある worktree。
// 成功条件: 知らせが投稿され、2万文字に収まること。
func TestUncleanable_本文は上限に収まる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	_, wt := leftoverOrphan(t, fx, 188)
	for i := range 60 {
		name := strings.Repeat("長", 60) + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if err := os.WriteFile(filepath.Join(wt.Path, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tickTimes(fx, 3)
	notices := deferredNoticesOf(fx, "I_node188")
	if len(notices) != 1 || len([]rune(notices[0].Body)) > 20100 || !strings.Contains(notices[0].Body, "ほかにもあります") {
		t.Errorf("知らせが違う: %d 件", len(notices))
	}
}
