package workspace

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/maimuzo/continuo/internal/atomicfile"
	"github.com/maimuzo/continuo/internal/i18n"
)

// この continuo が作った branch・引き継いで checkout した branch の控え（`.continuo_state/branches.json`。issue #369）。
//
// **なぜ要るか。**同じ機械の continuo は ghq の clone を1つ共有する。名前の接頭辞（既定 `continuo/`）だけで
// 孤児の branch を選ぶと、**別の continuo がまだ push していない branch を `git branch -D` で消す。**
// そこで、孤児の掃除（sweep.go）と `continuo abandon` の branch だけの片付け（issuebranch.go）は、
// この控えに在るものだけを消す。
//
// **控えを持たない Manager（BranchesPath が空。テストと `continuo doctor`）は、いままでどおり接頭辞だけで決める。**
//
// **プロセスをまたいだ排他は取らない。**同じ `.continuo_state/` を書くのは、常駐の本体と、
// 同じディレクトリで叩いた `continuo abandon` の2つだけである。読んで書き戻すあいだに相手が書くと
// 片方の変更が消えるが、消えるのは「1行足した」か「1行外した」のどちらかで、
// 足した行が消えれば **その branch を消さない側**に倒れ、外した行が戻れば **もう無い branch の名前が残る**だけである
// （掃除は実在する branch しか見ないので、何も消さない）。どちらも消してはならないものを消さない。

// branchesFilePerm は branches.json の権限である（`.continuo_state/` の中身は continuo だけが読み書きする）。
const branchesFilePerm os.FileMode = 0o600

// branchRecord は控えた branch 1本である。
type branchRecord struct {
	// Repo は branch が在る clone の作業ディレクトリである（シンボリックリンクを解いたもの。resolveOrClean）。
	Repo string `json:"repo"`
	// Branch は branch の名前である。
	Branch string `json:"branch"`
	// RecordedAt は控えた時刻である（人間が読むため。判定には使わない）。
	RecordedAt time.Time `json:"recorded_at"`
}

// branchesFile は branches.json の中身である。
type branchesFile struct {
	// Branches は控えた branch の一覧である。
	Branches []branchRecord `json:"branches"`
}

// TracksBranches は、この Manager が branches.json を持つか（一覧に在るものだけを消すか）を返す。
func (m *Manager) TracksBranches() bool { return m.branchesPath != "" }

// readBranches は branches.json を読む。**無ければ空の一覧を返す**（まだ1本も作っていない）。
//
// 戻り値: 読んだ一覧と、読めない・解釈できないときのエラー（そのときは消す判断に使ってはならない）。
func (m *Manager) readBranches() (branchesFile, error) {
	raw, err := os.ReadFile(m.branchesPath)
	if errors.Is(err, fs.ErrNotExist) {
		return branchesFile{}, nil
	}
	if err != nil {
		return branchesFile{}, i18n.Errorf(i18n.KeyWorkspaceBranchesReadFailed, m.branchesPath, err)
	}
	var file branchesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return branchesFile{}, i18n.Errorf(i18n.KeyWorkspaceBranchesReadFailed, m.branchesPath, err)
	}
	return file, nil
}

// writeBranches は branches.json を一時ファイルへ書き切ってから差し替える（internal/atomicfile）。
func (m *Manager) writeBranches(file branchesFile) error {
	if file.Branches == nil {
		file.Branches = []branchRecord{}
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return i18n.Errorf(i18n.KeyWorkspaceBranchesWriteFailed, m.branchesPath, err)
	}
	raw = append(raw, '\n')
	if err := atomicfile.Write(m.branchesPath, raw, branchesFilePerm); err != nil {
		return i18n.Errorf(i18n.KeyWorkspaceBranchesWriteFailed, m.branchesPath, err)
	}
	return nil
}

