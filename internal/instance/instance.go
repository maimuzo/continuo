// Package instance は「この continuo は誰か」と「その continuo の状態をどこに置くか」を1箇所で決める
// （issue #369。設計 3-17）。
//
// **1つのディレクトリが1つの continuo である。**起動したディレクトリ（引数の WORKFLOW.md の親。
// 省けばカレントディレクトリ）の下に `.continuo_state/` を作り、そこに次を置く。
//
//	.continuo_state/
//	  .gitignore        … `*` だけ。利用者が書き忘れても、中身が commit されない
//	  continuo.lock     … flock。同じディレクトリでの二重起動を止める（最初に取る）
//	  state.json        … continuo_id（ULID）と、作ったときの .continuo_state/ の絶対パス
//	  issues/           … issue ごとの Claude Code の設定・hook の逃がし先・system-prompt.md
//	  quota.json・margin-status・statusline-fetch/・plugins/
//	  branches.json・released.json・own-items.json
//
// **socket は `.continuo_state/` に置かない。**Unix domain socket のパスは macOS で103バイトまでで、
// 起動したディレクトリが深いと収まらない。socket は `<socket の置き場所>/<ULID>/` に置く
// （`internal/socketpath`）。**worktree は `<workspace.root>/<ULID>/` の下に置く**（WorktreeRoot）。
// どちらも ULID で分けるので、同じ機械の2つの continuo が互いの socket と worktree を取り違えない。
//
// **起動の順は呼ぶ側（internal/daemon）が守る。**
//
//  1. Paths.EnsureStateDir で `.continuo_state/` を 0700 で作る（中に `.gitignore`）
//  2. Paths.LockPath を flock で取る（internal/lock）
//  3. LoadOrCreateState で state.json を読む（無ければ作る）。コピー／移動の照合もここで行う
//  4. New で Instance を作り、PrepareSockets で socket の置き場所を決める
//
// ロックを先に取るので、state.json を同時に2つ作る競争が起きない。
//
// **サブコマンド（doctor・abandon・prompt・trust）は `.continuo_state/` を作らない。**
// ReadState で読むだけにし、無ければ ErrNotStarted を受け取る。
package instance

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/maimuzo/continuo/internal/atomicfile"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/socketpath"
)

const (
	// StateDirName は起動したディレクトリの下に作るディレクトリの名前である。
	StateDirName = ".continuo_state"

	// LockFileName は二重起動防止のロックファイル名である（internal/lock が使う）。
	//
	// **差し替えるとロックが切れるので、一時ファイルを経て書かない**（internal/lock は O_TRUNC も付けない）。
	LockFileName = "continuo.lock"

	// StateFileName は ULID と作った場所を記録するファイルの名前である。
	StateFileName = "state.json"

	// GitignoreFileName は `.continuo_state/` の中に置く `.gitignore` の名前である。
	GitignoreFileName = ".gitignore"

	// gitignoreContent は `.gitignore` の中身である。**`.continuo_state/` の中を全部無視させる。**
	// 中には issue ごとの設定ファイル（`env` を含む）が入る。
	gitignoreContent = "*\n"

	// IssuesDirName は issue ごとの設定ファイル・hook の逃がし先・system-prompt.md を置くディレクトリ名である。
	//
	// **internal/hookserver の IssuesDirName と同じ値でなければならない。**
	IssuesDirName = "issues"

	// QuotaFileName は使用率の保管値のファイル名である（issue #284）。
	QuotaFileName = "quota.json"

	// MarginStatusFileName は `margin-status` のファイル名である（internal/marginstatus の FileName と同じ）。
	MarginStatusFileName = "margin-status"

	// StatuslineFetchDirName は statusline取得用の設定ファイルを置くディレクトリ名である。
	StatuslineFetchDirName = "statusline-fetch"

	// PluginsDirName は plugin を書き出すディレクトリ名である（internal/agentplugin の PluginsDirName と同じ）。
	PluginsDirName = "plugins"

	// BranchesFileName は、この continuo が作った・引き継いだ branch の一覧のファイル名である。
	BranchesFileName = "branches.json"

	// ReleasedFileName は、released を書いた issue の控えのファイル名である。
	ReleasedFileName = "released.json"

	// OwnItemsFileName は、値が自分の選択肢だった item の控えのファイル名である。
	OwnItemsFileName = "own-items.json"

	// ULIDLen は ULID の文字数である。
	ULIDLen = 26

	// stateDirPerm は `.continuo_state/` を作るときの権限である。**本人だけが読み書きできる。**
	stateDirPerm = 0o700

	// stateFilePerm は state.json と `.gitignore` の権限である。
	stateFilePerm = 0o600
)

