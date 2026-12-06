// このファイルは、`continuo init --language` が書き出す言語を決めることを固定する（issue #373）。
// **外部へ1回も接続しない。**gh は `cli.Deps` で差し替える。
package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/cli"
	"github.com/maimuzo/continuo/internal/i18n"
)

// initWithLanguage は、LANG を英語にして `continuo init` を走らせ、終了コード・WORKFLOW.md の全文・標準出力・標準エラーを返す。
//
// **LANG を英語に固定するのは、issue #373 の状況（英語の OS で日本語の WORKFLOW.md を作りたい）を作るためである。**
// **言語は package の TestMain が固定した正の言語へ戻す**（`i18n.FromEnv` で戻すと、手元の LANG 次第で戻り先が変わる）。
//
// t: 呼び出し元のテスト。
// args: `init` に続く引数（書き出す先のディレクトリは、この関数が後ろへ足す）。
// 戻り値: 終了コード・WORKFLOW.md の全文（作られなければ空）・標準出力・標準エラー。
func initWithLanguage(t *testing.T, args ...string) (int, string, string, string) {
	t.Helper()
	t.Cleanup(func() { i18n.Use(i18n.SourceLang) })
	t.Setenv(i18n.EnvLangName, "en_US.UTF-8")
	t.Setenv("GH_HOST", "")
	dir := t.TempDir()
	deps := cli.Deps{ScaffoldDetect: fixedDetection}
	code, stdout, stderr := runCLIWith(deps, append(append([]string{"init"}, args...), dir), "")
	raw, _ := os.ReadFile(filepath.Join(dir, "WORKFLOW.md"))
	return code, string(raw), stdout, stderr
}

