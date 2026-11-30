package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/redact"
)

// 片付けられない worktree について、人間へ渡す文と手順を組む（設計 3-9 の手順2c・3-49。issue #359）。
//
// **名前・パス・エラーの文はエージェントが作れる。**公開の issue へ出すので、必ず SafeText を通す。
// **コマンドのパスは ShellPath を通す。**引用符で囲むと、投稿のときに home が `~` へ縮んで展開されなくなる。

// DeferKind は、片付けを見送った理由の種類である。**手順はこれで決まる。**
type DeferKind int

const (
	// DeferDirty は、コミットされていない変更が残っていることを表す。
	DeferDirty DeferKind = iota
	// DeferUnpushed は、push されていない成果が残っている（または判定する材料が無い）ことを表す。
	DeferUnpushed
	// DeferGitUnavailable は、git が答えないことを表す。
	DeferGitUnavailable
	// DeferUndeletable は、消し切れないディレクトリが残っていることを表す。
	DeferUndeletable
)

// 無害化した文字列の長さの上限である。
const (
	safeNameLimit = 80
	// SafeReasonLimit は理由とエラーの文の上限である。
	SafeReasonLimit = 500
)

// SafeText は、定型文でない文字列をコメントへ入れてよい形にする。
//
// 順は、home を縮める → 無害化する → 切る、である。**先に切ると、home の途中で切れて利用者名が残る。**
// コードの囲みに入れるので、`@` と HTML コメントは効かない。
//
// s: 元の文字列。
// limit: 文字数の上限。
// 戻り値: コードの囲みに入れた文字列。
func SafeText(s string, limit int) string {
	// **縮められなくても続ける。**投稿の口（redact.Paths）がもう一度縮め、縮められないことを警告する。
	short, _ := redact.Paths(s)
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '`':
			return '\''
		case r == utf8.RuneError, unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			return '?'
		}
		return r
	}, short)
	if runes := []rune(clean); len(runes) > limit {
		clean = string(runes[:limit]) + "…"
	}
	if strings.TrimSpace(clean) == "" {
		clean = "?"
	}
	return "`" + clean + "`"
}

// ErrorText は、エラーの文を直接の原因から先に並べる。
//
// **包んだ文は直接の原因が末尾に来る**ので、先頭から切ると落ちる。
//
// err: エラー。
// 戻り値: 文。
func ErrorText(err error) string {
	inner := err
	// **errno までは降りない。**`unlinkat …: permission denied` の形（どの場所か）を残すためである。
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		inner = pathErr
	} else {
		for next := errors.Unwrap(inner); next != nil; next = errors.Unwrap(inner) {
			inner = next
		}
	}
	full := err.Error()
	if inner.Error() == full {
		return full
	}
	return inner.Error() + " ← " + full
}

// ShellPath は、シェルへ貼ってよい形のパスを返す。
//
// **引用符を使わず、特殊な文字だけを `\` で守る。**home は先に `~` へ置き換える（展開できる形で残る）。
//
// path: 絶対パス。
// 戻り値の1つ目: 貼ってよい形。
// 戻り値の2つ目: 制御文字などを含み、コマンドへ入れられないときは false。
func ShellPath(path string) (string, bool) {
	prefix, rest := "", path
	if home, err := os.UserHomeDir(); err == nil {
		for _, r := range redact.HomeRanges(path, home) {
			if r[0] == 0 {
				prefix, rest = "~", path[r[1]:]
				break
			}
		}
	}
	escaped, ok := shellEscape(rest)
	return prefix + escaped, ok
}

// shellEscape は、シェルの特殊な文字を `\` で守る。
func shellEscape(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			return "", false
		case unicode.IsLetter(r), unicode.IsDigit(r), strings.ContainsRune("_-./+,:@%=", r):
		default:
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String(), true
}