// ErrNotStarted は、そのディレクトリで continuo がまだ一度も起動していない（state.json が無い）ことを表す。
//
// サブコマンドは `.continuo_state/` を作らないので、これを受け取ったら、それぞれの文面で知らせる
// （doctor は仮の ULID で検査を続け、abandon は片付けるものが無いとして止まる）。
var ErrNotStarted = i18n.Sentinel(i18n.KeyInstanceNotStarted)

// CopiedError は、`.continuo_state/` が別の場所から写したものであることを表す（照合の (2)）。
//
// **同じ ULID の continuo が元の場所にまだ居る。**ここで動かすと、相手の pane・hook・worktree に触る。
type CopiedError struct {
	// From は state.json に記録されていた、元の `.continuo_state/` の絶対パスである。
	From string
	// Here はいまの `.continuo_state/` の絶対パスである。
	Here string
}

// Error は error インターフェースを満たす。
func (e *CopiedError) Error() string {
	return i18n.T(i18n.KeyInstanceCopied, e.Here, e.From)
}

// MovedWithWorktreesError は、`.continuo_state/` を移したのに、その ULID の worktree が残っていることを表す
// （照合の (3)）。
//
// 身元ファイル・issue ごとの設定ファイル・hook の `--pending-dir` が古い場所の絶対パスを持つので、
// 移した先では引き継げない。
type MovedWithWorktreesError struct {
	// From は記録されていた元の `.continuo_state/` の絶対パスである。
	From string
	// Here はいまの `.continuo_state/` の絶対パスである。
	Here string
	// WorktreeRoot は残っている worktree の根（`<workspace.root>/<ULID>`）である。
	WorktreeRoot string
}

// Error は error インターフェースを満たす。
func (e *MovedWithWorktreesError) Error() string {
	return i18n.T(i18n.KeyInstanceMovedWithWorktrees, e.Here, e.From, e.WorktreeRoot)
}

// Paths は `.continuo_state/` の下の置き場所である。**ULID が決まる前から使える。**
//
// **PathsFor でしか作れない。**フィールドを外から埋められると、置き場所が別の規則で決まる経路ができる。
type Paths struct {
	startDir string
	stateDir string
}

// PathsFor は起動したディレクトリから Paths を作る。**ディレクトリは作らない。**
//
// startDir: 起動したディレクトリ（引数の WORKFLOW.md の親）の絶対パス。
// 戻り値: Paths と、startDir が空・相対パスのときのエラー。
func PathsFor(startDir string) (Paths, error) {
	if startDir == "" || !filepath.IsAbs(startDir) {
		return Paths{}, i18n.Errorf(i18n.KeyInstancePathsNotAbsolute, startDir)
	}
	clean := filepath.Clean(startDir)
	return Paths{startDir: clean, stateDir: filepath.Join(clean, StateDirName)}, nil
}

// PathsForConfig は WORKFLOW.md の絶対パスから Paths を作る（その親が起動したディレクトリである）。
//
// configPath: WORKFLOW.md の絶対パス。
// 戻り値: Paths と、configPath が空・相対パスのときのエラー。
func PathsForConfig(configPath string) (Paths, error) {
	if configPath == "" || !filepath.IsAbs(configPath) {
		return Paths{}, i18n.Errorf(i18n.KeyInstancePathsNotAbsolute, configPath)
	}
	return PathsFor(filepath.Dir(configPath))
}