// frontMatterLanguage は WORKFLOW.md の全文から、front matter の `language:` の行と、その下に続く説明の行を返す。
//
// t: 呼び出し元のテスト。
// raw: WORKFLOW.md の全文。
// 戻り値: `language:` の行から、次の `---` の直前まで。
func frontMatterLanguage(t *testing.T, raw string) string {
	t.Helper()
	at := strings.Index(raw, "\nlanguage: ")
	if at < 0 {
		t.Fatalf("front matter に language の行がありません")
	}
	rest := raw[at+1:]
	if end := strings.Index(rest, "\n---"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// 目的: LANG が英語の機械で `--language ja` を渡すと、日本語で運用する WORKFLOW.md ができることを確認する（issue #373）。
//
// **issue #373 の困りごとそのものである。**`continuo init` が LANG だけで言語を決めていたので、
// 英語の OS では `language: auto` と英語の「書く言語」の1行しか作れなかった。
//
// 与える情報: `LANG=en_US.UTF-8` と `--language ja`。
// 成功条件: 終了コード 0、front matter が `language: ja`、「書く言語」の1行が日本語、
// `auto` の前提の説明（「LANG を持たない環境では英語になる」）が残っていない、
// `init` の出力が日本語であること。
func TestInit_languageで渡した言語でWORKFLOW_mdを書く(t *testing.T) {
	code, workflow, stdout, stderr := initWithLanguage(t, "--language", "ja")

	if code != 0 {
		t.Fatalf("終了コードが %d です（stderr: %s）", code, stderr)
	}
	lang := frontMatterLanguage(t, workflow)
	if !strings.HasPrefix(lang, "language: ja ") {
		t.Errorf("front matter の language が ja になっていません:\n%s", lang)
	}
	if strings.Contains(lang, "LANG を持たない環境") {
		t.Errorf("ja を書いたのに、auto の前提の説明が残っています:\n%s", lang)
	}
	if !strings.Contains(workflow, "すべて日本語で書いてください") {
		t.Error("「書く言語」の1行が日本語になっていません")
	}
	if strings.Contains(workflow, "in English") {
		t.Error("LANG の言語（英語）の「書く言語」の1行が入っています")
	}
	// **`init` 自身の出力も選んだ言語になる。**検出結果より前に言語を切り替えている。
	if !strings.Contains(stdout, "WORKFLOW.md を作成しました") || strings.Contains(stdout, "Created WORKFLOW.md") {
		t.Errorf("init の出力が日本語になっていません:\n%s", stdout)
	}
}

// 目的: `--language en` を渡すと、英語で WORKFLOW.md を書くことを確認する（issue #373）。
// 与える情報: `LANG=en_US.UTF-8` と `--language en`。
// 成功条件: front matter が `language: en` で、「書く言語」の1行が英語であること。
func TestInit_languageにenを渡すと英語で書く(t *testing.T) {
	code, workflow, _, stderr := initWithLanguage(t, "--language", "en")

	if code != 0 {
		t.Fatalf("終了コードが %d です（stderr: %s）", code, stderr)
	}
	if !strings.HasPrefix(frontMatterLanguage(t, workflow), "language: en ") {
		t.Errorf("front matter の language が en になっていません")
	}
	if !strings.Contains(workflow, "commit messages and code comments in English") {
		t.Error("「書く言語」の1行が英語になっていません")
	}
}

// 目的: `--language` を省くか `auto` を渡したときは、今までどおり LANG から決めることを確認する（issue #373）。
//
// **`auto` を LANG の言語へ解いて `language: en` と書いてはならない。**`auto` は「指定していない」であって、
// あとで LANG の違う機械で読んだときに LANG に従うのが `auto` の意味である。
//
// 与える情報: `LANG=en_US.UTF-8` で、フラグなし・`--language auto`・`--language AUTO`・`--language=`。
// 成功条件: どれも終了コード 0 で、front matter が `language: auto` のまま、
// 「書く言語」の1行と `init` の出力が LANG の言語（英語）であること。
func TestInit_languageを省くかautoなら今までどおりLANGから決める(t *testing.T) {
	cases := [][]string{nil, {"--language", "auto"}, {"--language", "AUTO"}, {"--language="}}
	for _, args := range cases {
		code, workflow, stdout, stderr := initWithLanguage(t, args...)
		if code != 0 {
			t.Fatalf("%v: 終了コードが %d です（stderr: %s）", args, code, stderr)
		}
		if !strings.HasPrefix(frontMatterLanguage(t, workflow), "language: auto ") {
			t.Errorf("%v: front matter の language が auto のままではありません", args)
		}
		if !strings.Contains(workflow, "commit messages and code comments in English") {
			t.Errorf("%v: 「書く言語」の1行が LANG の言語（英語）になっていません", args)
		}
		if !strings.Contains(stdout, "Created WORKFLOW.md") {
			t.Errorf("%v: init の出力が LANG の言語（英語）になっていません:\n%s", args, stdout)
		}
	}
}

// 目的: 大文字や前後の空白が混じった値も受け付け、書き出すのは小文字に直した値であることを確認する（issue #373）。
//
// **書き出す値は front matter の検査（完全一致）に通る形でなければならない。**`JA` のまま書くと、
// 作った直後の WORKFLOW.md で常駐プロセスが起動しなくなる。
//
// 与える情報: `--language " JA "`。
// 成功条件: 終了コード 0 で、front matter が `language: ja` であること。
func TestInit_languageは大文字と空白を直して小文字で書く(t *testing.T) {
	code, workflow, _, stderr := initWithLanguage(t, "--language", " JA ")

	if code != 0 {
		t.Fatalf("終了コードが %d です（stderr: %s）", code, stderr)
	}
	if !strings.HasPrefix(frontMatterLanguage(t, workflow), "language: ja ") {
		t.Errorf("front matter の language が小文字の ja になっていません")
	}
}

// 目的: 資源の無い言語を、gh へも雛形へも渡さずに断ることを確認する（issue #373）。
//
// **黙って英語や LANG の言語で書かない。**書いたつもりの言語が効いていないことに、利用者は気づけない。
//
// 与える情報: `LANG=en_US.UTF-8` と `--language fr`。
// 成功条件: 終了コード 2 で、WORKFLOW.md が作られず、標準エラーが `--language` を名指しし、
// 受け付ける値を並べ、LANG の言語（英語）で出ること。
func TestInit_資源の無い言語は引数の誤りで断る(t *testing.T) {
	code, workflow, _, stderr := initWithLanguage(t, "--language", "fr")

	if code != 2 {
		t.Errorf("終了コードが %d です（2 であるべき）", code)
	}
	if workflow != "" {
		t.Error("断ったのに WORKFLOW.md が作られています")
	}
	for _, want := range []string{"--language", `"fr"`, `"ja"`, `"en"`, `"auto"`, "not accepted"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("標準エラーに %q がありません:\n%s", want, stderr)
		}
	}
}
