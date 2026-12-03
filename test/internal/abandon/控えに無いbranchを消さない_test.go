package abandon_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/maimuzo/continuo/internal/abandon"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/loop"
	"github.com/maimuzo/continuo/internal/workspace"
)

// withBranchList は、fixture の Manager を、branch の控え（branches.json）を持つものに作り直す（issue #369）。
//
// 戻り値: 控えのパス。
func withBranchList(t *testing.T, fx *fixture) string {
	t.Helper()
	branchesPath := filepath.Join(fx.Root, "branches.json")
	mgr, err := workspace.New(workspace.Options{
		Config:       fx.Config,
		Herdr:        fx.Herdr.Client(),
		Loop:         loop.Inline{},
		HomeDir:      filepath.Join(fx.Root, "home"),
		GhqList:      func(_ context.Context, _, _ string) (string, error) { return fx.Ghq.Path, nil },
		SettingsRoot: fx.SettingsRoot,
		BranchesPath: branchesPath,
	})
	if err != nil {
		t.Fatalf("workspace.New に失敗した: %v", err)
	}
	fx.Manager = mgr
	return branchesPath
}

// 目的: worktree が無いときに残った branch が、この continuo の控え（`.continuo_state/branches.json`）に無ければ、
// `--force` でも消さず、「この continuo が作った branch ではないので消しません」と `git branch -D` の手を出すことを確かめる
// （issue #369。同じ clone を使う別の continuo の、まだ push していない branch を消さない）。
// 与える情報: issue 999 の worktree は無く、控えに無い branch だけがあるリポジトリと `--force`。
// 成功条件: 終了コードが 0、branch が残り、控えに無いことを言う文が出ていること。
func Test_着手を取り消す_控えに無い残ったbranchはforceでも消さない(t *testing.T) {
	fx := newFixture(t)
	withBranchList(t, fx)
	branch, _ := orphanBranch(t, fx, 999)

	code := fx.Run(t, 999, func(opts *abandon.Options) { opts.Force = true })

	assertExit(t, fx, code, abandon.ExitOK)
	assertContains(t, fx, i18n.T(i18n.KeyAbandonOrphanBranchForeign, branch, fx.Repo.Dir, branch))
	if !branchExists(t, fx, branch) {
		t.Fatalf("控えに無い branch %s を消した", branch)
	}
}

// 目的: 控えに在る残った branch は、いままでどおり `--force` で消し、控えからも外れることを確かめる。
// 与える情報: issue 999 の worktree は無く、控えに足した branch があるリポジトリと `--force`。
// 成功条件: 終了コードが 0、branch が消えていて、控えからも外れていること。
func Test_着手を取り消す_控えに在る残ったbranchはforceで消す(t *testing.T) {
	fx := newFixture(t)
	withBranchList(t, fx)
	branch, _ := orphanBranch(t, fx, 999)
	if err := fx.Manager.RecordBranch(fx.Repo.Dir, branch); err != nil {
		t.Fatalf("RecordBranch に失敗した: %v", err)
	}

	code := fx.Run(t, 999, func(opts *abandon.Options) { opts.Force = true })

	assertExit(t, fx, code, abandon.ExitOK)
	if branchExists(t, fx, branch) {
		t.Fatalf("控えに在る branch %s を --force で消していない", branch)
	}
	if ok, err := fx.Manager.IsRecordedBranch(fx.Repo.Dir, branch); err != nil || ok {
		t.Errorf("消した branch %s が控えに残っている: %v %v", branch, ok, err)
	}
}