// StartDir は起動したディレクトリの絶対パスを返す。
func (p Paths) StartDir() string { return p.startDir }

// StateDir は `.continuo_state/` の絶対パスを返す。
//
// **plugin（`<StateDir>/plugins/…`）・issue ごとの設定（`<StateDir>/issues/…`）・quota.json・
// statusline-fetch/ を組み立てる基準である。**internal/orchestrator はこの値を受け取り、
// その下へ同じ名前で置く。
func (p Paths) StateDir() string { return p.stateDir }

// LockPath は二重起動防止のロックファイルの絶対パスを返す。
func (p Paths) LockPath() string { return p.join(LockFileName) }

// StatePath は state.json の絶対パスを返す。
func (p Paths) StatePath() string { return p.join(StateFileName) }

// IssuesDir は issue ごとの設定ファイル・hook の逃がし先・system-prompt.md を置くディレクトリを返す。
func (p Paths) IssuesDir() string { return p.join(IssuesDirName) }

// QuotaPath は quota.json の絶対パスを返す。
func (p Paths) QuotaPath() string { return p.join(QuotaFileName) }

// MarginStatusPath は margin-status の絶対パスを返す。
func (p Paths) MarginStatusPath() string { return p.join(MarginStatusFileName) }

// StatuslineFetchDir は statusline取得用の設定ファイルを置くディレクトリを返す。
func (p Paths) StatuslineFetchDir() string { return p.join(StatuslineFetchDirName) }

// PluginsDir は plugin を書き出すディレクトリ（`<StateDir>/plugins`）を返す。
func (p Paths) PluginsDir() string { return p.join(PluginsDirName) }

// BranchesPath は branches.json の絶対パスを返す。
func (p Paths) BranchesPath() string { return p.join(BranchesFileName) }

// ReleasedPath は released.json の絶対パスを返す。
func (p Paths) ReleasedPath() string { return p.join(ReleasedFileName) }

// OwnItemsPath は own-items.json の絶対パスを返す。
func (p Paths) OwnItemsPath() string { return p.join(OwnItemsFileName) }

// join は `.continuo_state/` の下のパスを組み立てる。
//
// **PathsFor を通していない Paths（ゼロ値）では空文字を返す。**`filepath.Join("", name)` は
// 相対パスの name になり、カレントディレクトリへ書いてしまう。
func (p Paths) join(name string) string {
	if p.stateDir == "" {
		return ""
	}
	return filepath.Join(p.stateDir, name)
}

// EnsureStateDir は `.continuo_state/` を 0700 で作り、中に `*` だけの `.gitignore` を置く。
//
// **常駐の起動だけが呼ぶ。**サブコマンドは作らない。
//
// **既にあるディレクトリの権限は変えない**（continuo は自分が作っていないディレクトリの権限を書き換えない）。
// **symlink とディレクトリでないものは止める。**辿った先へロックと state.json が落ちる。
// `.gitignore` は無いときだけ書く（利用者が書き足したものを潰さない）。
//
// 戻り値: 作れない・既にあるものが使えないときのエラー。
func (p Paths) EnsureStateDir() error {
	if p.stateDir == "" {
		return i18n.Errorf(i18n.KeyInstancePathsUnresolved)
	}
	switch err := os.Mkdir(p.stateDir, stateDirPerm); {
	case err == nil:
		// umask で削られた分を打ち消す。
		if err := os.Chmod(p.stateDir, stateDirPerm); err != nil {
			return i18n.Errorf(i18n.KeyInstanceStateDirFailed, p.stateDir, err)
		}
	case errors.Is(err, fs.ErrExist):
		if err := p.CheckStateDir(); err != nil {
			return err
		}
	default:
		return i18n.Errorf(i18n.KeyInstanceStateDirFailed, p.stateDir, err)
	}
	gi := p.join(GitignoreFileName)
	if _, err := os.Lstat(gi); errors.Is(err, fs.ErrNotExist) {
		if err := atomicfile.Write(gi, []byte(gitignoreContent), stateFilePerm); err != nil {
			return i18n.Errorf(i18n.KeyInstanceStateDirFailed, gi, err)
		}
	} else if err != nil {
		return i18n.Errorf(i18n.KeyInstanceStateDirFailed, gi, err)
	}
	return nil
}

