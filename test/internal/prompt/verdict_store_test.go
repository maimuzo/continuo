package prompt_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/agentplugin"
)

// このファイルは、pull request ができる前の実装の判断票（手元の置き場。issue #365）を、
// 実物の find-verdict.sh / post-verdict.sh / publish-verdict.sh / review-status.sh と、
// 状態を持つ偽の gh・本物の git で通して確かめる。

// storeGh は、GitHub の側の状態をディレクトリに持つ偽の gh である。
//
//	$ST/prs               `gh pr list` が返す行（「番号 open」か「番号 終わった時刻」）
//	$ST/issue/<ID>.md     issue のコメント
//	$ST/pr/<ID>.md        pull request のコメント（<ID>.other が在れば、別のアカウントのもの）
//	$ST/vis/<owner>_<repo> `gh repo view` の公開範囲
//	$ST/fail              このファイルの中身と一致するコマンドの先頭2語を終了コード 1 で落とす
//
// `--jq` は解釈せず、どの式が来たかを見分けて、その式が返す形の行を作る。
const storeGh = `#!/bin/sh
[ -f "$ST/fail" ] && [ "$1 $2" = "$(cat "$ST/fail")" ] && exit 1
rnd() {
  awk '/^<details>/ { exit }
    /^[|] *[0-9]+周目/ { n = $0; sub(/^[|] */, "", n); sub(/周目.*/, "", n); r = n + 0 }
    END { print r + 0 }' "$1"
}
# 最後の1件の「ID 最後の周 書かれた時刻」（時刻は <ID>.at があればそれ、無ければ固定）。
cand() { f=$(list "$1" | tail -n 1); [ -n "$f" ] || return 0; n=$(basename "$f" .md); at=2026-12-01T00:00:00Z; [ -f "$ST/$1/$n.at" ] && at=$(cat "$ST/$1/$n.at"); echo "$n $(rnd "$f") $at"; }
list() { for f in "$ST/$1"/*.md; do [ -f "$f" ] && head -n 1 "$f" | grep -q code-review-result && echo "$f"; done; }
jq=
prev=
for a in "$@"; do [ "$prev" = --jq ] && jq=$a; prev=$a; done
new() { i=$(ls "$ST/issue" "$ST/pr" | sed -n 's/^\([0-9]*\)\.md$/\1/p' | sort -n | tail -n 1); i=$(( ${i:-100} + 1 )); cp "$2" "$ST/$1/$i.md"; echo "https://github.com/o/r/issues/1#issuecomment-$i"; }
case "$1 $2" in
  "pr list") cat "$ST/prs" ;;
  "repo view") cat "$ST/vis/$(echo "$3" | tr / _)" ;;
  "issue view") cand issue ;;
  "pr view")
    case "$jq" in
      *createdAt*) cand pr ;;
      *other*) l=$(list pr | tail -n 1); [ -n "$l" ] && { n=$(basename "$l" .md); [ -f "$ST/pr/$n.other" ] && echo "$n other" || echo "$n"; } ;;
      *) for f in $(list pr); do n=$(basename "$f" .md); [ -f "$ST/pr/$n.other" ] || echo "$n"; done ;;
    esac ;;
  "api --method") for a in "$@"; do case "$a" in body=@*) b=${a#body=@};; */comments/*) i=${a##*/};; esac; done; cp "$b" "$ST/pr/$i.md" ;;
  "api "*) [ -f "$ST/failjson" ] && { echo '{"message":"API rate limit exceeded","status":"403"}'; exit 1; }; i=${2##*/}; for d in issue pr; do [ -f "$ST/$d/$i.md" ] && cat "$ST/$d/$i.md" && exit 0; done; exit 1 ;;
  "issue comment" | "pr comment")
    d=issue; [ "$1" = pr ] && d=pr
    while [ $# -gt 0 ]; do [ "$1" = --body-file ] && b=$2; shift; done
    new "$d" "$b" ;;
esac
`

// verdictMachine は、1台の機械（git の worktree とスクリプト）である。GitHub の状態は store で共有する。
type verdictMachine struct {
	t      *testing.T
	repo   string // git の worktree
	store  string // 偽の gh の状態
	plugin string // 書き出した plugin
	bin    string // 偽の gh を置いたディレクトリ
}

