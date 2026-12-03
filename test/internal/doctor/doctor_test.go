// **1周の中では「どの見出し語か」を区別しない**ので、
// 「その見出し語の前提が揃っていない」という同じ形に複数のテストが対応づく。
// 対応づけるのは、分岐の形が違うものと、結末が違うものだけである。
package doctor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/doctor"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
)

// wantLabels は出力に出る見出し語のキーである（設計 3-32。**この語と順序で固定する**）。
//
// **画面に出る語そのものではなくキーで比べる**（設計 3-35）。語は言語で変わる。
var wantLabels = []i18n.Key{
	doctor.LabelConfig,
	doctor.LabelCleanupStates,
	doctor.LabelMissingKeys,
	doctor.LabelPromptVariables,
	doctor.LabelClaude,
	doctor.LabelAgentTeams,
	doctor.LabelRuntimeDir,
	doctor.LabelClaudeHome,
	doctor.LabelWorkspaceRoot,
	doctor.LabelHerdr,
	doctor.LabelGHAuth,
	doctor.LabelBoard,
	doctor.LabelStatusNames,
	doctor.LabelRewriteKeys,
	doctor.LabelAutomations,
	doctor.LabelClone,
	doctor.LabelTrust,
	doctor.LabelCredentials,
}

// TestDoctor_read_projectだけでは合格しない は、scope の読み方を確かめる。
//
// 目的: `project` が単独の scope として並んでいることを合格の条件にすること。
// 与える情報: `Token scopes:` に `read:project` はあるが `project` が無い出力。
// 成功条件: `gh の認証` が `✗` になること。
func TestDoctor_read_projectだけでは合格しない(t *testing.T) {
	fx := newFixture(t)
	writeFakeGH(t, fx.BinDir, `github.com
  ✓ Logged in to github.com account tester (keyring)
  - Active account: true
  - Token scopes: 'gist', 'read:project', 'repo'
`, 0)

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelGHAuth, doctor.SymbolMissing)
}

// TestDoctor_有効なアカウントのブロックだけを読む は、複数アカウントの取り違えを防ぐ。
//
// 目的: `Active account: true` の行を持つブロックの `Token scopes:` だけを読むこと。
// 与える情報: 2つのアカウントがあり、**有効でないほうにだけ** `project` がある出力。
// 成功条件: `gh の認証` が `✗` になること（有効なほうの scope を読んでいる）。
func TestDoctor_有効なアカウントのブロックだけを読む(t *testing.T) {
	fx := newFixture(t)
	writeFakeGH(t, fx.BinDir, `github.com
  ✓ Logged in to github.com account other (keyring)
  - Active account: false
  - Token scopes: 'gist', 'project', 'repo'

  ✓ Logged in to github.com account tester (keyring)
  - Active account: true
  - Token scopes: 'gist', 'repo'
`, 0)

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelGHAuth, doctor.SymbolMissing)
}

// TestDoctor_ghを起動できなければ足りない は、gh そのものが動かない場合を確かめる。
//
// 目的: `gh auth status` を実行できないときに `✗` にすること。
// 与える情報: `gh auth status` を実行する関数が必ずエラーを返す差し替え。
// 成功条件: `gh の認証` が `✗` になり、説明にその理由が入ること。
func TestDoctor_ghを起動できなければ足りない(t *testing.T) {
	fx := newFixture(t)
	opts := fx.Options()
	opts.GHAuthStatus = func(context.Context) (string, error) {
		return "", errors.New("gh を起動できませんでした（テストの差し替え）")
	}

	report := doctor.Run(context.Background(), opts)

	gh := assertSymbol(t, report, doctor.LabelGHAuth, doctor.SymbolMissing)
	if !strings.Contains(gh.Detail, "テストの差し替え") {
		t.Fatalf("説明に gh の失敗の理由が入っていない: %q", gh.Detail)
	}
}

// TestDoctor_herdrのprotocolが設定と一致しなければ足りない は、herdr の検査を確かめる。
//
// 目的: socket の ping の応答の protocol が `herdr.protocol` と一致しなければ `✗` にすること。
// 与える情報: テスト用herdr mock が、設定より1つ古い protocol を返す。
// 成功条件: `herdr` が `✗` になり、説明に両方の版が入り、終了コードが 1 になること。
func TestDoctor_herdrのprotocolが設定と一致しなければ足りない(t *testing.T) {
	// **期待値を直書きしない。**既定値から引く（監査の指摘。5箇所に散っていた）。
	want := config.DefaultConfig().Herdr.Protocol
	older := want - 1

	fx := newFixture(t)
	fx.Herdr.SetProtocol(older)

	report := fx.Run(t)

	herdr := assertSymbol(t, report, doctor.LabelHerdr, doctor.SymbolMissing)
	if !strings.Contains(herdr.Detail, strconv.Itoa(older)) ||
		!strings.Contains(herdr.Detail, strconv.Itoa(want)) {
		t.Fatalf("説明に herdr 側の版と設定の期待値の両方が入っていない: %q", herdr.Detail)
	}
	if report.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", report.ExitCode())
	}
	// **1つ失敗しても残りを全部検査する。**
	assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolOK)
	assertSymbol(t, report, doctor.LabelClone, doctor.SymbolOK)
}

