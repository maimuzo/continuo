// continuo は GitHub Projects v2 のカンバンを見張り、issue ごとに git worktree を用意して
// herdr の pane で Claude Code を起動し、完了までを面倒見る常駐プロセスである。
// 設計の正は docs/plans/continuo_design.md にある。
// Package cli は continuo の CLI の実体である。
//
// **`cmd/continuo` に置かない。**`package main` の関数は `test/` から呼べないので、
// 実体をそこに置くと引数の受け取り方も終了コードも検査できない
// （2026-08-21 に、この理由で `cmd/continuo` のカバレッジが 27.9% まで落ちていた。設計 6-4）。
// **`cmd/continuo` は `cli.Run` を呼んで `os.Exit` するだけにする。**
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/maimuzo/continuo/internal/abandon"
	"github.com/maimuzo/continuo/internal/agentplugin"
	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/daemon"
	"github.com/maimuzo/continuo/internal/doctor"
	"github.com/maimuzo/continuo/internal/hookclient"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
	"github.com/maimuzo/continuo/internal/logging"
	"github.com/maimuzo/continuo/internal/prompt"
	"github.com/maimuzo/continuo/internal/ratelimit"
	"github.com/maimuzo/continuo/internal/scaffold"
	"github.com/maimuzo/continuo/internal/setup"
	"github.com/maimuzo/continuo/internal/statuslineclient"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/trust"
	"github.com/maimuzo/continuo/internal/workspace"
)

// version は、この実行ファイルがどの版から作られたかを表す。
//
// **ビルドのときに `-ldflags "-X …/internal/cli.version=v1.2.3"` で埋める。**
// 手元で `go build` しただけなら `dev` のままである。
//
// **左辺は変数の完全な位置でなければならない。**`-X main.version=…` と書いた版では、
// Go が何も言わないまま値が入らず、**入ったものが何版かを誰も確かめられなかった。**
var version = "dev"

// runVersion は `continuo version` サブコマンドである。
//
// **不具合の報告を受けたときに、どの配布物が動いているかを切り分けるために要る。**
// インストーラーが版を指定して取ってくる以上、入ったものが名乗れなければ意味がない。
//
// stdout: 出力先。
// 戻り値: 終了コード。常に 0。
func runVersion(stdout io.Writer) int {
	fmt.Fprintln(stdout, version)
	return 0
}

// Deps は CLI が外部へ繋ぐ処理をまとめたものである。
//
// **これを引数で渡せるようにしてあるのが、この package の作りの要点である。**
// GitHub・herdr・Keychain・ホームディレクトリへ実際に繋ぐ処理をここに集め、
// 検査ではそれぞれを偽物へ向ける。**この形にする前は `package main` に実体があり、
// 引数の受け取り方も終了コードも検査できなかった**（設計 6-4）。
//
// **ゼロ値のフィールドは既定（本物）に差し替わる**（withDefaults）。
// 検査は差し替えたいものだけを埋めればよい。
type Deps struct {
	// DoctorRun は前提の検査である。
	DoctorRun func(ctx context.Context, opts doctor.Options) doctor.Report
	// PromptFetchIssue は `continuo prompt --show --url` が issue を1件引く。
	//
	// **GitHub を叩くので、検査では必ず差し替える。**
	// 戻り値の2つ目は「カンバンから issue として組み立てられたか」であり、
	// **偽になる理由は「載っていない」だけではない**（Status 未設定・archive 済みなど）。
	PromptFetchIssue func(
		ctx context.Context, cfg config.TrackerConfig, endpoint, identifier string,
	) (tracker.Issue, bool, error)
	// UserHomeDir はホームディレクトリを引く。`~/.claude.json` を書き換える先が決まるので、
	// **検査では必ず一時ディレクトリへ向ける。**
	UserHomeDir func() (string, error)
	// DaemonRun は常駐の本体である。
	DaemonRun func(ctx context.Context, opts daemon.Options) error
	// SetupFetchStatusField はカンバンの Status のフィールドを読む。
	SetupFetchStatusField func(ctx context.Context, opts setup.FetchOptions) (setup.StatusField, error)
	// TrustPlan は信頼登録の対象を調べる（`git` と `~/.claude.json` を読む）。
	TrustPlan func(ctx context.Context, opts trust.Options) (*trust.Report, error)
	// TrustApply は `~/.claude.json` を書き換える。**検査では必ず差し替える。**
	TrustApply func(ctx context.Context, opts trust.Options, report *trust.Report) (*trust.ApplyResult, error)
	// ProbeKeychain は macOS の Keychain を読めるかを確かめる。
	ProbeKeychain func(ctx context.Context, timeout time.Duration) (ratelimit.KeychainProbe, error)
	// ScaffoldDetect は owner とカンバンの番号を `gh` から引く。
	ScaffoldDetect func(ctx context.Context, opts scaffold.DetectOptions) scaffold.Detection
	// AbandonRun は着手した issue を着手する前の状態へ戻す。
	// **worktree と branch と pane を消すので、検査では必ず差し替える。**
	AbandonRun func(ctx context.Context, opts abandon.Options) int
	// GOOS は動いている OS である。`continuo allow-keychain-access` は macOS 専用なので、
	// **macOS 以外での応答を検査するために差し替えられるようにしてある。**空なら runtime.GOOS。
	GOOS string
	// ForceExit は2回目の割り込みでプロセスを叩き落とす。**空なら os.Exit。**
	//
	// **ここだけは Run の戻り値を経由できない。**2回目の Ctrl+C は「後始末を待たない」
	// ことに意味があり、待ち込んでいる呼び出しの内側から即座に抜ける必要がある。
	// **検査ではここを差し替えて、os.Exit を呼ばせずに呼ばれたことだけを確かめる。**
	ForceExit func(code int)
}

// withDefaults は埋まっていないフィールドを本物で埋める。
//
// 戻り値: すべてのフィールドが埋まった Deps。
func (d Deps) withDefaults() Deps {
	if d.DoctorRun == nil {
		d.DoctorRun = doctor.Run
	}
	if d.PromptFetchIssue == nil {
		d.PromptFetchIssue = fetchIssueForPrompt
	}
	if d.UserHomeDir == nil {
		d.UserHomeDir = os.UserHomeDir
	}
	if d.DaemonRun == nil {
		d.DaemonRun = daemon.Run
	}
	if d.SetupFetchStatusField == nil {
		d.SetupFetchStatusField = setup.FetchStatusField
	}
	if d.TrustPlan == nil {
		d.TrustPlan = trust.Plan
	}
	if d.TrustApply == nil {
		d.TrustApply = trust.Apply
	}
	if d.ProbeKeychain == nil {
		d.ProbeKeychain = ratelimit.ProbeKeychain
	}
	if d.ScaffoldDetect == nil {
		d.ScaffoldDetect = scaffold.Detect
	}
	if d.AbandonRun == nil {
		d.AbandonRun = abandon.Run
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	if d.ForceExit == nil {
		d.ForceExit = os.Exit
	}
	return d
}

// Run は continuo の CLI 全体のエントリポイントである。os.Exit を直接呼ばないので
// テストから終了コードを検証できる。
//
// args: os.Args[1:] に相当するコマンドライン引数。
// stdin: 標準入力。`continuo hook` が hook の JSON を読む先である。
// stdout / stderr: 出力先。テストでは bytes.Buffer を渡して出力内容を検証できる。
// 戻り値: プロセスの終了コード（0 は正常終了）。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return RunWith(Deps{}, args, stdin, stdout, stderr)
}

// RunWith は外部へ繋ぐ処理を差し替えて CLI を動かす。
//
// **検査はこちらを呼ぶ。**埋めなかったフィールドは本物に差し替わるので、
// 差し替えたいものだけを渡せばよい。
//
// deps: 外部へ繋ぐ処理。ゼロ値なら全部が本物になる。
// args: os.Args[1:] に相当するコマンドライン引数。
// stdin: 標準入力。
// stdout / stderr: 出力先。
// 戻り値: プロセスの終了コード。
func RunWith(deps Deps, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	d := deps.withDefaults()
	// **まず環境変数 LANG で決める**（設計 3-35）。引数の誤りのように、設定ファイルを
	// 読むより前に出す文言があるためである。設定を読めたら useLanguageFromConfig が
	// 決め直す（**設定が主、環境変数が従**）。
	i18n.Use(i18n.FromEnv(os.Getenv))

	if len(args) > 0 {
		switch args[0] {
		case "hook":
			return runHook(args[1:], stdin, stdout, stderr)
		case "statusline":
			return runStatusline(args[1:], stdin, stdout)
		case "init":
			return runInit(d, args[1:], stdout, stderr)
		case "setup":
			return runSetup(d, args[1:], stdin, stdout, stderr)
		case "doctor":
			return runDoctor(d, args[1:], stdout, stderr)
		case "prompt":
			return runPrompt(d, args[1:], stdout, stderr)
		case "trust":
			return runTrust(d, args[1:], stdout, stderr)
		case "abandon":
			return runAbandon(d, args[1:], stdout, stderr)
		case "allow-keychain-access":
			return runAllowKeychainAccess(d, args[1:], stdout, stderr)
		case "version":
			return runVersion(stdout)
		}
	}
	return runMain(d, args, stdout, stderr)
}

