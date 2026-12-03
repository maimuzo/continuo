// Package claudedir は、この continuo が使う Claude Code の設定ディレクトリと、
// その中で continuo が読む場所を1か所で決める（issue #369）。
//
// **`claude.config_dir` を書いた continuo だけが、既定と違う場所を読む。**
// 書かない利用者では、どの場所もいままでと1つも変わらない（人間の了承の前提。
// https://github.com/maimuzo/continuo/issues/369#issuecomment-7348610515 ）。
//
//	何                         | claude.config_dir を書いたとき    | 書かないとき（いまどおり）
//	設定ディレクトリ           | <config_dir>                      | ~/.claude
//	会話の記録の根             | <config_dir>/projects             | ~/.claude/projects
//	.claude.json（信頼の記録） | <config_dir>/.claude.json         | ~/.claude.json（ホームの直下）
//
// **continuo のプロセスの環境変数 `CLAUDE_CONFIG_DIR` は見ない。**continuo が Claude Code へ渡すのは
// `claude.config_dir` の値だけなので、読む場所もそれに合わせる。プロセスの環境変数で場所を変えると、
// 書かない利用者の根が、continuo を起動したシェルの環境次第で動く。
//
// **ステータスラインの転送先（internal/orchestrator/statuslineforward.go）はこの関数を使わない。**
// あちらはいまプロセスの `CLAUDE_CONFIG_DIR` を読んでおり、ここへ寄せると書かない利用者の転送先が変わる。
//
// **`session-env` の検査（internal/fsprobe）もこの関数を使わない。**`CLAUDE_CONFIG_DIR` を変えたときに
// `session-env` が設定ディレクトリの下へ移るかを、Claude Code を対話で起動せずには測れなかった
// （2026-12-03。Claude Code 2.1.334 の `CLAUDE_CONFIG_DIR=<一時> claude --version` は何も作らなかった）。
// 測れていないので `~/.claude/session-env` のまま触らない。
package claudedir

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/maimuzo/continuo/internal/i18n"
)

// DefaultDirName はホームの下の既定の設定ディレクトリの名前である。
const DefaultDirName = ".claude"

// ConfigFileName は Claude Code が信頼済みフォルダとログインの記録を置くファイルの名前である。
//
// **既定ではホームの直下に置かれ、`CLAUDE_CONFIG_DIR` を渡すとその中に置かれる**（2026-12-02 に測った）。
const ConfigFileName = ".claude.json"

// ProjectsDirName は会話の記録（transcript）を置く、設定ディレクトリの下のディレクトリの名前である（設計 3-15）。
const ProjectsDirName = "projects"

// resolveHome は呼び出し側が渡したホームか、os.UserHomeDir の結果を返す。
func resolveHome(home string) (string, error) {
	if home != "" {
		return home, nil
	}
	return os.UserHomeDir()
}

// Dir は設定ディレクトリを返す。
//
// configured: `claude.config_dir` の値（`~` を展開したあとの絶対パス）。空なら書いていない。
// home: ホームディレクトリ。空なら os.UserHomeDir() の結果を使う（configured が空のときだけ引く）。
// 戻り値: configured が空でなければそのまま、空なら `<home>/.claude`。ホームを引けなければ誤り。
func Dir(configured, home string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	h, err := resolveHome(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(h, DefaultDirName), nil
}

// ConfigFile は `.claude.json` の絶対パスを返す。
//
// **書かないときはホームの直下である**（設定ディレクトリの中ではない。Claude Code の既定の置き場所）。
//
// configured: `claude.config_dir` の値。空なら書いていない。
// home: ホームディレクトリ。空なら os.UserHomeDir() の結果を使う（configured が空のときだけ引く）。
// 戻り値: `<configured>/.claude.json` か `<home>/.claude.json`。ホームを引けなければ誤り。
func ConfigFile(configured, home string) (string, error) {
	if configured != "" {
		return filepath.Join(configured, ConfigFileName), nil
	}
	h, err := resolveHome(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ConfigFileName), nil
}

// TranscriptRoot は会話の記録の根（`<設定ディレクトリ>/projects`）を返す。
//
// **`claude.config_dir` を書いたとき、Claude Code が会話の記録を `<config_dir>/projects` に書くことは、
// まだ測っていない**（issue #369。2つ目の Claude アカウントでの実機の確認で確かめる）。
// 外れていれば、hook が渡す会話の記録のパスがこの根の下に無いので、hookinput の WARN
// （根の外の会話の記録を捨てた）が出る。
//
// configured: `claude.config_dir` の値。空なら書いていない。
// home: ホームディレクトリ。空なら os.UserHomeDir() の結果を使う（configured が空のときだけ引く）。
// 戻り値: 根の絶対パス。ホームを引けなければ誤り。
func TranscriptRoot(configured, home string) (string, error) {
	dir, err := Dir(configured, home)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ProjectsDirName), nil
}

// CheckLoggedIn は、`claude.config_dir` を書いたときに、その設定ディレクトリに `.claude.json` が在るかを確かめる。
//
// **在らなければ、その設定ディレクトリの Claude アカウントにまだログインしていない。**
// ログインするまで `.claude.json` が無く、信頼の検査と statusline取得の clone 選びが1件も通らない。
// 誤りの文面に、使う前の4つの手順（ログイン → 設定 → `continuo trust` → 起動）を載せる（計画 15版の「ログイン」）。
//
// **書いていなければ何も確かめない**（いまの利用者の起動を変えない）。
//
// configured: `claude.config_dir` の値。空なら書いていない。
// 戻り値: 在れば nil。無い・読めないときは手順を載せた誤り。
func CheckLoggedIn(configured string) error {
	if configured == "" {
		return nil
	}
	path := filepath.Join(configured, ConfigFileName)
	_, err := os.Stat(path)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return i18n.Errorf(i18n.KeyClaudedirNotLoggedIn, path, LoginSteps(configured))
	}
	return i18n.Errorf(i18n.KeyClaudedirConfigFileUnreadable, path, err)
}

// LoginSteps は `claude.config_dir` を使う前の4つの手順を、人間へ見せる文で返す（計画 15版の「ログイン」）。
//
// configured: `claude.config_dir` の値。
// 戻り値: 4つの手順を並べた文。
func LoginSteps(configured string) string {
	return i18n.T(i18n.KeyClaudedirLoginSteps, configured)
}
