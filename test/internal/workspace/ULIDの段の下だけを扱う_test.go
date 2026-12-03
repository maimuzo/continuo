package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/workspace"
)

// issue #369: worktree を `<workspace.root>/<ULID>/` の下に分け、branch の控え（branches.json）に在るものだけを消し、
// clone のロックでプロセスをまたいで workspace の開け閉めの順番を決める。

// ulidA と ulidB はテストで使う continuo の ULID である（ULID の形を満たす架空の値）。
const (
	ulidA = "01JF3Z8Q4W5N6P7R8S9T0V1X2Y"
	ulidB = "01JG0000000000000000000K7M"
)

// writeFakeIdentity は、dir に身元ファイルだけを置いた「worktree らしきディレクトリ」を作る。
func writeFakeIdentity(t *testing.T, dir, identityFile, issueURL string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("%s を作れない: %v", dir, err)
	}
	raw, _ := json.Marshal(map[string]any{"issue_url": issueURL})
	if err := os.WriteFile(filepath.Join(dir, identityFile), raw, 0o600); err != nil {
		t.Fatalf("身元ファイルを書けない: %v", err)
	}
}

// 目的: ULID を渡した Manager が、worktree を `<workspace.root>/<ULID>/<host>/<owner>/<repo>/<スラグ>` に作り、
// 身元ファイルに owner_id を書き、走査では自分の ULID の下だけを見ることを確かめる。
// 与える情報: ULID A の Manager。別の ULID B の段の下と、どの ULID の段の下でもない（前の版の）場所に、
// 身元ファイルを持つディレクトリを置く。
// 成功条件: Prepare のパスが `<root>/<ULID A>/github.com/octocat/hello-world/…` で、身元ファイルの owner_id が ULID A、
// Scan が自分の1件だけを返すこと。
func TestULID_worktreeは自分のULIDの段の下に作り走査も自分の下だけを見る(t *testing.T) {
	fx := newFixture(t, fixtureOptions{InstanceULID: ulidA})
	ctx := context.Background()

	resolvedBase, err := filepath.EvalSymlinks(fx.Root)
	if err != nil {
		t.Fatalf("root を解決できない: %v", err)
	}
	if got, want := fx.Manager.ResolvedRoot(), filepath.Join(resolvedBase, ulidA); got != want {
		t.Fatalf("ResolvedRoot = %q, want %q", got, want)
	}
	if got := fx.Manager.BaseRoot(); got != resolvedBase {
		t.Fatalf("BaseRoot = %q, want %q", got, resolvedBase)
	}

	prepared, err := fx.Manager.Prepare(ctx, sampleIssue(188))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	wantPrefix := filepath.Join(resolvedBase, ulidA, "github.com", "octocat", "hello-world") + string(filepath.Separator)
	if !strings.HasPrefix(prepared.Path, wantPrefix) {
		t.Fatalf("worktree のパス = %q, want %q の下", prepared.Path, wantPrefix)
	}
	if err := fx.Manager.WriteIdentity(ctx, prepared.Path, workspace.Identity{IssueURL: sampleIssue(188).URL}); err != nil {
		t.Fatalf("WriteIdentity に失敗した: %v", err)
	}
	identity, err := fx.Manager.ReadIdentity(prepared.Path)
	if err != nil {
		t.Fatalf("ReadIdentity に失敗した: %v", err)
	}
	if identity.OwnerID != ulidA {
		t.Fatalf("身元ファイルの owner_id = %q, want %q", identity.OwnerID, ulidA)
	}

	idFile := fx.Config.Workspace.IdentityFile
	writeFakeIdentity(t, filepath.Join(fx.Root, ulidB, "github.com", "octocat", "hello-world", "continuo-octocat-hello-world-7"),
		idFile, "https://github.com/octocat/hello-world/issues/7")
	writeFakeIdentity(t, filepath.Join(fx.Root, "github.com", "octocat", "hello-world", "continuo-octocat-hello-world-8"),
		idFile, "https://github.com/octocat/hello-world/issues/8")

	scanned, err := fx.Manager.Scan()
	if err != nil {
		t.Fatalf("Scan に失敗した: %v", err)
	}
	if len(scanned) != 1 || scanned[0].Path != prepared.Path {
		t.Fatalf("Scan = %+v, want 自分の worktree %q の1件だけ", scanned, prepared.Path)
	}
}