// runInit は `continuo init` サブコマンドである。設定の雛形 WORKFLOW.md と、continuo が読まない見本の
// continuo-ci.yaml と WORKFLOW.local.md.template の3枚を置く（設計 3-32 / 5-3o）。
//
// **利用者に手で埋めさせない。**tracker.provider.owner と tracker.provider.project_number は
// gh から引いて雛形に書き込む。引けなかったときはプレースホルダのまま残し、
// 何を埋めればよいかを出す。**引けなくても失敗させない**（雛形そのものは書けるため）。
//
// 雛形を書き出す実体と gh から引く実体は internal/scaffold にある。ここが決めるのは、
// 引数の受け取り方と、出力の文言・終了コードだけである。
//
// args: `continuo init` に続く引数。位置引数は書き出す先のディレクトリを0個か1個。
// 省略したら、いまいるディレクトリに書く。--force で既存の WORKFLOW.md を上書きする。
// --owner / --project を渡すと、その値を使って gh を叩かない。
// --language ja / en を渡すと、front matter の `language` と `### 書く言語` の1行をその言語で書き、
// この先の出力もその言語で出す（issue #373）。省くか auto なら、今までどおり LANG から決める。
// stdout / stderr: 出力先。
// 戻り値: 終了コード。0 は書き出せた（--help / -h で使い方を出した場合も 0）、
// 1 は書き出せなかった（既にある・ディレクトリが無いなど）、2 は引数の指定が誤っている。
func runInit(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	forceFlag := fs.Bool("force", false, i18n.T(i18n.KeyCLIInitFlagForce))
	ownerFlag := fs.String("owner", "", i18n.T(i18n.KeyCLIInitFlagOwner))
	projectFlag := fs.Int("project", 0, i18n.T(i18n.KeyCLIInitFlagProject))
	hostFlag := fs.String("host", "", i18n.T(i18n.KeyCLIInitFlagHost))
	languageFlag := fs.String("language", "", i18n.T(i18n.KeyCLIInitFlagLanguage))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	// **書き出す言語を、ほかのどの検査よりも先に決める**（issue #373）。
	// 決まった言語は、front matter の `language`・`### 書く言語` の1行・この先 `init` が出す文言の3つに使う。
	// **検査の文言と gh の検出結果より前に `i18n.Use` を呼ぶのは、`init` の出力を1つの言語に揃えるためである。**
	// 後ろへ置くと、検出結果の行だけが LANG の言語で出る。
	// 断る文言は、まだ LANG の言語で出す（選ばれた言語がまだ無い）。
	lang, langOK := initLanguage(*languageFlag)
	if !langOK {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrLanguageInvalid, *languageFlag, initLanguageChoices()))
		return 2
	}
	if lang != "" {
		i18n.Use(lang)
	}

	// **接続先ホストを決める**（設計 3-86）。`--host` → 環境変数 GH_HOST → github.com の順である。
	//
	// **GH_HOST を見るのは、いまと同じホストを引くためである。**かつて `continuo init` は
	// gh の環境を組まなかったので、シェルに GH_HOST を置いた機械では、gh がそのホストの
	// カンバンを引いていた。**決まった値は gh へ渡し、WORKFLOW.md の `host:` にも書く**ので、
	// どのホストを引いたかが目に見える。
	// **どちらの値も同じ検査に通す。**通らない値を gh と雛形へ渡さない。
	host, hostSource := *hostFlag, "--host"
	if host == "" {
		host, hostSource = os.Getenv(config.EnvGHHost), config.EnvGHHost
	}
	if host == "" {
		host = config.DefaultHost
	}
	host, hostErr := config.NormalizeHost(host)
	if hostErr != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrHostInvalid, hostSource, hostErr))
		return 2
	}

	// gh から引いた値も同じ規則で弾く（internal/scaffold）。ここで弾くのは打ち間違いを
	// その場で知らせるためで、雛形へ書く前に止めれば YAML を壊した状態で残らない。
	if *ownerFlag != "" && !scaffold.ValidOwner(*ownerFlag) {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrOwnerInvalid, *ownerFlag))
		return 2
	}
	projectGiven := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "project" {
			projectGiven = true
		}
	})
	if projectGiven && *projectFlag <= 0 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrProjectPositive, *projectFlag))
		return 2
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrTooManyPositional, len(positional), positional))
		return 2
	}

	var dir string
	if len(positional) == 1 {
		dir = positional[0]
	}

	// gh を叩くのは、--owner / --project で渡されなかったぶんだけである（設計 3-32）。
	// 両方が渡されていれば Detect は1回も gh を起動しない。
	detection := d.ScaffoldDetect(context.Background(), scaffold.DetectOptions{
		Host:          host,
		Owner:         *ownerFlag,
		ProjectNumber: *projectFlag,
	})
	// **接続先ホストは、検出の実装が何であっても雛形へ書く**（設計 3-86）。
	detection.Values.Host = host
	// **言語も同じである**（issue #373）。空なら `language: auto` が残り、1行は LANG から決まる。
	detection.Values.Language = lang

	// **書くのは3枚である**（設計 5-3o）。
	// **WORKFLOW.md が設定で、continuo-ci.yaml は CI へ移すための見本、
	// WORKFLOW.local.md.template は個人の上書き（WORKFLOW.local.md）の見本である。**
	// **どれかが既にあっても、残りは書く。**版を上げた利用者が `continuo init` を叩くと、
	// 足りないものだけが増える。**これが移行の唯一の手順であり、
	// `--force` を要求してはならない**（要求すると、手で書いた本文を潰す `--force` を打たせる）。
	res := scaffold.WriteAll(dir, *forceFlag, detection.Values)

	// **WORKFLOW.md の「既にある」以外の失敗は、`continuo init` の失敗である。**
	// ディレクトリが無い・ディレクトリでない・symlink・書けない、のいずれかで、
	// **2枚目と3枚目は書いていない**（WriteAll）。同じ案内を何度も出さないよう、ここで終える。
	if res.WorkflowFailed() {
		switch {
		case errors.Is(res.WorkflowErr, scaffold.ErrDirNotFound):
			// ディレクトリは作らない（--force でも作らない）。打ち間違えたパスに
			// WORKFLOW.md が生まれると、利用者は作ったはずのファイルを見失う。
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrDirNotFound, res.WorkflowErr))
		case errors.Is(res.WorkflowErr, scaffold.ErrNotADirectory):
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrNotADirectory, res.WorkflowErr))
		case errors.Is(res.WorkflowErr, scaffold.ErrSymlink):
			// symlink は --force でも辿らない。辿ると指定されたディレクトリの外にある
			// リンク先を雛形で潰すため、--force を勧めてはならない。
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrSymlink, res.WorkflowErr))
		default:
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrWriteFailed, scaffold.WorkflowFileName(), res.WorkflowErr))
		}
		return 1
	}

	// **3枚とも既にあったときだけ、`--force` を勧めて 1 で終える。**
	// 1枚でも置けたなら、置けたことを報告して 0 で終える。
	if res.AllExisted() {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitErrAlreadyExists, res.Workflow.Path))
		return 1
	}

	if res.WorkflowErr == nil {
		if res.Workflow.Overwritten {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitOverwritten, res.Workflow.Path))
		} else {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitCreated, res.Workflow.Path))
		}
	} else {
		// **既にあった。触っていない。**
		// **`--force` を勧めてはならない。**あれは本文ごと上書きするので、
		// **利用者が手で書いた指示が1行も残らない**（docs/upgrading.md）。
		// **版を上げた利用者は、足りない見本（continuo-ci.yaml・WORKFLOW.local.md.template）を置くためにこの経路を通る。**
		// そこで破壊的なフラグを勧めると、案内と正面からぶつかる。
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitWorkflowKept, scaffold.WorkflowFileName(), res.Workflow.Path))
	}

	printInitCI(stdout, stderr, res)
	printInitLocal(stdout, stderr, res)

	// **1枚も書けなかったなら、成功で終えない。**
	// **`WORKFLOW.md` が既にあり、残りの2枚が「既にある」か「既にある」以外の理由で落ちた場合**
	// （少なくとも1枚は「既にある」以外）がこれに当たる（`AllExisted` は上で 1 を返している）。
	// **何も作っていないのに 0 を返すと、`continuo init` の成否で分岐する script が
	// 「置けた」と読む。**理由は `printInitCI` と `printInitLocal` が標準エラーへ出してある。
	if !res.Wrote() {
		return 1
	}

	// **検出の結果は、`WORKFLOW.md` を書いたときだけ出す。**
	// **2枚目と3枚目にはこの値を1つも埋めない**（`CITemplateWithValues` は `values` を使わず、3枚目は値を持たない）。
	// **出すと、触っていない `WORKFLOW.md` に値が入ったと読める。**
	// 版を上げた利用者は必ずこの経路を通るので、そこで嘘を出さない。
	if res.WorkflowErr == nil {
		printDetection(stdout, detection)
	}
	return 0
}

// initLanguage は `continuo init --language` の値を、書き出す言語に直す（issue #373）。
//
// **前後の空白を落とし、小文字にしてから見る。**`JA` も `AUTO` も受け付ける。
// 書き出すのは小文字に直した値なので、front matter の検査（完全一致の validateLanguage）にも通る。
//
// **i18n.Resolve を使わないのは、`auto` を言語へ解いてしまうためである。**`auto` と空は
// 「言語を指定していない」であって、LANG から決めた言語を書くのではない（`language: auto` を残す）。
//
// value: `--language` に渡された値（渡されなければ空文字）。
// 戻り値の1つ目: 書き出す言語。空なら「指定していない」（今までどおり LANG から決める）。
// 戻り値の2つ目: 受け付けられる値だったか。資源の無い言語なら false。
func initLanguage(value string) (i18n.Lang, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == i18n.LangConfigAuto {
		return "", true
	}
	if !i18n.Supported(i18n.Lang(v)) {
		return "", false
	}
	return i18n.Lang(v), true
}

// initLanguageChoices は `--language` に渡せる値を読める1行にする（`"en" / "ja" / "auto"`）。
//
// 戻り値: 資源のある言語と auto を並べた文字列。
func initLanguageChoices() string {
	parts := make([]string, 0, len(i18n.Available())+1)
	for _, l := range i18n.Available() {
		parts = append(parts, fmt.Sprintf("%q", string(l)))
	}
	parts = append(parts, fmt.Sprintf("%q", i18n.LangConfigAuto))
	return strings.Join(parts, " / ")
}

// printInitCI は continuo-ci.yaml について1行と、置いたときの案内を出す（設計 5-3o）。
//
// **WORKFLOW.md と書式を分ける。**どちらのファイルの話かが1行だけ読んで分かるよう、
// 文言へファイルの名前を渡す。
//
// **書けなくても `continuo init` は失敗にしない。**このファイルは設定ではなく、
// continuo は起動時に1バイトも読まない。**失敗にすると、CI を持たない利用者や、
// 書き込みを絞ったディレクトリで `continuo init` を通せなくなる。**
// **ただし黙って落とさない。**理由を標準エラーへ出す。
//
// stdout / stderr: 出力先。**置けたことは stdout、書けなかったことは stderr へ出す。**
// res: WriteAll が返した結果。
func printInitCI(stdout, stderr io.Writer, res scaffold.InitResult) {
	printInitSample(stdout, stderr, scaffold.CIFileName(), res.CI, res.CIErr, i18n.KeyCLIInitCIAdvice)
}

// printInitLocal は WORKFLOW.local.md.template について1行と、置いたときの案内を出す（設計 5-1a / 5-3o）。
//
// **continuo-ci.yaml と同じ扱いである**（printInitSample）。違うのは置いたときの案内だけである。
//
// stdout / stderr: 出力先。**置けたことは stdout、書けなかったことは stderr へ出す。**
// res: WriteAll が返した結果。
func printInitLocal(stdout, stderr io.Writer, res scaffold.InitResult) {
	printInitSample(stdout, stderr, scaffold.LocalTemplateFileName(), res.Local, res.LocalErr, i18n.KeyCLIInitLocalAdvice)
}

// printInitSample は、continuo が読まない見本1枚について1行と、置いたときの案内を出す（設計 5-3o）。
//
// **作成した・上書きした・既にある・書けない、の4つの文言は、どの見本にも同じキーを使う。**
// どれもファイルの名前を引数で受け、「continuo はこのファイルを読まない」はどの見本にも当たるためである。
// **案内だけは見本ごとに違う**（することが違う）ので、advice で受ける。
//
// stdout / stderr: 出力先。**置けたことは stdout、書けなかったことは stderr へ出す。**
// name: 見本のファイル名。
// r / err: WriteAll がその見本について返した結果と誤り。
// advice: 置いたときに出す案内のキー。
func printInitSample(stdout, stderr io.Writer, name string, r scaffold.Result, err error, advice i18n.Key) {
	switch {
	case err == nil:
		if r.Overwritten {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitCIOverwritten, name, r.Path))
		} else {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitCICreated, name, r.Path))
		}
		// **置いたときだけ案内を出す。**既にあるときは、利用者が一度読んでいる。
		fmt.Fprintln(stdout, i18n.T(advice))
	case errors.Is(err, scaffold.ErrAlreadyExists):
		// **既にあることは失敗ではない。**触っていないことが分かるよう、場所を出す。
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIInitCIKept, name, r.Path))
	default:
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIInitCIWriteFailed, name, err))
	}
}

