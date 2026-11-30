package abandon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/abandon"
	"github.com/maimuzo/continuo/internal/i18n"
)

// 目的: 消し切れないものがあれば `--force` でも消さずに止まり、画面に原因と次の手だけを出すことを確認する
// （issue #359）。**Status を戻す道を出すと、取り消したい issue に継続監視がもう一度着手する。**
// 与える情報: 中身のある、読めないディレクトリを持つ worktree。`--dry-run` と `--force`。
// 成功条件: どちらの画面にも消し切れないものが出る。`--force` は終了コード 1 で、worktree の `.git` が残り、
// 叩き直す案内が出て、Status を戻す案内が出ないこと。
func TestAbandon_消し切れないものがあれば止まり戻す道を出さない(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root では権限が効かない")
	}
	fx := newFixture(t)
	prepared := fx.Prepare(t, 188)
	dir := filepath.Join(prepared.Path, "secret")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	fx.Run(t, 188, func(opts *abandon.Options) { opts.DryRun = true })
	assertContains(t, fx, "Cannot be deleted")

	code := fx.Run(t, 188, func(opts *abandon.Options) { opts.Force = true })
	assertExit(t, fx, code, abandon.ExitStopped)
	assertContains(t, fx, "secret")
	assertContains(t, fx, "chmod -R u+rwX")
	assertContains(t, fx, i18n.T(i18n.KeyAbandonRetryHint))
	if strings.Contains(fx.Output(), "set the Status back") {
		t.Errorf("Status を戻す道を出している:\n%s", fx.Output())
	}
	if _, err := os.Lstat(filepath.Join(prepared.Path, ".git")); err != nil {
		t.Errorf("`.git` が消えている: %v", err)
	}
}