// TestDoctor_Statusの選択肢名が設定と一致しなければ足りない は、無言の0件を防ぐ検査である。
//
// 目的: `active_states` の選択肢名がカンバンに無ければ `✗` にすること
// （巡回が無言で0件を返す原因になる）。
// 与える情報: カンバン側の Status の選択肢から `In Progress` を落とした偽カンバン。
// 成功条件: `カンバン` が `✗` になり、説明に落とした名前が入り、clone と信頼登録が `!` になること。
func TestDoctor_Statusの選択肢名が設定と一致しなければ足りない(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetStatusOptions("Ice Box", "Ready", "Blocked", "In Review", "Done")

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolMissing)
	if !strings.Contains(board.Detail, "In Progress") {
		t.Fatalf("説明に一致しなかった Status 名が入っていない: %q", board.Detail)
	}
	assertSymbol(t, report, doctor.LabelClone, doctor.SymbolUnknown)
	assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolUnknown)
	if report.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", report.ExitCode())
	}
}

// TestDoctor_projectが見つからなければ足りない は、設定の誤りを検出する。
//
// 目的: project が見つからないときに `✗` にすること（設計 3-32 の「落ち方で分ける」）。
// 与える情報: `repositoryOwner` に null を返す偽カンバン。
// 成功条件: `カンバン` が `✗` になり、終了コードが 1 になること。
func TestDoctor_projectが見つからなければ足りない(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetFailure(failureNoProject)

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolMissing)
	if !strings.Contains(board.Detail, "project が見つかりません") {
		t.Fatalf("説明が project の不在を指していない: %q", board.Detail)
	}
	if report.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", report.ExitCode())
	}
}

// TestDoctor_レートリミットは確かめられなかったにする は、一時的な失敗を区別する。
//
// 目的: レートリミットに当たったときだけ `!` にし、終了コードを 0 のままにすること。
// 与える情報: 429 と `Retry-After` を返す偽カンバン。
// 成功条件: `カンバン` が `!`、clone と信頼登録が `!`、終了コードが 0 であること。
func TestDoctor_レートリミットは確かめられなかったにする(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetFailure(failureRateLimit)

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolUnknown)
	if !strings.Contains(board.Detail, "レートリミット") {
		t.Fatalf("説明がレートリミットを指していない: %q", board.Detail)
	}
	assertSymbol(t, report, doctor.LabelClone, doctor.SymbolUnknown)
	assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolUnknown)
	if report.ExitCode() != 0 {
		t.Fatalf("! だけなのに終了コードが %d だった\n%s", report.ExitCode(), renderReport(t, report))
	}
}

// TestDoctor_draft_issueは対象から外す は、リポジトリを持たない item の扱いを確かめる。
//
// 目的: draft issue（`Owner` / `Repo` が空）を対象リポジトリに含めないこと。
// 与える情報: draft issue だけが載っている偽カンバン。
// 成功条件: 対象0件として clone と信頼登録が `!` になり、終了コードが 0 であること。
func TestDoctor_draft_issueは対象から外す(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetItems(boardItem{ItemID: "PVTI_draft", State: "Ready"})

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolOK)
	if !strings.Contains(board.Detail, "対象リポジトリ 0件") {
		t.Fatalf("draft issue が対象リポジトリに数えられている: %q", board.Detail)
	}
	assertSymbol(t, report, doctor.LabelClone, doctor.SymbolUnknown)
	assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolUnknown)
	if report.ExitCode() != 0 {
		t.Fatalf("終了コードが %d だった", report.ExitCode())
	}
}

// TestDoctor_カンバンに載る全リポジトリを重複なく検査する は、対象の集め方を確かめる。
//
// 目的: 返ってきた issue の `nameWithOwner` を重複なく集め、**集まった全件**を検査すること。
// 与える情報: 2つのリポジトリの issue が3件（うち2件は同じリポジトリ）載った偽カンバン。
// 成功条件: clone の内訳が2件で、両方のリポジトリ名が出ること。
func TestDoctor_カンバンに載る全リポジトリを重複なく検査する(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetItems(
		boardItem{ItemID: "PVTI_1", NameWithOwner: "octocat/hello-world", Number: 188, State: "Ready"},
		boardItem{ItemID: "PVTI_2", NameWithOwner: "octocat/hello-world", Number: 189, State: "Ready"},
		boardItem{ItemID: "PVTI_3", NameWithOwner: "acme/anvil", Number: 3, State: "Ready"},
	)
	// **もう1つのリポジトリには clone を用意しない**（検査の対象になったことを記号で示す）。
	fx.GhqPaths = map[string]string{"octocat/hello-world": fx.RepoDir}

	report := fx.Run(t)

	clone := assertSymbol(t, report, doctor.LabelClone, doctor.SymbolMissing)
	if len(clone.Notes) != 2 {
		t.Fatalf("対象リポジトリの内訳が2件ではなく %d件だった: %v", len(clone.Notes), clone.Notes)
	}
	joined := strings.Join(clone.Notes, "\n")
	if !strings.Contains(joined, "octocat/hello-world") || !strings.Contains(joined, "acme/anvil") {
		t.Fatalf("内訳に両方のリポジトリが出ていない: %v", clone.Notes)
	}
}

