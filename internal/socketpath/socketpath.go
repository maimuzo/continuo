// Package socketpath は、Claude Code の hook を受け取る Unix domain socket の
// 置き場所を決める（docs/plans/continuo_design.md 3-23）。
//
// 設定例にあった `/run/continuo/hooks.sock` は macOS では起動できない（`/run` が
// 存在せず、ルートが読み取り専用なので作ることもできない）。そこでここでは
// 実測にもとづく探索順で置き場所を決め、Unix domain socket のパス長の上限も検査する。
//
// **socket は `<置き場所>/<ULID>/` の下に置く**（issue #369）。ULID は continuo 1つごとに
// `.continuo_state/state.json` に決まる識別子で、`internal/instance` が持つ。同じ機械で
// continuo を2つ動かしても、socket が重ならない。
package socketpath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/maimuzo/continuo/internal/i18n"
)

// MaxPathLen は continuo が許容する Unix domain socket のパス長の上限（バイト数）である。
//
// macOS は絶対パス103バイトまでで、104バイト以上は bind: invalid argument で失敗する
// （1バイトずつ伸ばして境界を特定した実測値。sockaddr_un の sun_path[104] に対応する）。
// Linux は107バイトまで通る。両対応のため、小さい方である103バイトを上限として採用する（3-23）。
const MaxPathLen = 103

// HookSocketFileName は hook を受ける socket のファイル名である。
const HookSocketFileName = "hooks.sock"

// StatuslineSocketFileName は使用率を受ける socket のファイル名である（issue #284）。
//
// **hook の socket とは別にする。**hook の socket に判別子を足して同じ socket で受けると、
// 判別子を知らない古い本体が使用率の行を hook として受け取る。hook の socket の決め方は変えない。
const StatuslineSocketFileName = "sl.sock"

// RuntimeDir は hook を受ける socket を置くディレクトリを、設計 3-23 の探索順で決める。
//
// 探索順（上から順に、最初に見つかったものを使う）:
//  1. envRuntimeDir（環境変数 CONTINUO_RUNTIME_DIR。運用者の逃げ道）
//  2. 環境変数 XDG_RUNTIME_DIR/continuo（Linux の本番。コンテナ内では設定されないことが
//     あるので必須にはしない。**設定されていても、そのディレクトリが実在しなければ使わない** —
//     `/run/user/<uid>` を作るのは systemd であり、アプリが作ってよい場所ではない）
//  3. macOS なら $TMPDIR/continuo（既にユーザー専用で drwx------）
//  4. どれも無ければ /tmp/continuo-<uid>（TmpFallbackDir。issue #369 で ~/.continuo/run から替えた。
//     `~/.continuo` を使わないため。作るときと既にあるときの検査は Prepare が行う）
//
// envRuntimeDir: 環境変数 CONTINUO_RUNTIME_DIR の値をそのまま渡す。空文字なら未指定として扱う。
// 戻り値: 決定したディレクトリの絶対パス。ここではまだディレクトリを作らない
// （作成は EnsureDir が担当する）。次のいずれかの場合にエラーを返す。
//   - 環境変数から得た値が絶対パスでない（起動したディレクトリによって socket の場所が
//     変わってしまい、身元ファイルに書いたパスとの一致検査が成立しないため）
func RuntimeDir(envRuntimeDir string) (string, error) {
	if envRuntimeDir != "" {
		if err := checkAbs(envRuntimeDir, i18n.T(i18n.KeySocketpathSourceEnvRuntimeDir)); err != nil {
			return "", err
		}
		return envRuntimeDir, nil
	}

	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		if err := checkAbs(xdg, i18n.T(i18n.KeySocketpathSourceEnvXDGRuntimeDir)); err != nil {
			return "", err
		}
		// **そのディレクトリが実在するときだけ使う。**
		//
		// `/run/user/<uid>` を作るのは systemd であって、アプリではない。
		// **systemd が動いていない環境（WSL など）では、環境変数だけが設定されていて
		// ディレクトリが無い。**そこへ `MkdirAll` すると `permission denied` で落ちる。
		// 実際、`continuo doctor` が8項目すべて通るのに起動だけが落ちた（issue #9）。
		//
		//	mkdir /run/user/1000: permission denied
		//
		// **無ければ次の候補へ落とす。**
		if fi, err := os.Stat(xdg); err == nil && fi.IsDir() {
			return filepath.Join(xdg, "continuo"), nil
		}
	}

	if runtime.GOOS == "darwin" {
		if tmp := os.Getenv("TMPDIR"); tmp != "" {
			if err := checkAbs(tmp, i18n.T(i18n.KeySocketpathSourceEnvTMPDir)); err != nil {
				return "", err
			}
			// **XDG と同じく、実在するときだけ使う。**
			// **これが macOS の本番経路である。**手で `TMPDIR` を export している、
			// per-user の一時ディレクトリが掃除された、launchd から起動した、といった場合に
			// 実在しないことがある。**実在を見ないと、起動してから初めて落ちる。**
			if fi, err := os.Stat(tmp); err == nil && fi.IsDir() {
				return filepath.Join(tmp, "continuo"), nil
			}
		}
	}

	return TmpFallbackDir(), nil
}