// CheckStateDir は、既に在る `.continuo_state/` が使えるか（symlink でもファイルでもないディレクトリか）を
// 読むだけで確かめる（EnsureStateDir と同じ検査。何も作らない。`continuo doctor` も使う）。
//
// 戻り値: 無ければ nil（まだ起動していない）。symlink・ディレクトリでないもの・調べられないときのエラー。
func (p Paths) CheckStateDir() error {
	if p.stateDir == "" {
		return i18n.Errorf(i18n.KeyInstancePathsUnresolved)
	}
	info, err := os.Lstat(p.stateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return i18n.Errorf(i18n.KeyInstanceStateDirFailed, p.stateDir, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
		return i18n.Errorf(i18n.KeyInstanceStateDirNotADirectory, p.stateDir)
	}
	return nil
}

// CheckStateDirWritable は、常駐が `.continuo_state/` を作れて、中へ書けるかを、**何も作らずに**確かめる
// （`continuo doctor` が使う。issue #369 実装レビュー3周目）。
//
//	`.continuo_state/` が在る   そのディレクトリに書き込み（と辿る）権限があるか
//	`.continuo_state/` が無い   起動したディレクトリに書き込み（と辿る）権限があるか（EnsureStateDir が作れるか）
//
// **symlink やディレクトリでないものの検査は CheckStateDir が行う。**こちらは権限だけを見る（access(2)。実 uid と実 gid で判定する）。
//
// 戻り値: 書けないときのエラー（常駐の EnsureStateDir と同じ文面）。書けるか、調べられないときは nil
// （調べられないものを止める理由にしない。常駐が起動のときに止める）。
func (p Paths) CheckStateDirWritable() error {
	if p.stateDir == "" {
		return nil
	}
	target := p.stateDir
	if _, err := os.Lstat(p.stateDir); errors.Is(err, fs.ErrNotExist) {
		target = filepath.Dir(p.stateDir)
	} else if err != nil {
		return nil
	}
	// W_OK|X_OK。作る・中へ書くには、書き込みと辿る権限が要る。
	if err := syscall.Access(target, accessWriteSearch); err != nil {
		return i18n.Errorf(i18n.KeyInstanceStateDirFailed, p.stateDir, err)
	}
	return nil
}

// accessWriteSearch は access(2) に渡す W_OK|X_OK である（syscall に名前付きの定数が無い OS があるので数で書く）。
const accessWriteSearch = 0x2 | 0x1

// State は state.json の中身である。
type State struct {
	// ContinuoID はこの continuo の ULID である。
	ContinuoID string `json:"continuo_id"`
	// StateDir は state.json を作ったときの `.continuo_state/` の絶対パスである（コピー／移動の照合に使う）。
	StateDir string `json:"state_dir"`
}

// ReadState は state.json を読むだけで、作らない（サブコマンドが使う）。
//
// p: 起動したディレクトリの Paths。
// 戻り値: 読んだ中身と、無ければ ErrNotStarted を包んだエラー、読めない・壊れているときのエラー。
func ReadState(p Paths) (State, error) {
	if p.stateDir == "" {
		return State{}, i18n.Errorf(i18n.KeyInstancePathsUnresolved)
	}
	raw, err := os.ReadFile(p.StatePath())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, ErrNotStarted
	}
	if err != nil {
		return State{}, i18n.Errorf(i18n.KeyInstanceStateReadFailed, p.StatePath(), err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, i18n.Errorf(i18n.KeyInstanceStateBroken, p.StatePath(), err)
	}
	if !ValidULID(st.ContinuoID) || !filepath.IsAbs(st.StateDir) {
		return State{}, i18n.Errorf(i18n.KeyInstanceStateBroken, p.StatePath(),
			i18n.Errorf(i18n.KeyInstanceStateBrokenFields, st.ContinuoID, st.StateDir))
	}
	return st, nil
}

// LoadOrCreateState は state.json を読み、無ければ作る。読めたら、コピー／移動の照合を通す（常駐の起動だけが呼ぶ）。
//
// **ロックを取ったあとに呼ぶこと。**先に呼ぶと、同時に起動した2つが別々の ULID を書く。
//
// 照合は次の順で決める（計画15版「コピーされた・移した `.continuo_state/`」）。
//
//  1. 記録した場所といまの場所が同じ（os.SameFile）なら続ける
//  2. 記録した場所に `.continuo_state/` がまだ在り、その state.json の ULID が同じなら、
//     写したものとして止める（*CopiedError）。ULID が違えば 3 へ進む
//  3. 移しただけのとき、`<workspace.root>/<ULID>/` の下に worktree が残っていれば止める（*MovedWithWorktreesError）。
//     残っていなければ、記録をいまの場所へ書き直して続ける
//
// **別の機械へ写したものは見分けない**（ホスト名はネットワークで変わり、重複もする）。
//
// p: 起動したディレクトリの Paths（EnsureStateDir を通したもの）。
// workspaceRoot: 設定の `workspace.root`（展開済みの絶対パス）。照合の 3 に使う。
// identityFile: 設定の `workspace.identity_file`。照合の 3 で worktree を見分けるのに使う。
// 戻り値: 使う State と、作れない・読めない・照合が通らないときのエラー。
func LoadOrCreateState(p Paths, workspaceRoot, identityFile string) (State, error) {
	st, err := ReadState(p)
	if errors.Is(err, ErrNotStarted) {
		id, gerr := NewULID(time.Now())
		if gerr != nil {
			return State{}, gerr
		}
		st = State{ContinuoID: id, StateDir: p.stateDir}
		if err := writeState(p, st); err != nil {
			return State{}, err
		}
		return st, nil
	}
	if err != nil {
		return State{}, err
	}
	if err := CheckStart(p, st, workspaceRoot, identityFile); err != nil {
		return State{}, err
	}
	if sameDir(st.StateDir, p.stateDir) {
		return st, nil
	}
	// 3: 移しただけで、worktree は残っていない。記録をいまの場所へ書き直す。
	st.StateDir = p.stateDir
	if err := writeState(p, st); err != nil {
		return State{}, err
	}
	return st, nil
}

// CheckStart は、常駐の起動が通す照合（LoadOrCreateState の 1〜3）を、読むだけで行う
// （記録の書き直しはしない。`continuo doctor` も使う）。
//
// p: いまの Paths。
// st: いまの場所の state.json の中身。
// workspaceRoot: 設定の `workspace.root`（展開済みの絶対パス）。
// identityFile: 設定の `workspace.identity_file`。
// 戻り値: 常駐が起動を止めるときのエラー（*CopiedError・*MovedWithWorktreesError・読めないとき）。通るなら nil。
func CheckStart(p Paths, st State, workspaceRoot, identityFile string) error {
	if err := CheckCopied(p, st); err != nil {
		return err
	}
	if sameDir(st.StateDir, p.stateDir) {
		return nil
	}
	has, err := HasWorktrees(workspaceRoot, st.ContinuoID, identityFile)
	if err != nil {
		return err
	}
	if has {
		return &MovedWithWorktreesError{
			From: st.StateDir, Here: p.stateDir,
			WorktreeRoot: WorktreeRootFor(workspaceRoot, st.ContinuoID),
		}
	}
	return nil
}

// CheckCopied は照合の (2)（写したもの）だけを行う（`continuo abandon` も使う）。
//
// **(3)（移しただけ）の記録の書き直しはしない。**abandon は state.json を書き換えない
// （`.continuo_state/` の中では branches.json だけを書く。internal/workspace/branches.go）。
//
// p: いまの Paths。
// st: いまの場所の state.json の中身。
// 戻り値: 写したものなら *CopiedError。記録した場所の state.json が在るのに読めない・壊れているときは
// 止めるためのエラー（移したものとは見なさない）。それ以外は nil。
func CheckCopied(p Paths, st State) error {
	if sameDir(st.StateDir, p.stateDir) {
		return nil
	}
	other, err := PathsFor(filepath.Dir(st.StateDir))
	if err != nil {
		return nil
	}
	// 記録した場所の `.continuo_state/` がいまの自分と同じ実体なら、それは (1) である。
	theirs, err := ReadState(other)
	if errors.Is(err, ErrNotStarted) {
		// 記録した場所に state.json が無い（`.continuo_state/` ごと無いときも同じ）→ 移しただけ（3 へ）。
		return nil
	}
	if err != nil {
		// **読めない・壊れているときは「移した」に流さない。**元の場所に同じ ULID の continuo が
		// 残っているかを決められないので、写したものを移したものと取り違えて二重に動かしうる。
		return i18n.Errorf(i18n.KeyInstanceOriginStateUnreadable, other.StatePath(), err)
	}
	if theirs.ContinuoID == st.ContinuoID {
		return &CopiedError{From: st.StateDir, Here: p.stateDir}
	}
	return nil
}

// sameDir は2つのパスが同じディレクトリの実体を指すかを返す（os.SameFile）。
//
// どちらかを stat できなければ偽を返す（記録した場所が消えていれば、同じではない）。
func sameDir(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

// writeState は state.json を一時ファイルへ書き切ってから差し替える（internal/atomicfile）。
func writeState(p Paths, st State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return i18n.Errorf(i18n.KeyInstanceStateWriteFailed, p.StatePath(), err)
	}
	raw = append(raw, '\n')
	if err := atomicfile.Write(p.StatePath(), raw, stateFilePerm); err != nil {
		return i18n.Errorf(i18n.KeyInstanceStateWriteFailed, p.StatePath(), err)
	}
	return nil
}

// WorktreeRootFor は、その ULID の continuo の worktree の根 `<workspace.root>/<ULID>` を返す。
//
// workspaceRoot: 設定の `workspace.root`（展開済みの絶対パス）。空なら空文字を返す。
// ulid: continuo の ULID。
func WorktreeRootFor(workspaceRoot, ulid string) string {
	if workspaceRoot == "" || ulid == "" {
		return ""
	}
	return filepath.Join(workspaceRoot, ulid)
}

// worktreeDepth は `<workspace.root>/<ULID>/` から worktree までの深さである。
//
// `<host>/<owner>/<repo>/<スラグ>` の**固定の4階層**で、internal/workspace の scanDepth と同じ値である
// （instance は workspace を import しないので、値だけを揃えている）。
const worktreeDepth = 4

// HasWorktrees は `<workspace.root>/<ULID>/` の下に worktree が1つでも残っているかを返す（照合の (3)）。
//
// **固定の4階層の末端で、`.git` か身元ファイルを持つディレクトリだけを数える。**
// 片付けたあとも `<host>/<owner>/<repo>` の空の段は残るので、直下の項目の数で決めると、
// 片付け済みの `.continuo_state/` を移しただけで永久に止まる。
//
// workspaceRoot: 設定の `workspace.root`。空なら偽。
// ulid: continuo の ULID。
// identityFile: 設定の `workspace.identity_file`（既定 `.continuo.json`）。空なら `.git` だけを見る。
// 戻り値: 1つでも在れば真。ディレクトリが無い・空の段だけなら偽。根を読めないときのエラー。
func HasWorktrees(workspaceRoot, ulid, identityFile string) (bool, error) {
	root := WorktreeRootFor(workspaceRoot, ulid)
	if root == "" {
		return false, nil
	}
	if _, err := os.ReadDir(root); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, i18n.Errorf(i18n.KeyInstanceWorktreeRootReadFailed, root, err)
	}
	return hasWorktreeBelow(root, worktreeDepth, identityFile), nil
}