// TestDoctor_cloneの検査はghq_list_p_eで行う は、呼び方を固定する。
//
// 目的: **`ghq list -p -e <owner>/<repo>` を使う**こと（設計 3-6 の3段と同じ呼び方）。
// **exit code は存在の有無にかかわらず 0 を返す**ので、出力の有無で判定する。
// 与える情報: 受け取った引数を記録する偽の `ghq` を PATH の先頭へ置いた状態
// （`ghq list` の差し替えを注入せず、本物の呼び出し経路を通す）。
// 成功条件: 記録された引数が `list -p -e octocat/hello-world` であること。
func TestDoctor_cloneの検査はghq_list_p_eで行う(t *testing.T) {
	fx := newFixture(t)
	// **注入をやめて、PATH のテスト用ghq mock を実際に起動させる。**
	fx.GhqPaths = nil

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelClone, doctor.SymbolOK)
	recorded, err := os.ReadFile(fx.GhqArgsFile)
	if err != nil {
		t.Fatalf("テスト用ghq mock が受け取った引数を読めません: %v", err)
	}
	if got := strings.TrimSpace(string(recorded)); got != "list -p -e github.com/octocat/hello-world" {
		t.Fatalf("ghq の呼び方が違う: %q", got)
	}
}

// TestDoctor_信頼登録されていなければ足りない は、信頼の検査を確かめる。
//
// 目的: clone のパスの `hasTrustDialogAccepted` が false なら `✗` にすること。
// 与える情報: `~/.claude.json` に承認していない登録を書いた状態。
// 成功条件: 信頼登録が `✗` になり、内訳に clone のパスが出て、直し方が出ること。
func TestDoctor_信頼登録されていなければ足りない(t *testing.T) {
	fx := newFixture(t)
	writeTrustFile(t, fx.Home, fx.RepoDir, false)

	report := fx.Run(t)

	trust := assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolMissing)
	if !strings.Contains(strings.Join(trust.Notes, "\n"), fx.RepoDir) {
		t.Fatalf("内訳に clone のパスが出ていない: %v", trust.Notes)
	}
	if len(trust.Remedies) == 0 {
		t.Fatalf("直し方が出ていない")
	}
	if report.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", report.ExitCode())
	}
}

// TestDoctor_信頼の鍵はcloneのパスでありworktreeのパスではない は、鍵の取り違えを防ぐ。
//
// 目的: **信頼を引く鍵は `ghq list -p -e` が返した clone の絶対パスである**こと（設計 3-32）。
// 与える情報: `~/.claude.json` には worktree のパスだけが承認済みとして登録されている状態。
// 成功条件: 信頼登録が `✗` になること（worktree のパスでは信頼済みにならない）。
func TestDoctor_信頼の鍵はcloneのパスでありworktreeのパスではない(t *testing.T) {
	fx := newFixture(t)
	worktreePath := filepath.Join(fx.Root, "wt", "hello-world-188")
	if err := os.MkdirAll(worktreePath, 0o700); err != nil {
		t.Fatalf("worktree の置き場所を作れません: %v", err)
	}
	doc := `{"projects":{"` + worktreePath + `":{"hasTrustDialogAccepted":true}}}`
	if err := os.WriteFile(filepath.Join(fx.Home, ".claude.json"), []byte(doc), 0o600); err != nil {
		t.Fatalf("~/.claude.json を書けません: %v", err)
	}

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolMissing)
}

// TestDoctor_資格情報_sourceがnoneならtoken_sourceを見ない は、枠の判定を使わない設定を確かめる。
//
// 目的: `rate_limit.source` が `none` なら、`token_source` を見ずに `✓` にすること。
// 与える情報: `source: none` かつ `token_source: env` で、その環境変数は未設定。
// 成功条件: 資格情報が `✓` になり、説明が「枠の判定を行わない設定」であること。
func TestDoctor_資格情報_sourceがnoneならtoken_sourceを見ない(t *testing.T) {
	fx := newFixture(t)
	fx.WriteWorkflow(t, "rate_limit:\n  source: none\n  token_source: env\n  token_env: CONTINUO_NO_SUCH_TOKEN\n")

	report := fx.Run(t)

	credentials := assertSymbol(t, report, doctor.LabelCredentials, doctor.SymbolOK)
	if !strings.Contains(credentials.Detail, "枠の判定を行わない設定") {
		t.Fatalf("説明が想定と違う: %q", credentials.Detail)
	}
}

// TestDoctor_資格情報_sourceがstatuslineならtoken_sourceを見ない は、usage API を読まない設定を確かめる
// （issue #284）。
//
// 目的: `rate_limit.source` が `statusline` なら、トークンを1回も読まないので、`token_source` を見ずに
// `✓` にすること。
// 与える情報: `source: statusline` かつ `token_source: env` で、その環境変数は未設定。
// 成功条件: 資格情報が `✓` になり、説明が「usage API を読まない設定」であること。
func TestDoctor_資格情報_sourceがstatuslineならtoken_sourceを見ない(t *testing.T) {
	fx := newFixture(t)
	fx.WriteWorkflow(t, "rate_limit:\n  source: statusline\n  token_source: env\n  token_env: CONTINUO_NO_SUCH_TOKEN\n")

	report := fx.Run(t)

	credentials := assertSymbol(t, report, doctor.LabelCredentials, doctor.SymbolOK)
	if !strings.Contains(credentials.Detail, "usage API を読まない設定") {
		t.Fatalf("説明が想定と違う: %q", credentials.Detail)
	}
}