// runPrompt は `continuo prompt` サブコマンドである（設計 5-3c / 5-3d。issue #288）。
//
// **出すのは、システムプロンプトと最初のプロンプトの2つである。**区切りの行（`prompt.Separator`）で分けて出す。
// **手順の本文（plugin `continuo-agent-procedures` のスキル）は出さない。**リポジトリの
// `plugins/continuo-agent-procedures/` にある。
//
// **3つの形がある。**
//
//	continuo prompt --show [ディレクトリ]             送る2つの文面（relay の節を除く）。**変数は展開しない**
//	continuo prompt --show --builtin                  組み込みだけ。**WORKFLOW.md を読まない**
//	continuo prompt --show --url <issue の URL>       送る2つの文面（relay の節を除く）。**変数をその issue の値で展開し、
//	                                                  plugin のディレクトリと12桁も実際の値で出す**
//
// **`--builtin` は、自分が書いた本文と仕組みの側を見比べるための道である。**
// 組み込みが既に言っていることを、本文に二重に書かずに済む。
//
// **`--url` は、本当に送られる文面を事前に確かめるための道である**（issue #183）。
// **番号ではなく URL で指す。**1枚のカンバンに複数のリポジトリの issue が載るので、
// 番号だけではどのリポジトリの issue か決まらない（人間の判断。設計 5-3f）。
// **変数は `prompt.RenderData` が組み立てる。**continuo が実際に送る経路と同じ関数であり、
// **別々に組み立てると、このコマンドは「送られる文面」ではないものを見せることになる。**
//
// **`--builtin` と `--url` は同時に指定できない。**`--builtin` の売りは
// 「`WORKFLOW.md` を1バイトも読まない」ことなのに、`--url` は front matter の
// `tracker.provider` を読まないと issue を引けない。**同時に許すと、その売りが消えたまま
// `--builtin` を名乗ることになる。**
//
// **標準出力には、送る文面だけを出す。**内訳は標準エラーへ出すので、
// `continuo prompt --show --builtin > builtin.md` が、区切りの行を除いて送る文面と1バイトも違わないファイルになる。
//
// d: 外部へ繋ぐ処理。**`--url` を付けたときだけ GitHub を叩く。**
// args: `continuo prompt` に続く引数。位置引数は WORKFLOW.md があるディレクトリを0個か1個。
// stdout / stderr: 出力先。
// 戻り値: 終了コード。0 は出せた（--help / -h も 0）、
// 1 は読めなかった（`WORKFLOW.md` / カンバン / 変数展開のいずれか）、
// 2 は引数の指定が誤っている（`--show` を付けていない場合を含む）。
func runPrompt(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo prompt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showFlag := fs.Bool("show", false, i18n.T(i18n.KeyCLIPromptFlagShow))
	builtinFlag := fs.Bool("builtin", false, i18n.T(i18n.KeyCLIPromptFlagBuiltin))
	urlFlag := fs.String("url", "", i18n.T(i18n.KeyCLIPromptFlagURL))
	attemptFlag := fs.Int("attempt", 0, i18n.T(i18n.KeyCLIPromptFlagAttempt))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}
	if !*showFlag {
		// **黙って全文を出さない。**将来 `continuo prompt` に別の仕事を足す余地を残す。
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrShowRequired))
		return 2
	}
	// **指定されたかを、値ではなく `Visit` で見る。**
	// **`--url` を値で見てはならない。**`--url ""` が「指定されていない」と同じ扱いになり、
	// **変数を展開しないまま終了コード 0 で出す。**環境変数が空のままスクリプトが叩くと、
	// **成功したのと見分けが付かない。**このコマンドがいちばん嫌う落ち方である。
	// `--attempt` も同じで、既定の 0 と「0 を明示された」を区別しないと `--attempt 0` が黙って通る。
	urlGiven, attemptGiven := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "url":
			urlGiven = true
		case "attempt":
			attemptGiven = true
		}
	})
	if urlGiven && *urlFlag == "" {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrURLEmpty))
		return 2
	}
	if urlGiven && *builtinFlag {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrURLWithBuiltin))
		return 2
	}
	if attemptGiven && *attemptFlag < 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrAttemptPositive, *attemptFlag))
		return 2
	}
	if attemptGiven && !urlGiven {
		// **黙って捨てない。**`--attempt` が効くのは変数を展開するときだけである。
		// **このコマンド自身が「気づけない出力が、いちばん悪い落ち方である」を理由に、
		// 展開できなかったら断ると決めている。**同じ理由がそのまま当たる。
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrAttemptNeedsURL))
		return 2
	}

	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrTooManyPositional, len(positional), positional))
		return 2
	}

	if *builtinFlag {
		// **WORKFLOW.md を1バイトも読まない。**組み込みは実行ファイルの中にあるので、
		// 設定が壊れている利用者でも読める。**自分が書いた本文と見比べる相手になる。**
		fmt.Fprint(stdout, prompt.Builtin())
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownHeading))
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownSystemBuiltin, countLines(prompt.BuiltinSystem())))
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownFirstBuiltin, countLines(prompt.BuiltinFirst())))
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownBuiltinOnly))
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownPluginPlaceholder))
		return 0
	}

	// **URL の形は、`WORKFLOW.md` を読む前に見る**（issue #183）。
	// **引数の形の誤りは、いちばん安く判定できる。**`--url ""` や `--builtin` との併用と
	// 同じ場所で断れる。**設定を先に読むと、URL を打ち間違えた人が終了コード 1
	// （設定を読めない）を受け取り、文書の表（URL の形が違う → 2）と食い違う。**
	identifier := ""
	var issueRef abandon.IssueRef
	if urlGiven {
		ref, id, idErr := promptIssueIdentifier(*urlFlag)
		if idErr != nil {
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrURLInvalid, idErr))
			return 2
		}
		identifier, issueRef = id, ref
	}

	var dir string
	if len(positional) == 1 {
		dir = positional[0]
	}
	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGetwd, err))
		return 1
	}
	path, err := config.ResolvePath(dir, workDir)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrResolveConfigPath, err))
		return 1
	}
	useLanguageFromConfig(path)

	loaded, err := config.Load(path)
	if err != nil {
		// **部分的な文面を出さない。**本文が抜けた文面は、送る文面ではない。
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrConfigLoad, err))
		return 1
	}

	// **本文は WORKFLOW.local.md から来ることがある**（設計 5-1a）。内訳には実際に来たファイルを出す。
	frag := prompt.BuildLoaded(loaded)

	if !urlGiven {
		fmt.Fprint(stdout, frag.Text())
		printPromptBreakdown(stderr, frag)
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownPluginPlaceholder))
		return 0
	}

	// **URL のホストが接続先ホストと違えば断る**（設計 3-86）。識別子はホストを持たないので、
	// 断らないと、接続先のカンバンに在る同じ番号の別の issue の文面を、何の断りも無く出す。
	// **設定を読んだあとでないと比べられない**ので、終了コードは 1 である（引けなかった、と同じ扱い）。
	if err := issueRef.CheckHost(loaded.Config.Tracker.Provider.Host); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	// **`--attempt 1` は「試行回数を渡さない」へ写す**（issue #183）。
	// **本番で `attempt` に入る最小値は 2 である**（`internal/orchestrator/turn.go` が
	// `RetryCount > 0` のときだけ `RetryCount + 1` を渡す）。
	// **1 をそのまま渡すと `{{if .attempt}}` が真になり、本番に存在しない文面を見せることになる。**
	// 「本当に送られる文面」を名乗るコマンドが、送られない文面を見せてはならない。
	var attempt *int
	if attemptGiven && *attemptFlag > 1 {
		n := *attemptFlag
		attempt = &n
	}
	return runPromptExpanded(d, identifier, attempt, loaded.Config, loaded.Path, frag, stdout, stderr)
}

// runPromptExpanded は `continuo prompt --show --url` の後半である（設計 5-3f。issue #183）。
//
// **変数が埋まらなかったら、何も出さずに終了コード 1 で断る。**
// **展開せずに出してはならない。**`--url` を付けたのに付けなかったときと同じものが出ると、
// **利用者はそれに気づけない。**気づけない出力が、いちばん悪い落ち方である。
//
// d: 外部へ繋ぐ処理。
// identifier: `--url` から作った `<owner>/<repo>#<番号>`。**形の検査は呼び出し側で済んでいる。**
// attempt: 何回目として展開するか。**nil なら1回目。**
// cfg: front matter の設定の全体（tracker セクションと、`margin_status_path` を決める `rate_limit` を読む。issue #262）。
// configPath: 読んだ WORKFLOW.md の絶対パス（その親の `.continuo_state/` から plugin と margin-status の場所を決める。issue #369）。
// frag: 組み立てた断片。
// stdout / stderr: 出力先。
// 戻り値: 終了コード。0 は出せた、1 は引けなかったか展開できなかった。**2 は返さない。**
// **接続先が不正なときも 1 である**（設計 5-3f の表と揃えてある）。
// 引数の形の誤りは呼び出し側（`runPrompt`）が 2 で断ってから、ここへ来る。
func runPromptExpanded(
	d Deps,
	identifier string,
	attempt *int,
	cfg config.Config,
	configPath string,
	frag prompt.Fragments,
	stdout, stderr io.Writer,
) int {
	// **接続先の差し替えは常駐プロセスと同じ環境変数で行う**（`runDoctor` と同じ）。
	// **宛先を確かめずにトークンを送らない。**
	endpoint := os.Getenv(daemon.EnvGraphQLEndpoint)
	if err := daemon.ValidateGraphQLEndpoint(endpoint); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGeneric, err))
		return 1
	}

	// **返らないまま人間を待たせない。**
	ctx, cancel := context.WithTimeout(context.Background(), promptFetchTimeout)
	defer cancel()

	issue, ok, err := d.PromptFetchIssue(ctx, cfg.Tracker, endpoint, identifier)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrFetchFailed, err))
		return 1
	}
	if !ok {
		// **「載っていません」とだけ言わない。**`FetchIssueByIdentifier` が偽を返す理由は
		// 5通りあり、Status 未設定は本番のカンバンでも104件中4件ある通常の状態である。
		// **`Bootstrap` を通していないので、`status_field` の綴りがずれていると全件がそう見える。**
		// **唯一の検出手段が `continuo doctor` なので、そこまで案内する。**
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrIssueNotOnBoard, identifier))
		return 1
	}

	// **`.continuo_state/` の場所を、常駐と同じ規則で求める**（issue #262 / #288 / #369）。
	// 起動したディレクトリ（WORKFLOW.md の親）の `.continuo_state/` から2つを決める。
	//
	//	margin_status_path  … 常駐が書く `.continuo_state/margin-status` と同じパス（`rate_limit.source: none` なら空）
	//	plugin のディレクトリ … 常駐が書き出す `.continuo_state/plugins/<12桁>/continuo-agent-procedures`
	//
	// **`.continuo_state/` を作らない**（まだ起動していなくても、置き場所は決まる）。
	// **ULID は使わない**（置き場所は ULID に依らない）。ULID を出すときは instance.ULIDOrPlaceholder で
	// まだ起動していなければ `<ULID>` を出す。
	// **求められなかったときは、置き換える語のまま出し、そのことを標準エラーに断る。**
	// 「送る文面と1バイトも違わない」の約束の例外になるためである。
	stateDir := ""
	// **ULID は、まだ起動していなければ `<ULID>` のまま出す**（`.continuo_state/` を作らない）。
	continuoValues := prompt.ContinuoValues{
		BoardOwner:  cfg.Tracker.Provider.Owner,
		BoardNumber: cfg.Tracker.Provider.ProjectNumber,
	}
	paths, pathErr := instance.PathsForConfig(configPath)
	if pathErr != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptWarnNoPluginDir, pathErr))
		// **使用率を読まない設定（`rate_limit.source: none`）では、マージンの1文はもともと出ない。**
		// そのときに「常駐は送る」と警告すると事実と違う。
		if cfg.RateLimit.Source != ratelimit.SourceNone {
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptWarnNoMarginStatusPath, pathErr))
		}
	} else {
		stateDir = paths.StateDir()
		if ulid := instance.ULIDOrPlaceholder(paths); ulid != instance.ULIDPlaceholder {
			continuoValues.ULID = ulid
		}
	}
	plugin := prompt.Plugin{}
	if stateDir != "" {
		plugin = prompt.Plugin{
			Dir:  agentplugin.PluginDir(stateDir),
			Hash: agentplugin.Hash(),
		}
	}
	data := prompt.RenderData(issue, attempt, cfg.Tracker.Provider.Handoff.ProgressIntervalMs,
		cfg.RateLimit, stateDir, continuoValues)
	// **全文と断片を一度に受け取る。**別々に呼ぶと、同じ解釈と実行を2回することになる。
	text, system, first, err := frag.RenderShow(data, plugin)
	if err != nil {
		// **`continuo prompt` の3つの形のうち、変数展開が走るのは `--url` だけである。**
		// 本文の `{{if}}` の閉じ忘れや一覧に無い変数は、ここで落ちる。
		// **このコマンドが最初の網ではない。**常駐は起動時に `Fragments.Validate()` で落ち、
		// `continuo doctor` は `prompt vars` を赤にする。**部分的な文面を出さない。**
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptErrRenderFailed, err))
		return 1
	}

	fmt.Fprint(stdout, text)
	// **数えるのは、展開したあとの断片である**（issue #183）。
	// **展開する前を数えると、`{{if .attempt}}` が落ちるぶんだけ行数が嘘になる。**
	printPromptBreakdownItems(stderr, system, first, frag)
	fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownExpanded, issue.Identifier))
	// **何回目として展開したかを必ず出す。**出さないと、`## これは N 回目の試行です` が
	// 出ないことを「文面から消えた」と読み違える。
	if attempt == nil {
		// **1回目は試行回数を渡さない。**`## これは N 回目の試行です` の節が出ないのはそのためである。
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownFirstAttempt))
	} else {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIPromptBreakdownAttempt, *attempt))
	}
	return 0
}