// hasWorktreeBelow は dir の depth 階層下に、`.git` か身元ファイルを持つディレクトリがあるかを返す。
//
// **途中の段が読めないときは「在る」と見る。**読めない段の下に worktree が残っているかもしれないので、
// 人間に片付けてもらう側へ倒す。symlink のディレクトリは辿らない（DirEntry.IsDir は symlink を偽とする）。
func hasWorktreeBelow(dir string, depth int, identityFile string) bool {
	if depth == 0 {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if identityFile != "" {
			if _, err := os.Lstat(filepath.Join(dir, identityFile)); err == nil {
				return true
			}
		}
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if hasWorktreeBelow(filepath.Join(dir, e.Name()), depth-1, identityFile) {
			return true
		}
	}
	return false
}

// Instance は ULID が決まった continuo 1つである。
type Instance struct {
	paths       Paths
	ulid        string
	localName   string
	provisional bool
}

// New は読んだ（作った）State から Instance を作る。
//
// p: 起動したディレクトリの Paths。
// st: LoadOrCreateState か ReadState が返したもの。
// localName: 設定の `continuo_local_name`（検査済み）。空なら表示名は ULID だけになる。
// 戻り値: Instance と、State の ULID が形に合わないときのエラー。
func New(p Paths, st State, localName string) (*Instance, error) {
	if !ValidULID(st.ContinuoID) {
		return nil, i18n.Errorf(i18n.KeyInstanceStateBroken, p.StatePath(),
			i18n.Errorf(i18n.KeyInstanceStateBrokenFields, st.ContinuoID, st.StateDir))
	}
	return &Instance{paths: p, ulid: st.ContinuoID, localName: localName}, nil
}

