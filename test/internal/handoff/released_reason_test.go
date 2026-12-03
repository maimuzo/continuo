package handoff_test

import (
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/i18n"
)

// 目的: 着手する前に hold を取り下げた released（理由 hold_withdrawn）が、「担当continuo は空になりました」も
// 「push しないでください」も書かず、取り下げたことだけを書くことを確認する（issue #369 実装レビュー1周目）。
//
// **取り下げた continuo は着手しておらず、欄にも触っていない。**理由が空の released の文面
// （担当を外された・push しないで）を出すと、読んだ人間が、作業が途中で止まったと読み違える。
//
// 与える情報: 自分から書いた（owner_id と from が同じ）hold_withdrawn の released。
// 成功条件: 印で始まり、JSON に理由が載り、取り下げの文が入り、理由が空のときの文が入らないこと。
//
//	理由が空のときの文の一部「push しないでください」は、文面の資源で確かめた。
func TestFormatReleased_holdを取り下げたときは取り下げたことだけを書く(t *testing.T) {
	i18n.Use(i18n.SourceLang)
	t.Cleanup(func() { i18n.Use(i18n.DefaultLang) })
	r := handoff.Released{
		OwnerID: "01JTESTC0NT1NV0000000000AA", Owner: "octocat-pc", From: "01JTESTC0NT1NV0000000000AA",
		Branch: "continuo/octocat/hello-world/188", At: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		Reason: handoff.ReleaseReasonHoldWithdrawn,
	}
	body := handoff.FormatReleased(r)
	if !strings.HasPrefix(body, config.HandoffReleasedMarker+"\n") {
		t.Fatalf("印で始まっていない:\n%s", body)
	}
	if !strings.Contains(body, `"reason":"hold_withdrawn"`) {
		t.Errorf("JSON に理由が載っていない:\n%s", body)
	}
	if !strings.Contains(body, "この hold を取り下げます") || !strings.Contains(body, "octocat-pc") {
		t.Errorf("取り下げの文が無い:\n%s", body)
	}
	if strings.Contains(body, "push しないでください") {
		t.Errorf("着手していないのに push しないでと書いた:\n%s", body)
	}
	got, ok := handoff.ParseReleased(body)
	if !ok || got.Reason != handoff.ReleaseReasonHoldWithdrawn || got.From != r.From {
		t.Errorf("読み戻せない: ok=%v %+v", ok, got)
	}
}

// 目的: 引き継ぎで手を離した released が、欄が空のまま別の continuo の hold が新しいときは
// 「別の continuo の選択肢になっています」と書かず、「空になり、別の continuo が担当を取りました」と書くことを確認する
// （issue #369 実装レビュー1周目）。EmptyValue は JSON へ出さない。
//
// 与える情報: EmptyValue が真と偽の handed_over の released。NotContinuoValue が真の released（実装レビュー3周目）。
// 成功条件: 空なら空の文、選択肢なら選択肢の文、選択肢でない値ならその文が1行目に入り、どれも JSON に欄が無いこと。
func TestFormatReleased_欄が空のまま引き継いだときはそう書く(t *testing.T) {
	i18n.Use(i18n.SourceLang)
	t.Cleanup(func() { i18n.Use(i18n.DefaultLang) })
	base := handoff.Released{
		OwnerID: "01JTESTC0NT1NV0000000000AA", Owner: "octocat-pc", From: "01JTESTC0NT1NV0000000000AA",
		Branch: "continuo/octocat/hello-world/188", At: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		Reason: handoff.ReleaseReasonHandedOver, Worktree: handoff.WorktreeRemoved, Head: "0123456",
	}
	empty := base
	empty.EmptyValue = true
	notContinuo := base
	notContinuo.NotContinuoValue = true
	for name, c := range map[string]struct {
		r    handoff.Released
		want string
		not  string
	}{
		"空":   {empty, "担当continuo の欄が空になり", "別の continuo の選択肢になっています"},
		"選択肢": {base, "別の continuo の選択肢になっています", "担当continuo の欄が空になり"},
		// **値が continuo の選択肢でない（direct chat の手を離す経路）なら、そう書く**（実装レビュー3周目）。
		"選択肢でない値": {notContinuo, "continuo の選択肢ではなくなりました", "別の continuo の選択肢になっています"},
	} {
		t.Run(name, func(t *testing.T) {
			body := handoff.FormatReleased(c.r)
			if !strings.Contains(body, c.want) {
				t.Errorf("%q が無い:\n%s", c.want, body)
			}
			if strings.Contains(body, c.not) {
				t.Errorf("%q が入っている:\n%s", c.not, body)
			}
			if strings.Contains(strings.ToLower(body), "emptyvalue") || strings.Contains(strings.ToLower(body), "notcontinuo") {
				t.Errorf("EmptyValue / NotContinuoValue を JSON へ出した:\n%s", body)
			}
		})
	}
}

// 目的: worktree の場所を持たない run から引き継ぎで手を離した released（Worktree が空）が、
// worktree に触っていないことと push を確かめていないことを書き、「片付けた」「残した」の文を書かないことを確認する
// （issue #369 実装レビュー4周目）。
//
// **残した文（abandon を叩いて）を出すと、新しい担当の人間が、無い worktree を探しに行く。**
//
// 与える情報: Worktree が空で Pushed が unknown の handed_over の released。
// 成功条件: worktree に触っていない文が入り、片付けた文・残した文が入らず、branch の名前が入ること。
func TestFormatReleased_worktreeが分からないrunから手を離したときはそう書く(t *testing.T) {
	i18n.Use(i18n.SourceLang)
	t.Cleanup(func() { i18n.Use(i18n.DefaultLang) })
	r := handoff.Released{
		OwnerID: "01JTESTC0NT1NV0000000000AA", Owner: "octocat-pc", From: "01JTESTC0NT1NV0000000000AA",
		Branch: "continuo/octocat/hello-world/188", At: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		Reason: handoff.ReleaseReasonHandedOver, Pushed: handoff.PushedUnknown,
	}
	body := handoff.FormatReleased(r)
	if !strings.Contains(body, "worktree には触らず") || !strings.Contains(body, r.Branch) {
		t.Errorf("worktree に触っていない文が無い:\n%s", body)
	}
	for _, not := range []string{"worktree を片付けました", "worktree は残しました"} {
		if strings.Contains(body, not) {
			t.Errorf("%q が入っている:\n%s", not, body)
		}
	}
}