// printPromptBreakdown は、どの断片がどこから来たかを標準エラーへ出す。
//
// **標準出力へ出さない。**`continuo prompt --show > out.md` が、送る文面と
// 1バイトも違わないファイルになるようにする（区切りの行を除く）。
//
// w: 出力先（標準エラー）。
// frag: 組み立てた断片。
func printPromptBreakdown(w io.Writer, frag prompt.Fragments) {
	printPromptBreakdownItems(w, frag.Items(), frag.FirstItems(), frag)
}

// printPromptBreakdownItems は、渡された断片の並びから内訳を組み立てる（issue #288）。
//
// **2つの文面のそれぞれを、組み込みと本文で数える。**
//
// **`--url` のときは、変数展開したあとの断片を渡す**（issue #183）。
// **展開する前を数えると、`{{if .attempt}}` が落ちるぶんだけ行数が嘘になる。**
// 見出しは「送る文面の内訳」なので、**送った文面を数えなければならない。**
//
// **本文の有無も断片から決める。**`frag.HasBody()` は展開する前の姿である。
// **本文が丸ごと `{{if .attempt}}` の中にある構成で1回目として展開すると、
// 本文は0行なのに「本文はありません」が出ないことになる。**
//
// **展開して空になった本文は、行数の行も出さない。**出すと
// 「本文 0 行」と「本文はありません」が同じ内訳に並び、**読む人がどちらが本当か決められない。**
//
// w: 出力先（標準エラー）。
// system: 数えるシステムプロンプトの断片。
// first: 数える最初のプロンプトの断片。
// frag: **本文のパスを引くためだけに使う。**行数も有無もここから取らない。
func printPromptBreakdownItems(w io.Writer, system, first []prompt.Fragment, frag prompt.Fragments) {
	fmt.Fprintln(w, i18n.T(i18n.KeyCLIPromptBreakdownHeading))
	hasBody := false
	for _, items := range [][]prompt.Fragment{system, first} {
		for _, it := range items {
			if it.Name == prompt.NameWorkflowBody && strings.TrimSpace(it.Text) != "" {
				hasBody = true
			}
		}
	}
	for _, part := range []struct {
		items   []prompt.Fragment
		builtin i18n.Key
		body    i18n.Key
	}{
		{system, i18n.KeyCLIPromptBreakdownSystemBuiltin, i18n.KeyCLIPromptBreakdownSystemBody},
		{first, i18n.KeyCLIPromptBreakdownFirstBuiltin, i18n.KeyCLIPromptBreakdownFirstBody},
	} {
		builtinLines := 0
		bodyLines := 0
		bodyPath := ""
		for _, it := range part.items {
			// **断片の名前で明示する。`default` に落とさない。**落とすと、断片が増えたときに
			// 組み込みの断片が WORKFLOW.md の名前で数えられる。
			switch it.Name {
			case prompt.NameBuiltinHead, prompt.NameBuiltinTail, prompt.NameFirstHead, prompt.NameFirstTail:
				builtinLines += countLines(it.Text)
			case prompt.NameWorkflowBody:
				// **展開して空になったら、行数の行を出さない。**下の「本文はありません」と
				// **同じ内訳の中で食い違う**（「本文 0 行」と「本文はありません」が並ぶ）。
				if strings.TrimSpace(it.Text) == "" {
					continue
				}
				bodyLines += countLines(it.Text)
				bodyPath = it.Path
			}
		}
		fmt.Fprintln(w, i18n.T(part.builtin, builtinLines))
		if bodyPath != "" {
			fmt.Fprintln(w, i18n.T(part.body, bodyLines, bodyPath))
		}
	}
	if !hasBody {
		fmt.Fprintln(w, i18n.T(i18n.KeyCLIPromptBreakdownBodyMissing, frag.BodyPath()))
	}
}

// countLines は、前後の空行を除いた行数を数える。
//
// s: 数える文字列。
// 戻り値: 空白だけなら 0、そうでなければ前後の空行を落とした行数。
func countLines(s string) int {
	s = strings.Trim(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if strings.TrimSpace(s) == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// runSetup は `continuo setup` サブコマンドである（設計 3-32 / RUCM
// docs/spec/usecases/particular_case/既存のボードのStatusを割り当てる.rucm.md）。
//
// **既にある WORKFLOW.md の Status の割り当てだけを書き換える。**カンバンの Status の選択肢を
// continuo の6つの役割（6つ目の direct chat は飛ばせる）へ割り当て、`scaffold.StatusKeyNames` が返す9つのキーの行を差し替える。
// **他の行には触れない。**利用者が `continuo init` のあとに手で直した行
// （`workspace.root`、`trust.repositories` から消した行など）を消さないためである。
//
// **WORKFLOW.md が無ければ止める。**雛形を置くのは `continuo init` の仕事であり、
// 2つのコマンドが同じファイルを作れると、どちらが正かが決まらない。
//
// **`--force` は無い。**書き換えるのが9つのキーの行だけになったので、上書きから守るものが無くなった。
// 何も守らないフラグを残すと、まだ何かを守っているように読める。
//
// **標準入力を握るのはこのサブコマンドだけである。**`continuo init` を対話にしないのは、
// 設定を作り直す自動化の経路を止めないためである。
//
// **カンバンは読むだけである。**選択肢が足りなければ、GitHub の画面から足すよう案内して打ち切る。
// **API で足させない**（`updateProjectV2Field` へ既存の選択肢の `id` を添えずに渡すと、
// 設定済みの Status の値が消える）。
//
// **検証はファイルが先、カンバンがあとである。**どうせ止まる実行で、先に gh を叩いて
// レートリミットを使う理由が無い。
//
// args: `continuo setup` に続く引数。位置引数は WORKFLOW.md があるディレクトリを0個か1個。
// --owner / --project は gh を叩かずにその値を使う（**どのカンバンを読むかの指定であり、
// WORKFLOW.md には書かない**）。
// --status-field は Status を読み書きする single-select フィールドの名前を渡す。
// stdin: 番号を読む先。
// stdout / stderr: 出力先。対話は stdout へ出す。
// 戻り値: 終了コード。0 は書き換えられた（--help / -h も 0）、
// 1 は書き換えずに終わった（WORKFLOW.md が無い・カンバンを読めない・選択肢が足りない・中断した）、
// 2 は引数の指定が誤っている。
func runSetup(d Deps, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ownerFlag := fs.String("owner", "", i18n.T(i18n.KeyCLISetupFlagOwner))
	projectFlag := fs.Int("project", 0, i18n.T(i18n.KeyCLISetupFlagProject))
	statusFieldFlag := fs.String("status-field", setup.DefaultStatusFieldName, i18n.T(i18n.KeyCLISetupFlagStatusField))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	if *ownerFlag != "" && !scaffold.ValidOwner(*ownerFlag) {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupErrOwnerInvalid, *ownerFlag))
		return 2
	}
	projectGiven := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "project" {
			projectGiven = true
		}
	})
	if projectGiven && *projectFlag <= 0 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupErrProjectPositive, *projectFlag))
		return 2
	}
	if strings.TrimSpace(*statusFieldFlag) == "" {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupErrStatusFieldEmpty))
		return 2
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupErrTooManyPositional, len(positional), positional))
		return 2
	}

	var dir string
	if len(positional) == 1 {
		dir = positional[0]
	}

	// **まず書き換える WORKFLOW.md があるかを確かめる**（RUCM「既存のボードのStatusを割り当てる」の基本フローの、指定されたパスと WORKFLOW.md を検査する段）。
	// ここで止まる実行では、役割の割り当てを1つも尋ねない。
	check, err := scaffold.CheckUpdatable(dir)
	if err != nil {
		return printScaffoldError(stderr, check, err)
	}

	// **設定を読めたら、その言語で対話を出す**（設計 3-35。設定が主、環境変数 LANG が従）。
	// **ここより前の文言は環境変数の言語のまま出る。**引数の誤りと `--help` の使い方は
	// 設定を読むより前に出るためである（run の冒頭のコメントを見よ）。
	//
	// **読めなくても止めない。**`continuo setup` は、`continuo init` が gh から値を引けず
	// プレースホルダの残った WORKFLOW.md に対しても走る。止めると、その利用者が
	// `continuo setup --owner <名前> --project <番号>` を1回も通せなくなる。
	//
	// **だが黙らない。**読めなかった理由をそのまま出す。`language` の綴りを誤った人は、
	// この1行で書ける値の一覧を受け取れる（config.Load が validateLanguage のエラーを包む）。
	// **黙ると、常駐プロセスを起動するまで綴りの誤りに気づけない。**
	//
	// **useLanguageFromConfig を使わないのは、読めなかったことを報告するためである**
	// （runTrust と同じ形。共有の関数は黙ったままにして、呼ぶ側が報告する）。
	if loaded, err := config.Load(check.Path); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupWarnConfigLoad, err))
	} else {
		useLanguage(loaded.Config)
	}

	// **どのカンバンを読むかは、WORKFLOW.md に書かれた値を先に使う**（設計 6-2）。
	// `continuo init` で埋めたのに `continuo setup` でもう一度 `--project` を要求するのは
	// 筋が通らない。**フラグが明示されたときだけフラグを優先する。**
	// ここで拾えなかったぶんだけ、`continuo init` と同じ経路で gh から引く。
	// **引いた値は WORKFLOW.md へ書かない。**どのカンバンの Status の選択肢を読むかを
	// 決めるためだけに使う。
	owner, projectNumber := *ownerFlag, *projectFlag
	if owner == "" {
		owner = check.Owner
	}
	if projectNumber <= 0 {
		projectNumber = check.ProjectNumber
	}
	// **接続先ホストは WORKFLOW.md の `tracker.provider.host` から取る**（設計 3-86）。
	// `continuo setup` にフラグは無い。WORKFLOW.md が在ることが前提だからである。
	detection := d.ScaffoldDetect(context.Background(), scaffold.DetectOptions{
		Host:          check.Host,
		Owner:         owner,
		ProjectNumber: projectNumber,
	})
	if code := checkDetectionForSetup(stderr, detection); code != 0 {
		return code
	}
	// **どのカンバンを読むかを画面に出す。**WORKFLOW.md に書かれた値と gh から引いた値が
	// 食い違っていても、出しておけば利用者がその場で気づける。
	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLISetupBoardUsing, detection.Values.Owner, detection.Values.ProjectNumber))

	field, err := d.SetupFetchStatusField(context.Background(), setup.FetchOptions{
		Host:          check.Host,
		Owner:         detection.Values.Owner,
		ProjectNumber: detection.Values.ProjectNumber,
		FieldName:     *statusFieldFlag,
	})
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupBoardErr, err))
		switch {
		case errors.Is(err, setup.ErrScopeMissing):
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupBoardRemedyScope, check.Host))
		case errors.Is(err, setup.ErrStatusFieldNotFound):
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupBoardRemedyStatusField))
		case errors.Is(err, setup.ErrRateLimited):
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupBoardRemedyRateLimited))
		default:
			fmt.Fprintln(stderr, i18n.T(i18n.KeyCLISetupBoardRemedyGeneric))
		}
		return 1
	}

	// **Ctrl+C を「割り当てを保存せずに終わる」に繋ぐ。**既定の動作のままだと、
	// 中断したことを利用者に伝えないままプロセスが消える。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	assignment, err := setup.Assign(ctx, setup.AssignOptions{
		FieldName: field.Name,
		Options:   field.Options,
		In:        stdin,
		Out:       stdout,
	})
	if err != nil {
		// **なぜ止まったかは setup.Assign が stdout へ出し終えている。**
		// ここで同じことを繰り返さない（同じ理由が2回並ぶと、2つ起きたように読める）。
		return 1
	}

	// **書き換えるのは Status の9つのキーの行だけである。**owner / project_number / trust.repositories は
	// `continuo init` が書いた値のまま残す。**Detect が引き直した値で上書きしない。**
	result, err := scaffold.UpdateStatuses(dir, assignment.Statuses())
	if err != nil {
		return printScaffoldError(stderr, result, err)
	}
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLISetupUpdated, result.Path))
	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLISetupUpdatedKeysNote))
	skipped := map[string]bool{}
	for _, k := range result.SkippedKeys {
		skipped[k] = true
	}
	for _, k := range scaffold.StatusKeyNames() {
		if skipped[k] {
			// **書けなかったキーを「書き換えた」の一覧へ混ぜない**（設計 3-83）。
			continue
		}
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLISetupUpdatedKey, k))
	}
	// **書けなかったキーは名指しで出す**（設計 3-83k）。
	// **黙って捨ててはならない。**利用者はその役割に答えている。
	// **足す行の見本は、親のキーの下にそのまま貼れる形で出す**（`  direct_chat_state: "<選んだ値>"`）。
	for _, k := range result.SkippedKeys {
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLISetupKeyNotWritten,
			k, result.Path, scaffold.StatusKeyLine(k, assignment.Statuses())))
	}
	return 0
}