// RecordBranch は、この continuo が作った（または引き継いで checkout した）branch を控えに足す。
//
// **既に在れば何もしない。**控えを持たない Manager では何もしない。
//
// **呼ぶのは worktree を用意したとき（Prepare）である。**引き継いだ branch も同じく足す
// （前の担当の控えからは、前の担当が released を書いたときに外れる。ForgetBranch）。
//
// repoDir: branch が在る clone の作業ディレクトリ。
// branch: branch の名前。
// 戻り値: 控えを読めない・書けないときのエラー。**呼び出し側は着手を止めない**
// （控えに無い branch は消されないだけである）。
func (m *Manager) RecordBranch(repoDir, branch string) error {
	if !m.TracksBranches() || repoDir == "" || branch == "" {
		return nil
	}
	m.branchesMu.Lock()
	defer m.branchesMu.Unlock()
	file, err := m.readBranches()
	if err != nil {
		// **読めない控えを上書きしない。**上書きすると、控えていた他の branch が控えから全部落ち
		// （孤児の掃除にも `continuo abandon` にも消されなくなる）、壊れた原因を人間が調べる手掛かりも消える。
		return err
	}
	repo := resolveOrClean(repoDir)
	for _, rec := range file.Branches {
		if rec.Repo == repo && rec.Branch == branch {
			return nil
		}
	}
	file.Branches = append(file.Branches, branchRecord{Repo: repo, Branch: branch, RecordedAt: m.now().UTC()})
	return m.writeBranches(file)
}

// ForgetBranch は branch を控えから外す。
//
// **呼ぶ場面は3つである。**片付けで branch を消したとき・孤児の掃除で消したとき（このパッケージの中）と、
// 担当が移って released を書いたとき（orchestrator。引き継いだ側の控えに移るので、前の担当が消さないように）。
// 控えに無ければ何もしない。控えを持たない Manager では何もしない。
//
// repoDir: branch が在る clone の作業ディレクトリ。
// branch: branch の名前。
// 戻り値: 控えを読めない・書けないときのエラー。
func (m *Manager) ForgetBranch(repoDir, branch string) error {
	if !m.TracksBranches() || repoDir == "" || branch == "" {
		return nil
	}
	m.branchesMu.Lock()
	defer m.branchesMu.Unlock()
	file, err := m.readBranches()
	if err != nil {
		return err
	}
	repo := resolveOrClean(repoDir)
	kept := make([]branchRecord, 0, len(file.Branches))
	removed := false
	for _, rec := range file.Branches {
		if rec.Repo == repo && rec.Branch == branch {
			removed = true
			continue
		}
		kept = append(kept, rec)
	}
	if !removed {
		return nil
	}
	file.Branches = kept
	return m.writeBranches(file)
}

// IsRecordedBranch は、branch が控えに在るか（この continuo が作った・引き継いだものか）を返す。
//
// **控えを持たない Manager では常に真を返す**（いままでどおり接頭辞だけで決める）。
//
// repoDir: branch が在る clone の作業ディレクトリ。
// branch: branch の名前。
// 戻り値: 控えに在れば真。控えを読めないときのエラー（そのときは消してはならない）。
func (m *Manager) IsRecordedBranch(repoDir, branch string) (bool, error) {
	if !m.TracksBranches() {
		return true, nil
	}
	set, err := m.recordedBranchSet(repoDir)
	if err != nil {
		return false, err
	}
	return set[branch], nil
}

// recordedBranchSet は、その clone について控えた branch の名前の集合を返す。
//
// repoDir: clone の作業ディレクトリ。
// 戻り値: 名前の集合と、控えを読めないときのエラー。
func (m *Manager) recordedBranchSet(repoDir string) (map[string]bool, error) {
	m.branchesMu.Lock()
	defer m.branchesMu.Unlock()
	file, err := m.readBranches()
	if err != nil {
		return nil, err
	}
	repo := resolveOrClean(repoDir)
	set := map[string]bool{}
	for _, rec := range file.Branches {
		if rec.Repo == repo {
			set[rec.Branch] = true
		}
	}
	return set, nil
}

// forgetDeletedBranch は、このパッケージが消した branch を控えから外し、外せなければログに残す。
func (m *Manager) forgetDeletedBranch(repoDir, branch string) {
	if err := m.ForgetBranch(repoDir, branch); err != nil {
		m.logger.Warn("消した branch を控え（branches.json）から外せませんでした（消した branch の名前が控えに残るだけで、害はありません）",
			"repo", repoDir, "branch", branch, "error", err)
	}
}
