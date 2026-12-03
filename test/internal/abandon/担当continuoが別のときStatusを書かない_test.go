package abandon_test

import (
	"errors"
	"testing"

	"github.com/maimuzo/continuo/internal/abandon"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
)

// otherContinuoOption は、別の continuo の担当continuo の選択肢の名前である（架空の ULID）。
const otherContinuoOption = "worker2_01JG4A9R5X6P7Q8S9T0V1W2X3K"

// selfOption は、この fixture の continuo の選択肢の名前を返す（`.continuo_state/state.json` の ULID）。
func selfOption(t *testing.T, fx *fixture) string {
	t.Helper()
	paths, err := instance.PathsForConfig(fx.WorkflowPath)
	if err != nil {
		t.Fatalf("置き場所を決められません: %v", err)
	}
	st, err := instance.ReadState(paths)
	if err != nil {
		t.Fatalf("state.json を読めません: %v", err)
	}
	return "worker1_" + st.ContinuoID
}

// 目的: 担当continuo が別の continuo の選択肢なら、`--to` を付けても Status を書かずに片付けることを確かめる
// （issue #369。前の担当のディレクトリで叩いた abandon が、新しい担当の issue の Status を書かない）。
// 与える情報: 失うものが無い issue 188 の worktree、continuo は動いていない、担当continuo が別の continuo、`--to Ice Box`。
// 成功条件: 終了コードが 0、worktree が消えている、カンバンへの書き込みが0件、「Status は動かしません」が出ていること。
func Test_担当continuoが別_toを付けてもStatusを書かない(t *testing.T) {
	fx := newFixture(t)
	prepared := fx.Prepare(t, 188)
	fx.Tracker.SetAssignee(otherContinuoOption)

	code := fx.Run(t, 188, func(opts *abandon.Options) { opts.ToState = "Ice Box" })

	assertExit(t, fx, code, abandon.ExitOK)
	assertWorktreeGone(t, fx, prepared.Path)
	assertContains(t, fx, i18n.T(i18n.KeyAbandonAssigneeForeign, otherContinuoOption))
	assertNotContains(t, fx, i18n.T(i18n.KeyAbandonStatusMoved, "Ice Box"))
	if updates := fx.Tracker.Updates(); len(updates) != 0 {
		t.Fatalf("担当continuo が別の continuo なのに Status を書いた: %v", updates)
	}
}

// 目的: continuo が動いていても、担当continuo が別の continuo なら park で Status を書かないことを確かめる（issue #369）。
// 与える情報: テストが掴んだロック（continuo が動いている）、pane の無い issue 188 の worktree、担当continuo が別の continuo。
// 成功条件: 終了コードが 0、カンバンへの書き込みが0件、worktree が消えていること。
func Test_担当continuoが別_動いていてもparkでStatusを書かない(t *testing.T) {
	fx := newFixture(t)
	prepared := fx.Prepare(t, 188)
	fx.Tracker.SetAssignee(otherContinuoOption)
	holdLock(t, fx)

	code := fx.Run(t, 188, nil)

	assertExit(t, fx, code, abandon.ExitOK)
	assertContains(t, fx, i18n.T(i18n.KeyAbandonAssigneeForeign, otherContinuoOption))
	if updates := fx.Tracker.Updates(); len(updates) != 0 {
		t.Fatalf("担当continuo が別の continuo なのに park で Status を書いた: %v", updates)
	}
	assertWorktreeGone(t, fx, prepared.Path)
}