// newVerdictStore は、偽の gh の状態を作る。
func newVerdictStore(t *testing.T) string {
	t.Helper()
	st := t.TempDir()
	for _, d := range []string{"issue", "pr", "vis"} {
		if err := os.MkdirAll(filepath.Join(st, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(st, "prs"), "")
	return st
}

// writeFile は、ファイルへ書く。
func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newVerdictMachine は、同じ store を見る別の機械を作る。
func newVerdictMachine(t *testing.T, store string) *verdictMachine {
	t.Helper()
	for _, c := range []string{"git", "sh"} {
		if _, err := exec.LookPath(c); err != nil {
			t.Skip(c + " がありません")
		}
	}
	plugin, err := agentplugin.Install(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(storeGh), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &verdictMachine{t: t, repo: t.TempDir(), store: store, plugin: plugin, bin: bin}
	for _, a := range [][]string{{"init", "-q", "-b", "work"}, {"-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", a...)
		cmd.Dir = m.repo
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, b)
		}
	}
	return m
}

// run は、スクリプトを叩いて、標準出力と終了コードを返す。
func (m *verdictMachine) run(script string, args ...string) (string, int) {
	m.t.Helper()
	all := append([]string{filepath.Join(m.plugin, "skills", script)}, args...)
	all = append(all, "ISSUE_URL=https://github.com/o/r/issues/1", "ISSUE_REPO=o/r")
	cmd := exec.Command("sh", all...)
	cmd.Dir = m.repo
	cmd.Env = append(os.Environ(), "ST="+m.store, "PATH="+m.bin+":"+os.Getenv("PATH"))
	b, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			code = e.ExitCode()
		} else {
			m.t.Fatal(err)
		}
	}
	return string(b), code
}

// post は、段0 と段5 を叩いて、手元の置き場に1周ぶん書く。戻り値は段0 の出力。
func (m *verdictMachine) post(counts string, extra ...string) string {
	m.t.Helper()
	found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元")
	id, no := "", "1"
	if i := strings.Index(found, "ID="); i >= 0 && strings.Contains(found, "NO=") {
		f := strings.Fields(found[i:])
		id = strings.TrimPrefix(f[0], "ID=")
		if len(f) > 1 {
			no = strings.TrimPrefix(f[1], "NO=")
		}
	}
	if strings.Contains(found, "1周目です。") && strings.Contains(found, "判断票はありません") {
		id, no = "", "1"
	}
	dir := m.t.TempDir()
	writeFile(m.t, filepath.Join(dir, "c"), counts+"\n")
	writeFile(m.t, filepath.Join(dir, "n"), "")
	writeFile(m.t, filepath.Join(dir, "r"), "中身 "+counts+"\n")
	args := append([]string{"KIND=実装", "PR=", "TO=手元", "ID=" + id, "NO=" + no,
		"COUNTS=" + filepath.Join(dir, "c"), "NOTE=" + filepath.Join(dir, "n"), "ROUND=" + filepath.Join(dir, "r")}, extra...)
	out, code := m.run("posting-review-verdict/scripts/post-verdict.sh", args...)
	if code != 0 {
		m.t.Fatalf("post-verdict.sh が落ちました（%d）: %s\n段0: %s", code, out, found)
	}
	return found
}

// files は、置き場の判断票の番号と本文を返す。
func (m *verdictMachine) files(sub string) map[string]string {
	m.t.Helper()
	out := map[string]string{}
	es, _ := filepath.Glob(filepath.Join(m.repo, ".git", "continuo-review-verdicts", sub, "*.md"))
	for _, e := range es {
		b, _ := os.ReadFile(e)
		out[filepath.Base(e)] = string(b)
	}
	return out
}

// remote は、store のコメントの本文を新しい番号順に並べて返す。
func (m *verdictMachine) remote(kind string) []string {
	m.t.Helper()
	es, _ := filepath.Glob(filepath.Join(m.store, kind, "*.md"))
	var out []string
	for _, e := range es {
		b, _ := os.ReadFile(e)
		out = append(out, string(b))
	}
	return out
}

