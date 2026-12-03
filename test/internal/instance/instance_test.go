package instance_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/instance"
)

// tempDir は一時ディレクトリを作り、symlink を解決したパスを返す。
//
// **macOS の `/var` は `/private/var` への symlink である。**解決しないと、記録した場所と
// いまの場所の文字列が食い違って見える。
//
// t: 呼び出し元のテスト。
// 戻り値: 実体のパス。
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ci")
	if err != nil {
		t.Fatalf("一時ディレクトリを作れません: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// startedPaths は start の下に `.continuo_state/` を作り、state.json を作ったうえで Paths と State を返す。
func startedPaths(t *testing.T, start, workspaceRoot string) (instance.Paths, instance.State) {
	t.Helper()
	if err := os.MkdirAll(start, 0o755); err != nil {
		t.Fatalf("起動したディレクトリを作れません: %v", err)
	}
	p, err := instance.PathsFor(start)
	if err != nil {
		t.Fatalf("PathsFor: %v", err)
	}
	if err := p.EnsureStateDir(); err != nil {
		t.Fatalf("EnsureStateDir: %v", err)
	}
	st, err := instance.LoadOrCreateState(p, workspaceRoot, ".continuo.json")
	if err != nil {
		t.Fatalf("LoadOrCreateState: %v", err)
	}
	return p, st
}

// 目的: ULID が26文字の Crockford Base32 で、時刻順に並び、毎回違うことを確かめる（issue #369）。
//
// 与える情報: 1ミリ秒ずつ進めた時刻で作った ULID。
// 成功条件: 形が合い、時刻の早い順に文字列としても並び、同じ時刻でも重ならないこと。
func TestNewULID_26文字で時刻順に並び重ならない(t *testing.T) {
	base := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	prev := ""
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id, err := instance.NewULID(base.Add(time.Duration(i) * time.Millisecond))
		if err != nil {
			t.Fatalf("NewULID: %v", err)
		}
		if !instance.ValidULID(id) {
			t.Fatalf("形が合わない ULID: %q", id)
		}
		if prev != "" && id <= prev {
			t.Fatalf("時刻順に並ばない: %q のあとに %q", prev, id)
		}
		prev = id
		same, err := instance.NewULID(base)
		if err != nil {
			t.Fatalf("NewULID: %v", err)
		}
		if seen[same] {
			t.Fatalf("同じ時刻の ULID が重なった: %q", same)
		}
		seen[same] = true
	}
}

// 目的: 表示名と「自分の選択肢」の判定が計画のとおりであることを確かめる（issue #369）。
//
// 与える情報: 呼び名あり・なしの Instance と、選択肢の名前のいくつか。
// 成功条件: 表示名が `<呼び名>_<ULID>` か ULID で、ULID そのものと `_<ULID>` で終わる名前だけが自分のものであること。
func TestDisplayName_呼び名と自分の選択肢(t *testing.T) {
	const ulid = "01JF3Z8Q4W5N6P7R8S9T0V1X2Y"
	if got := instance.DisplayNameFor("", ulid); got != ulid {
		t.Fatalf("呼び名なしの表示名 = %q", got)
	}
	if got := instance.DisplayNameFor("worker1", ulid); got != "worker1_"+ulid {
		t.Fatalf("呼び名ありの表示名 = %q", got)
	}
	cases := map[string]bool{
		ulid:                         true,
		"worker1_" + ulid:            true,
		"old-name_" + ulid:           true,
		"worker1" + ulid:             false, // `_` が無い
		ulid + "_worker1":            false,
		"01JG0000000000000000000000": false,
		"":                           false,
	}
	for name, want := range cases {
		if got := instance.OwnsOption(ulid, name); got != want {
			t.Fatalf("OwnsOption(%q) = %v, want %v", name, got, want)
		}
	}
	if instance.OwnsOption("", "") {
		t.Fatal("ULID が空なら何も自分のものではない")
	}
}

// 目的: `.continuo_state/` を 0700 で作り、中に `*` だけの .gitignore を置くことを確かめる（issue #369）。
//
// 与える情報: 空の起動したディレクトリ。
// 成功条件: `.continuo_state/` の権限が 0700 で、`.gitignore` の中身が `*` の1行であること。2回目も通ること。
func TestEnsureStateDir_0700で作りgitignoreを置く(t *testing.T) {
	start := tempDir(t)
	p, err := instance.PathsFor(start)
	if err != nil {
		t.Fatalf("PathsFor: %v", err)
	}
	if err := p.EnsureStateDir(); err != nil {
		t.Fatalf("EnsureStateDir: %v", err)
	}
	fi, err := os.Stat(p.StateDir())
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("権限が %v（0700 でない）", fi.Mode().Perm())
	}
	raw, err := os.ReadFile(filepath.Join(p.StateDir(), instance.GitignoreFileName))
	if err != nil {
		t.Fatalf(".gitignore を読めない: %v", err)
	}
	if string(raw) != "*\n" {
		t.Fatalf(".gitignore の中身 = %q", raw)
	}
	if err := p.EnsureStateDir(); err != nil {
		t.Fatalf("2回目の EnsureStateDir: %v", err)
	}
}