// TestDoctor_資格情報_envは環境変数の有無で分ける は、`token_source: env` の扱いを確かめる。
//
// 目的: `token_source` が `env` のとき、環境変数があれば `✓`、無ければ `✗` にすること。
// 与える情報: `source: oauth_usage_api` / `token_source: env` / `token_env: CONTINUO_DOCTOR_TOKEN`。
// 成功条件: 環境変数が無いと `✗`（説明に環境変数名が入る）、あると `✓` になること。
func TestDoctor_資格情報_envは環境変数の有無で分ける(t *testing.T) {
	fx := newFixture(t)
	fx.WriteWorkflow(t, "rate_limit:\n  source: oauth_usage_api\n  token_source: env\n  token_env: CONTINUO_DOCTOR_TOKEN\n")

	missing := fx.Run(t)
	res := assertSymbol(t, missing, doctor.LabelCredentials, doctor.SymbolMissing)
	if !strings.Contains(res.Detail, "CONTINUO_DOCTOR_TOKEN") {
		t.Fatalf("説明に環境変数名が入っていない: %q", res.Detail)
	}
	if missing.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", missing.ExitCode())
	}

	fx.Env["CONTINUO_DOCTOR_TOKEN"] = "dummy"
	present := fx.Run(t)
	assertSymbol(t, present, doctor.LabelCredentials, doctor.SymbolOK)
	if present.ExitCode() != 0 {
		t.Fatalf("すべて通ったのに終了コードが %d だった\n%s", present.ExitCode(), renderReport(t, present))
	}
}

// TestDoctor_資格情報_claude_credentialsはファイルの有無で分ける は、Keychain を触らないことを含めて確かめる。
//
// 目的: `token_source` が `claude_credentials` のとき、`~/.claude/.credentials.json` が
// あれば `✓`、無ければ `!` にすること（**Keychain は読まない。**読むと確認の画面が出て固まる）。
// 与える情報: `source: oauth_usage_api` / `token_source: claude_credentials` と、
// 一時ディレクトリのホーム（最初はファイルなし、次にファイルあり）。
// 成功条件: ファイルが無いと `!` で終了コードが 0、直し方に「起動には影響しません」が入り、
// ファイルがあると `✓` になること。
func TestDoctor_資格情報_claude_credentialsはファイルの有無で分ける(t *testing.T) {
	fx := newFixture(t)
	fx.WriteWorkflow(t, "rate_limit:\n  source: oauth_usage_api\n  token_source: claude_credentials\n")

	absent := fx.Run(t)
	res := assertSymbol(t, absent, doctor.LabelCredentials, doctor.SymbolUnknown)
	if !strings.Contains(res.Detail, "Keychain") {
		t.Fatalf("説明に Keychain の案内が入っていない: %q", res.Detail)
	}
	if !strings.Contains(strings.Join(res.Remedies, "\n"), "起動には影響しません") {
		t.Fatalf("直し方に「起動には影響しません」が入っていない: %v", res.Remedies)
	}
	if absent.ExitCode() != 0 {
		t.Fatalf("! だけなのに終了コードが %d だった\n%s", absent.ExitCode(), renderReport(t, absent))
	}

	claudeDir := filepath.Join(fx.Home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatalf("資格情報の置き場所を作れません: %v", err)
	}
	credentials := filepath.Join(claudeDir, ".credentials.json")
	if err := os.WriteFile(credentials, []byte(`{"claudeAiOauth":{"accessToken":"dummy"}}`), 0o600); err != nil {
		t.Fatalf("資格情報のファイルを書けません: %v", err)
	}

	present := fx.Run(t)
	got := assertSymbol(t, present, doctor.LabelCredentials, doctor.SymbolOK)
	if !strings.Contains(got.Detail, credentials) {
		t.Fatalf("説明にファイルのパスが入っていない: %q", got.Detail)
	}
}

// TestDoctor_有効なアカウントが1つも無ければブロックが1つでも足りない は、
// 単独のブロックに `Active account: false` と書かれている場合を確かめる。
//
// 目的: **読むのは `Active account: true` の行を持つブロックだけ**であり、
// **該当ブロックが1つも無ければ `✗`（未ログイン）**にすること（設計 3-32）。
// gh の有効なアカウントが別のホストにあると、`gh auth status --hostname github.com` は
// `Active account: false` のブロックを1つだけ出しうる。
// 与える情報: `Active account: false` のブロックが1つだけの出力（scope に `project` はある）。
// 成功条件: `gh の認証` が `✗` になり、直し方にログインの案内が出ること。
func TestDoctor_有効なアカウントが1つも無ければブロックが1つでも足りない(t *testing.T) {
	fx := newFixture(t)
	writeFakeGH(t, fx.BinDir, `github.com
  X Logged in to github.com account tester (keyring)
  - Active account: false
  - Token scopes: 'gist', 'project', 'repo'
`, 0)

	report := fx.Run(t)

	gh := assertSymbol(t, report, doctor.LabelGHAuth, doctor.SymbolMissing)
	if !strings.Contains(strings.Join(gh.Remedies, "\n"), "gh auth login --hostname github.com -s project") {
		t.Fatalf("直し方に `gh auth login --hostname github.com -s project` が無い: %v", gh.Remedies)
	}
}