// 目的: 手元の置き場に周ごとの判断票を書きため、完成時に pull request へ1度だけ貼ることを固定する。
//
// 与える情報: 2周（2周目で収まる）を書き、pull request を作り、publish を2度叩く。
// 成功条件: 1件のコメントに2周の表が入る。2度目は「貼るものがありません」で、置き場は空になる。
// 判断票は commit の対象（worktree の中）に1つも現れない。
func TestVerdictStore_書きためて完成時にまとめて貼る(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	if found := m.post("| 0 | 0 | 1 | 0 |"); !strings.Contains(found, "今回は 2 周目です") {
		t.Fatalf("2周目と出ていません: %s", found)
	}
	f := m.files("")
	if len(f) != 1 || !strings.Contains(f["01.md"], "| 2周目 | | 0 | 0 | 1 | 0 |") && !strings.Contains(f["01.md"], "| 2周目 ") {
		t.Fatalf("置き場が1ファイル2周になっていません: %v", f)
	}
	cmd := exec.Command("git", "status", "--short")
	cmd.Dir = m.repo
	if b, _ := cmd.CombinedOutput(); len(b) != 0 {
		t.Errorf("worktree の中に判断票が現れています: %s", b)
	}
	if out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code == 0 {
		t.Errorf("開いた pull request が無いのに貼れたと出ています: %s", out)
	}
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if code != 0 || !strings.Contains(out, "貼りました（1 件") {
		t.Fatalf("publish が貼れていません（%d）: %s", code, out)
	}
	if got := m.remote("pr"); len(got) != 1 || countRows(got[0]) != 2 || !strings.HasPrefix(got[0], "<!-- code-review-result -->\n<!-- continuo:agent -->\n") {
		t.Fatalf("pull request の判断票が2周の1件ではありません: %v", got)
	}
	if out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code != 0 || !strings.Contains(out, "貼るものがありません") {
		t.Errorf("2度目に何か貼っています（%d）: %s", code, out)
	}
	if len(m.files("")) != 0 || len(m.files("published-7")) != 1 {
		t.Error("貼り終えたファイルが published-7/ へ移っていません")
	}
	if found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(found, "開いた pull request があります") {
		t.Errorf("開いた pull request が在るのに TO=手元 を断っていません: %s", found)
	}
}

// 目的: PR= の書き忘れを止める守りを、TO=手元 を足しても残すことを固定する。
//
// 与える情報: KIND=実装 で PR= が空、TO= が無い引数と、TO=手元 を計画や PR= 付きで使う引数。
// 成功条件: どれも断り、置き場に何も書かない。
func TestVerdictStore_PRの書き忘れは断る(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	if out, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR="); !strings.Contains(out, "PR= が空です") {
		t.Errorf("段0 が断っていません: %s", out)
	}
	for _, a := range [][]string{{"KIND=実装", "PR="}, {"KIND=計画", "PR=", "TO=手元"}, {"KIND=実装", "PR=7", "TO=手元"}} {
		if out, code := m.run("posting-review-verdict/scripts/post-verdict.sh", a...); code != 2 {
			t.Errorf("%v を断っていません（%d）: %s", a, code, out)
		}
	}
	if len(m.files("")) != 0 {
		t.Error("断ったのに置き場へ書いています")
	}
}

// 目的: 止まるときに issue へ貼り、別の機械が続きの周から数え、元の機械へ戻っても古い判断票が最新にならないことを固定する。
//
// 与える情報: A が2周書いて issue へ貼る。B が取り込んで2周足して貼る。A へ戻る。
// 成功条件: B は3周目から、A は5周目から数える。A の古いファイルは superseded/ へ移る。
// pull request へ貼られるのは4周ぶんの表を持つ1件だけである。
func TestVerdictStore_機械をまたいで続きから数える(t *testing.T) {
	st := newVerdictStore(t)
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	a.post("| 0 | 1 | 0 | 0 |")
	a.post("| 0 | 1 | 0 | 0 |")
	if out, code := a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue"); code != 0 || !strings.Contains(out, "貼りました（1 件") {
		t.Fatalf("issue へ貼れていません（%d）: %s", code, out)
	}
	if out, _ := a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue"); !strings.Contains(out, "貼るものがありません") {
		t.Errorf("周が進んでいないのに、もう1度貼っています: %s", out)
	}
	if found, _ := a.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(found, "今回は 3 周目です") || len(a.files("")) != 1 {
		t.Errorf("同じ機械の再開で、自分が貼ったものを取り込んでいます: %s %v", found, a.files(""))
	}
	if found := b.post("| 0 | 1 | 0 | 0 |"); !strings.Contains(found, "今回は 3 周目です") {
		t.Fatalf("B が3周目から数えていません: %s", found)
	}
	b.post("| 0 | 0 | 0 | 0 |")
	if out, _ := b.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue"); !strings.Contains(out, "貼りました（1 件") {
		t.Fatalf("B が足した周を貼れていません: %s", out)
	}
	if found, _ := a.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(found, "今回は 5 周目です") {
		t.Fatalf("A が B の続きから数えていません: %s", found)
	}
	if len(a.files("")) != 1 || len(a.files("superseded")) != 1 {
		t.Errorf("A の古いファイルが superseded/ へ移っていません: %v", a.files(""))
	}
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	if out, code := a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code != 0 {
		t.Fatalf("publish が落ちました: %s", out)
	}
	if got := a.remote("pr"); len(got) != 1 || countRows(got[0]) != 4 {
		t.Errorf("pull request の判断票が4周の1件ではありません: %v", got)
	}
	// B の残りは、同じ判断票が pull request に在るので貼られない。
	if out, _ := b.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); !strings.Contains(out, "貼るものがありません") || len(b.remote("pr")) != 1 {
		t.Errorf("B の残りが pull request の最新になっています: %s", out)
	}
}