// Provisional は、まだ起動していないディレクトリで `continuo doctor` が使う仮の Instance を作る。
//
// **ULID は呼ぶたびに新しく作る**（プロセスごとの一度きりの値）。固定にすると、同時に走る2つの doctor が
// 同じ socket の置き場所を取り合う。**state.json には書かない。**
//
// p: 起動したディレクトリの Paths。
// localName: 設定の `continuo_local_name`（読めていれば）。
// 戻り値: 仮の Instance と、乱数を引けなかったときのエラー。
func Provisional(p Paths, localName string) (*Instance, error) {
	id, err := NewULID(time.Now())
	if err != nil {
		return nil, err
	}
	return &Instance{paths: p, ulid: id, localName: localName, provisional: true}, nil
}

// Paths は `.continuo_state/` の下の置き場所を返す。
func (i *Instance) Paths() Paths { return i.paths }

// ULID はこの continuo の ULID を返す。
func (i *Instance) ULID() string { return i.ulid }

// IsProvisional は Provisional で作った仮の Instance かを返す。
func (i *Instance) IsProvisional() bool { return i.provisional }

// LocalName は設定の `continuo_local_name` を返す（無ければ空文字）。
func (i *Instance) LocalName() string { return i.localName }

// DisplayName は担当continuo の欄に出す表示名を返す。
//
// `continuo_local_name` があれば `<呼び名>_<ULID>`、無ければ ULID そのものである。
func (i *Instance) DisplayName() string { return DisplayNameFor(i.localName, i.ulid) }

