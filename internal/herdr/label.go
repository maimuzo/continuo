package herdr

import "fmt"

// IssueLabel は pane と herdr workspace に貼る label を組み立てる。
//
// **形は `owner/repo/issues/N` である。**issue の URL をそのまま貼ると、herdr の一覧で
// 先頭が全部 `https://github.com/` になり、見分けたい部分が右へ押し出される。
//
// **label は人間が herdr の画面で見分けるためのものである。**continuo は読み戻さない
// （復元の照合は pane の cwd と worktree のパスで行う。設計 3-3）。
// **例外は statusline取得用の workspace だけである**（StatuslineFetchLabel。issue #284）。
// したがって形を変えても復元は壊れない（StatuslineFetchLabel の形を変えるときは、下の2つの読み方を見ること）。
//
// **draft issue のためにガードを置く。**着手の経路では
// `internal/orchestrator/dispatch.go` が Dispatchable で弾いているが、弾く条件が
// 将来変わったときに `//issues/0` のような壊れた label が黙って書かれるのを防ぐ。
//
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// number: issue の番号。
// 戻り値: 組み立てた label。owner か repo が空、または number が0以下なら空文字。
func IssueLabel(owner, repo string, number int) string {
	if owner == "" || repo == "" || number <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/%s/issues/%d", owner, repo, number)
}

// StatuslineFetchLabel は、statusline取得（使用率を受け取るために短い haiku の Claude Code を
// 開くこと。issue #284）の workspace に貼る label である。
//
// **continuo は、この label だけは読み戻す。**閉じ残しの statusline取得の workspace を
// 片付けるとき、閉じ残しの一覧の ID が、いまも statusline取得の workspace を指しているかを
// この label で確かめる（ID が別の workspace に使い回されていたら閉じない）。
// **もう1つ、作るのに失敗したとき（応答が期限を過ぎた・ID が返らなかった）に、作る前と後の一覧の差から
// 増えた statusline取得の workspace を、この label で見分けて閉じ残しの一覧へ拾う**（internal/workspace の
// OpenStatuslineWorkspace）。**名前を変えると、この2つが黙って効かなくなる。**
//
// **常駐が貼るのは、この後ろに ULID を足したもの（StatuslineFetchLabelFor）である**（issue #369）。
// この定数そのものは、ULID の決まらない道（テスト）でだけ貼る。
const StatuslineFetchLabel = "continuo statusline fetch"

// StatuslineFetchLabelFor は、その ULID の continuo が statusline取得の workspace に貼る label を返す
// （`continuo statusline fetch <ULID>`。issue #369）。
//
// **ULID を足すのは、同じ機械の2つの continuo が herdr の画面を共有するためである。**閉じ残しの片付けと、
// 作るのに失敗したときの一覧の差は、自分の label だけを見る。他の continuo の statusline取得の workspace を、
// 自分の閉じ残しとして閉じない。
//
// ulid: continuo の ULID。空なら StatuslineFetchLabel をそのまま返す。
func StatuslineFetchLabelFor(ulid string) string {
	if ulid == "" {
		return StatuslineFetchLabel
	}
	return StatuslineFetchLabel + " " + ulid
}