// 目的: 完成のあとに再開しても、issue に残した古い判断票が pull request の最新にならないことを固定する。
//
// 与える情報: 1周目で止まって issue に貼り、2周目で収まって pull request へ貼ったあとに再開する。
// 成功条件: 置き場は空のままで、publish は何も貼らず、次の周は3周目である。
func TestVerdictStore_完成後の再開で古い判断票を貼らない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	m.post("| 0 | 0 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	out, _ := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if !strings.Contains(out, "貼るものがありません") || len(m.remote("pr")) != 1 {
		t.Errorf("再開で古い判断票を貼っています: %s", out)
	}
	if found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=7"); !strings.Contains(found, "今回は 3 周目です") {
		t.Errorf("次の周が3周目ではありません: %s", found)
	}
}

// 目的: 数え直した判断票が、周の番号の大きい古い判断票に負けないことを固定する。
//
// 与える情報: A が3周書いて issue へ貼り、B が数え直して1周書いて貼り、A へ戻る。B の時計は進んでいないことがある。
// 成功条件: A は、数え直した判断票の2周目から数える。
func TestVerdictStore_数え直しは古い判断票に負けない(t *testing.T) {
	st := newVerdictStore(t)
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	for i := 0; i < 3; i++ {
		a.post("| 0 | 1 | 0 | 0 |")
	}
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	// B は数え直す。ID= を空のまま NO=1 で叩く。
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "c"), "| 0 | 1 | 0 | 0 |\n")
	writeFile(t, filepath.Join(dir, "r"), "x\n")
	out, code := b.run("posting-review-verdict/scripts/post-verdict.sh", "KIND=実装", "PR=", "TO=手元", "ID=", "NO=1", "RESET=1",
		"COUNTS="+filepath.Join(dir, "c"), "NOTE=", "ROUND="+filepath.Join(dir, "r"))
	if code != 0 {
		t.Fatalf("数え直しを書けません: %s", out)
	}
	b.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	if found, _ := a.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(found, "今回は 2 周目です") {
		t.Errorf("A が数え直した判断票から数えていません: %s", found)
	}
}

// 目的: 前の pull request が終わったあとの2つ目の作業で、前の回の判断票を使わないことを固定する。
//
// 与える情報: 前の回の判断票が置き場と issue に残り、pull request 7 はマージ済み。
// 成功条件: 1周目から数え、前のファイルは superseded/ へ移る。
func TestVerdictStore_終わった回の判断票は使わない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	writeFile(t, filepath.Join(st, "prs"), "7 2099-01-01T00:00:00Z\n")
	found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元")
	if !strings.Contains(found, "前の判断票はありません。今回は1周目です") || len(m.files("superseded")) != 1 {
		t.Fatalf("終わった回の判断票を使っています: %s", found)
	}
	// 機械の時計が終わった時刻より遅れていても、新しい置き場は捨てられない。
	m.post("| 0 | 1 | 0 | 0 |")
	if found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(found, "今回は 2 周目です") {
		t.Errorf("新しい置き場が、終わった回として捨てられています: %s", found)
	}
}