// TestDoctor_Active_accountの行が無い版のghではブロックが1つなら読む は、
// 上の判定が古い版の gh を巻き込まないことを確かめる。
//
// 目的: **`Active account:` の行を1つも出さない版の gh** では、ブロックが1つだけなら
// その `Token scopes:` を読むこと（「行が無い」と「false と書いてある」を区別する）。
// 与える情報: `Active account:` の行が無く、`project` の scope を持つブロックが1つだけの出力。
// 成功条件: `gh の認証` が `✓` になること。
func TestDoctor_Active_accountの行が無い版のghではブロックが1つなら読む(t *testing.T) {
	fx := newFixture(t)
	writeFakeGH(t, fx.BinDir, `github.com
  ✓ Logged in to github.com account tester (keyring)
  - Token scopes: 'gist', 'project', 'repo'
`, 0)

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelGHAuth, doctor.SymbolOK)
}

// TestDoctor_確かめられなかった検査の説明に件数の見出しを出さない は、
// 記号と説明の食い違いを防ぐ。
//
// 目的: 記号が `!` のときに「0件が未承認です」のような件数の見出しを出さないこと。
// 見出しの行だけを読むと「未承認は0件＝問題なし」に見えてしまう。
// 与える情報: clone が1件も見つからない状態（信頼登録は鍵が無いので `!` になる）。
// 成功条件: 信頼登録の説明が「確かめられませんでした」であり、「0件が未承認」と出ないこと。
func TestDoctor_確かめられなかった検査の説明に件数の見出しを出さない(t *testing.T) {
	fx := newFixture(t)
	fx.GhqPaths = map[string]string{}

	report := fx.Run(t)

	trust := assertSymbol(t, report, doctor.LabelTrust, doctor.SymbolUnknown)
	if !strings.Contains(trust.Detail, "確かめられませんでした") {
		t.Fatalf("説明が「確かめられなかった」になっていない: %q", trust.Detail)
	}
	if strings.Contains(trust.Detail, "0件が未承認") {
		t.Fatalf("記号が ! なのに「0件が未承認」と出ている: %q", trust.Detail)
	}
}

// TestDoctor_対象が0件のときの集計は問題ありと読ませない は、集計の行の文言を確かめる。
//
// 目的: **カンバンが空なのは設定の誤りではない**（設計 3-32）ので、`!` だけのときの集計を
// 「問題があります」と書かないこと。
// 与える情報: item が1件も無い偽カンバン（clone と信頼登録が `!` になる）。
// 成功条件: 集計の行が「足りないものはありません」を含み、「件に問題があります」を含まないこと。
func TestDoctor_対象が0件のときの集計は問題ありと読ませない(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetItems()

	report := fx.Run(t)

	out := renderReport(t, report)
	if !strings.Contains(out, "足りないものはありません") {
		t.Fatalf("集計の行が「足りないものはありません」になっていない:\n%s", out)
	}
	if strings.Contains(out, "件に問題があります") {
		t.Fatalf("✗ が0件なのに「問題があります」と出ている:\n%s", out)
	}
	if report.ExitCode() != 0 {
		t.Fatalf("! だけなのに終了コードが %d だった:\n%s", report.ExitCode(), out)
	}
}

// equalKeys は見出し語のキーの並びが等しいかを返す。
//
// a: 比べる並び。
// b: 比べる並び。
// 戻り値: 長さも中身も等しければ true。
func equalKeys(a, b []i18n.Key) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// equalStrings は文字列の並びが等しいかを返す。
//
// a: 比べる並び。
// b: 比べる並び。
// 戻り値: 長さも中身も等しければ true。
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestDoctor_トークンが失効していれば認証の直し方を出す は、直す先の取り違えを防ぐ。
//
// 目的: 401（トークンが無効・失効）なのに「owner / project_number / status_field を
// 確認してください」と案内すると、人間が直す先を取り違える（設計 3-32 は落ち方で
// 分けることを求めている）。
// 与える情報: 401 を返す偽カンバン。ほかの前提は揃っている。
// 成功条件: カンバンが `✗` になり、直し方が `gh auth refresh` か token_env を指すこと。
// **owner / project_number を確認せよという案内を出さないこと。**
func TestDoctor_トークンが失効していれば認証の直し方を出す(t *testing.T) {
	fx := newFixture(t)
	fx.GitHub.SetFailure(failureBadCredentials)

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolMissing)
	joined := strings.Join(board.Remedies, " / ")
	if !strings.Contains(joined, "gh auth refresh") || !strings.Contains(joined, "token_env") {
		t.Fatalf("直し方が認証の入れ直しを指していない: %q", joined)
	}
	if strings.Contains(joined, "project_number") {
		t.Fatalf("認証の失効なのに tracker.provider を直せと案内している: %q", joined)
	}
}

// TestDoctor_接続先を差し替えているとカンバンの説明に出す は、繋ぎ先の秘匿を防ぐ。
//
// 目的: 接続先は環境変数1つで差し替わり、そこへ GitHub のトークンが送られる。
// **本物の GitHub でない宛先に繋いだことが出力に出ないと、人間が気づけない。**
// 与える情報: 偽カンバン（httptest の 127.0.0.1）を接続先にした doctor。
// 成功条件: カンバンの説明に「接続先を差し替えています」と、その URL が出ること。
func TestDoctor_接続先を差し替えているとカンバンの説明に出す(t *testing.T) {
	fx := newFixture(t)

	report := fx.Run(t)

	board := assertSymbol(t, report, doctor.LabelBoard, doctor.SymbolOK)
	if !strings.Contains(board.Detail, "接続先を差し替えています") {
		t.Fatalf("接続先を差し替えたことが説明に出ていない: %q", board.Detail)
	}
	if !strings.Contains(board.Detail, fx.GitHub.URL) {
		t.Fatalf("差し替えた接続先の URL が説明に出ていない: %q", board.Detail)
	}
}