// TmpFallbackDir は、探索順の最後の候補 `/tmp/continuo-<uid>` を返す（issue #369）。
//
// **`/tmp` は誰でも書ける場所である。**別の利用者が先に同じ名前のディレクトリや symlink を
// 置いておけば、socket をそこへ作らせられる。だから Prepare は、ここを使うときだけ、
// 既にあるものが symlink でないディレクトリで、持ち主が自分で、権限が 0700 ちょうどかを確かめ、
// 違えば起動を止める（ensureTmpBase）。
//
// 戻り値: `/tmp/continuo-<uid>` の絶対パス。
func TmpFallbackDir() string {
	return filepath.Join("/tmp", fmt.Sprintf("continuo-%d", os.Getuid()))
}

// Prepare は、continuo 1つぶんの socket の置き場所 `<置き場所>/<ULID>/` を実際に使える状態にして、
// そのディレクトリと hook を受ける socket のパスを返す（issue #369）。
//
// **「決める」「用意する」「長さを確かめる」を1つの入口にまとめたものである。**
//
// 分かれていたときは、`RuntimeDir` が返した値を `EnsureDir` へ食わせるテストが
// リポジトリに1本も無かった。**その継ぎ目を、実在しない `XDG_RUNTIME_DIR` が通り抜けて
// 利用者に届いた**（issue #9。`continuo doctor` は8項目すべて通るのに起動だけが
// `mkdir /run/user/1000: permission denied` で落ちた）。
//
// **本番もテストも、この1つの入口を通す。**そうすれば、決めた値が外の世界で
// 通用するかを、必ず誰かが確かめることになる。
//
// envRuntimeDir: 環境変数 CONTINUO_RUNTIME_DIR の値。空文字なら未指定として扱う。
// ulid: その continuo の ULID（`internal/instance` が決めたもの）。空や `/` を含む値は誤り。
// 戻り値の1つ目: `<置き場所>/<ULID>` の絶対パス（**作られている**。0700）。
// 戻り値の2つ目: その下の hook を受ける socket の絶対パス（socket そのものはまだ作らない）。
// 戻り値の3つ目: 置き場所を決められない・用意できない・パスが長すぎるときのエラー。
func Prepare(envRuntimeDir, ulid string) (string, string, error) {
	if ulid == "" || strings.ContainsAny(ulid, "/\x00") || ulid == "." || ulid == ".." {
		return "", "", i18n.Errorf(i18n.KeySocketpathPrepareInvalidULID, ulid)
	}
	base, err := RuntimeDir(envRuntimeDir)
	if err != nil {
		return "", "", err
	}
	dir := filepath.Join(base, ulid)
	// **長さは作る前に確かめる。**長すぎると分かっているディレクトリを作り残さない。
	sock, err := Resolve(dir)
	if err != nil {
		// **直し方は CONTINUO_RUNTIME_DIR しかない**（ULID の段は縮められない）ので、それを案内する。
		return "", "", i18n.Errorf(i18n.KeySocketpathPrepareTooLong, err)
	}
	// **置き場所そのものも確かめる**（issue #369 実装レビュー3周目）。前の版は socket をこの置き場所の直下に置き、
	// EnsureDir で symlink でないか・group / other に開いていないかを確かめていた。`<ULID>/` の段を足したあとも
	// 同じ強さを保つ。確かめないと、誰でも書ける置き場所（例: 0777 の CONTINUO_RUNTIME_DIR）で、
	// 別の利用者が `<ULID>/` を先に作って hooks.sock を listen できる。
	if base == TmpFallbackDir() {
		if err := ensureTmpBase(base); err != nil {
			return "", "", err
		}
	} else if err := EnsureDir(base); err != nil {
		return "", "", err
	}
	if err := EnsureDir(dir); err != nil {
		return "", "", err
	}
	return dir, sock, nil
}

// ensureTmpBase は `/tmp/continuo-<uid>` を用意する（issue #369）。
//
// **無ければ 0700 で作る。**既にあれば、`os.Lstat` で（symlink を辿らずに）次の3つを確かめ、
// 1つでも違えば起動を止める。**権限も持ち主も書き換えない**（自分が作っていないものに手を触れない）。
//
//   - symlink でないディレクトリである（symlink なら、辿った先へ socket が落ちる）
//   - 持ち主が自分である（別の利用者が先に作った置き場所へ socket を作らない）
//   - 権限が 0700 ちょうどである
//
// dir: `TmpFallbackDir()` の値。
// 戻り値: 作れない・確かめが通らないときのエラー。
func ensureTmpBase(dir string) error {
	switch err := os.Mkdir(dir, 0o700); {
	case err == nil:
		if err := os.Chmod(dir, 0o700); err != nil {
			return i18n.Errorf(i18n.KeySocketpathEnsureDirChmodFailed, dir, err)
		}
		return nil
	case errors.Is(err, fs.ErrExist):
	default:
		return i18n.Errorf(i18n.KeySocketpathEnsureDirMkdirFailed, dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirLstatFailed, dir, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirSymlink, dir)
	}
	if !info.IsDir() {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirNotADirectory, dir)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return i18n.Errorf(i18n.KeySocketpathTmpBaseNotOwned, dir, st.Uid, os.Getuid())
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		return i18n.Errorf(i18n.KeySocketpathTmpBasePermNot0700, dir, perm)
	}
	return nil
}