// 目的: 公開範囲が違うとき、issue へは件数だけを貼り、別の機械が続きを書き足せることを固定する。
//
// 与える情報: issue のリポジトリは PUBLIC、コードのリポジトリは PRIVATE。1周目に削除がある。
// 成功条件: issue のコメントに中身も削除の文も無く、件数と削除の有無がある。別の機械は2周目を同じ表に足す。
func TestVerdictStore_公開範囲が違えば件数だけを貼る(t *testing.T) {
	st := newVerdictStore(t)
	writeFile(t, filepath.Join(st, "vis", "o_r"), "PUBLIC\n")
	writeFile(t, filepath.Join(st, "vis", "o_code"), "PRIVATE\n")
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "c"), "| 0 | 1 | 0 | 0 |\n")
	writeFile(t, filepath.Join(dir, "n"), "秘密の削除\n")
	writeFile(t, filepath.Join(dir, "r"), "秘密の中身\n")
	args := []string{"KIND=実装", "PR=", "TO=手元", "ID=", "NO=1", "PRREPO=o/code",
		"COUNTS=" + filepath.Join(dir, "c"), "NOTE=" + filepath.Join(dir, "n"), "ROUND=" + filepath.Join(dir, "r")}
	if out, code := a.run("posting-review-verdict/scripts/post-verdict.sh", args...); code != 0 {
		t.Fatalf("書けません: %s", out)
	}
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue", "PRREPO=o/code")
	got := a.remote("issue")
	if len(got) != 1 || strings.Contains(got[0], "秘密") || countRows(got[0]) != 1 || !strings.Contains(got[0], "- 1周目で削除:") {
		t.Fatalf("件数だけになっていません: %v", got)
	}
	found, _ := b.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元", "PRREPO=o/code")
	if !strings.Contains(found, "ID=01 NO=2") {
		t.Fatalf("B が2周目から数えていません: %s", found)
	}
	args[4], args[3] = "NO=2", "ID=01"
	if out, code := b.run("posting-review-verdict/scripts/post-verdict.sh", args...); code != 0 || countRows(b.files("")["01.md"]) != 2 {
		t.Errorf("件数だけの判断票へ書き足せていません: %s %v", out, b.files(""))
	}
}

// 目的: 貼る途中で失敗したら非 0 で止まり、叩き直すと残りだけを貼ることを固定する。
//
// 与える情報: 置き場に2ファイル。pull request へのコメントが失敗する。移す前に落ちた状態も作る。
// 成功条件: 失敗したら置き場に残り、直ったあとは同じ本文を二重に貼らない。
func TestVerdictStore_途中で失敗しても残りだけを貼る(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	writeFile(t, filepath.Join(st, "fail"), "pr comment")
	if out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code == 0 || len(m.files("")) != 1 {
		t.Fatalf("失敗したのに 0 で終わったか、置き場から消えました: %s", out)
	}
	if err := os.Remove(filepath.Join(st, "fail")); err != nil {
		t.Fatal(err)
	}
	// 貼ったが移す前に落ちた状態。
	writeFile(t, filepath.Join(st, "pr", "200.md"), m.files("")["01.md"])
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if n := len(m.remote("pr")); n != 1 {
		t.Errorf("同じ判断票を二重に貼っています（%d 件）", n)
	}
}

// 目的: 別のアカウントが貼った pull request の判断票は、書き換えずに遷移表を写して新しく貼ることを固定する。
//
// 与える情報: pull request に、別のアカウントの1周目の判断票がある。
// 成功条件: 段0 が OWN=no を出し、段5 が元のコメントを変えずに2周の表の1件を新しく貼る。
func TestVerdictStore_別のアカウントの判断票は書き換えない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	body := "<!-- code-review-result -->\n<!-- continuo:agent -->\n# レビューの判断票（実装）\n\n" + transitionHeader +
		"\n| --- | --- | --- | --- | --- |\n| 1周目 | 0 | 1 | 0 | 0 |\n\n<details>\n<summary>1周目</summary>\n\nx\n\n</details>\n"
	writeFile(t, filepath.Join(st, "pr", "150.md"), body)
	writeFile(t, filepath.Join(st, "pr", "150.other"), "")
	found, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=7")
	if !strings.Contains(found, "ID=150 NO=2 OWN=no") {
		t.Fatalf("OWN=no を出していません: %s", found)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "c"), "| 0 | 0 | 0 | 0 |\n")
	writeFile(t, filepath.Join(dir, "r"), "y\n")
	out, code := m.run("posting-review-verdict/scripts/post-verdict.sh", "KIND=実装", "PR=7", "ID=150", "NO=2", "OWN=no",
		"COUNTS="+filepath.Join(dir, "c"), "NOTE=", "ROUND="+filepath.Join(dir, "r"))
	got := m.remote("pr")
	if code != 0 || len(got) != 2 || got[0] != body || countRows(got[1]) != 2 {
		t.Errorf("別のアカウントの判断票を書き換えたか、表を写していません（%d）: %s\n%v", code, out, got)
	}
}