// TestDoctor_claude が PATH に無ければ落とす は、着手する前に気づけることを確かめる。
//
// **この検査が無かったために、実運用で issue が1件無駄に止まった**（2026-08-21、設計 6-2）。
// claude が無くても herdr は pane を作れるので、着手は段9 まで進み、段10 の
// `agent_status: unknown` で初めて分かる。**そこまで行くと worktree も pane も作ったあとである。**
//
// 目的: `claude.kind` の実行ファイルが PATH に無いとき、`claude` の行が `✗` になり、
// 直し方が出て、終了コードが 1 になること。
// 与える情報: claude 以外の前提はすべて揃った状態。`LookPath` が必ず失敗する。
// 成功条件: `claude` が `✗`、直し方が1件以上、**残りの検査も全部走っていること**。
func TestDoctor_claudeがPATHに無ければ落とす(t *testing.T) {
	fx := newFixture(t)
	fx.ClaudePath = "" // PATH に無い状態にする

	report := doctor.Run(context.Background(), fx.Options())

	res := assertSymbol(t, report, doctor.LabelClaude, doctor.SymbolMissing)
	if len(res.Remedies) == 0 {
		t.Errorf("claude が無いのに直し方が出ていない: %+v", res)
	}
	// **1つ落ちても残りを全部検査する**（設計 3-32）。
	if got := labelsOf(report); len(got) != len(wantLabels) {
		t.Errorf("claude が落ちたら残りを検査していない: %v", got)
	}
	if report.ExitCode() != 1 {
		t.Errorf("終了コードが 1 でない: %d", report.ExitCode())
	}
}

