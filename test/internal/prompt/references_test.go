package prompt_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/agentplugin"
	"github.com/maimuzo/continuo/internal/prompt"
)

// このファイルは、めったに通らない手順を移した参照ファイル（スキルの references/ の下）と、
// SKILL.md に残した入口が噛み合っていることを確かめる（issue #375）。

// referencePath は、SKILL.md の入口が参照ファイルを指すパスの行に当たる。
var referencePath = regexp.MustCompile(`(?m)^    CONTINUO_PLUGIN_DIR/(skills/[a-z-]+/references/[a-z-]+\.md)$`)

// referenceRule は、入口が必ず持つ、読み直すかを決める文である。
//
// **印は穴あきの形で書く。**実物を書くと、書き出したあとの入口が参照ファイルの最後の行と同じ文字列を持ち、
// 開いていなくても「見えている」と判定される。
const referenceRule = "このファイルを Read で読んだ結果が、最後の行の `<!-- continuo-reference-end: <ファイル> <12桁> -->` まで会話に見えていれば、読み直しません。" +
	"12桁がシステムプロンプトの対応表の上の値と同じものだけを数え、compaction の要約の中のものは数えません。"

// 目的: 参照ファイルが、決めた印で終わり、SKILL.md の印を持たず、どれかの SKILL.md から指されていることを固定する。
//
// 与える情報: 埋め込んだ plugin の references/ の下の全ファイルと、スキル11本の SKILL.md。
// 成功条件: 最後の行が `<!-- continuo-reference-end: <スキル>/<ファイル> CONTINUO_PLUGIN_HASH -->` で、
// `continuo-skill-end` が無く、1行目が `# ` の見出しで、SKILL.md のパスの行に出てくること。
// SKILL.md が指すパスがどれも実在し、パスと同じ数だけ、読み直すかを決める文が在ること。
// SKILL.md に参照ファイルの印の実物が無いこと。
func TestReferences_印と入口が噛み合っている(t *testing.T) {
	files := referenceFiles()
	if len(files) == 0 {
		t.Fatal("参照ファイルが1つもありません（検査が的を外しています）")
	}
	pointed := map[string]bool{}
	for _, name := range prompt.Skills {
		body := skillBody(t, name)
		paths := referencePath.FindAllStringSubmatch(body, -1)
		for _, m := range paths {
			pointed[m[1]] = true
			if !slices.Contains(files, m[1]) {
				t.Errorf("%s が指す %s が実在しません", name, m[1])
			}
		}
		if n := strings.Count(body, "/references/"); n != len(paths) {
			t.Errorf("%s に、決めた形の行ではない参照ファイルのパスがあります（全部で %d 個、決めた形は %d 個）", name, n, len(paths))
		}
		if n := strings.Count(body, referenceRule); n != len(paths) {
			t.Errorf("%s の入口 %d 個に対して、読み直すかを決める文が %d 個です", name, len(paths), n)
		}
		if n := strings.Count(body, "continuo-reference-end"); n != len(paths) {
			t.Errorf("%s に、入口の文のほかに参照ファイルの印が書いてあります（%d 個）。実物を書くと、開かなくても見えていると判定されます", name, n)
		}
	}
	for _, rel := range files {
		data, _ := agentplugin.RawFile(rel)
		body := string(data)
		if !pointed[rel] {
			t.Errorf("%s を指す SKILL.md がありません", rel)
		}
		if !strings.HasPrefix(body, "# ") {
			t.Errorf("%s の1行目が `# ` の見出しではありません", rel)
		}
		if strings.Contains(body, "continuo-skill-end") {
			t.Errorf("%s に SKILL.md の終わりの印があります。SKILL.md の本文が見えていると読み違えます", rel)
		}
		lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
		label := strings.Replace(strings.TrimPrefix(rel, "skills/"), "/references/", "/", 1)
		want := "<!-- continuo-reference-end: " + label + " " + agentplugin.HashPlaceholder + " -->"
		if last := lines[len(lines)-1]; last != want {
			t.Errorf("%s の最後の行が %q です（%q のはず）", rel, last, want)
		}
		if n := strings.Count(body, "continuo-reference-end"); n != 1 {
			t.Errorf("%s に参照ファイルの印が %d 個あります（1個のはず）", rel, n)
		}
	}
}