// 目的: `.continuo_state/` が symlink なら止めることを確かめる（辿った先へロックと state.json を落とさない）。
//
// 与える情報: 別のディレクトリを指す symlink の `.continuo_state`。
// 成功条件: EnsureStateDir がエラーを返すこと。
func TestEnsureStateDir_symlinkなら止める(t *testing.T) {
	start := tempDir(t)
	other := tempDir(t)
	if err := os.Symlink(other, filepath.Join(start, instance.StateDirName)); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	p, _ := instance.PathsFor(start)
	if err := p.EnsureStateDir(); err == nil {
		t.Fatal("symlink の .continuo_state/ を受け付けた")
	}
}

// 目的: 置き場所が `.continuo_state/` の下に1か所で決まることを確かめる（issue #369）。
//
// 与える情報: 起動したディレクトリ。
// 成功条件: 各ファイルのパスが計画の名前で `.continuo_state/` の直下にあること。
func TestPaths_置き場所はcontinuo_stateの下(t *testing.T) {
	start := tempDir(t)
	p, err := instance.PathsForConfig(filepath.Join(start, "WORKFLOW.md"))
	if err != nil {
		t.Fatalf("PathsForConfig: %v", err)
	}
	sd := filepath.Join(start, ".continuo_state")
	want := map[string]string{
		"StateDir":           sd,
		"LockPath":           filepath.Join(sd, "continuo.lock"),
		"StatePath":          filepath.Join(sd, "state.json"),
		"IssuesDir":          filepath.Join(sd, "issues"),
		"QuotaPath":          filepath.Join(sd, "quota.json"),
		"MarginStatusPath":   filepath.Join(sd, "margin-status"),
		"StatuslineFetchDir": filepath.Join(sd, "statusline-fetch"),
		"PluginsDir":         filepath.Join(sd, "plugins"),
		"BranchesPath":       filepath.Join(sd, "branches.json"),
		"ReleasedPath":       filepath.Join(sd, "released.json"),
		"OwnItemsPath":       filepath.Join(sd, "own-items.json"),
	}
	got := map[string]string{
		"StateDir":           p.StateDir(),
		"LockPath":           p.LockPath(),
		"StatePath":          p.StatePath(),
		"IssuesDir":          p.IssuesDir(),
		"QuotaPath":          p.QuotaPath(),
		"MarginStatusPath":   p.MarginStatusPath(),
		"StatuslineFetchDir": p.StatuslineFetchDir(),
		"PluginsDir":         p.PluginsDir(),
		"BranchesPath":       p.BranchesPath(),
		"ReleasedPath":       p.ReleasedPath(),
		"OwnItemsPath":       p.OwnItemsPath(),
	}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("%s = %q, want %q", k, got[k], w)
		}
	}
	if _, err := instance.PathsFor("relative/dir"); err == nil {
		t.Fatal("相対パスを受け付けた")
	}
	if (instance.Paths{}).LockPath() != "" {
		t.Fatal("ゼロ値の Paths がパスを返した（カレントディレクトリへ書いてしまう）")
	}
}