// IsOwnOption は、担当continuo の欄の選択肢の名前が自分のものかを返す（OwnsOption を見よ）。
func (i *Instance) IsOwnOption(name string) bool { return OwnsOption(i.ulid, name) }

// WorktreeRoot はこの continuo の worktree の根 `<workspace.root>/<ULID>` を返す。
//
// workspaceRoot: 設定の `workspace.root`（展開済みの絶対パス）。
func (i *Instance) WorktreeRoot(workspaceRoot string) string {
	return WorktreeRootFor(workspaceRoot, i.ulid)
}

// PrepareSockets は socket の置き場所 `<socket の置き場所>/<ULID>/`（0700）を作り、
// そのディレクトリと hook を受ける socket のパスを返す（internal/socketpath の Prepare）。
//
// envRuntimeDir: 環境変数 CONTINUO_RUNTIME_DIR の値。
// 戻り値: ディレクトリ・hook の socket のパスと、決められない・作れない・長すぎるときのエラー。
// **使用率の socket（sl.sock）は `socketpath.ResolveStatusline(dir)` で同じディレクトリに決める。**
func (i *Instance) PrepareSockets(envRuntimeDir string) (dir string, hookSocket string, err error) {
	return socketpath.Prepare(envRuntimeDir, i.ulid)
}