// checkDetectionForSetup は、対話に入れるだけの情報がカンバンから引けたかを確かめる。
//
// **`continuo setup` は owner とカンバンの番号が両方決まらないと1歩も進めない**
// （`continuo init` は決まらなくても雛形を書けるので、ここだけ扱いが違う）。
//
// w: 出力先。
// d: scaffold.Detect が返した結果。
// 戻り値: 進んでよければ 0、進めなければ終了コード 1。
func checkDetectionForSetup(w io.Writer, d scaffold.Detection) int {
	if d.Values.Owner == "" {
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupBoardErrOwner, fieldReason(d, scaffold.OwnerKey)))
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupBoardRemedyOwner))
		return 1
	}
	if d.Values.ProjectNumber <= 0 {
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupBoardErrProject, fieldReason(d, scaffold.ProjectKey)))
		for _, c := range candidatesOf(d, scaffold.ProjectKey) {
			fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupBoardCandidate, c.Owner, c.Number, c.Title, c.URL))
		}
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupBoardRemedyProject))
		return 1
	}
	return 0
}

// fieldReason は、あるキーを決められなかった理由の1行を取り出す。
//
// d: scaffold.Detect が返した結果。
// key: scaffold.OwnerKey などのキーのパス。
// 戻り値: 理由の1行。該当するキーが無ければ空文字。
func fieldReason(d scaffold.Detection, key string) string {
	for _, f := range d.Fields {
		if f.Key == key {
			return f.Reason
		}
	}
	return ""
}

// candidatesOf は、あるキーについて並んだカンバンの候補を取り出す。
//
// d: scaffold.Detect が返した結果。
// key: scaffold.ProjectKey などのキーのパス。
// 戻り値: 候補の一覧。無ければ nil。
func candidatesOf(d scaffold.Detection, key string) []scaffold.Project {
	for _, f := range d.Fields {
		if f.Key == key {
			return f.Candidates
		}
	}
	return nil
}

// printScaffoldError は WORKFLOW.md を書き換えられない理由を出し、終了コードを決める。
//
// **`continuo setup` 専用の文言を使う。**`continuo init` の文言をそのまま出すと、
// 叩いていないコマンドの名前が案内に出る。
//
// w: 出力先。
// result: scaffold が返した結果（パスだけ埋まっていることがある）。
// err: scaffold が返した非 nil のエラー。
// 戻り値: 終了コード 1。
func printScaffoldError(w io.Writer, result scaffold.Result, err error) int {
	switch {
	case errors.Is(err, scaffold.ErrNotFound):
		// **雛形を作るのは `continuo init` の仕事である。**setup は作らずに案内して止まる。
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrNotFound, pathOf(result, err)))
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrNotFoundRemedy))
	case errors.Is(err, scaffold.ErrHostInvalid):
		// **黙って github.com のカンバンを読みに行かない**（設計 3-86）。
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrHostInvalid, err))
	case errors.Is(err, scaffold.ErrKeysNotFound):
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrKeysNotFound, err))
	case errors.Is(err, scaffold.ErrKeysNotRewritable):
		// **書き換えずに止めたことを言う。**ここで黙って書くと、YAML として読めない
		// WORKFLOW.md ができあがったうえで「書き換えました」と出る。
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrKeysNotRewritable, err))
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrKeysNotRewritableRemedy))
	case errors.Is(err, scaffold.ErrWouldBreakConfig):
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrWouldBreakConfig, err))
	case errors.Is(err, scaffold.ErrDirNotFound):
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrDirNotFound, err))
	case errors.Is(err, scaffold.ErrNotADirectory):
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrNotADirectory, err))
	case errors.Is(err, scaffold.ErrSymlink):
		// symlink は辿らない。辿ると指定されたディレクトリの外にあるリンク先を書き換える。
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrSymlink, err))
	default:
		fmt.Fprintln(w, i18n.T(i18n.KeyCLISetupErrWriteFailed, err))
	}
	return 1
}

// pathOf は「WORKFLOW.md がありません」の文言に出すパスを決める。
//
// result: scaffold が返した結果。
// err: scaffold が返したエラー（パスを含む文言を持つ）。
// 戻り値: Result.Path が埋まっていればそれ、無ければエラーの文言。
func pathOf(result scaffold.Result, err error) string {
	if result.Path != "" {
		return result.Path
	}
	return err.Error()
}

// useLanguageFromConfig は WORKFLOW.md を読んで、画面に出す文言の言語を決め直す（設計 3-35）。
//
// **設定が主、環境変数 LANG が従である。**run が起動直後に環境変数から決めた言語を、
// 設定に書かれた `language` で上書きする。
//
// **設定を読めなくても止めない。**読めないこと自体は、それぞれのサブコマンドが自分の
// 文言で報告する（`continuo doctor` は検査結果の1件目として出す）。ここで読むのは
// 言語を決めるためだけであり、読めなければ環境変数から決めた言語のまま進む。
//
// path: 読む WORKFLOW.md の絶対パス。
func useLanguageFromConfig(path string) {
	loaded, err := config.Load(path)
	if err != nil {
		return
	}
	useLanguage(loaded.Config)
}

// useLanguage は検証済みの設定から、画面に出す文言の言語を決める（設計 3-35）。
//
// **`config.Load` が対応していない言語を先に弾いている**ので、ここへ来る値は
// 空文字・`auto`・資源のある言語のいずれかである。i18n.Resolve はそれ以外の値に対しても
// 既定の言語（i18n.DefaultLang）を返すので、決められないまま進むことはない。
//
// cfg: config.Load を通した設定。
func useLanguage(cfg config.Config) {
	lang, _ := i18n.Resolve(cfg.Language, os.Getenv)
	i18n.Use(lang)
}

// printDetection は、雛形の値をどう決めたかを人が読める形で出す（設計 3-32）。
//
// 記号は `continuo doctor` と同じものを使う。埋まったものは ✓、埋まらなかったものは !
// （雛形そのものは書けているので、✗ ではない）。
//
// w: 出力先。
// d: Detect が返した結果。
func printDetection(w io.Writer, d scaffold.Detection) {
	for _, f := range d.Fields {
		if f.Filled {
			fmt.Fprintln(w, i18n.T(i18n.KeyCLIInitDetectFilled, f.Key, f.Value, f.Reason))
		} else {
			fmt.Fprintln(w, i18n.T(i18n.KeyCLIInitDetectUnfilled, f.Key, f.Reason))
		}
		for _, c := range f.Candidates {
			fmt.Fprintln(w, i18n.T(i18n.KeyCLIInitDetectCandidate, c.Owner, c.Number, c.Title, c.URL))
		}
		// **埋まったときも案内を出す。**trust.repositories は埋めて終わりではなく、
		// **人間が要らない行を消して初めて意味を持つ**（設計 3-33）。
		// 埋まった場合に黙ると、その手順が誰にも伝わらない。
		for _, a := range f.Advice {
			fmt.Fprintln(w, i18n.T(i18n.KeyCLIInitDetectAdvice, a))
		}
	}
	if !d.AllFilled() {
		fmt.Fprintln(w, i18n.T(i18n.KeyCLIInitDetectPlaceholderNote))
	}
}

// trustInternalErrorExitCode は `continuo trust` が調査も登録も行えなかったときの終了コードである。
//
// **登録の対象が残っていること（1）と区別する。**スクリプトから「まだ承認していないものがある」と
// 「trust 自体が動けなかった」を言い分けられるようにする。
const trustInternalErrorExitCode = 3