// 目的: pull request がまだ無いときの「レビューの結果」の節が、手元の判断票から出て、手元の絶対パスを含まないことを固定する。
//
// 与える情報: 置き場に収まった1周。
// 成功条件: 「収まった（1周目）」と「まだありません」が出て、worktree のパスが出ない。
func TestVerdictStore_状態の節は手元の判断票から出る(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 0 | 1 | 0 |")
	out, code := m.run("finishing-run/scripts/review-status.sh", "PR=", "TO=手元", "PRREPO=o/r")
	if code != 0 || !strings.Contains(out, "実装レビュー: 収まった（1周目）") || !strings.Contains(out, "pull request: まだありません") {
		t.Errorf("手元の判断票から節を出せていません（%d）: %s", code, out)
	}
	if strings.Contains(out, m.repo) || strings.Contains(out, ".git/") {
		t.Errorf("手元の絶対パスが出ています: %s", out)
	}
}

// 目的: 開いた pull request が在るときの TO=issue が、issue へ貼らないことを固定する。
//
// 与える情報: 置き場に判断票が在り、pull request 7 が開いている。
// 成功条件: 「貼るものがありません」で終わり、issue にコメントが増えない。
func TestVerdictStore_開いたpullrequestが在ればissueへ貼らない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	if code != 0 || !strings.Contains(out, "貼るものがありません") || len(m.remote("issue")) != 0 {
		t.Errorf("開いた pull request が在るのに issue へ貼っています（%d）: %s", code, out)
	}
}

// 目的: pull request の判断票を読めないときに、二重に貼ったり、貼らずに移したりしないことを固定する。
//
// 与える情報: pull request に自分の判断票が在り、`gh api` が失敗する。
// 成功条件: 非 0 で終わり、置き場のファイルが残る。
func TestVerdictStore_読めないときは貼らずに止まる(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "pr", "200.md"), strings.Replace(m.files("")["01.md"], "1周目", "0周目", 1))
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	writeFile(t, filepath.Join(st, "fail"), "api repos/o/r/issues/comments/200")
	out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if code == 0 || len(m.files("")) != 1 {
		t.Errorf("読めないのに貼ったか、移しています（%d）: %s", code, out)
	}
}

// 目的: 突然止まった機械だけが進めた周が、別の機械が完成させた判断票に勝たないことを固定する。
//
// 与える情報: A が1周目を issue へ貼り、置き場だけで2・3周目を書いて止まる。B は取り込んで2周目で収まり、
// pull request へ貼る。A へ戻る。
// 成功条件: A は何も貼らず、pull request の判断票は B の2周の1件のまま、次の周は3周目である。
func TestVerdictStore_枝分かれした古い判断票は貼らない(t *testing.T) {
	st := newVerdictStore(t)
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	a.post("| 0 | 1 | 0 | 0 |")
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	a.post("| 0 | 2 | 0 | 0 |")
	a.post("| 0 | 3 | 0 | 0 |")
	if found := b.post("| 0 | 0 | 0 | 0 |"); !strings.Contains(found, "今回は 2 周目です") {
		t.Fatalf("B が2周目から数えていません: %s", found)
	}
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	if out, code := b.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code != 0 {
		t.Fatalf("B が貼れません: %s", out)
	}
	out, _ := a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if !strings.Contains(out, "貼るものがありません") || len(a.remote("pr")) != 1 {
		t.Errorf("A の古い判断票が pull request の最新になっています: %s", out)
	}
	if found, _ := a.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=7"); !strings.Contains(found, "今回は 3 周目です") {
		t.Errorf("次の周が3周目ではありません: %s", found)
	}
}

