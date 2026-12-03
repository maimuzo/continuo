// issue #369（担当を「担当continuo」の欄の ULID で決め、移ったら前の担当が push してから引き継ぐ）で
// 書き直したスクリプト check-assignee.sh を、偽の gh で叩いて、出る1行を確かめる。
//
// **外部へ1回も接続しない。**偽の gh を PATH の先頭に置き、接続先も存在しないホストに向けてから叩く。
// **偽の gh は `--jq` の式を、手元の `jq` で評価する。**スクリプトの式そのものを確かめるためである
// （式を見分けて決まった行を返すだけの偽物では、式の誤りが素通りする）。`jq` が無い機械では飛ばす。
package prompt_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 偽の gh が返す値の ULID と名前である（架空の値）。
const (
	caMyULID    = "01JF3Z8Q4W5N6P7R8S9T0V1X2Y"
	caOtherULID = "01JG4A9R5X6P7Q8S9T0V1W2X3Z"
	caMe        = "octocat"
	caIssueURL  = "https://github.com/octocat/hello-world/issues/42"
)

// checkAssigneeGh は、check-assignee.sh が叩く3つの `gh api` に答える偽の gh である。
//
// 環境変数でファイルを渡す（無ければ終了コード 1 で、読めなかったことにする）。
//
//	FAKE_USER      `gh api user` の応答の JSON
//	FAKE_GQL       `gh api graphql` の応答の JSON
//	FAKE_COMMENTS  `gh api repos/…/issues/…/comments` の応答の JSON（1ページ）
//
// **`--jq` の式は手元の `jq -r` で評価する**（gh の `--jq` も文字列をそのまま出す）。
const checkAssigneeGh = `#!/bin/sh
jq=
prev=
kind=
for a in "$@"; do
  [ "$prev" = --jq ] && jq=$a
  case "$a" in
    graphql) kind=gql ;;
    user) kind=user ;;
    repos/*/comments*) kind=comments ;;
  esac
  prev=$a
done
case "$kind" in
  user) f=$FAKE_USER ;;
  gql) f=$FAKE_GQL ;;
  comments) f=$FAKE_COMMENTS ;;
  *) echo "偽の gh: 知らない呼び出しです: $*" >&2; exit 1 ;;
esac
[ -n "$f" ] && [ -f "$f" ] || { echo '{"message":"Not Found"}'; exit 1; }
if [ -n "$jq" ]; then jq -r "$jq" "$f"; else cat "$f"; fi
`

// caComment は、偽の REST が返すコメント1件である。
type caComment struct {
	Body   string `json:"body"`
	User   any    `json:"user"`
	Assoc  string `json:"author_association,omitempty"`
	Number int    `json:"id"`
}

// caHold は hold のコメントを作る。
//
// ownerID: JSON の `owner_id`（空なら欄を入れない。前の版の hold）。
// login: 投稿者のログイン名。
// assoc: 投稿者の立場（空なら欄を入れない。読めない立場）。
// 戻り値: コメント1件。
func caHold(ownerID, login, assoc string) caComment {
	payload := map[string]string{"assignee": login, "branch": "continuo/octocat/hello-world/42", "at": "2026-12-03T10:00:00+09:00"}
	if ownerID != "" {
		payload["owner_id"] = ownerID
		payload["owner"] = "worker1_" + ownerID
	}
	data, _ := json.Marshal(payload)
	return caComment{
		Body:  "<!-- continuo:hold -->\n" + string(data) + "\n\nこの issue の担当になりました。\n",
		User:  map[string]string{"login": login},
		Assoc: assoc,
	}
}

// caReleased は released のコメントを作る。
//
// ownerID: 書いた側の `owner_id`。
// from: 外された側の `owner_id`。
// login: 投稿者のログイン名。
// assoc: 投稿者の立場。
// 戻り値: コメント1件。
func caReleased(ownerID, from, login, assoc string) caComment {
	data, _ := json.Marshal(map[string]string{
		"owner_id": ownerID, "owner": ownerID, "from": from,
		"branch": "continuo/octocat/hello-world/42", "at": "2026-12-03T11:00:00+09:00",
	})
	return caComment{
		Body:  "<!-- continuo:released -->\n" + string(data) + "\n\n担当を外しました。\n",
		User:  map[string]string{"login": login},
		Assoc: assoc,
	}
}