// runTrust は `continuo trust` サブコマンドである（設計 3-33）。
//
// **`WORKFLOW.md` の `trust.repositories` に人間が列挙したリポジトリだけを対象に、
// `~/.claude.json` の `hasTrustDialogAccepted` を `true` にする。**
// **カンバンから自動で集めない。**カンバンは他人が編集できるので、そこから集めると
// issue を足せる人が信頼させるリポジトリを増やせてしまう。
//
// **`--dry-run` は信頼のダイアログの代わりである。**対象の `.claude/settings.json` の
// `permissions.allow` と `permissions.additionalDirectories`、`.mcp.json` の MCP サーバーを出す。
// **これが無いと、人間が中身を確かめる機会が消える。**登録するときも同じ一覧を先に出す。
//
// **人間に問い返さない。**対話するコマンドは `continuo setup` の1つに寄せてある。
//
// args: `continuo trust` に続く引数（--dry-run と、WORKFLOW.md のパスを0個か1個）。
// stdout / stderr: 出力先。要求内容と結果は stdout へ出す。
// 戻り値: 終了コード。0 は「登録した」または「登録するものが無かった」、
// **1 は登録の対象が残っている**（--dry-run のとき、または調べられなかったものがあるとき）、
// 2 は引数の指定が誤っている（--help / -h なら 0）、
// 3 は設定を読めない・`~/.claude.json` を読み書きできない。
func runTrust(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo trust", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dryRunFlag := fs.Bool("dry-run", false, i18n.T(i18n.KeyCLITrustFlagDryRun))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrTooManyPositional, len(positional), positional))
		return 2
	}

	var argPath string
	if len(positional) == 1 {
		argPath = positional[0]
	}

	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGetwd, err))
		return trustInternalErrorExitCode
	}
	path, err := config.ResolvePath(argPath, workDir)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrResolveConfigPath, err))
		return trustInternalErrorExitCode
	}
	loaded, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrLoadConfig, path, err))
		return trustInternalErrorExitCode
	}
	// **設定を読めたので、ここから先は設定の言語で出す**（設計 3-35）。
	useLanguage(loaded.Config)

	// **ホームディレクトリは os.UserHomeDir で引く。**`~/.claude.json` を書き換えるので、
	// 引けないまま既定値へ落とさない（別の場所を書き換えることになる）。
	homeDir, err := d.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrHomeDir, err))
		return trustInternalErrorExitCode
	}

	// **clone を引く相手も取ってくる相手も、接続先ホストである**（設計 3-86）。
	host := loaded.Config.Tracker.Provider.Host
	// **`claude.config_dir` を書いていれば、その設定ディレクトリの `.claude.json` に書く**（issue #369）。
	opts := trust.Options{
		Repositories:    loaded.Config.Trust.RepositoryNames(),
		HomeDir:         homeDir,
		Host:            host,
		ClaudeConfigDir: loaded.Config.Claude.ConfigDir,
	}
	// **`--dry-run` では clone を取りに行かない。**読むだけのつもりで叩いた人の
	// ディスクを無断で使わないため（設計 3-22 / 3-33）。
	if !*dryRunFlag {
		opts.FetchClone = workspace.GhqGetForHost(host)
		opts.OnFetch = func(repository string) {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLITrustFetchingClone, repository))
		}
		opts.OnFetched = func(clonePath string) {
			fmt.Fprintln(stdout, i18n.T(i18n.KeyCLITrustFetchedClone, clonePath))
		}
	}
	report, err := d.TrustPlan(context.Background(), opts)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrPlan, err))
		return trustInternalErrorExitCode
	}
	// **登録するときも、まず要求内容を出す。**`--dry-run` を叩かずに実行した人にも、
	// 何を許すことになったのかが同じ画面に残る。
	if err := trust.WriteRequirements(stdout, report); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrWriteRequirements, err))
		return trustInternalErrorExitCode
	}

	if *dryRunFlag {
		fmt.Fprintf(stdout, "\n%s\n", i18n.T(i18n.KeyCLITrustDryRunNote))
		if len(report.Pending()) > 0 || len(report.Problems()) > 0 {
			return 1
		}
		return 0
	}

	// **書き込むものがあるときだけ警告を出す。**毎回出すと、何も起きない実行でも
	// 警告が並び、本当に書き換えるときの一行が埋もれる。
	if len(report.Pending()) > 0 {
		fmt.Fprintf(stdout, "\n%s\n", i18n.T(i18n.KeyCLITrustWarnConcurrent, report.ClaudeConfigPath))
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLITrustWarnCloseClaude))
	}
	fmt.Fprintf(stdout, "\n")

	result, err := d.TrustApply(context.Background(), opts, report)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrApply, err))
		return trustInternalErrorExitCode
	}
	if err := trust.WriteApplyResult(stdout, result); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLITrustErrWriteResult, err))
		return trustInternalErrorExitCode
	}
	// 調べられなかったものと、書いたのに確認できなかったものは、まだ人間の手が要る。
	if len(report.Problems()) > 0 || len(result.VerifyProblems) > 0 {
		return 1
	}
	return 0
}

// runAllowKeychainAccess は `continuo allow-keychain-access` サブコマンドである。
//
// **Keychain へのアクセスを人間に1回だけ許可させるためにある。**macOS の Keychain は、
// 初めて読む実行ファイルに対して確認のダイアログを出す。**無人で走る continuo が
// そのダイアログに当たると、答える人がいないまま枠の判定の期限が切れる。**
// 人間が端末にいるうちに1回読んでおき、「常に許可」を選ばせるのがこのコマンドの仕事である。
//
// **読むのは項目の名前だけである。**トークンの値は画面にもログにも出さない
// （internal/ratelimit の ProbeKeychain）。
//
// **設定ファイルは読まない。**読む先は `rate_limit.token_source` の値によらず Keychain の
// 1項目に決まっており、WORKFLOW.md がまだ無い段階でも叩けたほうがよい。
//
// args: `continuo allow-keychain-access` に続く引数（**位置引数は受け付けない**）。
// stdout / stderr: 出力先。案内と結果は stdout へ、引数の誤りは stderr へ出す。
// 戻り値: 終了コード。**macOS 以外は 0**（何もしない）、読めたら 0、
// 読めなかった・期限内に返らなかったら 1、引数の指定が誤っていれば 2（--help / -h なら 0）。
func runAllowKeychainAccess(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo allow-keychain-access", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 0 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIAllowKeychainAccessErrTooManyPositional, len(positional), positional))
		return 2
	}

	// **macOS 以外では何もしない。**`security` はほかの OS に無く、
	// 「失敗した」と出すのは誤った案内になる（前提が違うだけである）。
	if d.GOOS != "darwin" {
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessNotDarwin, d.GOOS))
		return 0
	}

	// **読みに行く前に案内を出す。**ダイアログが出てから何を選べばよいかを探させない。
	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessBefore, ratelimit.KeychainService))
	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessBeforeDialog))

	// **人間がダイアログに答えるのを待つので、無人の経路より長い上限を使う**
	// （ratelimit.AllowAccessTimeout）。
	probe, err := d.ProbeKeychain(context.Background(), ratelimit.AllowAccessTimeout)
	switch {
	case errors.Is(err, ratelimit.ErrKeychainTimeout):
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessTimeoutHeadline, ratelimit.AllowAccessTimeout))
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessTimeoutHowTo))
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessTimeoutCauses))
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessTimeoutRemedy))
		return 1
	case err != nil:
		printKeychainFailure(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessErrHeadline, ratelimit.KeychainService, err))
		return 1
	case !probe.HasAccessToken:
		// **読めた項目は出す。**何が入っていたのかが分かると、人間は次に何を疑えばよいか判断できる。
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessFields, strings.Join(probe.Fields, ", ")))
		printKeychainFailure(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessNoAccessToken, ratelimit.KeychainService))
		return 1
	default:
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessOK, ratelimit.KeychainService))
		// **出すのは名前だけである。**値（トークン）は1つも出さない。
		fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIAllowKeychainAccessFields, strings.Join(probe.Fields, ", ")))
		return 0
	}
}

// printKeychainFailure は Keychain を読めなかったときの案内を、原因と対処つきで出す（設計 3-34b）。
//
// **1行だけ出して終わらない。**読んだ人が次に何をすればよいかを、確かめ方・よくある原因・
// 対処の3つで書く。
//
// w: 出力先。
// headline: 1行目（何が起きたか）。
func printKeychainFailure(w io.Writer, headline string) {
	fmt.Fprintln(w, headline)
	fmt.Fprintln(w, i18n.T(i18n.KeyCLIAllowKeychainAccessErrHowTo, ratelimit.KeychainService))
	fmt.Fprintln(w, i18n.T(i18n.KeyCLIAllowKeychainAccessErrCauses))
	fmt.Fprintln(w, i18n.T(i18n.KeyCLIAllowKeychainAccessErrRemedy))
}

// runDoctor は `continuo doctor` サブコマンドである（設計 3-32）。
//
// **前提を見出し語ごとに検査して、足りないものと直し方を出す。**検査の実体は internal/doctor に
// あり、ここが決めるのは引数の受け取り方・出力先・終了コードだけである。
//
// **1つ失敗しても残りを全部検査する。**そのため、この関数は途中で戻らない。
//
// **検査そのものに期限を付ける**（`doctor.DefaultTimeout`）。gh / ghq / herdr / GitHub を
// 叩くので、期限が無いと「前提を機械的に検査する」道具が固まって人間の手が止まる。
//
// args: `continuo doctor` に続く引数（WORKFLOW.md のパスを0個か1個）。
// stdout / stderr: 出力先。検査結果は stdout へ出す。
// 戻り値: 終了コード。**`✗` が1つでもあれば 1、`!` だけなら 0**（設計 3-32）。
// 引数の指定が誤っていれば 2（--help / -h なら 0）。
// **いまいるディレクトリを引けなかった場合・接続先の環境変数が不正な場合・
// 検査結果を書き出せなかった場合は 3**（`✗` があった場合の 1 と区別できるようにする）。
// `--missing-keys-patch` の終了コードは runDoctorMissingKeysPatch が決める。
func runDoctor(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// **差分だけを出す口を分ける。**検査結果に混ぜて出した差分は、見出し語の桁に
	// 揃えて字下げされるので、そのままでは `patch` に渡せない。
	// **人間が読む差分と、機械へ渡す差分の両方が要る**（設計 3-75）。
	patchFlag := fs.Bool("missing-keys-patch", false, i18n.T(i18n.KeyCLIDoctorFlagMissingKeysPatch))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorErrTooManyPositional, len(positional), positional))
		return 2
	}

	var argPath string
	if len(positional) == 1 {
		argPath = positional[0]
	}

	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGetwd, err))
		return doctorInternalErrorExitCode
	}
	// **設定ファイルの場所が決まらなくても検査は続ける。**場所が決まらないことは
	// 「設定ファイルを読めない」の一種であり、doctor はそれも記号で報告する対象である。
	path, err := config.ResolvePath(argPath, workDir)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorWarnPathUnresolved, err))
	}
	// **設定を読めたら、その言語で検査結果を出す**（設計 3-35）。読めなくても検査は続ける
	// （読めなかったこと自体が検査結果の1件目になる）。
	useLanguageFromConfig(path)

	// **差分だけを求められたら、検査は1つも行わない。**外部（gh / ghq / herdr /
	// GitHub）へ1回も出ずに、雛形と WORKFLOW.md の原文だけを突き合わせる。
	if *patchFlag {
		return runDoctorMissingKeysPatch(path, stdout, stderr)
	}

	// **接続先の差し替えは常駐プロセスと同じ環境変数で行う**（daemon.EnvGraphQLEndpoint）。
	// 空なら、設定の接続先ホストから導いた宛先を読む（読み取りだけである。設計 3-86）。
	// **常駐プロセスと同じ検査を通す。**ここへ `gh auth token` のトークンが送られるので、
	// 宛先を確かめずに使わない。
	endpoint := os.Getenv(daemon.EnvGraphQLEndpoint)
	if err := daemon.ValidateGraphQLEndpoint(endpoint); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGeneric, err))
		return doctorInternalErrorExitCode
	}

	// **検査が返らないまま人間を待たせない。**全体にも1項目にも上限を置く（doctor 側の既定）。
	ctx, cancel := context.WithTimeout(context.Background(), doctor.DefaultTimeout)
	defer cancel()

	report := d.DoctorRun(ctx, doctor.Options{
		ConfigPath:      path,
		GraphQLEndpoint: endpoint,
	})
	if err := report.Write(stdout); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorErrWriteReport, err))
		return doctorInternalErrorExitCode
	}
	return report.ExitCode()
}

