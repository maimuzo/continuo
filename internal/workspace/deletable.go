package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/maimuzo/continuo/internal/i18n"
)

// 消す前に「消し切れるか」を確かめる（設計 3-9 の手順2e。issue #359）。
//
// **消し切れない場所があるのに消し始めると、`.git` と身元ファイルだけが消えた worktree が残る。**
// `os.RemoveAll` も `git worktree remove --force` も、消せるものを消してから最初のエラーを返すためである。

// 調べに使う access(2) のモードである（書ける・中へ入れる）。
const accessWriteExec = 0x2 | 0x1

// 持ち主の読みと実行の印である。**両方が付いていれば、書けないだけなので権限を足せる。**
const ownerReadExec fs.FileMode = 0o500

// DirAccess は、1つのディレクトリを自分が扱えるかの答えである。
type DirAccess struct {
	// OwnerUID は持ち主の利用者 ID である。
	OwnerUID uint32
	// Mode は権限のビットである。
	Mode fs.FileMode
	// Writable は、書けて中へ入れるかどうかである（access(2) の答え）。
	Writable bool
	// Sticky は、sticky の印が付いているかどうかである（他人の項目は、書けても消せない）。
	Sticky bool
}

// DirAccessFunc は、ディレクトリを自分が扱えるかを答える関数の型である。
//
// **他人の持ち物は、特権の無いテストでは作れない。**差し替えられるようにしてある。
type DirAccessFunc func(path string) (DirAccess, error)

// dirAccess は本番の DirAccessFunc である。
//
// path: 調べるディレクトリの絶対パス。
// 戻り値の1つ目: 扱えるかの答え。
// 戻り値の2つ目: 調べられなかった場合のエラー。
func dirAccess(path string) (DirAccess, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return DirAccess{}, err
	}
	out := DirAccess{
		Mode:     info.Mode().Perm(),
		Writable: syscall.Access(path, accessWriteExec) == nil,
		Sticky:   info.Mode()&fs.ModeSticky != 0,
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		out.OwnerUID = st.Uid
	}
	return out, nil
}

// Undeletable は、continuo の利用者では中を消せないディレクトリ1件である。
type Undeletable struct {
	// Rel は worktree からの相対パスである（worktree 自身なら "."）。
	Rel string
	// Own は、自分の持ち物かどうかである（権限を直せば消せる）。
	Own bool
	// Root は、持ち主が root かどうかである。
	Root bool
	// Mode は権限のビットである。
	Mode fs.FileMode
	// Unreadable は、中身を読めなかったことを表す（空かもしれない）。
	Unreadable bool
	// Unknown は、持ち主も権限も調べられなかったことを表す。
	Unknown bool
}

// owner は、持ち主を公開してよい粒度の語で返す。
//
// **アカウント名を出さない。**issue は公開のことがある。
func (u Undeletable) owner() string {
	return ownerWord(u.Own, u.Root)
}

// deletableScan は、worktree を消し切れるかを調べた結果である。
type deletableScan struct {
	// undeletable は消し切れないディレクトリである（いちばん上だけ）。
	undeletable []Undeletable
	// fixable は、権限を足せば消せるディレクトリの相対パスである。
	fixable []string
}