// caCase は、1つの場合に偽の gh へ渡すものである。
type caCase struct {
	// value は担当continuo の欄の値である（nil なら空）。
	value *string
	// onBoard が偽なら、カンバンにこの issue が無い。
	onBoard bool
	// comments は issue のコメント（古い順）。
	comments []caComment
	// noComments が真なら、コメントを読めない。
	noComments bool
}

// runCheckAssignee は、check-assignee.sh を偽の gh で叩き、出た1行を返す。
//
// t: テストコンテキスト。
// shell: 叩くシェル（sh か dash）。
// c: 偽の gh へ渡すもの。
// args: スクリプトへ渡す引数。
// 戻り値: 標準出力（末尾の改行を落としたもの）。
func runCheckAssignee(t *testing.T, shell string, c caCase, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte, perm os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, perm); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("gh", []byte(checkAssigneeGh), 0o755)
	script := write("check-assignee.sh", []byte(scriptText(t, "starting-run", "check-assignee.sh")), 0o644)

	user := write("user.json", []byte(`{"login":"`+caMe+`"}`), 0o644)
	var value any
	if c.value != nil {
		value = map[string]string{"name": *c.value}
	}
	nodes := []any{
		// 別のカンバンの item。**番号か持ち主が違うものは読まない。**
		// 番号が違うもの（持ち主は同じ）と、番号が同じで持ち主が違うものを、本物より前に置く。
		// どちらの絞りが抜けても、先頭の囮の値（自分の ULID）を読んで「担当は自分です」が出る。
		map[string]any{"project": map[string]any{"number": 3, "owner": map[string]string{"login": "octocat"}},
			"fieldValueByName": map[string]string{"name": caMyULID}},
		map[string]any{"project": map[string]any{"number": 10, "owner": map[string]string{"login": "hubot"}},
			"fieldValueByName": map[string]string{"name": caMyULID}},
	}
	if c.onBoard {
		nodes = append(nodes, map[string]any{
			"project":          map[string]any{"number": 10, "owner": map[string]string{"login": "OctoCat"}},
			"fieldValueByName": value,
		})
	}
	gql, _ := json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{"issue": map[string]any{
		"projectItems": map[string]any{"nodes": nodes}}}}})
	gqlPath := write("gql.json", gql, 0o644)
	env := []string{"FAKE_USER=" + user, "FAKE_GQL=" + gqlPath}
	if !c.noComments {
		for i := range c.comments {
			c.comments[i].Number = i + 1
		}
		data, _ := json.Marshal(append([]caComment{}, c.comments...))
		env = append(env, "FAKE_COMMENTS="+write("comments.json", data, 0o644))
	}

	cmd := exec.Command(shell, append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "GH_HOST=invalid.invalid", "GH_TOKEN=invalid", "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s で check-assignee.sh が終了コード 0 以外で終わりました（どの場合も 0 のはず）: %v\n%s\n%s", shell, err, out.String(), errb.String())
	}
	got := strings.TrimRight(out.String(), "\n")
	if strings.Contains(got, "\n") {
		t.Fatalf("%s で check-assignee.sh が2行以上出しました（1行のはず）:\n%s\n標準エラー:\n%s", shell, got, errb.String())
	}
	return got
}