// runDoctorMissingKeysPatch は `continuo doctor --missing-keys-patch` である（設計 3-75）。
//
// **雛形にあって WORKFLOW.md に書かれていない設定項目を足す差分だけを、
// 標準出力へそのまま出す。**検査は1つも行わず、外部へも1回も出ない。
//
// **`patch` にそのまま渡せる形にしてある。**`continuo doctor` が出す直し方の
// 1行が、この口をそのまま呼ぶ
// （`continuo doctor --missing-keys-patch <パス> | patch -p0 <パス>`）。
//
// **当てる相手をパイプの先の引数でも名指しする**（設計 3-75c）。差分の `---` の行は
// 絶対パスなので、**GNU patch はそれを「いまいるディレクトリの外」として捨てる。**
//
// **書かない。**書き換えるのは `patch` であり、continuo ではない。
// **利用者が当てる前に差分を読めるようにするため**で、`continuo setup` のように
// continuo が直接書き換える形にはしない。
//
// path: 読み込む WORKFLOW.md の絶対パス。
// stdout / stderr: 出力先。差分は stdout へ出す。
// 戻り値: 終了コード。**足す項目が1つも無ければ、何も出さずに 0 で終わる。**
// **WORKFLOW.md を読めない・front matter を切り出せない・差分を書き出せない場合は 3。**
// この口は検査をしないので、1（検査で `✗` があった）の意味を持たない。
func runDoctorMissingKeysPatch(path string, stdout, stderr io.Writer) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorErrMissingKeysPatch, err))
		return doctorInternalErrorExitCode
	}
	res, err := scaffold.MissingKeys(path, string(raw))
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorErrMissingKeysPatch, err))
		return doctorInternalErrorExitCode
	}
	if res.Patch == "" {
		return 0
	}
	if _, err := io.WriteString(stdout, res.Patch); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIDoctorErrMissingKeysPatch, err))
		return doctorInternalErrorExitCode
	}
	return 0
}

// runAbandon は `continuo abandon` サブコマンドである。
//
// **間違えて着手した issue を、着手する前の状態へ戻す。**worktree・pane・
// herdr の workspace・branch を消し、`--to` があれば Status をその値へ動かす。
// 段の中身は internal/abandon にあり、ここが決めるのは引数の受け取り方と終了コードだけである。
//
// **位置引数は `init` / `doctor` / `trust` と揃える。**1つ目が issue の URL、
// 2つ目が WORKFLOW.md のあるディレクトリ（省略すると、いまいるディレクトリ）である。
//
// **`--dry-run` を先に出せるようにしてある。**worktree と branch を消すコマンドで、
// 何が消えるかを見る手段が無いのは危ない。
//
// **`SIGINT` / `SIGTERM` で止まれるようにする。**段1 は pane が閉じるのを最大で
// `herdr.read_timeout_ms` の10倍だけ待つので、その間に人間が止められなければならない。
//
// args: `continuo abandon` に続く引数（--dry-run / --force / --to / --park と、
// issue の URL、WORKFLOW.md のあるディレクトリ）。
// stdout / stderr: 出力先。消すものの一覧は stdout へ出す。
// 戻り値: 終了コード。**0 は消した・消すものが無かった・`--dry-run` で見せ終わった**、
// **1 は何も消さずに止まったか、消す途中で失敗した**、
// 2 は引数の指定が誤っている（--help / -h なら 0）。
func runAbandon(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo abandon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// **使い方を自分で出す。**flag は自分が知っているフラグしか出さないので、
	// 既定のままだと `continuo abandon --help` に位置引数が1つも載らない。
	fs.Usage = func() {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIAbandonUsage))
		fs.PrintDefaults()
	}
	dryRunFlag := fs.Bool("dry-run", false, i18n.T(i18n.KeyCLIAbandonFlagDryRun))
	forceFlag := fs.Bool("force", false, i18n.T(i18n.KeyCLIAbandonFlagForce))
	toFlag := fs.String("to", "", i18n.T(i18n.KeyCLIAbandonFlagTo))
	parkFlag := fs.String("park", "", i18n.T(i18n.KeyCLIAbandonFlagPark))
	// **`--id` は消した**（issue #369）。abandon は、引数の WORKFLOW.md の親の `.continuo_state/` を読む
	// （常駐している側と同じ場所である）。
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) == 0 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIAbandonErrIssueURLRequired))
		return 2
	}
	if len(positional) > 2 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIAbandonErrTooManyPositional, len(positional), positional))
		return 2
	}

	issueURL := positional[0]
	var argPath string
	if len(positional) == 2 {
		argPath = positional[1]
	}

	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGetwd, err))
		return 1
	}
	path, err := config.ResolvePath(argPath, workDir)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrResolveConfigPath, err))
		return 1
	}
	// **設定を読めたら、その言語で出す**（設計 3-35）。読めなければ abandon 自身が
	// 「WORKFLOW.md を読めません」を出すので、ここでは環境変数から決めた言語のまま進む。
	useLanguageFromConfig(path)

	// **トークンを載せる前に接続先を確かめる。**abandon はカンバンの Status を読み書きするので、
	// 常駐プロセスと同じ検査を通す。
	//
	// **この検査が拒むのは平文の http だけである**（ループバック宛は通す。
	// daemon.ValidateGraphQLEndpoint を見よ）。**https ならどのホストでも通る**ので、
	// 「宛先が GitHub であること」の保証ではない。**環境変数を書き換えられる人は、
	// この検査を通る別の宛先へトークンを送れる。**それを防ぐのは環境変数の側の管理である。
	endpoint := os.Getenv(daemon.EnvGraphQLEndpoint)
	if err := daemon.ValidateGraphQLEndpoint(endpoint); err != nil {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIErrGeneric, err))
		return 1
	}

	// **人間が止められるようにする。**pane が閉じるのを待つあいだ、Ctrl+C で抜けられる。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return d.AbandonRun(ctx, abandon.Options{
		ConfigPath:      path,
		IssueURL:        issueURL,
		DryRun:          *dryRunFlag,
		Force:           *forceFlag,
		ToState:         *toFlag,
		ParkState:       *parkFlag,
		GraphQLEndpoint: endpoint,
		Out:             stdout,
		Err:             stderr,
	})
}

// doctorInternalErrorExitCode は `continuo doctor` が検査そのものを実施・報告できなかった
// ときの終了コードである。
//
// **`✗` があったこと（1）と、引数の誤り（2）のどちらとも別の値にする。**
// スクリプトから「前提が足りない」と「doctor 自体が動けなかった」を区別できるようにする。
const doctorInternalErrorExitCode = 3