// GuidanceInput は、人間へ渡す手順を組むための材料である。
type GuidanceInput struct {
	// WorktreePath は worktree の絶対パスである。
	WorktreePath string
	// Kinds は見送った理由の種類である（エラーで片付かなかったときは空）。
	Kinds []DeferKind
	// Undeletable は消し切れないディレクトリである。
	Undeletable []Undeletable
	// ScanIncomplete は、消し切れるかを調べ切れなかったことを表す。
	ScanIncomplete bool
	// Err は片付けのエラーである（見送りなら nil）。
	Err error
	// RemovalStarted は、消し始めてから落ちたことを表す（控えたエラーを含む）。
	RemovalStarted bool
	// PrevState は、continuo が動かす前の Status である。
	PrevState string
	// DispatchState は着手待ちの Status である。
	DispatchState string
	// IssueURL は**照合した** issue の URL である。空なら消す手順を出さない。
	IssueURL string
	// ConfigPath は WORKFLOW.md の絶対パスである（空でもよい）。
	ConfigPath string
}

// has は、その種類の理由があるかを返す。
func (in GuidanceInput) has(kind DeferKind) bool {
	for _, k := range in.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// gitDirExists は worktree の `.git` が残っているかを返す。
func gitDirExists(worktreePath string) bool {
	_, err := os.Lstat(filepath.Join(worktreePath, ".git"))
	return err == nil
}

// FirstSteps は、どの道を選ぶときも先にすることを返す（Markdown）。
//
// **見るだけの段である。**持ち主や権限を変える段は PermissionSteps が返す。
//
// 戻り値: 人間が上から順に読む段落。
func (in GuidanceInput) FirstSteps() []string {
	path, ok := ShellPath(in.WorktreePath)
	if !ok {
		return []string{i18n.T(i18n.KeyWorkspaceGuidanceByHand)}
	}
	cmds := "ls -la " + path
	if !errors.Is(in.Err, ErrRepoMismatch) && !in.has(DeferGitUnavailable) && gitDirExists(in.WorktreePath) {
		cmds += "\ngit -C " + path + " status"
	}
	return []string{i18n.T(i18n.KeyWorkspaceGuidanceInspect) + "\n" + fence(cmds)}
}

// PermissionSteps は、消してよいと決めたあとに、continuo が消せるようにする段を返す（Markdown）。
//
// 戻り値: 段落。要らなければ空。
func (in GuidanceInput) PermissionSteps() []string {
	path, ok := ShellPath(in.WorktreePath)
	if !ok {
		return nil
	}
	var foreign, own bool
	for _, u := range in.Undeletable {
		if u.Own {
			own = true
		} else {
			foreign = true
		}
	}
	var out []string
	if foreign || in.ScanIncomplete {
		out = append(out, i18n.T(i18n.KeyWorkspaceGuidanceChown)+"\n"+
			fence(`sudo chown -hR "$(id -u)" `+path)+"\n"+
			i18n.T(i18n.KeyWorkspaceGuidanceDocker)+"\n"+
			fence(`docker run --rm --network none --user 0 --entrypoint chown -v `+path+
				`:/target <image> -hR "$(id -u)" /target`))
	}
	if own || in.ScanIncomplete {
		out = append(out, i18n.T(i18n.KeyWorkspaceGuidanceChmod)+"\n"+fence("chmod -R u+rwX "+path))
	}
	return out
}

// Choices は、人間が選べる道を返す（Markdown の箇条書きの1項目ずつ）。
//
// 戻り値: 道。
func (in GuidanceInput) Choices() []string {
	mismatch := errors.Is(in.Err, ErrRepoMismatch)
	work := in.has(DeferDirty) || in.has(DeferUnpushed)
	noGit := in.has(DeferGitUnavailable) && !gitDirExists(in.WorktreePath)
	prev := SafeText(in.PrevState, safeNameLimit)
	var out []string
	if mismatch {
		return []string{i18n.T(i18n.KeyWorkspaceGuidanceMismatch, prev), i18n.T(i18n.KeyWorkspaceGuidanceKeep)}
	}
	// **途中で落ちたあとの「未コミット」は、消えたファイルのことである。**commit させる道を出さない。
	if work && !in.RemovalStarted {
		out = append(out,
			i18n.T(i18n.KeyWorkspaceGuidanceAskAgent, SafeText(in.DispatchState, safeNameLimit)),
			i18n.T(i18n.KeyWorkspaceGuidanceBySelf, prev))
	}
	// **途中で落ちたときに戻す道を出すのは、git がまだ答えると分かっているときだけである。**
	// 落ちた削除は git の登録を消していることがあり、そのときは戻しても片付かない。
	gitAnswers := in.has(DeferUndeletable) && !in.has(DeferGitUnavailable)
	if !work && !noGit && (!in.RemovalStarted || gitAnswers) {
		out = append(out, i18n.T(i18n.KeyWorkspaceGuidanceReturn, prev))
	}
	if work || in.has(DeferGitUnavailable) || in.RemovalStarted {
		if abandon := in.abandonCommand(); abandon != "" {
			label := i18n.T(i18n.KeyWorkspaceGuidanceDiscard)
			if in.RemovalStarted || len(in.Undeletable) > 0 {
				// **原因が残っていれば `abandon` も同じ場所で落ちる。**先に直させる。
				label = i18n.T(i18n.KeyWorkspaceGuidanceFixFirst) + "\n  " + label
			}
			out = append(out, label+"\n"+indent(fence(abandon)))
		}
	}
	return append(out, i18n.T(i18n.KeyWorkspaceGuidanceKeep))
}

// abandonCommand は、丸ごと捨てるコマンドを返す。組めなければ空文字。
func (in GuidanceInput) abandonCommand() string {
	if in.IssueURL == "" {
		return ""
	}
	state, ok1 := shellEscape(in.PrevState)
	url, ok2 := shellEscape(in.IssueURL)
	if !ok1 || !ok2 {
		return ""
	}
	cmd := "continuo abandon --force --to " + state + " " + url
	if in.ConfigPath != "" {
		if config, ok := ShellPath(in.ConfigPath); ok {
			cmd += " " + config
		}
	}
	return cmd
}

// UndeletableReason は、消し切れないディレクトリ1件の理由の文を返す。
func UndeletableReason(u Undeletable) string {
	name := SafeText(u.Rel, safeNameLimit)
	if u.Unreadable {
		return i18n.T(i18n.KeyWorkspaceUndeletableUnreadable, name, u.owner(), u.Mode.String())
	}
	if u.Unknown {
		return i18n.T(i18n.KeyWorkspaceUndeletableUnknown, name)
	}
	return i18n.T(i18n.KeyWorkspaceUndeletableReason, name, u.owner(), u.Mode.String())
}

// ownerWord は持ち主を表す語を返す。
func ownerWord(own, root bool) string {
	switch {
	case own:
		return i18n.T(i18n.KeyWorkspaceOwnerSelf)
	case root:
		return "root"
	}
	return i18n.T(i18n.KeyWorkspaceOwnerOther)
}

// overviewCounts は件数だけの概要を返す。
func overviewCounts(files, dirs int) string {
	return i18n.T(i18n.KeyWorkspaceOverviewCounts, files, dirs)
}

// overviewMore は「ほかにもある」の行を返す。
func overviewMore() string { return i18n.T(i18n.KeyWorkspaceOverviewMore) }

// overviewUnknown は、調べられなかった項目の行を返す。
func overviewUnknown(name string) string { return i18n.T(i18n.KeyWorkspaceOverviewUnknown, name) }

// overviewEntry は1項目の行を返す。
func overviewEntry(name string, dir bool, owner string, size int64, known bool, date string) string {
	kind := i18n.T(i18n.KeyWorkspaceOverviewFile)
	if dir {
		kind = i18n.T(i18n.KeyWorkspaceOverviewDir)
	}
	sizeText := i18n.T(i18n.KeyWorkspaceOverviewSizeUnknown)
	if known {
		sizeText = humanSize(size)
	}
	return i18n.T(i18n.KeyWorkspaceOverviewEntry, name, kind, owner, sizeText, date)
}

// fence はコマンドを囲みに入れる。
func fence(cmds string) string { return "```sh\n" + cmds + "\n```" }

// indent は箇条書きの中の囲みを字下げする。
func indent(s string) string { return "  " + strings.ReplaceAll(s, "\n", "\n  ") }