// DisplayNameFor は表示名を組み立てる（DisplayName を見よ）。
func DisplayNameFor(localName, ulid string) string {
	if localName == "" {
		return ulid
	}
	return localName + "_" + ulid
}

// OwnsOption は、担当continuo の欄の選択肢の名前が、その ULID の continuo のものかを返す。
//
// **名前が ULID そのものか、`_<ULID>` で終わるものが自分の選択肢である。**呼び名を変えても
// ULID は変わらないので、前の呼び名の選択肢も自分のものとして見つかる。
//
// ulid: 自分の ULID。空なら偽。
// name: 選択肢の名前。
func OwnsOption(ulid, name string) bool {
	if ulid == "" {
		return false
	}
	return name == ulid || strings.HasSuffix(name, "_"+ulid)
}

// crockford は ULID の文字集合（Crockford の Base32。I・L・O・U を除く）である。
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewULID は ULID を1つ作る（時刻の48ビット＋乱数の80ビットを Crockford の Base32 で26文字にする）。
//
// **依存を足さない。**`crypto/rand` と時刻から自前で作る。
//
// now: 先頭の時刻に使う時刻。
// 戻り値: 26文字の ULID と、乱数を引けなかったときのエラー。
func NewULID(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UnixMilli())
	for k := 0; k < 6; k++ {
		b[5-k] = byte(ms >> (8 * k))
	}
	if _, err := rand.Read(b[6:]); err != nil {
		return "", i18n.Errorf(i18n.KeyInstanceULIDRandFailed, err)
	}
	return encodeULID(b), nil
}

// encodeULID は128ビットを26文字の Crockford Base32 にする（先頭の1文字は上位3ビット）。
func encodeULID(b [16]byte) string {
	out := make([]byte, ULIDLen)
	// 128 ビットを 5 ビットずつ、末尾から詰める（26*5 = 130 なので先頭の文字は 0〜7）。
	var acc uint32
	bits := 0
	idx := ULIDLen - 1
	for k := 15; k >= 0; k-- {
		acc |= uint32(b[k]) << bits
		bits += 8
		for bits >= 5 {
			out[idx] = crockford[acc&31]
			idx--
			acc >>= 5
			bits -= 5
		}
	}
	for idx >= 0 {
		out[idx] = crockford[acc&31]
		acc >>= 5
		idx--
	}
	return string(out)
}

// ValidULID は s が ULID の形（26文字の Crockford Base32 の大文字。先頭は 0〜7）かを返す。
func ValidULID(s string) bool {
	if len(s) != ULIDLen {
		return false
	}
	if s[0] < '0' || s[0] > '7' {
		return false
	}
	for k := 0; k < len(s); k++ {
		if !strings.ContainsRune(crockford, rune(s[k])) {
			return false
		}
	}
	return true
}

// ULIDPlaceholder は、まだ起動していないディレクトリで ULID の代わりに見せる語である（`continuo prompt` が使う）。
const ULIDPlaceholder = "<ULID>"

// ULIDOrPlaceholder は、そのディレクトリの continuo の ULID を、作らずに読んで返す。
//
// **まだ起動していない・読めないときは ULIDPlaceholder を返す**（`continuo prompt` は送る文面を見せるだけで、
// `.continuo_state/` を作らない）。
//
// p: 起動したディレクトリの Paths。
// 戻り値: ULID か ULIDPlaceholder。
func ULIDOrPlaceholder(p Paths) string {
	st, err := ReadState(p)
	if err != nil {
		return ULIDPlaceholder
	}
	return st.ContinuoID
}
