package workspace_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/redact"
	"github.com/maimuzo/continuo/internal/workspace"
)

// foreignDir は、名前が一致するディレクトリだけを「他人の持ち物」と答える DirAccessFunc を返す。
//
// **他人の持ち物は、特権の無いテストでは作れない。**
//
// name: 他人の持ち物にするディレクトリの名前。
// 戻り値: 差し替えの関数。
func foreignDir(name string) workspace.DirAccessFunc {
	return func(path string) (workspace.DirAccess, error) {
		info, err := os.Lstat(path)
		if err != nil {
			return workspace.DirAccess{}, err
		}
		if filepath.Base(path) == name {
			return workspace.DirAccess{OwnerUID: 0, Mode: 0o755, Writable: false}, nil
		}
		return workspace.DirAccess{
			OwnerUID: uint32(os.Geteuid()), Mode: info.Mode().Perm(), Writable: info.Mode().Perm()&0o300 == 0o300,
		}, nil
	}
}

// ignoredDir は、ignore された、中身のあるディレクトリを worktree に作る（未コミットに数えられない）。
func ignoredDir(t *testing.T, worktree, name string) string {
	t.Helper()
	dir := filepath.Join(worktree, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("ディレクトリを作れない: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data"), []byte("x"), 0o600); err != nil {
		t.Fatalf("ファイルを書けない: %v", err)
	}
	out, err := exec.Command("git", "-C", worktree, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		t.Fatalf("exclude の場所を引けない: %v", err)
	}
	path := strings.TrimSpace(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(worktree, path)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("exclude を開けない: %v", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString("/" + name + "/\n"); err != nil {
		t.Fatalf("exclude へ書けない: %v", err)
	}
	return dir
}

// 目的: `before_remove` が消し切れないものを片付けたら、そのまま片付くことを確認する。
// 与える情報: 他人の持ち物のディレクトリと、それを消す `before_remove`。
// 成功条件: worktree が片付くこと。
func TestCleanup_before_removeが片付けたら消す(t *testing.T) {
	cf := newCleanupFixtureWith(t, fixtureOptions{
		DirAccess: foreignDir("container_backup"),
		Mutate: func(cfg *config.Config) {
			hook := "rm -r container_backup"
			cfg.WorkspaceHooks.BeforeRemove = &hook
		},
	})
	ignoredDir(t, cf.Prepared.Path, "container_backup")
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil || !result.Removed {
		t.Fatalf("片付いていない: %+v, %v", result, err)
	}
}

// 目的: 自分の持ち物で、読めて書けないだけのディレクトリは、権限を足して消すことを確認する。
// 与える情報: `0555` のディレクトリ（中に symlink。先は worktree の外の `0555` のディレクトリ）。
// 成功条件: worktree が片付き、symlink の先の権限が変わっていないこと。
func TestCleanup_自分の書けないディレクトリは権限を足して消す(t *testing.T) {
	cf := newCleanupFixture(t, nil)
	outside := t.TempDir()
	if err := os.Chmod(outside, 0o555); err != nil {
		t.Fatalf("権限を落とせない: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	dir := ignoredDir(t, cf.Prepared.Path, "cache")
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatalf("symlink を作れない: %v", err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("権限を落とせない: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil || !result.Removed {
		t.Fatalf("片付いていない: %+v, %v", result, err)
	}
	if info, statErr := os.Stat(outside); statErr != nil || info.Mode().Perm() != 0o555 {
		t.Fatalf("symlink の先の権限が変わっている: %v %v", info, statErr)
	}
}

// 目的: 自分の持ち物でも読めないディレクトリは、見ないまま消さないことを確認する。
// 与える情報: 中身のある `0000` と `0600` のディレクトリ。
// 成功条件: 見送りになり、自分の持ち物として返ること。
func TestCleanup_読めない自分のディレクトリは消さない(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root では権限が効かない")
	}
	for _, mode := range []fs.FileMode{0o000, 0o600} {
		cf := newCleanupFixture(t, nil)
		dir := ignoredDir(t, cf.Prepared.Path, "secret")
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatalf("権限を落とせない: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
		if err != nil {
			t.Fatalf("mode=%v: %v", mode, err)
		}
		if !result.Deferred || len(result.Undeletable) != 1 || !result.Undeletable[0].Own {
			t.Fatalf("mode=%v: 見送っていない: %+v", mode, result)
		}
	}
}

// 目的: 消している途中で落ちたら、消えた身元ファイルを書き戻すことを確認する。
// 書き戻さないと、巡回がその worktree を二度と見つけられない。
// 与える情報: `.git` と身元ファイルを消してから失敗する関数。
// 成功条件: ErrRemoveFailed が返り、身元ファイルが元の issue を指して在ること。
func TestCleanup_途中で落ちたら身元ファイルを書き戻す(t *testing.T) {
	var cf *cleanupFixture
	cf = newCleanupFixtureWith(t, fixtureOptions{RemoveAll: func(path string) error {
		_ = os.Remove(filepath.Join(path, ".git"))
		_ = os.Remove(cf.Manager.IdentityPath(path))
		return &fs.PathError{Op: "unlinkat", Path: path, Err: fs.ErrPermission}
	}})
	cf.Herdr.SetOnRequest(herdr.MethodWorktreeRemove, func(_ map[string]any) {})
	_, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if !errors.Is(err, workspace.ErrRemoveFailed) {
		t.Fatalf("消し始めてから落ちたと分からない: %v", err)
	}
	if text := workspace.ErrorText(err); !strings.HasPrefix(text, "unlinkat ") {
		t.Errorf("直接の原因が先頭に無い: %q", text)
	}
	identity, readErr := cf.Manager.ReadIdentity(cf.Prepared.Path)
	if readErr != nil || identity.ProjectItemID != "PVTI_test" {
		t.Fatalf("身元ファイルを書き戻していない: %+v %v", identity, readErr)
	}
}

// 目的: 未コミットの項目の名前を、日本語でも先頭が ` M` でも、名前の変更でも正しく返すことを確認する。
// 与える情報: 追跡済みの変更・日本語の未追跡・名前の変更。
// 成功条件: 名前が欠けず、変更前の名前が混ざらないこと。
func TestCleanup_未コミットの項目の名前を返す(t *testing.T) {
	cf := newCleanupFixture(t, nil)
	wt := cf.Prepared.Path
	for _, n := range []string{"a.md", "old.md"} {
		if err := os.WriteFile(filepath.Join(wt, n), []byte("中身 "+n+"\n"), 0o600); err != nil {
			t.Fatalf("書けない: %v", err)
		}
	}
	runGit(t, wt, "add", ".")
	runGit(t, wt, "commit", "--quiet", "-m", "用意")
	if err := os.WriteFile(filepath.Join(wt, "a.md"), []byte("変えた\n"), 0o600); err != nil {
		t.Fatalf("書けない: %v", err)
	}
	runGit(t, wt, "mv", "old.md", "new.md")
	if err := os.WriteFile(filepath.Join(wt, "日本語.md"), []byte("x"), 0o600); err != nil {
		t.Fatalf("書けない: %v", err)
	}
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil {
		t.Fatalf("Cleanup に失敗した: %v", err)
	}
	if got := strings.Join(result.DirtyEntries, "|"); got != "a.md|new.md|日本語.md" {
		t.Fatalf("名前が違う: %q", got)
	}
}

// 目的: コメントへ入れる文字列が、囲みから抜け出さず、home の途中で切れないことを確認する。
// 与える情報: 改行・バッククォート・`@`・HTML コメントを含む名前と、上限の境で home が切れる長さの文。
// 成功条件: 1行のコードの囲みになり、home の綴りが残らないこと。
func TestSafeText_囲みから抜け出さずhomeが残らない(t *testing.T) {
	home := "/home/taro-yamada"
	t.Setenv("HOME", home)
	got := workspace.SafeText("a`\n<!-- continuo:agent -->@octocat", 80)
	if strings.Count(got, "`") != 2 || strings.ContainsAny(got, "\n") {
		t.Errorf("囲みから抜け出す: %q", got)
	}
	for limit := 1; limit < 40; limit++ {
		if out := workspace.SafeText("失敗 "+home+"/worktrees/x", limit); strings.Contains(out, "/home") {
			t.Fatalf("limit=%d: home が残る: %q", limit, out)
		}
	}
}

// 目的: コメントのコマンドのパスが、シェルで元のパスを指すことを確認する。
// 与える情報: 空白・引用符・`$`・日本語を含むパス（記号入りの home の下）。
// 成功条件: sh が展開した結果が元のパスと同じこと。改行を含むパスはコマンドにしないこと。
func TestShellPath_shで元のパスを指す(t *testing.T) {
	home := "/tmp/ho me'x"
	t.Setenv("HOME", home)
	path := home + "/wt/a b'c$d`e(日本)"
	shell, ok := workspace.ShellPath(path)
	if !ok || !strings.HasPrefix(shell, "~/") {
		t.Fatalf("home が縮まっていない: %q %v", shell, ok)
	}
	cmd := exec.Command("sh", "-c", "printf %s "+shell)
	cmd.Env = append(os.Environ(), "HOME="+home)
	// **投稿の口がもう一度縮めても、指す先が変わらない。**
	if again, _ := redact.Paths(shell); again != shell {
		t.Errorf("投稿のときに変わる: %q", again)
	}
	out, err := cmd.Output()
	if err != nil || string(out) != path {
		t.Fatalf("元のパスを指さない: %q, %v", out, err)
	}
	if _, ok := workspace.ShellPath("/tmp/a\nb"); ok {
		t.Fatal("改行を含むパスをコマンドにしている")
	}
}

// 目的: 手順が、その状態で効くものだけになることを確認する（受け入れ目標3）。
// 与える情報: 消し切れない・未コミット・`.git` が無い・途中で落ちた・取り違え、の材料。
// 成功条件: それぞれの状態で、出るべき道だけが出ること。
func TestGuidance_状態ごとに効く道だけを出す(t *testing.T) {
	withGit := t.TempDir()
	if err := os.WriteFile(filepath.Join(withGit, ".git"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := workspace.GuidanceInput{
		WorktreePath: withGit, PrevState: "AI Done", DispatchState: "Ready",
		IssueURL: "https://github.com/octocat/hello-world/issues/1", ConfigPath: "/tmp/c/WORKFLOW.md",
	}
	all := func(in workspace.GuidanceInput) string {
		return strings.Join(append(append(in.FirstSteps(), in.PermissionSteps()...), in.Choices()...), "\n")
	}
	foreign := base
	foreign.Kinds = []workspace.DeferKind{workspace.DeferUndeletable}
	foreign.Undeletable = []workspace.Undeletable{{Rel: "x", Root: true}}
	if s := all(foreign); !strings.Contains(s, "chown -hR") || !strings.Contains(s, "docker run") ||
		strings.Contains(s, "abandon") || strings.Contains(s, "chmod -R") {
		t.Errorf("消し切れないときの手順が違う:\n%s", s)
	}
	dirty := base
	dirty.Kinds = []workspace.DeferKind{workspace.DeferDirty}
	if s := all(dirty); !strings.Contains(s, `--to AI\ Done https://github.com/octocat/hello-world/issues/1 /tmp/c/WORKFLOW.md`) ||
		!strings.Contains(s, "Ready") || strings.Contains(s, "chown") {
		t.Errorf("未コミットのときの手順が違う:\n%s", s)
	}
	noGit := base
	noGit.WorktreePath = t.TempDir()
	noGit.Kinds = []workspace.DeferKind{workspace.DeferGitUnavailable}
	if s := all(noGit); strings.Contains(s, "git -C") || !strings.Contains(s, "abandon --force") ||
		strings.Contains(s, "次の巡回が片付けます") {
		t.Errorf("`.git` が無いときの手順が違う:\n%s", s)
	}
	mismatch := base
	mismatch.Err = workspace.ErrRepoMismatch
	mismatch.RemovalStarted = true
	if s := all(mismatch); strings.Contains(s, "git -C") || strings.Contains(s, "abandon") {
		t.Errorf("取り違えのときに、断られる手順を出している:\n%s", s)
	}
}

// 目的: 途中で落ちた worktree に、効く道を出すことを確認する（受け入れ目標3）。
// 与える情報: 途中で落ちた控え。`.git` が在る・無い。
// 成功条件: 捨てる道に、先に原因を直すことが添えてある。戻す道は、git が答えると分かっているときだけ出る。
// 消えたファイルを commit させる道は出ない。
func TestGuidance_途中で落ちたときは原因を直す道を出す(t *testing.T) {
	for _, withGit := range []bool{true, false} {
		dir := t.TempDir()
		if withGit {
			if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		in := workspace.GuidanceInput{
			WorktreePath: dir, PrevState: "Done", RemovalStarted: true,
			Kinds:    []workspace.DeferKind{workspace.DeferGitUnavailable},
			IssueURL: "https://github.com/octocat/hello-world/issues/1",
		}
		s := strings.Join(in.Choices(), "\n")
		// **落ちた削除は git の登録を消していることがある。**`.git` が在っても、戻して片付くとは言えない。
		if strings.Contains(s, "上の原因を直してから、Status を") {
			t.Errorf("withGit=%v: 戻しても片付かないのに、戻す道を出している:\n%s", withGit, s)
		}
		if !strings.Contains(s, "残っていると同じ場所で止まります") || !strings.Contains(s, "abandon --force") {
			t.Errorf("withGit=%v: 捨てる道に、先に直すことが無い:\n%s", withGit, s)
		}
	}
	in := workspace.GuidanceInput{WorktreePath: t.TempDir(), PrevState: "Done", RemovalStarted: true, DispatchState: "Ready"}
	if err := os.WriteFile(filepath.Join(in.WorktreePath, ".git"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	in.Kinds = []workspace.DeferKind{workspace.DeferUndeletable}
	if s := strings.Join(in.Choices(), "\n"); !strings.Contains(s, "上の原因を直してから、Status を") {
		t.Errorf("git が答えるのに戻す道が無い:\n%s", s)
	}
	in.Kinds = []workspace.DeferKind{workspace.DeferDirty}
	if s := strings.Join(in.Choices(), "\n"); strings.Contains(s, "commit して push") || strings.Contains(s, "Ready") {
		t.Errorf("消えたファイルを commit させる道を出している:\n%s", s)
	}
}

// 目的: 空の読めないディレクトリだけなら、いままでどおり片付くことを確認する。
// 与える情報: 空の `0000` のディレクトリ。
// 成功条件: worktree が片付くこと。
func TestCleanup_空の読めないディレクトリは片付く(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root では権限が効かない")
	}
	cf := newCleanupFixture(t, nil)
	dir := ignoredDir(t, cf.Prepared.Path, "empty")
	if err := os.Remove(filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil || !result.Removed {
		t.Fatalf("片付いていない: %+v, %v", result, err)
	}
}

// 目的: 1回きりの失敗なら、その場のやり直しで片付くことを確認する。
// 与える情報: 1回目だけ失敗する、実体を消す関数。
// 成功条件: worktree が片付くこと。
func TestCleanup_1回きりの失敗はやり直しで片付く(t *testing.T) {
	calls := 0
	cf := newCleanupFixtureWith(t, fixtureOptions{RemoveAll: func(path string) error {
		calls++
		if calls == 1 {
			return errors.New("テストが1回だけ失敗させる")
		}
		return os.RemoveAll(path)
	}})
	cf.Herdr.SetOnRequest(herdr.MethodWorktreeRemove, func(_ map[string]any) {})
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil || !result.Removed || calls != 2 {
		t.Fatalf("やり直しで片付いていない: %+v, %v, %d 回", result, err, calls)
	}
}

// 目的: 調べられないディレクトリの持ち主を作り話にしないことを確認する。
// 与える情報: 特定のディレクトリだけ調べられない口。
// 成功条件: 見送りになり、理由に「調べられませんでした」が入り、制御文字が無害化されること。
func TestCleanup_調べられないディレクトリは持ち主を名乗らない(t *testing.T) {
	cf := newCleanupFixtureWith(t, fixtureOptions{DirAccess: func(path string) (workspace.DirAccess, error) {
		if strings.HasSuffix(path, "\x1b[2J") {
			return workspace.DirAccess{}, errors.New("input/output error")
		}
		return workspace.DirAccess{OwnerUID: uint32(os.Geteuid()), Mode: 0o700, Writable: true}, nil
	}})
	// 名前に制御文字を含むディレクトリは exclude に書けないので、未コミットの検査を飛ばす。
	if err := os.MkdirAll(filepath.Join(cf.Prepared.Path, "x\x1b[2J", "y"), 0o700); err != nil {
		t.Fatal(err)
	}
	req := cleanupRequest(cf)
	req.Force = true
	result, err := cf.Manager.Cleanup(context.Background(), req)
	if err != nil || !result.Deferred {
		t.Fatalf("見送っていない: %+v, %v", result, err)
	}
	if r := result.Reasons[0]; !strings.Contains(r, "調べられませんでした") || strings.Contains(r, "\x1b") {
		t.Errorf("理由が違う: %q", r)
	}
}

// 目的: 見送るときは、空の読めないディレクトリも消さないことを確認する（受け入れ目標1）。
// 与える情報: 空の `0000` と、中身のある `0000`。
// 成功条件: 見送りになり、両方が残ること。
func TestCleanup_見送るときは空のディレクトリも消さない(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root では権限が効かない")
	}
	cf := newCleanupFixture(t, nil)
	empty := ignoredDir(t, cf.Prepared.Path, "empty")
	if err := os.Remove(filepath.Join(empty, "data")); err != nil {
		t.Fatal(err)
	}
	full := ignoredDir(t, cf.Prepared.Path, "full")
	for _, dir := range []string{empty, full} {
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}
	result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
	if err != nil || !result.Deferred || len(result.Undeletable) != 2 {
		t.Fatalf("見送っていない: %+v, %v", result, err)
	}
	if _, err := os.Lstat(empty); err != nil {
		t.Errorf("見送るのに空のディレクトリを消している: %v", err)
	}
}

// 目的: 書き込みの印が在るのに書けないものと、他人の項目が入った sticky のディレクトリを、消し始めないことを確認する。
// 与える情報: 差し替えの口で作った、印の在る書けないディレクトリと、sticky のディレクトリ。
// 成功条件: 見送りになり、`.git` が残ること。
func TestCleanup_権限の印では直せないものを消し始めない(t *testing.T) {
	self := uint32(os.Geteuid())
	for name, special := range map[string]workspace.DirAccess{
		"変更不可の印": {OwnerUID: self, Mode: 0o755, Writable: false},
		"sticky": {OwnerUID: self + 1, Mode: 0o777, Writable: true, Sticky: true},
	} {
		t.Run(name, func(t *testing.T) {
			cf := newCleanupFixtureWith(t, fixtureOptions{DirAccess: func(path string) (workspace.DirAccess, error) {
				switch {
				case filepath.Base(path) == "special":
					return special, nil
				case filepath.Base(filepath.Dir(path)) == "special":
					return workspace.DirAccess{OwnerUID: self + 1, Mode: 0o600, Writable: true}, nil
				}
				return workspace.DirAccess{OwnerUID: self, Mode: 0o700, Writable: true}, nil
			}})
			ignoredDir(t, cf.Prepared.Path, "special")
			result, err := cf.Manager.Cleanup(context.Background(), cleanupRequest(cf))
			if err != nil || !result.Deferred || len(result.Undeletable) != 1 {
				t.Fatalf("見送っていない: %+v, %v", result, err)
			}
			if _, err := os.Lstat(filepath.Join(cf.Prepared.Path, ".git")); err != nil {
				t.Errorf("`.git` が消えている: %v", err)
			}
		})
	}
}

// 目的: 概要に名前を出す範囲と件数の上限を確認する（受け入れ目標2。名前は公開される）。
// 与える情報: 理由が未コミットでない（名前を渡さない）とき、25件の未コミットのとき。
// 成功条件: 前者は件数だけで名前が出ず、後者は20件と「ほかにもあります」になること。
func TestOverview_名前を出す範囲と上限(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env.customer"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := fx.Manager.Overview(context.Background(), dir, nil, nil, false)
	if len(lines) != 1 || strings.Contains(lines[0], "customer") {
		t.Errorf("名前を出している: %q", lines)
	}
	var names []string
	for range 25 {
		names = append(names, ".env.customer")
	}
	lines = fx.Manager.Overview(context.Background(), dir, nil, names, false)
	if len(lines) != 21 || lines[20] != "ほかにもあります" {
		t.Errorf("上限が違う: %d 件 %q", len(lines), lines[len(lines)-1])
	}
}

// 目的: 調べが取り消されたら、検算のために開いた workspace を閉じ、worktree を残すことを確認する。
// 与える情報: 調べの途中で取り消される ctx。
// 成功条件: エラーになり、worktree が残り、workspace を閉じること。
func TestCleanup_調べが途中で止まったら開いたworkspaceを閉じる(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cf := newCleanupFixtureWith(t, fixtureOptions{DirAccess: func(string) (workspace.DirAccess, error) {
		cancel()
		return workspace.DirAccess{OwnerUID: uint32(os.Geteuid()), Mode: 0o700, Writable: true}, nil
	}})
	ignoredDir(t, cf.Prepared.Path, "sub")
	if _, err := cf.Manager.Cleanup(ctx, cleanupRequest(cf)); !errors.Is(err, context.Canceled) {
		t.Fatalf("取り消しが返らない: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(cf.Prepared.Path, ".git")); err != nil {
		t.Errorf("worktree が消えている: %v", err)
	}
	if got := countMethod(cf.Herdr.Methods(), herdr.MethodWorkspaceClose); got != 1 {
		t.Errorf("開いた workspace を閉じていない: %d 回", got)
	}
}