// reorderArgs は、位置引数のあとに書かれたフラグを前へ寄せてから flag へ渡すための並べ替えである。
//
// **`git` も `docker` も `gh` も、フラグを後ろに書ける。**利用者はそちらに慣れているので、
// `continuo abandon <URL> --dry-run` を弾かずに受け付ける。Go の標準 flag は最初の
// 位置引数で解釈をやめてしまうため、**渡す前にこちらで並べ替える。**
//
// **並べ替えの規則は3つだけである。**
//
//  1. `-` で始まる引数はフラグ側へ、それ以外は位置引数側へ寄せる（`-` 単体は位置引数）
//  2. **`--` が現れたら、それ以降は全部位置引数として扱う**（一般的な作法）
//  3. **値を取るフラグの次の引数は、フラグの値として一緒に連れて行く**
//     （`--to "Ice Box"` の `Ice Box` を位置引数と取り違えない）
//
// **値を取るかどうかは fs に登録済みのフラグから引く**（flagTakesValue）。
// 「値を取るフラグの名前」の一覧を別に持たない。**知らないフラグはそのままフラグ側へ置く。**
// 「定義されていない」と落とすのは fs.Parse の仕事であり、ここで握り潰さない。
//
// fs: 並べ替えの対象。**フラグを登録し終えてから呼ぶこと**（登録前だと値を取るかを引けない）。
// args: サブコマンド名を除いた引数。
// 戻り値: フラグ・`--`・位置引数 の順に並べ替えた引数。
func reorderArgs(fs *flag.FlagSet, args []string) []string {
	flags := make([]string, 0, len(args)+1)
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		// `-` 単体は「標準入力」を指す引数として使われる慣習があり、フラグではない。
		if len(a) < 2 || !strings.HasPrefix(a, "-") {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		if flagTakesValue(fs, a) && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	// **`--` を必ず挟む。**挟まないと、`--` のあとに書かれた `-` で始まる位置引数が、
	// 並べ替えたあとの fs.Parse でフラグとして解釈し直される。
	return append(append(flags, "--"), positional...)
}

// flagTakesValue は、そのフラグが次の引数を値として取るかを返す。
//
// **bool のフラグだけが値を取らない。**flag パッケージは bool を
// `IsBoolFlag() bool` を持つ値として登録するので、それで見分ける。
//
// fs: フラグを登録し終えた FlagSet。
// arg: `-force` や `--to` のような、`-` で始まる引数そのもの。
// 戻り値: 次の引数を値として取るなら真。`--to=Ice Box` のように値が同じ引数に入っている場合と、
// fs が知らないフラグの場合は偽（後者は fs.Parse が「定義されていない」と落とす）。
func flagTakesValue(fs *flag.FlagSet, arg string) bool {
	name := strings.TrimLeft(arg, "-")
	if strings.ContainsRune(name, '=') {
		return false
	}
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !(ok && b.IsBoolFlag())
}

// parseErrorExitCode は flag.FlagSet.Parse が返したエラーを終了コードに直す。
//
// flag パッケージは `--help` / `-h` を受け取ると、使い方を出したうえで flag.ErrHelp を返す。
// これは利用者が意図して求めたものなので、引数の指定の誤り（終了コード 2）と同じ扱いにしない。
//
// err: fs.Parse が返した非 nil のエラー。
// 戻り値: flag.ErrHelp なら 0、それ以外（未知のフラグ、値の形式違いなど）は 2。
func parseErrorExitCode(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

// runMain は継続監視の本体である（設計 3-4 の「起動から復元までの順序」）。
//
// **結線の実体は internal/daemon にある。**ここが決めるのは、引数の受け取り方・
// ログの出力先・`SIGINT` / `SIGTERM` を受けるコンテキストの作り方・終了コードだけである
// （`package main` の非公開関数は test/ から呼べないため、実体を internal へ置く）。
//
// args: `continuo` に続く引数（--log-level / --port と、WORKFLOW.md のパスを0個か1個）。
// stdout / stderr: 出力先。
// 戻り値: 終了コード。0 は正常終了（SIGINT / SIGTERM での停止を含む）、
// **1 は起動できなかったか、巡回中に落ちた**（ログの文言で言い分ける）、
// 2 は引数の指定が誤っている。
func runMain(d Deps, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// **サブコマンドの一覧を出す。**
	//
	// flag は自分が知っているフラグしか出さないので、既定のままだと
	// `continuo --help` に `init` も `doctor` も載らない。**利用者は、何が使えるかを
	// 引数の一覧からしか知れない。**
	fs.Usage = func() {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIMainUsage))
		fs.PrintDefaults()
	}
	logLevelFlag := fs.String("log-level", "info", i18n.T(i18n.KeyCLIMainFlagLogLevel))
	// **`SPEC.md` 13.7 の「CLI `--port` overrides `server.port`」である。**
	// 既定値では区別が付かないので、渡されたかどうかは fs.Visit で見る
	// （`--port=0` は「OS に空きポートを選ばせる」という意味を持つ指定であり、
	// 「指定しなかった」と同じ扱いにしてはならない）。
	portFlag := fs.Int("port", 0, i18n.T(i18n.KeyCLIMainFlagPort))
	// **`--id` は消した**（issue #369）。別の continuo として動かすときは、別のディレクトリで起動する
	// （1つのディレクトリが1つの continuo である。状態は起動したディレクトリの `.continuo_state/` に置く）。
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return parseErrorExitCode(err)
	}
	var port *int
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			port = portFlag
		}
	})
	// **`--port` は `server.port` を上書きするので、同じ範囲で検査する。**
	//
	// **設定ファイル側だけを検査しても意味が無い**（`--port` が後から上書きする）。
	// ここで弾かないと、範囲外の値のまま常駐を始めて、待ち受けの段で初めて落ちる
	// （2026-08-21 にテストで発見。設計 6-2）。
	if port != nil && (*port < 0 || *port > 65535) {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIMainErrPortRange, *port))
		return 2
	}

	// **フラグは reorderArgs が前へ寄せ終えている。**ここに残るのは位置引数だけであり、
	// `-` で始まるものが残っていれば、それは `--` のあとに書かれた位置引数である。
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIMainErrTooManyPositional, len(positional), positional))
		return 2
	}

	var argPath string
	if len(positional) == 1 {
		argPath = positional[0]
	}

	// 認識できないログレベルを黙って info に落とすと、無人運用では
	// 「指定したつもりのレベルが効いていない」ことに誰も気づけない。必ず警告を出す。
	level, levelOK := logging.ParseLevel(*logLevelFlag)
	logger := logging.New(stderr, level)
	if !levelOK {
		logger.Warn("ログレベルの指定を認識できないため info として扱います",
			"log_level", *logLevelFlag,
			"accepted", "debug|info|warn|error")
	}

	workDir, err := os.Getwd()
	if err != nil {
		logger.Error("作業ディレクトリの取得に失敗しました", "error", err)
		return 1
	}

	path, err := config.ResolvePath(argPath, workDir)
	if err != nil {
		logger.Error("設定ファイルの場所を決められません", "error", err)
		return 1
	}

	// **SIGINT / SIGTERM で巡回を止める。**受けたあとの作法（巡回を止め・hook の受け口を
	// 閉じ・turn ループの終了を待つ・**pane は閉じない**）は internal/daemon が持つ。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// **1回目で待たせる理由を出し、2回目で即座に終わらせる。**
	// **既定の動作へ戻すやり方は使わない**（戻る先が「無視」になりうる。
	// 理由は daemon.WatchInterrupt にある）。
	stopWatch := daemon.WatchInterrupt(logger, d.ForceExit)
	defer stopWatch()

	// **設定を読めたら、その言語で出す**（設計 3-35）。読めなければ daemon.Run が
	// 起動できない理由をログに出すので、ここでは環境変数から決めた言語のまま進む。
	useLanguageFromConfig(path)

	fmt.Fprintln(stdout, i18n.T(i18n.KeyCLIMainStarting, path))
	if err := d.DaemonRun(ctx, daemon.Options{
		ConfigPath: path,
		Logger:     logger,
		Port:       port,
	}); err != nil {
		// **起動できなかったのか、動いていたものが落ちたのかを言い分ける。**
		// 無人運用のログを後から読む人間が、起動失敗と実行中の異常終了を取り違えないようにする。
		if errors.Is(err, daemon.ErrStartup) {
			logger.Error("continuo を起動できません", "error", err)
		} else {
			logger.Error("continuo が異常終了しました（起動は済んでいました）", "error", err)
		}
		return 1
	}
	logger.Info("continuo を終了しました")
	return 0
}

// runStatusline は `continuo statusline` サブコマンドである（issue #284）。
//
// **人間が直接叩くものではない。**continuo が issue ごとの設定ファイルと statusline取得用の
// 設定ファイルの `statusLine` に書き、Claude Code がステータスラインを描き直すたびに実行する。
// 標準入力の使用率を `--socket` の `sl.sock` へ1行で送り、そのあと利用者のステータスラインへ転送する。
// **転送先が無ければ固定の1行 `continuo`、あれば転送した出力を出す**（設計 3-84）。
// 転送先は環境変数 `CONTINUO_STATUSLINE_COMMAND` から読み、`statuslineclient.Run` へ引数で渡す
// （continuo が着手のときに issue ごとの設定ファイルの `env` へ書く。テストが実行した環境に
// 左右されないよう、Run の中では読まない）。
//
// **どんな失敗でも終了コード 0 で終える。**引数が読めないときは、何も送らず転送もせずに固定の1行を出す。
// **使うフラグは `--socket` だけである。**フラグを足したり名前を変えたりすると、新しい本体が
// 書いた設定ファイルを古い実行ファイルが読めなくなる（hook と同じく、描き直すたびに実行ファイルを
// exec する約束である）。
//
// args: `statusline` より後ろの引数。
// stdin: ステータスラインの入力。
// stdout: ステータスラインの出力先。
// 戻り値: 終了コード。いつも 0。
func runStatusline(args []string, stdin io.Reader, stdout io.Writer) int {
	fs := flag.NewFlagSet("continuo statusline", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	socketFlag := fs.String("socket", "", "")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil || *socketFlag == "" || !filepath.IsAbs(*socketFlag) {
		fmt.Fprintln(stdout, statuslineclient.Output)
		return 0
	}
	return statuslineclient.Run(stdin, stdout, *socketFlag, os.Getenv(statuslineclient.EnvForwardCommand))
}

// runHook は `continuo hook` サブコマンドである（設計 3-2）。
//
// 標準入力の hook の JSON を hook 受け口の socket へ1行で転送し、本体の応答を待たずに終わる。
// socket へ繋がらなければ --pending-dir の下へ逃がす（設計 3-19）。実体は
// internal/hookclient にあり、ここが決めるのは引数の受け取り方と、標準エラーへ出す文言だけである。
//
// **どの経路でも終了コードは 0 にする。**continuo が落ちていても、逃がし先へ書けなくても、
// エージェントを止めないためである。引数の指定が誤っている場合だけ 1 を返す。
// **2 を返してはならない。**Claude Code は hook の終了コード 2 を「その操作を止めろ」の
// 合図として扱うため、Stop hook で 2 を返すとエージェントが止まれなくなる。
//
// **標準出力へ書くのは1つの場合だけである**（issue #274。設計 3-25）。転送できた `Stop` の
// `last_assistant_message` に、取り得る値に無い表明が在るときに、差し戻しの JSON を1行書く
// （`writeStopBlock`）。**それ以外は1バイトも書かない。終了コードはどちらでも 0 である。**
//
// args: `continuo hook` に続く引数（--socket / --pending-dir）。
// stdin: hook の JSON の入力元。
// stdout: 差し戻しの JSON の出力先。
// stderr: 出力先。転送できなかった理由をここへ出す。
// **`--socket` と `--pending-dir` は絶対パスでなければ受け付けない。**hook の cwd は
// worktree なので（設計 1-5）、相対パスを受けると逃がし先が worktree の中に掘られ、
// continuo は `.continuo_state/issues/` の下しか走査しないので**永久に読まれない。**
// 受け口の側（`hookserver.New`）も同じ理由で絶対パスを要求している。
//
// 戻り値: 終了コード。--help / -h なら 0、引数の指定が誤っていれば 1、それ以外は常に 0。
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("continuo hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socketFlag := fs.String("socket", "", i18n.T(i18n.KeyCLIHookFlagSocket))
	pendingDirFlag := fs.String("pending-dir", "", i18n.T(i18n.KeyCLIHookFlagPendingDir))
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if len(fs.Args()) > 0 {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookErrPositional, fs.Args()))
		return 1
	}
	if *socketFlag == "" {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookErrSocketRequired))
		return 1
	}
	// --pending-dir も必須にする。指定が落ちていると continuo が落ちている間の hook が
	// socket にも逃がし先にも残らず、設計 3-19 の逃がし先が丸ごと無効になる。
	// 設定ファイルのテンプレートの書き間違いを、hook 側で黙って見逃さない。
	if *pendingDirFlag == "" {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookErrPendingDirRequired))
		return 1
	}
	if !filepath.IsAbs(*socketFlag) {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookErrSocketAbs, *socketFlag))
		return 1
	}
	if !filepath.IsAbs(*pendingDirFlag) {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookErrPendingDirAbs, *pendingDirFlag))
		return 1
	}

	result := hookclient.Forward(hookclient.Config{
		SocketPath: *socketFlag,
		PendingDir: *pendingDirFlag,
		Stdin:      stdin,
	})

	if result.Truncated {
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookTruncated))
	}
	switch result.Outcome {
	case hookclient.OutcomeSpilled:
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookSpilled, result.PendingPath, result.Err))
	case hookclient.OutcomeDropped:
		fmt.Fprintln(stderr, i18n.T(i18n.KeyCLIHookDropped, result.Err))
	}
	writeStopBlock(stdout, result, *pendingDirFlag)
	return 0
}

// stopBlockOutput は、`Stop` hook が差し戻すときに標準出力へ返す JSON である（issue #274）。
//
// Claude Code は `decision` が `block` の `Stop` hook を受けると、turn を終わらせずに、
// `reason` を指示としてエージェントへ渡す。
type stopBlockOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// writeStopBlock は、転送した `Stop` の表明を調べ、値が決まり以外なら差し戻しの JSON を
// 標準出力へ1行書く（issue #274 の経路1。設計 3-25）。
//
// **差し戻すとき以外は、標準出力へ1バイトも書かない。**いままでの `continuo hook` と
// 同じ出力のままにする。
//
// **転送できたときだけ調べる**（`result.Line` が入っているとき）。転送は呼び出し側が
// 先に済ませているので、ここで何が起きても turn の終わりの通知は本体へ届いている。
//
// **JSON は全部組み立ててから1回で書く。**書きかけの JSON を標準出力に残さない。
//
// **`recover` で包む。**Go の panic は終了コード 2 になり、`Stop` hook の 2 は
// 「その操作を止めろ」と読まれて、エージェントが turn を終えられなくなる。
// 落ちたら何も書かずに戻り、呼び出し側が 0 を返す。
//
// stdout: 標準出力。
// result: 転送の結果。
// pendingDir: `--pending-dir` に渡された絶対パス。
func writeStopBlock(stdout io.Writer, result hookclient.Result, pendingDir string) {
	defer func() { _ = recover() }()
	if len(result.Line) == 0 {
		return
	}
	decision := hookclient.CheckStop(result.Line, pendingDir)
	if !decision.Block {
		return
	}
	out, err := json.Marshal(stopBlockOutput{Decision: "block", Reason: decision.Reason})
	if err != nil {
		return
	}
	_, _ = stdout.Write(append(out, '\n'))
}