// checkAbs は socket の置き場所として渡されたパスが絶対パスかどうかを検査する。
//
// path: 検査対象のパス。
// source: エラーメッセージに出す、その値の出どころの説明。
// **呼ぶ側は i18n.T(i18n.KeySocketpathSource*) で引いた文言を渡すこと。**
// 文字列リテラルを直接渡すと、その一文だけが訳されないまま残る。
// 戻り値: 絶対パスでない場合にエラーを返す。
func checkAbs(path, source string) error {
	if !filepath.IsAbs(path) {
		return i18n.Errorf(i18n.KeySocketpathCheckAbsNotAbsolute, source, path)
	}
	return nil
}

// checkPathLen は socket のパス長が MaxPathLen 以内かどうかを検査する。
// path: 検査対象の絶対パス。
// 戻り値: MaxPathLen を超えている場合にエラーを返す。
func checkPathLen(path string) error {
	if len(path) > MaxPathLen {
		return i18n.Errorf(i18n.KeySocketpathCheckPathLenTooLong, len(path), MaxPathLen, path)
	}
	return nil
}

// Resolve は dir の下に置く hook socket の絶対パスを組み立て、パス長を検査する。
// dir: `<置き場所>/<ULID>`（Prepare が返したもの、またはそれに準じるディレクトリ）。
// 戻り値: <dir>/hooks.sock の絶対パス。MaxPathLen バイトを超える場合はエラーを返す。
func Resolve(dir string) (string, error) {
	p := filepath.Join(dir, HookSocketFileName)
	if err := checkPathLen(p); err != nil {
		return "", err
	}
	return p, nil
}

// ResolveStatusline は dir の下に置く使用率の socket（sl.sock）の絶対パスを組み立て、
// パス長を検査する（issue #284）。
//
// dir: hook の socket を置いているディレクトリ（`<置き場所>/<ULID>`。Prepare が返したもの）。
// 戻り値: <dir>/sl.sock の絶対パス。MaxPathLen バイトを超える場合はエラーを返す。
func ResolveStatusline(dir string) (string, error) {
	p := filepath.Join(dir, StatuslineSocketFileName)
	if err := checkPathLen(p); err != nil {
		return "", err
	}
	return p, nil
}

// EnsureDir は socket を置くディレクトリを用意する。
//
// **権限を書き換えるのは continuo 自身が作ったディレクトリだけである。**
// 既にあるディレクトリは検査するだけで、権限に手を触れない。
// `CONTINUO_RUNTIME_DIR` に利用者が既に持っているディレクトリを向けたとき、
// 無条件に 0700 へ落とすと、その権限を黙って壊してしまうためである。
//
// 自分で作った場合は umask で削られた分を打ち消すために 0700 へ設定し直す
// （設計 3-23。「Go が作る socket の権限は umask 次第で、既定の環境では 0755
// （誰でも接続できる）になる」ことが実測されているため、ディレクトリの権限を
// 主たる防御にする）。
//
// dir: 用意するディレクトリの絶対パス。
// 戻り値: 次のいずれかの場合にエラーを返す。
//   - 作成に失敗した
//   - 自分で作ったディレクトリの権限を 0700 に設定できなかった
//   - 既にあるものが symlink である（辿った先へ socket と flock が落ちるため）
//   - 既にあるものがディレクトリでない
//   - 既にあるディレクトリの権限が group / other に開いている（continuo は
//     自分が作っていないディレクトリの権限を書き換えないので、人間に直してもらう）
func EnsureDir(dir string) error {
	if parent := filepath.Dir(dir); parent != dir {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return i18n.Errorf(i18n.KeySocketpathEnsureDirParentMkdirFailed, parent, err)
		}
	}

	switch err := os.Mkdir(dir, 0o700); {
	case err == nil:
		// 自分で作った。umask で削られた分を打ち消して 0700 に固定する。
		if err := os.Chmod(dir, 0o700); err != nil {
			return i18n.Errorf(i18n.KeySocketpathEnsureDirChmodFailed, dir, err)
		}
		return nil
	case errors.Is(err, fs.ErrExist):
		return checkExistingDir(dir)
	default:
		return i18n.Errorf(i18n.KeySocketpathEnsureDirMkdirFailed, dir, err)
	}
}

// checkExistingDir は既にあるディレクトリが socket の置き場所として使えるかを検査する。
// **検査するだけで、権限を書き換えない。**
//
// dir: 検査対象の絶対パス。
// 戻り値: symlink である・ディレクトリでない・権限が group / other に開いている場合のエラー。
func checkExistingDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirLstatFailed, dir, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirSymlink, dir)
	}
	if !info.IsDir() {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirNotADirectory, dir)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return i18n.Errorf(i18n.KeySocketpathCheckExistingDirPermTooOpen, dir, perm)
	}
	return nil
}