// 目的: 取り込んだだけの機械の判断票が、もう一方の機械の新しい周に勝たないことを固定する（向きが逆の枝分かれ）。
//
// 与える情報: A が1周目を issue へ貼る。B は取り込むだけ。A は3周まで進めて issue へ貼る。B が再開し、
// 取り込んだ続きを書いて止まらずに居るあいだに、A が完成させる。
// 成功条件: B の再開は4周目からで、A の完成のあとの B の publish は何も貼らない。
func TestVerdictStore_取り込んだだけの機械は勝たない(t *testing.T) {
	st := newVerdictStore(t)
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	find := func(m *verdictMachine) string {
		out, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元")
		return out
	}
	a.post("| 0 | 1 | 0 | 0 |")
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	find(b)
	a.post("| 0 | 1 | 0 | 0 |")
	a.post("| 0 | 1 | 0 | 0 |")
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	if got := find(b); !strings.Contains(got, "今回は 4 周目です") {
		t.Fatalf("B が A の続きの4周目から数えていません: %s", got)
	}
	// B が手元で進めたまま（公開せずに）止まり、A が完成させる。
	b.post("| 0 | 1 | 0 | 0 |")
	a.post("| 0 | 0 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	if out, code := a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr"); code != 0 {
		t.Fatalf("A が貼れません: %s", out)
	}
	out, _ := b.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if !strings.Contains(out, "貼るものがありません") || len(b.remote("pr")) != 1 || countRows(b.remote("pr")[0]) != 4 {
		t.Errorf("B の公開していない周が pull request の最新になっています: %s", out)
	}
}

// 目的: まとめて貼る途中で落ちたとき、残りのファイルが残りとして続くことを固定する。
//
// 与える情報: 置き場に、貼り終えたと控える前に落ちた 01.md（pull request に同じ本文が在る）と、続きの 02.md がある。
// 成功条件: 01.md は貼り直さず、02.md だけが貼られる。
func TestVerdictStore_まとめ貼りの途中で落ちても続きを貼る(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	dir := filepath.Join(m.repo, ".git", "continuo-review-verdicts")
	first := m.files("")["01.md"]
	writeFile(t, filepath.Join(dir, "02.md"), strings.Replace(first, "| 1周目 ", "| 2周目 ", 1))
	writeFile(t, filepath.Join(st, "pr", "200.md"), first)
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	out, code := m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=pr")
	if code != 0 || len(m.remote("pr")) != 2 || len(m.files("")) != 0 {
		t.Errorf("続きを貼れていません（%d）: %s\n%v", code, out, m.remote("pr"))
	}
}

// 目的: 公開された判断票の本文を読み損なっても、誤りの JSON を判断票として取り込まないことを固定する。
//
// 与える情報: A が issue へ貼った判断票。B の段0 のときだけ `gh api` が、誤りの JSON を出して失敗する。
// 成功条件: B は「1周目として貼らないでください」で止まり、置き場に何も入らない。通信が戻れば2周目から数える。
func TestVerdictStore_読み損ねた判断票を取り込まない(t *testing.T) {
	st := newVerdictStore(t)
	a, b := newVerdictMachine(t, st), newVerdictMachine(t, st)
	a.post("| 0 | 1 | 0 | 0 |")
	a.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	writeFile(t, filepath.Join(st, "failjson"), "")
	out, _ := b.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元")
	if !strings.Contains(out, "1周目として貼らないでください") || len(b.files("")) != 0 {
		t.Fatalf("読み損ねたのに取り込んでいます: %s %v", out, b.files(""))
	}
	if err := os.Remove(filepath.Join(st, "failjson")); err != nil {
		t.Fatal(err)
	}
	if out, _ := b.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(out, "今回は 2 周目です") {
		t.Errorf("通信が戻っても数えられません: %s", out)
	}
}

// 目的: 開いた pull request が在るのに TO=手元 で状態の節を出そうとしたら、終了コード 2 で止めることを固定する。
//
// 与える情報: 置き場に判断票が在り、pull request 7 が開いている。
// 成功条件: 終了コードが 2 で、「まだありません」と出ない。
func TestVerdictStore_開いたpullrequestが在れば状態の節は止まる(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	writeFile(t, filepath.Join(st, "prs"), "7 open\n")
	out, code := m.run("finishing-run/scripts/review-status.sh", "PR=", "TO=手元", "PRREPO=o/r")
	if code != 2 || strings.Contains(out, "まだありません") || !strings.Contains(out, "引数を直して") {
		t.Errorf("止まっていません（%d）: %s", code, out)
	}
}

