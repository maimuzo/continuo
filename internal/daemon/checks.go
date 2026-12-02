package daemon

import (
	"context"
	"log/slog"
	"time"

	"github.com/maimuzo/continuo/internal/claudedir"
	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/fsprobe"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/tracker"
)

// runStartupChecks は起動時の検査を全部通す（設計 3-6）。
//
// **1つでも失敗したら起動を止める。**無言で止まる経路が多いので、ここで全部潰す。
//
//	書ける場所があるか              … **ホームが read-only なら着手のたびに落ちる**（issue #11）
//	claude.config_dir のログイン    … **`.claude.json` が無いと信頼の検査が1件も通らない**（issue #369）
//	gh が使えるか                  … エージェントが `gh issue comment` でコメントを書く（5-3）
//	gh auth status の scope        … `project` が無いとカンバンを読めない
//	herdr の socket と protocol     … 通信できない
//	Status の選択肢名が設定と一致するか … **合わないと GraphQL がエラーを出さずに 0 件を返し、
//	                                 キューが永久に止まる**
//
// **設定ファイルの未知キーと不正値は `config.Load` が既に見ている。**
//
// **ここで落ちても pane を閉じてはならない**（呼び出し側の責任。設計 3-4）。
// この関数は pane を1つも触らない。
//
// **リポジトリの信頼登録はここでは検査しない**（設計 3-6）。対象リポジトリの集合は
// カンバンを読むまで確定しないので、dispatch の直前に issue ごとに検査する。
//
// **外向きの呼び出しには必ず期限を与える。**`gh` の起動・herdr の socket・GitHub の
// GraphQL はどれも応答が返らないことがあり、期限が無いと**起動が無言で止まる**
// （復元にも巡回にも進まない）。
//
// ctx: 呼び出しに適用するコンテキスト。
// cfg: 検証済みの設定。
// d: 組み立て済みの依存。
// timeout: この関数全体の上限。0 以下なら DefaultStartupCheckTimeout を使う。
// logger: ログの出力先。
// 戻り値: いずれかの検査に落ちた場合のエラー。
func runStartupChecks(
	ctx context.Context,
	cfg config.Config,
	d *deps,
	timeout time.Duration,
	logger *slog.Logger,
) error {
	if timeout <= 0 {
		timeout = DefaultStartupCheckTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// **書けなければならない場所に、実際に書いて確かめる**（issue #11）。
	//
	// **doctor と同じ関数（fsprobe）を呼び、落ち方だけを変える。**doctor は記号で並べ、
	// 起動はここで止める。**外へ出る検査より先に置く。**ホームが read-only なら、
	// gh も herdr もカンバンも全部通ったうえで、着手のたびに落ち続けることになる。
	if err := fsprobe.CheckWritablePlaces("", cfg.Workspace.Root); err != nil {
		return i18n.Errorf(i18n.KeyDaemonRunStartupChecksNotWritable, err)
	}
	logger.Info("書けなければならない場所に書けることを確かめました", "workspace_root", cfg.Workspace.Root)

	// **`claude.config_dir` を書いていれば、その設定ディレクトリでログインを済ませたかを確かめる**（issue #369）。
	// `.claude.json` が無いまま動くと、信頼の検査と statusline取得の clone 選びが1件も通らず、issue が1件も始まらない。
	// 止めて、使う前の4つの手順（ログイン → 設定 → `continuo trust` → 起動）を案内する。書いていなければ何もしない。
	if err := claudedir.CheckLoggedIn(cfg.Claude.ConfigDir); err != nil {
		return err
	}

	if err := tracker.CheckGHAvailable(); err != nil {
		return err
	}
	if err := tracker.CheckGHProjectScope(ctx, cfg.Tracker.Provider.Host, nil); err != nil {
		return err
	}
	logger.Info("gh の認証と scope を確かめました", "scope", "project",
		"host", tracker.NormalizedHost(cfg.Tracker.Provider.Host))

	ping, err := d.Herdr.CheckProtocol(ctx, cfg.Herdr.Protocol)
	if err != nil {
		return i18n.Errorf(i18n.KeyDaemonRunStartupChecksHerdrUnreachable, err)
	}
	logger.Info("herdr の socket に到達しました", "protocol", ping.Protocol)

	if err := d.Tracker.Bootstrap(ctx, cfg.Tracker); err != nil {
		// **接続先が github.com でないときは、`continuo doctor` へ案内する**（設計 3-86）。
		// スキーマの照会は doctor にしか置いていない（人間の決定。issue #86）。
		// GitHub Enterprise Server 3.19 以下では Bootstrap が GraphQL の誤りで落ちるので、
		// 「Status の選択肢名が一致しません」だけを出すと、利用者は Status の名前を直しに行く。
		// **`<名前>.ghe.com` の接続先では、版に触れない。**GitHub が運営していて、利用者は版を上げられない
		// （`continuo doctor` の直し方と同じ分け方。internal/doctor の schemaUnsupported）。
		if host := tracker.NormalizedHost(cfg.Tracker.Provider.Host); host != config.DefaultHost {
			if tracker.IsTenancyHost(host) {
				return i18n.Errorf(i18n.KeyDaemonRunStartupChecksBootstrapFailedOnTenancy, host, err)
			}
			return i18n.Errorf(i18n.KeyDaemonRunStartupChecksBootstrapFailedOnHost, host, err)
		}
		return i18n.Errorf(i18n.KeyDaemonRunStartupChecksStatusOptionMismatch, err)
	}
	return nil
}