// 目的: 担当continuo が別の continuo で、continuo が動いていて pane が生きていれば、`--force` でも何も消さずに
// 止まることを確かめる（issue #369。前の担当が push を頼んでいる途中の pane を消さない）。
// 与える情報: テストが掴んだロック、pane が生きている issue 188 の worktree、担当continuo が別の continuo、`--force`。
// 成功条件: 終了コードが止まる値、worktree が残る、カンバンへの書き込みが0件、released を待つ案内が出ていること。
func Test_担当continuoが別_動いていてpaneが生きていればforceでも止まる(t *testing.T) {
	fx := newFixture(t)
	prepared := fx.Prepare(t, 188)
	fx.Tracker.SetAssignee(otherContinuoOption)
	holdLock(t, fx)
	fx.Herdr.SetPaneListScript(func(int) []map[string]any { return panesAt(prepared.Path) })

	code := fx.Run(t, 188, func(opts *abandon.Options) { opts.Force = true })

	assertExit(t, fx, code, abandon.ExitStopped)
	assertWorktreeExists(t, fx, prepared.Path)
	if updates := fx.Tracker.Updates(); len(updates) != 0 {
		t.Fatalf("止まるべきなのに Status を書いた: %v", updates)
	}
	assertContains(t, fx, i18n.T(i18n.KeyAbandonErrAssigneeForeignPaneAlive, "w1:p1"))
}

// 目的: 担当continuo の欄を読めなければ、Status を書く前に何も消さずに止まることを確かめる（issue #369）。
// 与える情報: issue 188 の worktree、`--to Ice Box`、欄の読み取りが失敗するカンバン。
// 成功条件: 終了コードが止まる値、worktree が残る、カンバンへの書き込みが0件、理由が出ていること。
func Test_担当continuoの欄を読めなければ止まる(t *testing.T) {
	fx := newFixture(t)
	prepared := fx.Prepare(t, 188)
	readErr := errors.New("欄を読めない")
	fx.Tracker.SetAssigneeError(readErr)

	code := fx.Run(t, 188, func(opts *abandon.Options) { opts.ToState = "Ice Box" })

	assertExit(t, fx, code, abandon.ExitStopped)
	assertWorktreeExists(t, fx, prepared.Path)
	assertContains(t, fx, i18n.T(i18n.KeyAbandonErrAssigneeUnreadable, "octocat/hello-world#188", readErr))
	if updates := fx.Tracker.Updates(); len(updates) != 0 {
		t.Fatalf("欄を読めないのに Status を書いた: %v", updates)
	}
}

// 目的: 担当continuo が自分の選択肢なら、いまどおり `--to` の Status を書くことを確かめる（issue #369）。
// 与える情報: issue 188 の worktree、担当continuo が自分の選択肢、`--to Ice Box`。
// 成功条件: 終了コードが 0、カンバンへの書き込みが `Ice Box` の1件、欄を1回読んだこと。
func Test_担当continuoが自分ならいまどおりStatusを書く(t *testing.T) {
	fx := newFixture(t)
	fx.Prepare(t, 188)
	fx.Tracker.SetAssignee(selfOption(t, fx))

	code := fx.Run(t, 188, func(opts *abandon.Options) { opts.ToState = "Ice Box" })

	assertExit(t, fx, code, abandon.ExitOK)
	assertContains(t, fx, i18n.T(i18n.KeyAbandonStatusMoved, "Ice Box"))
	if updates := fx.Tracker.Updates(); len(updates) != 1 || updates[0].State != "Ice Box" {
		t.Fatalf("自分の担当なのに Status を書いていない: %v", updates)
	}
	if fx.Tracker.AssigneeReads() != 1 {
		t.Fatalf("担当continuo の欄を1回読んでいない（%d 回）", fx.Tracker.AssigneeReads())
	}
}

// 目的: Status を書かない実行（continuo が動いていない・`--to` が無い）では、担当continuo の欄を読まないことを確かめる
// （issue #369。読む理由の無い実行で API を使わない）。
// 与える情報: issue 188 の worktree、`--to` 無し、担当continuo が別の continuo。
// 成功条件: 終了コードが 0、欄を1度も読んでいないこと。
func Test_Statusを書かない実行では担当continuoの欄を読まない(t *testing.T) {
	fx := newFixture(t)
	fx.Prepare(t, 188)
	fx.Tracker.SetAssignee(otherContinuoOption)

	code := fx.Run(t, 188, nil)

	assertExit(t, fx, code, abandon.ExitOK)
	if fx.Tracker.AssigneeReads() != 0 {
		t.Fatalf("Status を書かない実行で担当continuo の欄を %d 回読んだ", fx.Tracker.AssigneeReads())
	}
}