// 目的: PRREPO= や HEAD= の書き忘れと、段0 を飛ばした1周目の書き込みで、置き場を壊さないことを固定する。
//
// 与える情報: HEAD=別名 で始めた置き場。HEAD= を付けずに段0 と段5 を叩く。付けて、ID= を空のまま段5 を叩く。
// 成功条件: 書き忘れは「違います」で止まり、ファイルが残る。ID= が空の段5 は終了コード 2 で断る。
func TestVerdictStore_書き忘れで置き場を壊さない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	out, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元", "HEAD=other")
	if !strings.Contains(out, "違います") || len(m.files("")) != 1 {
		t.Errorf("HEAD= の違いで止まっていません: %s", out)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "c"), "| 0 | 1 | 0 | 0 |\n")
	writeFile(t, filepath.Join(dir, "r"), "x\n")
	args := []string{"KIND=実装", "PR=", "TO=手元", "ID=", "NO=1", "COUNTS=" + filepath.Join(dir, "c"), "NOTE=", "ROUND=" + filepath.Join(dir, "r")}
	if out, code := m.run("posting-review-verdict/scripts/post-verdict.sh", args...); code != 2 || len(m.files("")) != 1 {
		t.Errorf("置き場に判断票が在るのに、1周目として書いています（%d）: %s", code, out)
	}
	// 手元に残りが在るまま pull request へ書くのも断る。
	args2 := []string{"KIND=実装", "PR=7", "ID=", "NO=1", "COUNTS=" + filepath.Join(dir, "c"), "NOTE=", "ROUND=" + filepath.Join(dir, "r")}
	if out, code := m.run("posting-review-verdict/scripts/post-verdict.sh", args2...); code != 2 {
		t.Errorf("残りが在るのに pull request へ書いています（%d）: %s", code, out)
	}
}

// 目的: 人間の指示で push 先が本当に変わったとき、RETARGET=1 で置き場を続けられることを固定する。
//
// 与える情報: 既定の branch で1周書いた置き場。HEAD=other に変わる。
// 成功条件: RETARGET=1 を付けた段0 は2周目と出し、そのあとは HEAD=other で付けなくても続けられる。
func TestVerdictStore_push先が変わっても続けられる(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	find := func(extra ...string) string {
		out, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", append([]string{"KIND=実装", "PR=", "TO=手元"}, extra...)...)
		return out
	}
	if out := find("HEAD=other"); !strings.Contains(out, "RETARGET=1") {
		t.Fatalf("直し方が分かりません: %s", out)
	}
	if out := find("HEAD=other", "RETARGET=1"); !strings.Contains(out, "今回は 2 周目です") {
		t.Fatalf("RETARGET=1 で続けられません: %s", out)
	}
	if out := find("HEAD=other"); !strings.Contains(out, "今回は 2 周目です") {
		t.Errorf("控えが替わっていません: %s", out)
	}
}

// 目的: 公開された判断票を人が消しても、手元の続きを捨てないことを固定する。
//
// 与える情報: 1周目と2周目を別のコメントで issue へ貼り、手元で3周目まで書いたあと、2つ目のコメントが消える。
// 成功条件: 段0 は4周目と出し、手元のファイルは残る。
func TestVerdictStore_公開された判断票が消えても手元を捨てない(t *testing.T) {
	st := newVerdictStore(t)
	m := newVerdictMachine(t, st)
	m.post("| 0 | 1 | 0 | 0 |")
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	m.post("| 0 | 1 | 0 | 0 |")
	m.run("posting-review-verdict/scripts/publish-verdict.sh", "TO=issue")
	m.post("| 0 | 1 | 0 | 0 |")
	if err := os.Remove(filepath.Join(st, "issue", "102.md")); err != nil {
		t.Fatal(err)
	}
	if out, _ := m.run("posting-review-verdict/scripts/find-verdict.sh", "KIND=実装", "PR=", "TO=手元"); !strings.Contains(out, "今回は 4 周目です") {
		t.Errorf("手元の続きを捨てています: %s %v", out, m.files(""))
	}
}