// scanDeletable は worktree を辿り、消し切れないディレクトリと権限を足せるディレクトリを返す。
//
// **symlink は追わない。**辿るのは本物のディレクトリだけである。
// **消し切れないディレクトリの中へは下りない**（いちばん上だけを数える）。
//
// ctx: 取り消されたら途中で止める。
// root: worktree の絶対パス。
// 戻り値の1つ目: 調べた結果（途中で止めた場合は、そこまでの結果）。
// 戻り値の2つ目: 途中で止めた場合のエラー。
func (m *Manager) scanDeletable(ctx context.Context, root string) (deletableScan, error) {
	var scan deletableScan
	self := uint32(os.Geteuid())
	var walk func(rel string) error
	walk = func(rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(root, rel)
		access, err := m.dirAccess(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			scan.undeletable = append(scan.undeletable, Undeletable{Rel: rel, Unknown: true})
			return nil
		}
		found := Undeletable{
			Rel: rel, Own: access.OwnerUID == self, Root: access.OwnerUID == 0, Mode: access.Mode,
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			// **読めないものは、中の未コミットを git も見ていない。**自分の持ち物でも、見ないまま消さない。
			found.Unreadable = true
			scan.undeletable = append(scan.undeletable, found)
			return nil
		}
		if len(entries) == 0 {
			// 空なら親から消せる。
			return nil
		}
		if !access.Writable {
			// **書き込みの印が無いものだけを直せるとする。**印が在るのに書けないのは、変更不可の印・
			// 読み取り専用の mount などであり、権限を足しても消せない。
			if !found.Own || access.Mode&ownerReadExec != ownerReadExec || access.Mode&0o200 != 0 {
				scan.undeletable = append(scan.undeletable, found)
				return nil
			}
			scan.fixable = append(scan.fixable, rel)
		}
		if access.Sticky && !found.Own && self != 0 && m.hasForeignEntry(path, entries, self) {
			// sticky のディレクトリでは、他人の項目は書ける権限があっても消せない。
			scan.undeletable = append(scan.undeletable, found)
			return nil
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if err := walk(filepath.Join(rel, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	err := walk(".")
	return scan, err
}

// hasForeignEntry は、ディレクトリの中に自分の持ち物でない項目があるかを返す。
func (m *Manager) hasForeignEntry(dir string, entries []os.DirEntry, self uint32) bool {
	for _, entry := range entries {
		access, err := m.dirAccess(filepath.Join(dir, entry.Name()))
		if err == nil && access.OwnerUID != self {
			return true
		}
	}
	return false
}

// dropEmptyUnreadable は、残りが読めないディレクトリ1つだけのとき、空なら取り除く。
//
// **空なら、読めなくても rmdir で消せる。**中身があれば rmdir は失敗するので、成果は失われない。
// **ほかに1つでも消し切れないものがあるときは、触らない。**見送るのに一部だけ消した、を起こさないためである。
//
// root: worktree の絶対パス。
// scan: 調べた結果（取り除けたものを外す）。
func (m *Manager) dropEmptyUnreadable(root string, scan *deletableScan) {
	if len(scan.undeletable) != 1 {
		return
	}
	u := scan.undeletable[0]
	if !u.Unreadable || u.Rel == "." || syscall.Rmdir(filepath.Join(root, u.Rel)) != nil {
		return
	}
	scan.undeletable = nil
}

// FindUndeletable は、消し切れないディレクトリを返す（知らせる側が理由と手順を組むのに使う）。
//
// ctx: 期限が切れたら途中で止める。
// worktreePath: worktree の絶対パス。
// 戻り値の1つ目: 消し切れないディレクトリ。
// 戻り値の2つ目: 調べ切れなかった場合のエラー。
func (m *Manager) FindUndeletable(ctx context.Context, worktreePath string) ([]Undeletable, error) {
	scan, err := m.scanDeletable(ctx, worktreePath)
	return scan.undeletable, err
}

// addOwnerWrite は、権限を足せるディレクトリに持ち主の書き込みを足す（削除の直前）。
//
// **worktree の外の権限は変えない。**worktree を根として開いた os.Root の中で開き、開いた fd に対して
// 権限を変える。**調べたあとに symlink へ差し替わっていたら、何もしない。**
// **失敗しても止めない。**削除が落ちれば、そこで知らせる。
//
// root: worktree の絶対パス。
// rels: 権限を足すディレクトリの相対パス。
func (m *Manager) addOwnerWrite(root string, rels []string) {
	if len(rels) == 0 {
		return
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		m.logger.Warn("権限を足すために worktree を開けません", "worktree", root, "error", err)
		return
	}
	defer func() { _ = dir.Close() }()
	for _, rel := range rels {
		if err := addOwnerWriteAt(dir, rel); err != nil {
			m.logger.Warn("ディレクトリに書き込みの権限を足せません",
				"worktree", root, "dir", rel, "error", err)
		}
	}
}

// addOwnerWriteAt は、根の中の1つのディレクトリに持ち主の書き込みを足す。
func addOwnerWriteAt(dir *os.Root, rel string) error {
	f, err := dir.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	here, err := dir.Lstat(rel)
	if err != nil {
		return err
	}
	if !os.SameFile(here, info) {
		return errors.New("symlink: " + rel)
	}
	return f.Chmod(info.Mode().Perm() | 0o200)
}

// ErrRemoveFailed は、消し始めてから worktree を消し切れなかったことを表す。
//
// **このとき `.git` や身元ファイルが既に消えていることがある。**
var ErrRemoveFailed = i18n.Sentinel(i18n.KeyWorkspaceErrRemoveFailed)

// removeTree は worktree の実体を消す。**落ちたらその場で1回だけやり直す**
// （消している最中に別のプロセスが書いた、のような1回きりの失敗を人間へ回さない）。
//
// path: 消す worktree の絶対パス。
// 戻り値: 2回とも落ちた場合のエラー。
func (m *Manager) removeTree(path string) error {
	err := m.removeAll(path)
	if err == nil {
		return nil
	}
	m.logger.Warn("worktree を消せなかったので、もう一度だけ試します", "worktree", path, "error", err)
	return m.removeAll(path)
}

// restoreIdentity は、途中で落ちた削除で消えた身元ファイルを書き戻す。
//
// **消えたままだと、巡回がこの worktree を見つけられない。**書き戻せなくても止めない。
//
// worktreePath: worktree の絶対パス。
// identity: 消す前に読んだ身元ファイル。
func (m *Manager) restoreIdentity(worktreePath string, identity *Identity) {
	// **読んで書き戻すほかの経路と重ねない。**
	unlock := m.identityMu.lock(identityLockKey(worktreePath))
	defer unlock()
	path := m.IdentityPath(worktreePath)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if _, err := os.Lstat(worktreePath); err != nil {
		return
	}
	if err := m.writeIdentityFile(worktreePath, *identity); err != nil {
		m.logger.Warn("途中で落ちた片付けの身元ファイルを書き戻せません",
			"worktree", worktreePath, "error", err)
	}
}

// 概要に出す項目の上限と、大きさを測る時間の上限である。
const (
	// reasonLimit は、消し切れないディレクトリを理由に並べる件数の上限である。
	reasonLimit      = 10
	overviewLimit    = 20
	overviewSizeTime = 2 * time.Second
)

// Overview は残っているものの概要を、1項目1行で返す（設計 3-9 の手順2c）。
//
// **名前を出すのは、消し切れないディレクトリと、未コミットで見送ったときの `git status` の項目だけである。**
// ほかの理由では、最上位の件数だけを出す（push していない名前を公開しないため）。
// **概要のために git を走らせない。**見送りの判定が取った行を使う。
//
// ctx: 大きさを測る時間の上限に使う。
// worktreePath: worktree の絶対パス。
// undeletable: 消し切れないディレクトリ。
// dirty: 未コミットの項目の相対パス（ほかの理由なら空）。
// dirtyMore: dirty が途中で切れているかどうか。
// 戻り値: 概要の行。
func (m *Manager) Overview(
	ctx context.Context, worktreePath string, undeletable []Undeletable, dirty []string, dirtyMore bool,
) []string {
	ctx, cancel := context.WithTimeout(ctx, overviewSizeTime)
	defer cancel()
	var rels []string
	for _, u := range undeletable {
		rels = append(rels, u.Rel)
	}
	rels = append(rels, dirty...)
	if len(rels) == 0 {
		files, dirs := countTopLevel(worktreePath)
		return []string{overviewCounts(files, dirs)}
	}
	more := dirtyMore
	if len(rels) > overviewLimit {
		rels, more = rels[:overviewLimit], true
	}
	var lines []string
	for _, rel := range rels {
		lines = append(lines, m.overviewLine(ctx, worktreePath, rel))
	}
	if more {
		lines = append(lines, overviewMore())
	}
	return lines
}

// overviewLine は概要の1行を作る。
func (m *Manager) overviewLine(ctx context.Context, root, rel string) string {
	path := filepath.Join(root, rel)
	info, err := os.Lstat(path)
	if err != nil {
		return overviewUnknown(SafeText(rel, safeNameLimit))
	}
	owner := ""
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		owner = ownerWord(st.Uid == uint32(os.Geteuid()), st.Uid == 0)
	}
	size := info.Size()
	known := true
	if info.IsDir() {
		size, known = dirSize(ctx, path)
	}
	return overviewEntry(SafeText(rel, safeNameLimit), info.IsDir(), owner, size, known,
		info.ModTime().Format("2006-01-02"))
}

// dirSize はディレクトリの中のファイルの大きさの合計を返す。**読めない場所があれば「不明」とする。**
func dirSize(ctx context.Context, root string) (int64, bool) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err == nil
}

// countTopLevel は worktree の最上位のファイルとディレクトリの数を返す。
func countTopLevel(root string) (files, dirs int) {
	f, err := os.Open(root)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	for {
		entries, err := f.ReadDir(256)
		for _, e := range entries {
			if e.IsDir() {
				dirs++
			} else {
				files++
			}
		}
		if err != nil {
			// 読み終わりでも、途中で読めなくなったときでも、数えた分を返す。
			return files, dirs
		}
	}
}

// humanSize は大きさを人間が読む形にする。
func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