// 目的: 初回は ULID と作った場所を state.json に書き、2回目は同じ ULID を読むことを確かめる（照合の (1)）。
//
// 与える情報: 空の起動したディレクトリで2回呼ぶ。
// 成功条件: 2回とも同じ ULID で、state.json の state_dir がいまの `.continuo_state/` であること。
func TestLoadOrCreateState_初回に作り2回目は同じULIDを読む(t *testing.T) {
	start := tempDir(t)
	p, st := startedPaths(t, start, filepath.Join(start, "wt"))
	if !instance.ValidULID(st.ContinuoID) {
		t.Fatalf("ULID の形が合わない: %q", st.ContinuoID)
	}
	if st.StateDir != p.StateDir() {
		t.Fatalf("state_dir = %q, want %q", st.StateDir, p.StateDir())
	}
	again, err := instance.LoadOrCreateState(p, filepath.Join(start, "wt"), ".continuo.json")
	if err != nil {
		t.Fatalf("2回目: %v", err)
	}
	if again.ContinuoID != st.ContinuoID {
		t.Fatalf("2回目の ULID が変わった: %q → %q", st.ContinuoID, again.ContinuoID)
	}
	raw, err := os.ReadFile(p.StatePath())
	if err != nil {
		t.Fatalf("state.json を読めない: %v", err)
	}
	var onDisk map[string]string
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("state.json が JSON でない: %v", err)
	}
	if onDisk["continuo_id"] != st.ContinuoID || onDisk["state_dir"] != p.StateDir() {
		t.Fatalf("state.json の中身 = %v", onDisk)
	}
}