// caShells は、確かめるシェルである（macOS の /bin/sh は bash 3.2、CI の ubuntu は dash）。
//
// t: テストコンテキスト。
// 戻り値: 在るシェルの名前。
func caShells(t *testing.T) []string {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq がありません。偽の gh が --jq の式を評価できないので飛ばします")
	}
	out := []string{"sh"}
	for _, s := range []string{"bash", "dash"} {
		if _, err := exec.LookPath(s); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// 目的: 担当continuo の欄と hold・released から出す1行が、場合ごとに決まっていることを固定する（issue #369）。
//
// **欄が空でも、いちばん新しい hold が自分のもので外されていなければ進む**（選択肢が一瞬消えて空になっても止まらない）。
// **移ったときは、いちばん新しい hold が自分のものかで push してよいかが分かれる。**
// **数える印は、`owner_id` を持ち、自分のログイン名か OWNER・MEMBER・COLLABORATOR が書いたものだけ。**
// 立場を読めない印が1件でもあれば「確かめられませんでした」を出し、push させない。
//
// 与える情報: 偽の gh が返す欄の値・コメント（hold・released）。
// 成功条件: 場合ごとに、決まった1行が出ること。どのシェルでも同じであること。
func TestCheckAssignee_担当continuoの欄とholdで出す1行が決まる(t *testing.T) {
	mine := "worker1_" + caMyULID
	bare := caMyULID
	other := "worker2_" + caOtherULID
	empty := (*string)(nil)
	// **自分の ULID で始まるだけの名前は、自分の選択肢ではない**（`_<ULID>` で終わるか、ULID そのもの）。
	// 末尾が ULID の形でもないので、continuo の選択肢でもない（本体の `tracker.OptionULID` と同じ）。
	prefixOnly := caMyULID + "_x"
	// continuo の選択肢ではない値（人間が足した選択肢・Crockford の base32 に無い I を含む・小文字・頭が `_` だけ）。
	human := "Todo"
	notCrockford := "worker2_" + caOtherULID[:25] + "I"
	lower := "worker2_" + strings.ToLower(caOtherULID)
	bareUnderscore := "_" + caOtherULID
	// 頭が `_` だけで、末尾が自分の ULID の名前。末尾の一致で比べると自分と認めてしまう（本体は認めない）。
	myBareUnderscore := "_" + caMyULID

	const (
		self       = "担当は自分です。進めます"
		emptyMine  = "担当continuo は空ですが、いちばん新しい hold は自分のものです。進めます"
		lostOther  = "担当が外れました（担当continuo が空で、いちばん新しい hold が自分のものではありません）。push しません"
		lostFreed  = "担当が外れました（担当continuo が空で、自分の hold は外されています）。push しません"
		movedMine  = "担当が移りました。いちばん新しい hold は自分のものです（push してよい）。担当continuo は "
		movedOther = "担当が移りました。いちばん新しい hold は自分のものではありません（push しない）。担当continuo は "
		unreadable = "確かめられませんでした（印を書いた人の立場を読めません）"
		emptyNone  = "担当continuo は空で、hold もありません。進めます"
		notOption  = "担当continuo の値 %s は continuo の選択肢ではありません。いまの担当のまま進めます"
	)
	notOptionOf := func(v string) string { return strings.Replace(notOption, "%s", v, 1) }

	cases := []struct {
		name string
		c    caCase
		want string
	}{
		{"欄が自分の呼び名付きの選択肢", caCase{value: &mine, onBoard: true}, self},
		{"欄が自分の ULID そのもの", caCase{value: &bare, onBoard: true}, self},
		{"欄が空で自分の hold", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caOtherULID, "hubot", "MEMBER"),
			caHold(caMyULID, caMe, "OWNER"),
		}}, emptyMine},
		{"欄が空で他人の hold が新しい", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caHold(caOtherULID, "hubot", "COLLABORATOR"),
		}}, lostOther},
		// 本体は数えられる hold が無ければ印を付けずに続ける（handover.go の observeAssignee の `!hold.Found`）。
		{"欄が空で hold が無い", caCase{value: empty, onBoard: true}, emptyNone},
		{"欄が空で owner_id の無い前の版の hold しか無い", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold("", caMe, "OWNER"),
		}}, emptyNone},
		{"欄が空で立場の無い第三者の hold しか無い", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caOtherULID, "mallory", "NONE"),
		}}, emptyNone},
		{"欄が空で自分の hold に released が付いた", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caReleased(caOtherULID, caMyULID, "hubot", "MEMBER"),
		}}, lostFreed},
		{"移って自分の hold", caCase{value: &other, onBoard: true, comments: []caComment{
			caHold(caOtherULID, "hubot", "MEMBER"),
			// 前の hold への released は、そのあとの自分の hold を外さない。
			caReleased(caMyULID, caOtherULID, caMe, "OWNER"),
			caHold(caMyULID, caMe, "OWNER"),
		}}, movedMine + other + " です"},
		{"移って他人の hold", caCase{value: &other, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caHold(caOtherULID, "hubot", "MEMBER"),
		}}, movedOther + other + " です"},
		{"移って自分の hold に released が付いた", caCase{value: &other, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caReleased(caOtherULID, caMyULID, "hubot", "MEMBER"),
		}}, movedOther + other + " です"},
		// 本体は continuo の選択肢ではない値では印を動かさず run を続ける（handover.go の observeAssignee の `case set`）。
		// **hold は読まない**（他人の hold が新しくても、いまの担当のまま進む）。
		{"自分の ULID で始まるだけの名前は continuo の選択肢ではない", caCase{value: &prefixOnly, onBoard: true, comments: []caComment{
			caHold(caOtherULID, "hubot", "MEMBER"),
		}}, notOptionOf(prefixOnly)},
		{"人間が足した選択肢", caCase{value: &human, onBoard: true, noComments: true}, notOptionOf(human)},
		{"末尾が Crockford の base32 に無い文字を含む", caCase{value: &notCrockford, onBoard: true}, notOptionOf(notCrockford)},
		{"末尾の ULID が小文字", caCase{value: &lower, onBoard: true}, notOptionOf(lower)},
		{"頭が _ だけ", caCase{value: &bareUnderscore, onBoard: true}, notOptionOf(bareUnderscore)},
		{"頭が _ だけで末尾が自分の ULID", caCase{value: &myBareUnderscore, onBoard: true}, notOptionOf(myBareUnderscore)},
		{"立場の無い第三者の新しい hold は数えない", caCase{value: &other, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caHold(caOtherULID, "mallory", "NONE"),
			caReleased(caOtherULID, caMyULID, "mallory", "CONTRIBUTOR"),
		}}, movedMine + other + " です"},
		{"owner_id の無い前の版の hold は数えない", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caHold("", "hubot", "MEMBER"),
		}}, emptyMine},
		{"自分のログイン名の印は立場を見ない", caCase{value: empty, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, ""),
		}}, emptyMine},
		{"立場を読めない", caCase{value: &other, onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			caHold(caOtherULID, "hubot", ""),
		}}, unreadable},
		{"コメントを読めない", caCase{value: &other, onBoard: true, noComments: true},
			"確かめられませんでした（issue のコメントを読めません）"},
		{"カンバンに issue が無い", caCase{value: &mine, onBoard: false},
			"確かめられませんでした（カンバン octocat の 10 番に、この issue が見つかりません）"},
	}

	for _, shell := range caShells(t) {
		for _, tc := range cases {
			got := runCheckAssignee(t, shell, tc.c, caIssueURL, caMyULID, "octocat", "10")
			if got != tc.want {
				t.Errorf("%s・%s: 出た1行が違います\n  got:  %s\n  want: %s", shell, tc.name, got, tc.want)
			}
		}
	}
}