// 目的: ULID の形でない値を渡すと、Manager を組み立てないことを確かめる（パスの段に混ぜない）。
// 与える情報: InstanceULID に `../x` を渡す。
// 成功条件: workspace.New が誤りを返すこと。
func TestULID_形でない値はManagerを組み立てない(t *testing.T) {
	cfg := *config.DefaultConfig()
	cfg.Workspace.Root = filepath.Join(t.TempDir(), "worktrees")
	if _, err := workspace.New(workspace.Options{Config: cfg, HomeDir: t.TempDir(), InstanceULID: "../x"}); err == nil {
		t.Fatal("ULID の形でない値で workspace.New が通った")
	}
	if _, err := workspace.New(workspace.Options{Config: cfg, HomeDir: t.TempDir(), BranchesPath: "branches.json"}); err == nil {
		t.Fatal("相対パスの BranchesPath で workspace.New が通った")
	}
}

// readBranchesJSON は branches.json の (repo, branch) の組を読む。
func readBranchesJSON(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("branches.json を読めない: %v", err)
	}
	var file struct {
		Branches []struct {
			Repo   string `json:"repo"`
			Branch string `json:"branch"`
		} `json:"branches"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("branches.json を解釈できない: %v\n%s", err, raw)
	}
	var names []string
	for _, b := range file.Branches {
		names = append(names, b.Branch)
	}
	return names
}

// 目的: 孤児の掃除が、控え（branches.json）に在る branch だけを消し、控えに無い branch（同じ clone を使う
// 別の continuo のもの）を残すことを確かめる。Prepare が自分の branch を控えに足すことも確かめる。
// 与える情報: 控えを持つ Manager で Prepare し、控えに足した `continuo/orphan-mine` と、控えに無い
// `continuo/orphan-other` を作って掃除する。
// 成功条件: Prepare の branch が控えに在り、掃除で `continuo/orphan-mine` だけが消えて控えからも外れ、
// `continuo/orphan-other` が残ること。
func TestBranches_孤児の掃除は控えに在るbranchだけを消す(t *testing.T) {
	branchesPath := filepath.Join(t.TempDir(), "branches.json")
	fx := newFixture(t, fixtureOptions{InstanceULID: ulidA, BranchesPath: branchesPath})
	ctx := context.Background()

	prepared, err := fx.Manager.Prepare(ctx, sampleIssue(188))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	if got := readBranchesJSON(t, branchesPath); !slices.Contains(got, prepared.Branch.String()) {
		t.Fatalf("Prepare の branch が控えに無い: %v", got)
	}

	runGit(t, fx.Repo.Dir, "branch", "continuo/orphan-mine")
	runGit(t, fx.Repo.Dir, "branch", "continuo/orphan-other")
	if err := fx.Manager.RecordBranch(fx.Repo.Dir, "continuo/orphan-mine"); err != nil {
		t.Fatalf("RecordBranch に失敗した: %v", err)
	}

	deleted, err := fx.Manager.SweepOrphanBranches(ctx, workspace.OrphanBranchSweepRequest{
		Worktrees: []string{prepared.Path},
	})
	if err != nil {
		t.Fatalf("SweepOrphanBranches に失敗した: %v", err)
	}
	if len(deleted) != 1 || !strings.HasSuffix(deleted[0], "continuo/orphan-mine") {
		t.Fatalf("消した branch = %v, want continuo/orphan-mine の1本", deleted)
	}
	branches := runGit(t, fx.Repo.Dir, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if !strings.Contains(branches, "continuo/orphan-other") {
		t.Fatalf("控えに無い branch を消した: %s", branches)
	}
	if got := readBranchesJSON(t, branchesPath); slices.Contains(got, "continuo/orphan-mine") {
		t.Fatalf("消した branch が控えに残っている: %v", got)
	}
}

// 目的: 控えを読めないときは、孤児の掃除が1本も消さないことを確かめる（消さない側へ倒す）。
// 与える情報: 壊れた branches.json と、接頭辞に合う worktree の無い branch。
// 成功条件: 1本も消さず、branch が残ること。
func TestBranches_控えが壊れていれば孤児の掃除は1本も消さない(t *testing.T) {
	branchesPath := filepath.Join(t.TempDir(), "branches.json")
	fx := newFixture(t, fixtureOptions{BranchesPath: branchesPath})
	ctx := context.Background()
	prepared, err := fx.Manager.Prepare(ctx, sampleIssue(188))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	runGit(t, fx.Repo.Dir, "branch", "continuo/orphan")
	if err := os.WriteFile(branchesPath, []byte("{broken"), 0o600); err != nil {
		t.Fatalf("壊れた控えを書けない: %v", err)
	}
	deleted, err := fx.Manager.SweepOrphanBranches(ctx, workspace.OrphanBranchSweepRequest{Worktrees: []string{prepared.Path}})
	if err != nil || len(deleted) != 0 {
		t.Fatalf("SweepOrphanBranches = (%v, %v), want 1本も消さない", deleted, err)
	}
}

// 目的: `continuo abandon` の branch だけの片付けの部品が、控えに無い branch を Foreign と答え、消さないことを確かめる。
// 控えに足したあとは消せて、控えからも外れることも確かめる。
// 与える情報: issue 4001 の branch を clone に作り、控えには足さない。
// 成功条件: FindIssueBranch が Foreign を返し、DeleteIssueBranch が誤りを返して branch が残る。
// RecordBranch のあとは Foreign が偽になり、消せて、控えから外れる。
func TestBranches_控えに無い残ったbranchはForeignと答えて消さない(t *testing.T) {
	branchesPath := filepath.Join(t.TempDir(), "branches.json")
	fx := newFixture(t, fixtureOptions{InstanceULID: ulidA, BranchesPath: branchesPath})
	ctx := context.Background()
	issue := sampleIssue(4001)
	name, _, err := workspace.RenderBranch(fx.Config.Herdr.Worktree.BranchTemplate, issue)
	if err != nil {
		t.Fatalf("branch 名を組み立てられない: %v", err)
	}
	runGit(t, fx.Repo.Dir, "branch", name.String())

	found, err := fx.Manager.FindIssueBranch(ctx, issue)
	if err != nil {
		t.Fatalf("FindIssueBranch に失敗した: %v", err)
	}
	if !found.Exists || !found.Foreign {
		t.Fatalf("FindIssueBranch = %+v, want Exists かつ Foreign", found)
	}
	if err := fx.Manager.DeleteIssueBranch(ctx, found); err == nil {
		t.Fatal("控えに無い branch を DeleteIssueBranch が消した")
	}
	if !strings.Contains(runGit(t, fx.Repo.Dir, "branch", "--list", name.String()), name.String()) {
		t.Fatal("控えに無い branch が消えた")
	}

	if err := fx.Manager.RecordBranch(fx.Repo.Dir, name.String()); err != nil {
		t.Fatalf("RecordBranch に失敗した: %v", err)
	}
	found, err = fx.Manager.FindIssueBranch(ctx, issue)
	if err != nil || found.Foreign {
		t.Fatalf("控えに足したあとの FindIssueBranch = (%+v, %v), want Foreign が偽", found, err)
	}
	if err := fx.Manager.DeleteIssueBranch(ctx, found); err != nil {
		t.Fatalf("控えに在る branch を消せない: %v", err)
	}
	if got := readBranchesJSON(t, branchesPath); slices.Contains(got, name.String()) {
		t.Fatalf("消した branch が控えに残っている: %v", got)
	}
}

// holdCloneLockAsOtherProcess は、別のプロセスの continuo が clone のロックを持っている形を作る
// （同じファイルを別の fd で開いて flock する。flock は開いたファイルごとに掛かる）。
// 戻り値: ロックを放す関数。
func holdCloneLockAsOtherProcess(t *testing.T, repoDir string) func() {
	t.Helper()
	path := filepath.Join(repoDir, ".git", workspace.CloneLockFileName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("clone のロックファイルを開けない: %v", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		t.Fatalf("clone のロックを取れない: %v", err)
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
	t.Cleanup(release)
	return release
}

// 目的: 別のプロセスが clone のロックを持っている間、statusline取得は workspace を作らずに見送り、
// 着手の段7 は worktree.open を送らずに待ち、放されたあとに開くことを確かめる。
// 与える情報: 別の fd で clone のロックを持ったまま、OpenStatuslineWorkspace と Prepare を呼ぶ。
// 成功条件: OpenStatuslineWorkspace が ErrStatuslineCloneBusy を返し workspace.create を送らない。
// Prepare は holdWait 待っても返らず worktree.open を送らない。放したあとに Prepare が成功する。
func TestCloneLock_別のプロセスが持つ間はstatusline取得を見送り段7は待つ(t *testing.T) {
	fx := newStatuslineFixture(t, fixtureOptions{})
	release := holdCloneLockAsOtherProcess(t, fx.Repo.Dir)
	before := len(fx.Herdr.Requests())

	if _, err := fx.Manager.OpenStatuslineWorkspace(context.Background(), fx.Repo.Dir); !errors.Is(err, workspace.ErrStatuslineCloneBusy) {
		t.Fatalf("OpenStatuslineWorkspace = %v, want ErrStatuslineCloneBusy", err)
	}
	if got := methodsAfter(fx.Herdr, before); slices.Contains(got, herdr.MethodWorkspaceCreate) {
		t.Fatalf("ロックが持たれているのに workspace.create を送った: %v", got)
	}

	prepared := asyncResult(func() error {
		_, err := fx.Manager.Prepare(context.Background(), sampleIssue(188))
		return err
	})
	time.Sleep(holdWait)
	assertNotReturned(t, prepared, "Prepare")
	if got := methodsAfter(fx.Herdr, before); slices.Contains(got, herdr.MethodWorktreeOpen) {
		t.Fatalf("ロックが持たれているのに worktree.open を送った: %v", got)
	}
	release()
	if err := waitResult(t, prepared, "Prepare"); err != nil {
		t.Fatalf("放したあとの Prepare が失敗した: %v", err)
	}
	if got := methodsAfter(fx.Herdr, before); !slices.Contains(got, herdr.MethodWorktreeOpen) {
		t.Fatalf("放したあとに worktree.open を送っていない: %v", got)
	}
}

// 目的: 別のプロセスが clone のロックを持っている間、巡回の中の片付け（NoWait）が待たずに ErrCloneBusy を返し、
// 何も消さないことを確かめる。待つ片付けは ctx が切れたら諦めることも確かめる。
// 与える情報: worktree を1つ用意したあと、別の fd で clone のロックを持ち、NoWait と、期限付きの待つ Cleanup を呼ぶ。
// 成功条件: NoWait は ErrCloneBusy、待つほうは context.DeadlineExceeded を返し、worktree が残ること。
func TestCloneLock_別のプロセスが持つ間はNoWaitの片付けがErrCloneBusyを返す(t *testing.T) {
	cf := newCleanupFixtureWith(t, fixtureOptions{})
	holdCloneLockAsOtherProcess(t, cf.Repo.Dir)

	if _, err := cf.Manager.Cleanup(context.Background(), forceCleanup(cf.Prepared.Path, true)); !errors.Is(err, workspace.ErrCloneBusy) {
		t.Fatalf("NoWait の Cleanup = %v, want ErrCloneBusy", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), holdWait)
	defer cancel()
	if _, err := cf.Manager.Cleanup(ctx, forceCleanup(cf.Prepared.Path, false)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("待つ Cleanup = %v, want context.DeadlineExceeded", err)
	}
	if _, err := os.Stat(cf.Prepared.Path); err != nil {
		t.Fatalf("ロックが持たれているのに worktree が消えた: %v", err)
	}
}

// 目的: ULID を渡した Manager の statusline取得が、label に ULID を足し、`claude.config_dir` を書いたときだけ
// `CLAUDE_CONFIG_DIR` を `workspace.create` の env に載せ、閉じ残しの片付けでは他の ULID の label の
// workspace を閉じないことを確かめる。
// 与える情報: ULID A と `claude.config_dir` を持つ Manager。閉じ残しの一覧に、ULID B の label の workspace を入れる。
// 成功条件: workspace.create の label が `continuo statusline fetch <ULID A>`、env の CLAUDE_CONFIG_DIR が設定の値で、
// 閉じ残しの片付けが ULID B の workspace に workspace.close を送らずに一覧から外すこと。
func TestStatuslineULID_labelにULIDを足しenvに設定ディレクトリを載せ他のULIDの閉じ残しを閉じない(t *testing.T) {
	configDir := t.TempDir()
	fx := newStatuslineFixture(t, fixtureOptions{
		InstanceULID: ulidA,
		Mutate:       func(cfg *config.Config) { cfg.Claude.ConfigDir = configDir },
	})
	ws, _ := openStatusline(t, fx, fx.Repo.Dir)
	var create *recordedRequest
	for _, r := range fx.Herdr.Requests() {
		if r.Method == herdr.MethodWorkspaceCreate {
			r := r
			create = &r
		}
	}
	if create == nil {
		t.Fatal("workspace.create が届いていない")
	}
	wantLabel := herdr.StatuslineFetchLabelFor(ulidA)
	if create.Params["label"] != wantLabel || wantLabel != "continuo statusline fetch "+ulidA {
		t.Fatalf("label = %v, want %q", create.Params["label"], "continuo statusline fetch "+ulidA)
	}
	env, _ := create.Params["env"].(map[string]any)
	if env[herdr.ClaudeConfigDirEnv] != configDir {
		t.Fatalf("env = %v, want CLAUDE_CONFIG_DIR=%q", create.Params["env"], configDir)
	}
	fx.Herdr.SetResult(herdr.MethodWorkspaceList, workspaceListResult())
	if _, err := fx.Manager.CloseStatuslineWorkspace(context.Background(), ws); err != nil {
		t.Fatalf("CloseStatuslineWorkspace に失敗した: %v", err)
	}

	fx.Herdr.SetResult(herdr.MethodWorkspaceList, workspaceListResult(
		statuslineEntry("w31", herdr.StatuslineFetchLabelFor(ulidB), "")))
	before := len(fx.Herdr.Requests())
	remaining := fx.Manager.CloseLeftoverStatuslineWorkspaces(context.Background(), []string{"w31"})
	if len(remaining) != 0 {
		t.Fatalf("他の ULID の閉じ残しが一覧に残った: %v", remaining)
	}
	if got := methodsAfter(fx.Herdr, before); slices.Contains(got, herdr.MethodWorkspaceClose) {
		t.Fatalf("他の ULID の statusline取得の workspace に workspace.close を送った: %v", got)
	}
}

// 目的: `claude.config_dir` を書かない Manager の statusline取得が、env を送らないことを確かめる（いまと同じ引数）。
// 与える情報: config_dir の無い Manager。
// 成功条件: workspace.create の params に env が無いこと。
func TestStatuslineULID_設定ディレクトリを書かなければenvを送らない(t *testing.T) {
	fx := newStatuslineFixture(t, fixtureOptions{InstanceULID: ulidA})
	openStatusline(t, fx, fx.Repo.Dir)
	for _, r := range fx.Herdr.Requests() {
		if r.Method == herdr.MethodWorkspaceCreate {
			if _, ok := r.Params["env"]; ok {
				t.Fatalf("config_dir を書いていないのに env を送った: %v", r.Params)
			}
			return
		}
	}
	t.Fatal("workspace.create が届いていない")
}

// 目的: その issue の branch が、自分の worktree 以外（別の ULID の段の下・どの ULID の段の下でもない場所）に
// 出ているかを見分けて答えることを確かめる。自分の worktree は数えない。
// 与える情報: ULID A の Manager で issue 188 を Prepare したあと、その branch を手で別の場所へ移せないので、
// 別の issue 189 の branch を、ULID B の段の下に git で worktree として出す。issue 190 の branch は
// どの ULID の段の下でもない場所に出す。
// 成功条件: issue 188 は空、issue 189 は Kind が ElsewhereOtherInstance で OwnerULID が B、Guidance に
// `continuo abandon <URL>` が入る。issue 190 は ElsewhereNoInstance で Guidance に `worktree remove` が入る。
func TestElsewhere_issueのbranchが別のworktreeに出ているかを見分ける(t *testing.T) {
	fx := newFixture(t, fixtureOptions{InstanceULID: ulidA})
	ctx := context.Background()

	if _, err := fx.Manager.Prepare(ctx, sampleIssue(188)); err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	got, err := fx.Manager.BranchCheckedOutElsewhere(ctx, sampleIssue(188))
	if err != nil || len(got) != 0 {
		t.Fatalf("自分の worktree だけのとき = (%+v, %v), want 空", got, err)
	}

	add := func(issue workspace.IssueRef, path string) {
		name, _, err := workspace.RenderBranch(fx.Config.Herdr.Worktree.BranchTemplate, issue)
		if err != nil {
			t.Fatalf("branch 名を組み立てられない: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("親を作れない: %v", err)
		}
		runGit(t, fx.Repo.Dir, "worktree", "add", "-b", name.String(), path, "HEAD")
	}
	otherPath := filepath.Join(fx.Root, ulidB, "github.com", "octocat", "hello-world", "prev-189")
	add(sampleIssue(189), otherPath)
	legacyPath := filepath.Join(fx.Root, "github.com", "octocat", "hello-world", "legacy-190")
	add(sampleIssue(190), legacyPath)

	got, err = fx.Manager.BranchCheckedOutElsewhere(ctx, sampleIssue(189))
	if err != nil || len(got) != 1 {
		t.Fatalf("issue 189 = (%+v, %v), want 1件", got, err)
	}
	if got[0].Kind != workspace.ElsewhereOtherInstance || got[0].OwnerULID != ulidB {
		t.Fatalf("issue 189 = %+v, want ElsewhereOtherInstance / %s", got[0], ulidB)
	}
	if g := got[0].Guidance(sampleIssue(189).URL); !strings.Contains(g, "continuo abandon "+sampleIssue(189).URL) {
		t.Fatalf("Guidance に abandon の手が無い: %s", g)
	}

	got, err = fx.Manager.BranchCheckedOutElsewhere(ctx, sampleIssue(190))
	if err != nil || len(got) != 1 || got[0].Kind != workspace.ElsewhereNoInstance {
		t.Fatalf("issue 190 = (%+v, %v), want ElsewhereNoInstance の1件", got, err)
	}
	if g := got[0].Guidance(sampleIssue(190).URL); !strings.Contains(g, "worktree remove") {
		t.Fatalf("Guidance に worktree remove の手が無い: %s", g)
	}
}