// copyStateDir は src の `.continuo_state/` の state.json を dst の `.continuo_state/` へ写す。
func copyStateDir(t *testing.T, src, dst instance.Paths) {
	t.Helper()
	if err := os.MkdirAll(dst.StateDir(), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	raw, err := os.ReadFile(src.StatePath())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := os.WriteFile(dst.StatePath(), raw, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// 目的: 写した `.continuo_state/` は、元の場所に同じ ULID が残っていれば止めることを確かめる（照合の (2)）。
//
// 与える情報: 元の場所の `.continuo_state/` を別のディレクトリへ写したもの。
// 成功条件: 写した側の LoadOrCreateState と CheckCopied が *CopiedError を返すこと。
func TestLoadOrCreateState_写したものは止める(t *testing.T) {
	root := tempDir(t)
	orig, _ := startedPaths(t, filepath.Join(root, "a"), filepath.Join(root, "wt"))
	copied, err := instance.PathsFor(filepath.Join(root, "b"))
	if err != nil {
		t.Fatalf("PathsFor: %v", err)
	}
	copyStateDir(t, orig, copied)

	_, err = instance.LoadOrCreateState(copied, filepath.Join(root, "wt"), ".continuo.json")
	var ce *instance.CopiedError
	if !errors.As(err, &ce) {
		t.Fatalf("写したものを止めなかった: %v", err)
	}
	st, err := instance.ReadState(copied)
	if err != nil {
		t.Fatalf("ReadState: %v", err)
	}
	if err := instance.CheckCopied(copied, st); !errors.As(err, &ce) {
		t.Fatalf("CheckCopied が写したものを止めなかった: %v", err)
	}
	// 元の場所はそのまま動く。
	if _, err := instance.LoadOrCreateState(orig, filepath.Join(root, "wt"), ".continuo.json"); err != nil {
		t.Fatalf("元の場所が止まった: %v", err)
	}
}

// 目的: 移しただけで worktree が残っていなければ、記録をいまの場所へ書き直して続けることを確かめる（照合の (3)）。
//
// 与える情報: `.continuo_state/` を別のディレクトリへ rename したもの。worktree の根は空。
// 成功条件: 同じ ULID で続き、state.json の state_dir がいまの場所に書き直されていること。
func TestLoadOrCreateState_移しただけなら記録を書き直して続ける(t *testing.T) {
	root := tempDir(t)
	orig, st := startedPaths(t, filepath.Join(root, "a"), filepath.Join(root, "wt"))
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	moved, _ := instance.PathsFor(filepath.Join(root, "b"))
	if err := os.Rename(orig.StateDir(), moved.StateDir()); err != nil {
		t.Fatalf("rename: %v", err)
	}
	got, err := instance.LoadOrCreateState(moved, filepath.Join(root, "wt"), ".continuo.json")
	if err != nil {
		t.Fatalf("移しただけなのに止まった: %v", err)
	}
	if got.ContinuoID != st.ContinuoID || got.StateDir != moved.StateDir() {
		t.Fatalf("got = %+v", got)
	}
	again, err := instance.ReadState(moved)
	if err != nil || again.StateDir != moved.StateDir() {
		t.Fatalf("記録が書き直されていない: %+v, %v", again, err)
	}
}

// 目的: 移したのに自分の ULID の下に worktree が残っていれば止めることを確かめる（照合の (3)）。
//
// 与える情報: `.continuo_state/` を rename し、`<workspace.root>/<ULID>/<host>/<owner>/<repo>/<スラグ>/.git`（ファイル）を置いたもの。
// 成功条件: *MovedWithWorktreesError が返り、state.json が書き直されていないこと。
func TestLoadOrCreateState_移してworktreeが残っていれば止める(t *testing.T) {
	root := tempDir(t)
	wt := filepath.Join(root, "wt")
	orig, st := startedPaths(t, filepath.Join(root, "a"), wt)
	leaf := filepath.Join(wt, st.ContinuoID, "github.com", "octocat", "hello-world", "1-x")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(leaf, ".git"), []byte("gitdir: /x\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	moved, _ := instance.PathsFor(filepath.Join(root, "b"))
	if err := os.Rename(orig.StateDir(), moved.StateDir()); err != nil {
		t.Fatalf("rename: %v", err)
	}
	_, err := instance.LoadOrCreateState(moved, wt, ".continuo.json")
	var me *instance.MovedWithWorktreesError
	if !errors.As(err, &me) {
		t.Fatalf("worktree が残っているのに止めなかった: %v", err)
	}
	if me.WorktreeRoot != filepath.Join(wt, st.ContinuoID) {
		t.Fatalf("WorktreeRoot = %q", me.WorktreeRoot)
	}
	again, _ := instance.ReadState(moved)
	if again.StateDir != orig.StateDir() {
		t.Fatalf("止めたのに記録が書き直された: %q", again.StateDir)
	}
}

// moveStateDir は root/a で起動した `.continuo_state/` を root/b へ rename し、移した先の Paths と State を返す。
func moveStateDir(t *testing.T, root, wt string) (instance.Paths, instance.Paths, instance.State) {
	t.Helper()
	orig, st := startedPaths(t, filepath.Join(root, "a"), wt)
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	moved, _ := instance.PathsFor(filepath.Join(root, "b"))
	if err := os.Rename(orig.StateDir(), moved.StateDir()); err != nil {
		t.Fatalf("rename: %v", err)
	}
	return orig, moved, st
}

// 目的: 片付けたあとに残る空の段（`<host>/<owner>/<repo>` やスラグの空ディレクトリ）だけなら、移したものとして続けることを確かめる（issue #369 実装レビュー1周目 HIGH）。
//
// 与える情報: `.continuo_state/` を rename し、`<workspace.root>/<ULID>/` の下に `.git` も身元ファイルも無い4階層の空ディレクトリと、途中の段の空ディレクトリを置いたもの。
// 成功条件: 止まらずに同じ ULID で続き、state.json の state_dir がいまの場所に書き直されていること。
func TestLoadOrCreateState_移して空の段だけ残っていれば続ける(t *testing.T) {
	root := tempDir(t)
	wt := filepath.Join(root, "wt")
	_, moved, st := moveStateDir(t, root, wt)
	for _, d := range []string{
		filepath.Join(wt, st.ContinuoID, "github.com", "octocat", "hello-world", "1-x"),
		filepath.Join(wt, st.ContinuoID, "github.com", "octocat", "spoon-knife"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	got, err := instance.LoadOrCreateState(moved, wt, ".continuo.json")
	if err != nil {
		t.Fatalf("空の段だけなのに止まった: %v", err)
	}
	if got.ContinuoID != st.ContinuoID || got.StateDir != moved.StateDir() {
		t.Fatalf("got = %+v", got)
	}
}

// 目的: 末端に身元ファイル（設定の名前）だけが残っていても worktree と見て止めることを確かめる。
//
// 与える情報: `.continuo_state/` を rename し、4階層の末端に `.custom-identity.json` だけを置いたもの。身元ファイルの名前に同じ名前を渡す。
// 成功条件: *MovedWithWorktreesError が返ること。名前を既定の `.continuo.json` で渡すと止まらないこと。
func TestHasWorktrees_身元ファイルの名前は設定に従う(t *testing.T) {
	root := tempDir(t)
	wt := filepath.Join(root, "wt")
	_, moved, st := moveStateDir(t, root, wt)
	leaf := filepath.Join(wt, st.ContinuoID, "github.com", "octocat", "hello-world", "1-x")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(leaf, ".custom-identity.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if has, err := instance.HasWorktrees(wt, st.ContinuoID, ".continuo.json"); err != nil || has {
		t.Fatalf("別の名前の身元ファイルを worktree と見た: has=%v err=%v", has, err)
	}
	_, err := instance.LoadOrCreateState(moved, wt, ".custom-identity.json")
	var me *instance.MovedWithWorktreesError
	if !errors.As(err, &me) {
		t.Fatalf("身元ファイルが残っているのに止めなかった: %v", err)
	}
}

// 目的: 記録した元の場所の state.json が在るのに壊れているときは、移したものに流さずに止めることを確かめる（issue #369 実装レビュー1周目 MEDIUM）。
//
// 与える情報: `.continuo_state/` を写し（元を残し）、元の state.json を JSON でない中身に書き換えたもの。
// 成功条件: LoadOrCreateState と CheckCopied がエラーを返し、それが *CopiedError ではなく、エラーに元の state.json のパスが含まれ、写した側の state.json が書き直されていないこと。
func TestCheckCopied_元のstate_jsonが壊れていれば止める(t *testing.T) {
	root := tempDir(t)
	wt := filepath.Join(root, "wt")
	orig, st := startedPaths(t, filepath.Join(root, "a"), wt)
	if err := os.MkdirAll(filepath.Join(root, "b", instance.StateDirName), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	copied, _ := instance.PathsFor(filepath.Join(root, "b"))
	raw, err := os.ReadFile(orig.StatePath())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := os.WriteFile(copied.StatePath(), raw, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(orig.StatePath(), []byte("not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err = instance.LoadOrCreateState(copied, wt, ".continuo.json")
	var ce *instance.CopiedError
	if err == nil || errors.As(err, &ce) {
		t.Fatalf("壊れた元の state.json で止まらなかった（または写したものとした）: %v", err)
	}
	if !strings.Contains(err.Error(), orig.StatePath()) {
		t.Fatalf("エラーに元の state.json のパスが無い: %v", err)
	}
	if err := instance.CheckCopied(copied, st); err == nil || errors.As(err, &ce) {
		t.Fatalf("CheckCopied が止めなかった: %v", err)
	}
	again, _ := instance.ReadState(copied)
	if again.StateDir != orig.StateDir() {
		t.Fatalf("止めたのに記録が書き直された: %q", again.StateDir)
	}
}

// 目的: 移したあとに元の場所で別の continuo を作っただけなら、写したものとは見なさないことを確かめる（照合の (2) の但し書き）。
//
// 与える情報: `.continuo_state/` を rename し、元の場所で新しく起動したもの。
// 成功条件: 移した側が止まらずに同じ ULID で続くこと。
func TestLoadOrCreateState_元の場所が別のULIDなら写したものではない(t *testing.T) {
	root := tempDir(t)
	wt := filepath.Join(root, "wt")
	orig, st := startedPaths(t, filepath.Join(root, "a"), wt)
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	moved, _ := instance.PathsFor(filepath.Join(root, "b"))
	if err := os.Rename(orig.StateDir(), moved.StateDir()); err != nil {
		t.Fatalf("rename: %v", err)
	}
	_, other := startedPaths(t, filepath.Join(root, "a"), wt)
	if other.ContinuoID == st.ContinuoID {
		t.Fatal("元の場所で新しく作った ULID が同じになった")
	}
	got, err := instance.LoadOrCreateState(moved, wt, ".continuo.json")
	if err != nil || got.ContinuoID != st.ContinuoID {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

// 目的: サブコマンド用の読むだけの開き方が、まだ起動していないディレクトリで ErrNotStarted を返し、何も作らないことを確かめる。
//
// 与える情報: `.continuo_state/` の無い起動したディレクトリ。
// 成功条件: ReadState が ErrNotStarted を返し、`.continuo_state/` が作られず、ULIDOrPlaceholder が `<ULID>` を返すこと。
func TestReadState_まだ起動していなければ作らずに知らせる(t *testing.T) {
	start := tempDir(t)
	p, _ := instance.PathsFor(start)
	if _, err := instance.ReadState(p); !errors.Is(err, instance.ErrNotStarted) {
		t.Fatalf("ErrNotStarted でない: %v", err)
	}
	if _, err := os.Stat(p.StateDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".continuo_state/ が作られた: %v", err)
	}
	if got := instance.ULIDOrPlaceholder(p); got != instance.ULIDPlaceholder {
		t.Fatalf("ULIDOrPlaceholder = %q", got)
	}
}

// 目的: doctor の仮の ULID が、呼ぶたびに違い、state.json を書かないことを確かめる。
//
// 与える情報: `.continuo_state/` の無い起動したディレクトリで2回作る。
// 成功条件: 2つの ULID が違い、どちらも仮であり、`.continuo_state/` が作られないこと。
func TestProvisional_呼ぶたびに違い何も書かない(t *testing.T) {
	start := tempDir(t)
	p, _ := instance.PathsFor(start)
	a, err := instance.Provisional(p, "")
	if err != nil {
		t.Fatalf("Provisional: %v", err)
	}
	b, err := instance.Provisional(p, "")
	if err != nil {
		t.Fatalf("Provisional: %v", err)
	}
	if a.ULID() == b.ULID() || !a.IsProvisional() || !b.IsProvisional() {
		t.Fatalf("仮の ULID: %q / %q", a.ULID(), b.ULID())
	}
	if _, err := os.Stat(p.StateDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".continuo_state/ が作られた: %v", err)
	}
}

// 目的: socket の置き場所が `<CONTINUO_RUNTIME_DIR>/<ULID>/hooks.sock` になり、ULID の段が 0700 で作られることを確かめる。
//
// 与える情報: PrepareSockets の引数（CONTINUO_RUNTIME_DIR の値に当たるもの）に渡す一時ディレクトリ。
// **環境変数は設定しない。**引数で渡す値がそのまま置き場所になることを見る。
// 成功条件: パスがその形で、ディレクトリの権限が 0700 であること。worktree の根が `<root>/<ULID>` であること。
func TestPrepareSockets_ULIDごとの段に置く(t *testing.T) {
	start := tempDir(t)
	// **socket のパスは103バイトまでなので、短い `/tmp` の下に置く**（macOS の既定の TMPDIR は長い）。
	rt, err := os.MkdirTemp("/tmp", "rt")
	if err != nil {
		t.Fatalf("一時ディレクトリを作れません: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rt) })
	p, st := startedPaths(t, start, filepath.Join(start, "wt"))
	inst, err := instance.New(p, st, "worker1")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	dir, sock, err := inst.PrepareSockets(rt)
	if err != nil {
		t.Fatalf("PrepareSockets: %v", err)
	}
	if dir != filepath.Join(rt, st.ContinuoID) || sock != filepath.Join(rt, st.ContinuoID, "hooks.sock") {
		t.Fatalf("dir=%q sock=%q", dir, sock)
	}
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("ULID の段の権限: %v %v", fi, err)
	}
	if got := inst.WorktreeRoot("/w"); got != filepath.Join("/w", st.ContinuoID) {
		t.Fatalf("WorktreeRoot = %q", got)
	}
	if !strings.HasPrefix(inst.DisplayName(), "worker1_") || !inst.IsOwnOption(inst.DisplayName()) {
		t.Fatalf("DisplayName = %q", inst.DisplayName())
	}
}