// 目的: 本文の途中に引用した印を、印として数えないことを固定する（issue #369）。
//
// **印は本文の先頭に在るものだけである**（本体の `payloadAfterMarker` と同じ）。
// 人間が説明のために hold を引用したコメントを数えると、引用した hold の持ち主の担当に見える。
//
// 与える情報: 欄が空で、自分の hold のあとに、他人の hold を本文の途中に引用したコメントを置いたもの。
// 成功条件: 「担当continuo は空ですが、いちばん新しい hold は自分のものです。進めます」が出ること。
func TestCheckAssignee_本文の途中の印は数えない(t *testing.T) {
	quoted := caHold(caOtherULID, "hubot", "MEMBER")
	quoted.Body = "前の担当の印は次のとおりでした。\n\n" + quoted.Body
	for _, shell := range caShells(t) {
		got := runCheckAssignee(t, shell, caCase{onBoard: true, comments: []caComment{
			caHold(caMyULID, caMe, "OWNER"),
			quoted,
		}}, caIssueURL, caMyULID, "octocat", "10")
		if want := "担当continuo は空ですが、いちばん新しい hold は自分のものです。進めます"; got != want {
			t.Errorf("%s: 本文の途中の印を数えています\n  got:  %s\n  want: %s", shell, got, want)
		}
	}
}

// 目的: 引数が足りない・形が違うときに、gh を叩かずに「確かめられませんでした」を出すことを固定する（issue #369）。
//
// **引数は jq の式へ埋め込むので、許す文字を絞る。**システムプロンプトの値が埋まらずに山括弧の語のまま
// 渡されたときも、ここで止まる。
//
// 与える情報: 引数が3つ・ULID が山括弧の語のまま・カンバンの番号が数でない・URL が pull request のもの。
// 成功条件: どれも「確かめられませんでした（」で始まる1行が出ること。
func TestCheckAssignee_引数の誤りは確かめられませんでした(t *testing.T) {
	for _, shell := range caShells(t) {
		for _, args := range [][]string{
			{caIssueURL, caMyULID, "octocat"},
			{caIssueURL, "<自分の continuo の ULID>", "octocat", "10"},
			{caIssueURL, caMyULID, "octocat", "10; true"},
			{caIssueURL, caMyULID, `octocat"`, "10"},
			{"https://github.com/octocat/hello-world/pull/42", caMyULID, "octocat", "10"},
		} {
			got := runCheckAssignee(t, shell, caCase{onBoard: true}, args...)
			if !strings.HasPrefix(got, "確かめられませんでした（") {
				t.Errorf("%s・引数 %q: 「確かめられませんでした」が出ません: %s", shell, args, got)
			}
		}
	}
}
