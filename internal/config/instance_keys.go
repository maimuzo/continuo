package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/maimuzo/continuo/internal/i18n"
)

// キーの名前（issue #369）。誤りの文面に出す。
const (
	keyContinuoLocalName = "continuo_local_name"
	keyClaudeConfigDir   = "claude.config_dir"
)

// EnvClaudeConfigDir は Claude Code の設定ディレクトリを決める環境変数の名前である（issue #369）。
//
// **continuo は `claude.config_dir` を書いたときだけ、これを pane のシェルへ渡す。**
// `claude.env` に書いても、Claude Code が設定を読んだあとにしか効かないのでアカウントは切り替わらない。
const EnvClaudeConfigDir = "CLAUDE_CONFIG_DIR"

// MaxLocalNameLen は `continuo_local_name` に書ける文字数の上限である。
const MaxLocalNameLen = 32

// RemovedKeys は、前の版にあって消したキーである（issue #369）。
//
// **未知のキーの誤りより先に、名前を挙げて止める。**「未知のキー」とだけ言われても、
// 前の版の WORKFLOW.md を使い続けている利用者は、何が起きたのか分からない。
// 並びは front matter の上から下の順である（誤りを出す順を毎回同じにする）。
var RemovedKeys = []string{
	"tracker.provider.handoff.recheck_interval_ms",
	"tracker.provider.handoff.on_assignee_gate",
	"claude.hook_bridge",
}

// checkRemovedKeys は、消したキーが front matter に残っていないかを見る（issue #369）。
//
// **残っていれば、そのキーの名前を挙げて止める。**`claude.hook_bridge` は親ごと消したので、
// その下に何を書いていても（`listen: null` だけでも）止める。
//
// frontMatter: front matter の YAML 本体。
// 戻り値: 残っていたときのエラー。YAML として読めないときは nil（続く厳密な読み込みが行番号つきで出す）。
func checkRemovedKeys(frontMatter string) error {
	var tree map[string]any
	if err := yaml.Unmarshal([]byte(frontMatter), &tree); err != nil || tree == nil {
		return nil
	}
	for _, key := range RemovedKeys {
		if hasKeyPath(tree, strings.Split(key, ".")) {
			return i18n.Errorf(i18n.KeyConfigRemovedKey, key)
		}
	}
	return nil
}

// hasKeyPath は入れ子の map にドット区切りの道筋のキーが在るかを返す（値が null でも在るとみなす）。
func hasKeyPath(tree map[string]any, path []string) bool {
	cur := tree
	for i, k := range path {
		v, ok := cur[k]
		if !ok {
			return false
		}
		if i == len(path)-1 {
			return true
		}
		next, ok := v.(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	return false
}

// validateInstanceKeys は issue #369 で足したキーと、それに絡む組み合わせを検査する（展開の前に見てよいもの）。
//
//   - `continuo_local_name` は `[a-z0-9][a-z0-9-]*` で、MaxLocalNameLen 文字まで
//     （担当continuo の欄の選択肢の名前 `<呼び名>_<ULID>` に入る）
//   - `claude.env` に `CLAUDE_CONFIG_DIR` を書いていたら誤り（`claude.config_dir` へ移すよう案内する。
//     `GH_HOST` の検査と同じ形）
//   - `claude.config_dir` と `rate_limit.source: oauth_usage_api` の組は誤り（`statusline` か `none` を案内する）
//
// cfg: 検査する設定。
// 戻り値: 最初に見つかった誤り。
func validateInstanceKeys(cfg *Config) error {
	if name := cfg.ContinuoLocalName; name != "" {
		if len(name) > MaxLocalNameLen || !validLocalNameShape(name) {
			return invalidValueError(keyContinuoLocalName, name,
				i18n.T(i18n.KeyConfigValidateLocalName, MaxLocalNameLen))
		}
	}
	if _, ok := cfg.Claude.Env[EnvClaudeConfigDir]; ok {
		return i18n.Errorf(i18n.KeyConfigClaudeEnvConfigDir, EnvClaudeConfigDir, keyClaudeConfigDir)
	}
	if cfg.Claude.ConfigDir != "" && cfg.RateLimit.Source == RateLimitSourceOAuthUsageAPI {
		return i18n.Errorf(i18n.KeyConfigClaudeConfigDirOAuth, keyClaudeConfigDir, RateLimitSourceOAuthUsageAPI)
	}
	return nil
}

// validLocalNameShape は name が `[a-z0-9]` で始まり、以降が `[a-z0-9-]` だけかを見る。
func validLocalNameShape(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '-' && i > 0:
		default:
			return false
		}
	}
	return true
}

// validateClaudeConfigDir は展開したあとの `claude.config_dir` を検査する（issue #369）。
//
// **書いていなければ何もしない**（continuo は何も渡さず、いままでと同じに動く）。
// 書いていれば、絶対パスで、在るディレクトリで、`'`・改行・NUL を含まないこと。
// `'` を通さないのは、pane のシェルへ `export CLAUDE_CONFIG_DIR='<パス>'` と単引用符で囲んで送るためである。
//
// cfg: 展開を通したあとの設定。
// 戻り値: 誤り。
func validateClaudeConfigDir(cfg *Config) error {
	dir := cfg.Claude.ConfigDir
	if dir == "" {
		return nil
	}
	if strings.ContainsAny(dir, "'\n\r\x00") {
		return invalidValueError(keyClaudeConfigDir, dir, i18n.T(i18n.KeyConfigValidateConfigDirChars))
	}
	if !filepath.IsAbs(dir) {
		return invalidValueError(keyClaudeConfigDir, dir, i18n.T(i18n.KeyConfigValidateConfigDirNotAbs))
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return invalidValueError(keyClaudeConfigDir, dir, i18n.T(i18n.KeyConfigValidateConfigDirMissing))
	}
	return nil
}