// 目的: 入口に、参照ファイルを読む場面と読まない場面が書いてあることを固定する。
//
// 与える情報: finishing-run と starting-run の SKILL.md の、手順を移した節。
// 成功条件: 「読まずに進みません」と、場面の条件と、開く前に知らないと誤る決まりが、SKILL.md の側に在ること。
func TestReferences_入口に読む場面がある(t *testing.T) {
	for _, c := range []struct {
		skill, heading string
		needles        []string
	}{
		{prompt.SkillFinishingRun, "## まとめて直したとき", []string{
			"グループでまとめて直したときに行います。",
			"直そうとして止まった issue や、この worktree では直せない別のリポジトリの issue",
			"説明の書かせ直しを頼まれたときも行います",
			"計画の確認で止まるとき・担当が移ったとき・「reporting-progress」の切り上げのときは行いません",
			"読まずに進みません",
		}},
		{prompt.SkillStartingRun, "## 担当が移ったとき", []string{
			"先にスクリプトを叩き、出た文で道を選びます",
			"**`blocked` を出しません。**",
			"道2 では push しません",
			"読まずに進みません",
		}},
	} {
		section := sectionOf(t, skillBody(t, c.skill), c.heading)
		for _, n := range c.needles {
			if !strings.Contains(section, n) {
				t.Errorf("%s の SKILL.md の %q に %q がありません", c.skill, c.heading, n)
			}
		}
	}
}

// 目的: 参照ファイルへ移してはならない手順が、SKILL.md の本文に在ることを固定する。
//
// **分岐元の取り込みと、頼みが要る操作の決まりは、読み落とすと取り返しがつかない**（issue #375 の本文の指示）。
//
// 与える情報: starting-run と trusting-instructions の SKILL.md。
// 成功条件: 身元ファイルの `base` を読む・取ってくる・マージする の3つと、頼みが要る操作の節が在ること。
func TestReferences_移してはならない手順は本文に在る(t *testing.T) {
	for skill, needles := range map[string][]string{
		prompt.SkillStartingRun: {
			"### 段2. 分岐元の名前を決める", "worktree の直下にある continuo の身元ファイル（既定 `.continuo.json`）の \"base\" の値",
			"### 段3. 取り込む", "**2つ目. 分岐元。**段2 で決めた名前を取り込みます。", "git merge --abort",
		},
		prompt.SkillImplementingAndPushing: {"git fetch origin", "git merge "},
		prompt.SkillTrustingInstructions:   {"## 頼みが要る操作（本番の環境への書き込み・pull request のマージ・release の作成）"},
	} {
		body := skillBody(t, skill)
		for _, n := range needles {
			if !strings.Contains(body, n) {
				t.Errorf("%s の SKILL.md の本文に %q がありません", skill, n)
			}
		}
	}
}

// 目的: 「報告」の節の見本が1か所に在り、ほかの見本がそこを指していることを固定する。
//
// 与える情報: スキル11本の SKILL.md。
// 成功条件: 4つの箇条の見本が writing-comments-for-humans に1つだけ在り、
// ほかの見出しの下は、4つの箇条の書き方の在りかと「この行は消す」を持つ案内の1行であること。
func TestReferences_報告の見本は1か所にある(t *testing.T) {
	const heading = "## 報告: この issue の受け入れ目標と、いまの作業と、残り"
	samples, guides := 0, 0
	for _, name := range prompt.Skills {
		lines := strings.Split(skillBody(t, name), "\n")
		for i, line := range lines {
			if line != heading {
				continue
			}
			next := lines[i+2]
			if strings.HasPrefix(next, "- 受け入れ目標:") {
				samples++
				sample := strings.Join(lines[i+2:min(i+14, len(lines))], "\n")
				for _, item := range []string{"- いまの作業:", "- 残りの作業", "- 人間が次にすること:"} {
					if !strings.Contains(sample, item) {
						t.Errorf("%s の「報告」の見本に %q がありません", name, item)
					}
				}
				if name != prompt.SkillWritingCommentsForHumans {
					t.Errorf("%s に「報告」の見本の写しがあります。案内の1行に替えてください", name)
				}
				continue
			}
			guides++
			for _, w := range []string{"4つの箇条", "「どのコメントにも、受け入れ目標・いまの作業・残りを書く」の見本の形で書く", "この行は消す"} {
				if !strings.Contains(next, w) {
					t.Errorf("%s の「報告」の見出しの下の案内に %q がありません: %q", name, w, next)
				}
			}
		}
	}
	if samples != 1 || guides != 7 {
		t.Errorf("「報告」の見本が %d 個、案内が %d 個です（1個と7個のはず）", samples, guides)
	}
}
