package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
)

// 同じ PC で、その issue の branch が別の worktree に出たままかを見る（issue #369）。
//
// **なぜ要るか。**同じ機械の continuo は ghq の clone を共有する。担当が A から B へ移ったとき、
// A が残した worktree がその issue の branch を出したままだと、B の `git worktree add` は
// `already checked out` で断られ、B は着手に失敗し続ける。**B は A の worktree を消してはならない**
// （A のまだ push していない変更かもしれない）。そこで、着手の前にこれを見て、出ていれば見送り、
// どの worktree かと片付け方を人間へ見せる（呼ぶのは orchestrator。入札・hold・Status を書く前）。

// ElsewhereKind は、その branch を出している worktree が誰のものかの見当である。
type ElsewhereKind int

const (
	// ElsewhereOtherInstance は、同じ `workspace.root` の別の ULID の段の下の worktree である
	// （同じ機械の前の担当の continuo のもの）。
	ElsewhereOtherInstance ElsewhereKind = iota
	// ElsewhereNoInstance は、どの ULID の段の下でもない worktree である
	// （前の版の continuo が `<workspace.root>/<host>/…` に作ったもの、別の `workspace.root` を使う continuo のもの、
	// 人間が自分で作ったもの）。
	ElsewhereNoInstance
	// ElsewhereClone は、clone の作業ディレクトリそのものがその branch を出していることである。
	ElsewhereClone
)

// ElsewhereCheckout は、その issue の branch を出している、自分の worktree 以外の worktree 1つである。
type ElsewhereCheckout struct {
	// Kind は誰の worktree かの見当である。
	Kind ElsewhereKind
	// Path はその worktree の絶対パスである（`git worktree list --porcelain` の答え）。
	Path string
	// RepoDir は clone の作業ディレクトリである（ghq の答え）。
	RepoDir string
	// Branch はその issue の branch の名前である。
	Branch string
	// OwnerULID は、Kind が ElsewhereOtherInstance のときの、その段の ULID である（それ以外は空文字）。
	OwnerULID string
}

// Guidance は、人間へ見せる1段落（誰の worktree か・どう片付けるか）を返す。
//
// issueURL: その issue の URL（`continuo abandon <issue の URL>` の手に入れる）。
// 戻り値: 現在の言語の文。
func (c ElsewhereCheckout) Guidance(issueURL string) string {
	switch c.Kind {
	case ElsewhereOtherInstance:
		return i18n.T(i18n.KeyWorkspaceElsewhereOtherInstance, c.Branch, c.Path, c.OwnerULID, issueURL)
	case ElsewhereClone:
		return i18n.T(i18n.KeyWorkspaceElsewhereClone, c.Branch, c.Path, c.Path)
	default:
		return i18n.T(i18n.KeyWorkspaceElsewhereNoInstance, c.Branch, c.Path, c.RepoDir, c.Path)
	}
}

// BranchCheckedOutElsewhere は、その issue の branch が、自分の ULID の下のその issue のパス以外の worktree に
// 出ていないかを、clone の `git worktree list --porcelain` で見る（issue #369）。
//
// **自分の worktree（`<自分の根>/<host>/<owner>/<repo>/<スラグ>`）は数えない。**それは Prepare が使い直す。
// **実体の無い登録も数えない。**Prepare は最初に `git worktree prune` を撃つので、着手の邪魔にならない。
//
// **1文字も書き換えない。**消すかどうかは人間が決める（Guidance の手を見せる）。
//
// ctx: git と ghq の実行に使う。
// issue: 着手しようとしている issue。
// 戻り値の1つ目: 出ている worktree の一覧（無ければ空）。
// 戻り値の2つ目: branch 名を組み立てられない・clone が無い（ErrCloneNotFound）・ghq や git を実行できないときの誤り。
// **誤りのときは「出ていない」と読んではならない**（呼び出し側は見送るか、次の巡回で見直す）。
func (m *Manager) BranchCheckedOutElsewhere(ctx context.Context, issue IssueRef) ([]ElsewhereCheckout, error) {
	loc, warnings, err := Locate(m.resolvedRoot, m.cfg.Herdr.Worktree.BranchTemplate, issue)
	if err != nil {
		return nil, err
	}
	m.logWarnings(warnings)
	clone, err := m.clonePath(ctx, issue.Owner, issue.Repo)
	if err != nil {
		return nil, err
	}
	if clone == "" {
		return nil, i18n.Errorf(i18n.KeyWorkspaceIssueBranchCloneNotFound, ErrCloneNotFound, issue.Owner, issue.Repo)
	}
	entries, err := gitWorktreeEntries(ctx, clone)
	if err != nil {
		return nil, err
	}
	branch := loc.Branch.String()
	var found []ElsewhereCheckout
	for _, entry := range entries {
		if entry.Branch != branch || samePath(entry.Path, loc.Path) {
			continue
		}
		if _, statErr := os.Stat(entry.Path); errors.Is(statErr, fs.ErrNotExist) {
			continue
		}
		found = append(found, m.classifyElsewhere(entry.Path, clone, branch))
	}
	return found, nil
}

// classifyElsewhere は、worktree のパスから誰の worktree かの見当を付ける。
//
// **パスだけで決める**（身元ファイルはエージェントが書き換えられる）。`workspace.root` の直下の段が
// ULID の形で、自分の ULID でなければ、同じ機械の別の continuo のものと見る。
//
// path: worktree の絶対パス。
// clone: clone の作業ディレクトリ。
// branch: branch の名前。
func (m *Manager) classifyElsewhere(path, clone, branch string) ElsewhereCheckout {
	c := ElsewhereCheckout{Kind: ElsewhereNoInstance, Path: path, RepoDir: clone, Branch: branch}
	if samePath(path, clone) {
		c.Kind = ElsewhereClone
		return c
	}
	if owner := m.otherInstanceULID(path); owner != "" {
		c.Kind = ElsewhereOtherInstance
		c.OwnerULID = owner
	}
	return c
}

// otherInstanceULID は、path が `<workspace.root>/<別の continuo の ULID>/` の下にあれば、その ULID を返す。
//
// **パスだけで決める**（classifyElsewhere と repoworkspace.go の引き継ぎが使う）。
//
// path: 調べるパス。
// 戻り値: 別の continuo の ULID。自分の段・段の外・ULID の形でない段なら空文字。
func (m *Manager) otherInstanceULID(path string) string {
	rel, err := filepath.Rel(m.baseRoot, resolveOrClean(path))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	if instance.ValidULID(first) && first != m.ulid {
		return first
	}
	return ""
}