// TestDoctor_ClaudeCodeの設定ディレクトリは検査のあとに残らない は、
// 検査が使い捨てのディレクトリを片付けることを確かめる。
//
// 目的: `~/.claude/session-env` の下に、検査に使ったディレクトリを残さないこと。
// 与える情報: 何も壊していない状態。
// 成功条件: `Claude の設定` が `✓` で、`session-env` の中身が0件であること。
func TestDoctor_ClaudeCodeの設定ディレクトリは検査のあとに残らない(t *testing.T) {
	fx := newFixture(t)

	report := fx.Run(t)

	assertSymbol(t, report, doctor.LabelClaudeHome, doctor.SymbolOK)
	entries, err := os.ReadDir(filepath.Join(fx.Home, ".claude", "session-env"))
	if err != nil {
		t.Fatalf("session-env を読めません: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("検査に使ったディレクトリが残っている: %v", entries)
	}
}

// TestDoctor_worktreeの置き場所に書けなければ落とす は、
// 着手してから初めて落ちる経路を、doctor が先に指摘することを確かめる（issue #11）。
//
// 目的: `workspace.root` に書けないとき `worktree の場所` が `✗` になること。
// 与える情報: `workspace.root` の親を書けない権限にした状態。
// 成功条件: `worktree の場所` が `✗`、直し方が1件以上、終了コードが 1 であること。
func TestDoctor_worktreeの置き場所に書けなければ落とす(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限に関係なく書けるので、この検査は成立しない")
	}
	fx := newFixture(t)
	// `workspace.root` は `<root>/wt` である（fixture の WriteWorkflow）。
	// **その親を書けなくする。**root そのものを 0500 にすると他の検査まで巻き添えになるので、
	// 先に `wt` を作ってから、その中を書けなくする。
	wt := filepath.Join(fx.Root, "wt")
	if err := os.MkdirAll(wt, 0o500); err != nil {
		t.Fatalf("worktree の置き場所を作れません: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(wt, 0o700) })

	report := fx.Run(t)

	res := assertSymbol(t, report, doctor.LabelWorkspaceRoot, doctor.SymbolMissing)
	if len(res.Remedies) == 0 {
		t.Fatalf("書けないのに直し方が出ていない: %+v", res)
	}
	if report.ExitCode() != 1 {
		t.Fatalf("✗ があるのに終了コードが %d だった", report.ExitCode())
	}
}

// TestDoctor_身元を確かめられないworktreeがあれば落とす は、起動より前に気づけることを
// 確かめる（設計 3-49）。
//
// 目的: `workspace.on_broken_worktree` の既定は `stop` である。**身元を確かめられない
// worktree が1件でもあると continuo は起動しない。**doctor が黙っていると、利用者は
// 起動してから初めてそれを知る。
//
// 与える情報: `workspace.root` の4階層目に置いた、身元ファイルを読めない worktree。
//
// 成功条件: `worktree の場所` が `✗`、直し方が1件以上、**その worktree が消えないこと。**
func TestDoctor_身元を確かめられないworktreeがあれば落とす(t *testing.T) {
	fx := newFixture(t)
	// `workspace.root` は `<root>/wt` である（fixture の WriteWorkflow）。
	// 置き場所は `<root>/<host>/<owner>/<repo>/<スラグ>` の固定4階層である（設計 3-22）。
	broken := filepath.Join(fx.Root, "wt", "github.com", "octocat", "hello-world",
		"continuo-octocat-hello-world-188")
	if err := os.MkdirAll(broken, 0o700); err != nil {
		t.Fatalf("壊れた worktree を作れません: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(broken, ".continuo.json"), []byte("{壊れている"), 0o600); err != nil {
		t.Fatalf("壊れた身元ファイルを書けません: %v", err)
	}

	report := fx.Run(t)

	res := assertSymbol(t, report, doctor.LabelWorkspaceRoot, doctor.SymbolMissing)
	if len(res.Remedies) == 0 {
		t.Fatalf("壊れた worktree があるのに直し方が出ていない: %+v", res)
	}
	if _, err := os.Stat(broken); err != nil {
		t.Fatalf("doctor が壊れた worktree を消してしまった: %v", err)
	}
}

// 目的: 起動済みのディレクトリでは、doctor が ULID の段（`<workspace.root>/<ULID>/`）の下の壊れた worktree を見つけ、
// 段がまだ無ければ何も作らないことを確かめる（issue #369 実装レビュー1周目 MEDIUM）。
//
// 与える情報: state.json を作った起動したディレクトリ。1回目は ULID の段が無い状態、2回目は段の4階層目に身元ファイルを読めない worktree を置いた状態。
// 成功条件: 1回目は `worktree の場所` が `✓` で ULID の段が作られないこと。2回目は `✗` で、その worktree が消えないこと。
func TestDoctor_起動済みならULIDの段の下を見て何も作らない(t *testing.T) {
	fx := newFixture(t)
	fx.StartState(t)
	paths, err := instance.PathsForConfig(fx.WorkflowPath)
	if err != nil {
		t.Fatalf("PathsForConfig: %v", err)
	}
	st, err := instance.ReadState(paths)
	if err != nil {
		t.Fatalf("ReadState: %v", err)
	}
	ulidRoot := filepath.Join(fx.Root, "wt", st.ContinuoID)

	report := fx.Run(t)
	assertSymbol(t, report, doctor.LabelWorkspaceRoot, doctor.SymbolOK)
	if _, err := os.Stat(ulidRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("doctor が ULID の段を作った: %v", err)
	}

	broken := filepath.Join(ulidRoot, "github.com", "octocat", "hello-world", "continuo-octocat-hello-world-188")
	if err := os.MkdirAll(broken, 0o700); err != nil {
		t.Fatalf("壊れた worktree を作れません: %v", err)
	}
	if err := os.WriteFile(filepath.Join(broken, ".continuo.json"), []byte("{壊れている"), 0o600); err != nil {
		t.Fatalf("壊れた身元ファイルを書けません: %v", err)
	}
	report = fx.Run(t)
	assertSymbol(t, report, doctor.LabelWorkspaceRoot, doctor.SymbolMissing)
	if _, err := os.Stat(broken); err != nil {
		t.Fatalf("doctor が壊れた worktree を消してしまった: %v", err)
	}
}

// 目的: claude の版が下限より古ければ `claude` の行が `✗` になり、上げ方が出ることを確かめる（issue #288）。
//
// **古い版では、常駐は起動しない。**doctor が黙っていると、利用者は起動してから初めて知る。
//
// 与える情報: `--version` が `2.1.250 (Claude Code)` を返す claude。
// 成功条件: `claude` が `✗` で、説明に読めた版と下限が出て、直し方が1件以上あること。
func TestDoctor_claudeの版が古ければ落とす(t *testing.T) {
	fx := newFixture(t)
	fx.ClaudeVersion = "2.1.250 (Claude Code)\n"

	report := doctor.Run(context.Background(), fx.Options())

	res := assertSymbol(t, report, doctor.LabelClaude, doctor.SymbolMissing)
	for _, want := range []string{"2.1.250", "2.1.304"} {
		if !strings.Contains(res.Detail, want) {
			t.Errorf("説明に %q がありません: %+v", want, res)
		}
	}
	if len(res.Remedies) == 0 {
		t.Errorf("版が古いのに直し方が出ていない: %+v", res)
	}
}

// 目的: claude の版を読めなければ、`claude` の行は `✓` のまま注意を添えることを確かめる（issue #288）。
//
// **Claude Code を起動するのは herdr の pane の PATH である。**doctor の PATH で読めないだけで止めると、
// pane では動く利用者を突き放す。常駐も、読めなければ警告だけで起動する。
//
// 与える情報: `--version` を叩けない claude。
// 成功条件: `claude` が `✓` で、注意に下限の版が出ること。
func TestDoctor_claudeの版を読めなければ注意だけ添える(t *testing.T) {
	fx := newFixture(t)
	fx.ClaudeVersionErr = errors.New("exit status 1")

	report := doctor.Run(context.Background(), fx.Options())

	res := assertSymbol(t, report, doctor.LabelClaude, doctor.SymbolOK)
	if !strings.Contains(strings.Join(res.Notes, "\n"), "2.1.304") {
		t.Errorf("版を読めなかったことの注意が出ていない: %+v", res)
	}
}

// 目的: 起動が止まる `.continuo_state/` を、doctor が `✗` で知らせることを確かめる（issue #369 実装レビュー2周目）。
//
// **doctor が `✓` を出したのに起動が止まると、利用者は doctor を信じて起動し、そこで初めて止まる。**
// 起動と同じ照合（写しの検出・置き場所の形）を doctor も通す。
//
// 与える情報: (a) 別のディレクトリで作った state.json を、WORKFLOW.md の隣の `.continuo_state/` へ写したもの。
// (b) `.continuo_state` を別のディレクトリへのシンボリックリンクにしたもの。(c) 壊れた state.json。
// (d) 中へ書けない `.continuo_state/`。(e) `.continuo_state/` を作れない起動したディレクトリ。
// 成功条件: どれも `hook の置き場所` の行が `✗` で、説明に起動を止める旨が出ること。
func TestDoctor_起動が止まるcontinuo_stateならばつを出す(t *testing.T) {
	blocked := i18n.T(i18n.KeyDoctorInstanceBlocked, "")
	t.Run("写した", func(t *testing.T) {
		fx := newFixture(t)
		other := t.TempDir()
		orig, err := instance.PathsFor(other)
		if err != nil {
			t.Fatalf("PathsFor: %v", err)
		}
		if err := orig.EnsureStateDir(); err != nil {
			t.Fatalf("EnsureStateDir: %v", err)
		}
		if _, err := instance.LoadOrCreateState(orig, filepath.Join(other, "wt"), ".continuo.json"); err != nil {
			t.Fatalf("LoadOrCreateState: %v", err)
		}
		raw, err := os.ReadFile(orig.StatePath())
		if err != nil {
			t.Fatalf("state.json を読めません: %v", err)
		}
		here, err := instance.PathsForConfig(fx.WorkflowPath)
		if err != nil {
			t.Fatalf("PathsForConfig: %v", err)
		}
		if err := os.MkdirAll(here.StateDir(), 0o700); err != nil {
			t.Fatalf(".continuo_state/ を作れません: %v", err)
		}
		if err := os.WriteFile(here.StatePath(), raw, 0o600); err != nil {
			t.Fatalf("state.json を写せません: %v", err)
		}

		res := assertSymbol(t, fx.Run(t), doctor.LabelRuntimeDir, doctor.SymbolMissing)
		if !strings.Contains(res.Detail, blocked) {
			t.Errorf("起動を止める旨が説明に無い: %q", res.Detail)
		}
	})
	// **壊れた state.json は、常駐の起動が止める**（LoadOrCreateState がそのまま返す。issue #369 実装レビュー3周目）。
	// 注釈に落として ✓ を出すと、起動だけが落ちる。
	t.Run("壊れたstate.json", func(t *testing.T) {
		fx := newFixture(t)
		here, err := instance.PathsForConfig(fx.WorkflowPath)
		if err != nil {
			t.Fatalf("PathsForConfig: %v", err)
		}
		if err := os.MkdirAll(here.StateDir(), 0o700); err != nil {
			t.Fatalf(".continuo_state/ を作れません: %v", err)
		}
		if err := os.WriteFile(here.StatePath(), []byte("{壊れている"), 0o600); err != nil {
			t.Fatalf("state.json を書けません: %v", err)
		}

		assertSymbol(t, fx.Run(t), doctor.LabelRuntimeDir, doctor.SymbolMissing)
	})
	// **`.continuo_state/` を作れない・中へ書けないときも、常駐の起動が止める**（EnsureStateDir と state.json の書き込み。
	// issue #369 実装レビュー3周目）。doctor は何も作らずに access(2) で見る。
	t.Run("書けないcontinuo_state", func(t *testing.T) {
		fx := newFixture(t)
		here, err := instance.PathsForConfig(fx.WorkflowPath)
		if err != nil {
			t.Fatalf("PathsForConfig: %v", err)
		}
		if err := os.MkdirAll(here.StateDir(), 0o700); err != nil {
			t.Fatalf(".continuo_state/ を作れません: %v", err)
		}
		if err := os.Chmod(here.StateDir(), 0o500); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(here.StateDir(), 0o700) })

		assertSymbol(t, fx.Run(t), doctor.LabelRuntimeDir, doctor.SymbolMissing)
	})
	t.Run("continuo_stateを作れない起動したディレクトリ", func(t *testing.T) {
		fx := newFixture(t)
		start := filepath.Dir(fx.WorkflowPath)
		// **socket の置き場所は先に作っておく**（この fixture では起動したディレクトリの下にあり、
		// 作れないと socket の側の ✗ と見分けが付かない）。
		if err := os.MkdirAll(fx.RunDir, 0o700); err != nil {
			t.Fatalf("socket の置き場所を作れません: %v", err)
		}
		if err := os.Chmod(start, 0o500); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(start, 0o700) })

		res := assertSymbol(t, fx.Run(t), doctor.LabelRuntimeDir, doctor.SymbolMissing)
		if !strings.Contains(res.Detail, ".continuo_state") {
			t.Errorf("`.continuo_state/` を作れないことが説明に無い: %q", res.Detail)
		}
	})
	t.Run("シンボリックリンク", func(t *testing.T) {
		fx := newFixture(t)
		here, err := instance.PathsForConfig(fx.WorkflowPath)
		if err != nil {
			t.Fatalf("PathsForConfig: %v", err)
		}
		if err := os.Symlink(t.TempDir(), here.StateDir()); err != nil {
			t.Fatalf("シンボリックリンクを作れません: %v", err)
		}

		res := assertSymbol(t, fx.Run(t), doctor.LabelRuntimeDir, doctor.SymbolMissing)
		if !strings.Contains(res.Detail, blocked) {
			t.Errorf("起動を止める旨が説明に無い: %q", res.Detail)
		}
	})
}
