// Package config は WORKFLOW.md（front matter + 本文）を読み込み、検証し、
// 環境変数・チルダの展開まで済ませた設定を提供する。
//
// front matter のキー構成は docs/plans/continuo_design.md の 5-2 を正とする。
// キー名を変えるときは必ずその節も合わせて直すこと。
package config

// Config は WORKFLOW.md の front matter をパースした結果である。
// フィールドは docs/plans/continuo_design.md の 5-2 に定義された YAML キーと1対1に対応する。
// 各サブ構造体のコメントも同じ節の説明をそのまま転記している。
type Config struct {
	// Tracker は GitHub Projects v2 のカンバンをどう見るかを決める（SPEC.md 5.3 由来。名前は変えない）。
	Tracker TrackerConfig `yaml:"tracker"`
	// Polling は巡回の間隔を決める。
	Polling PollingConfig `yaml:"polling"`
	// Workspace は worktree の置き場所と身元ファイルの名前を決める。
	Workspace WorkspaceConfig `yaml:"workspace"`
	// WorkspaceHooks は worktree のライフサイクルに沿って呼ぶ外部コマンドを決める。
	// 仕様の hooks（SPEC.md 5.3）を Claude Code の hook と混同しないよう改名してある（設計 8-1）。
	WorkspaceHooks WorkspaceHooksConfig `yaml:"workspace_hooks"`
	// Agent は同時実行数・turn 数・引き継ぎ回数の上限を決める。
	Agent AgentConfig `yaml:"agent"`
	// Claude は Claude Code の起動方法を決める（仕様の codex セクションの全面差し替え。設計 8-1）。
	Claude ClaudeConfig `yaml:"claude"`
	// Herdr は herdr の socket API との接続方法・待ち時間と、worktree の作り方を決める
	// （仕様に対応物が無い独自区分）。
	Herdr HerdrConfig `yaml:"herdr"`
	// Naming は識別子の正規化の挙動を決める（3-7）。
	Naming NamingConfig `yaml:"naming"`
	// Cleanup は worktree と branch の後始末の挙動を決める（3-9）。
	Cleanup CleanupConfig `yaml:"cleanup"`
	// RateLimit は Claude Code のレートリミット待機の挙動を決める（3-27。仕様の範囲外）。
	RateLimit RateLimitConfig `yaml:"rate_limit"`
	// Trust はリポジトリの信頼確認をどう扱うかを決める（3-11 / 4-3）。
	Trust TrustConfig `yaml:"trust"`
	// Restart は再起動時に孤児となった実行中 issue をどう扱うかを決める（3-4）。
	Restart RestartConfig `yaml:"restart"`
	// Server は任意の HTTP ダッシュボードの起動を決める（SPEC.md 13.7 の任意拡張）。
	Server ServerConfig `yaml:"server"`
	// Language は画面に出す文言の言語である（3-35）。
	// "auto" なら環境変数 LANG から決める。"ja" / "en" を直接書いてもよい。
	// **設定が主、環境変数が従である。**ここに書いた値は環境変数より優先する。
	// **どちらでも決まらなければ英語になる。**日本語で使うなら "ja" と書くこと。
	Language string `yaml:"language"`
}

// TrackerProviderCommentsConfig は GitHub からコメントをどう取ってくるかを決める。
//
// **ここに置くのは GitHub 固有の制約に縛られる項目だけである。**取得の件数と並び順は
// GitHub の GraphQL の connection（first の上限が 100）に縛られる。
// マーカーは GitHub 固有ではないので TrackerCommentsConfig（tracker.comments）に置く。
//
// 読むのは「エージェントがコメントを書いたかどうかを判別するため」であって、
// プロンプトへ渡すためではない（設計 3-29）。issue の中身はプロンプトに埋め込まず、
// エージェントが gh の JSON 出力で自分で読む（設計 3-72。テキスト表示は使わせない）。
// **例外は1つだけある。**信頼できる人間のコメントだけを、最初のメッセージの末尾に付けて渡す
// （`agent.relay_trusted_comments`。設計 3-85）。それは別の問い合わせで読み、この設定は使わない。
//
// **取得そのものを止める設定は持たない。**取得しないと、成功した run も
// 「エージェントがコメントを書いていない」と判定されて failure_state へ落ちる。
type TrackerProviderCommentsConfig struct {
	// Max は取得する件数の上限である。
	Max int `yaml:"max"`
	// Order は並び順である。想定する値は "oldest_first" のみ。
	Order string `yaml:"order"`
}

// TrackerCommentsConfig は continuo とエージェントのあいだのコメントの取り決めである。
//
// **GitHub 固有ではない。**どのトラッカーを相手にしても、continuo は「先頭に印がある
// コメント」でエージェントの発言と自分の発言を見分ける。だから provider の下ではなく
// tracker の直下に置く。
type TrackerCommentsConfig struct {
	// Marker はエージェントが書くコメントの先頭に必ず書かせる固定の印である（2-2）。
	Marker string `yaml:"marker"`
	// SelfMarker は continuo 自身が書くコメントの印である。次の turn の入力からはこの印のコメントを外す。
	SelfMarker string `yaml:"self_marker"`
}

// TrackerProviderConfig は GitHub Projects v2 アダプタが所有する設定である。
// 仕様はこの中身を規定しないので、continuo 独自の構造で持つ。
type TrackerProviderConfig struct {
	// Host は接続先の GitHub のホスト名である（設計 3-86）。既定は "github.com"。
	//
	// **GitHub Enterprise を使うときに書き換える。**自社のサーバ（GitHub Enterprise Server）なら
	// そのホスト名、GitHub が運営する版なら `<名前>.ghe.com` を書く。
	// **continuo 自身の GraphQL・continuo が起こす `gh` と `ghq`・エージェントが叩く `gh` の
	// 宛先を、全部この1つから決める。**
	//
	// **走っている最中には読み直さない**（`internal/config/reload.go` の読み直す項目に入れていない）。
	// 変えたら continuo を再起動する。
	Host string `yaml:"host"`
	// Owner は project を所有する GitHub organization / user 名である。
	Owner string `yaml:"owner"`
	// ProjectNumber は project #3 のような番号である。
	ProjectNumber int `yaml:"project_number"`
	// StatusField はカンバン上の Status フィールドの名前である。
	StatusField string `yaml:"status_field"`
	// TokenSource は continuo 自身がカンバンを読むための認証の取り方である。"gh_auth" か "env" のどちらか。
	TokenSource string `yaml:"token_source"`
	// TokenEnv は TokenSource が "env" のときだけ使う、トークンを格納した環境変数名である。
	TokenEnv string `yaml:"token_env"`
	// Comments は GitHub からコメントを取ってくるときの件数と並び順である。
	Comments TrackerProviderCommentsConfig `yaml:"comments"`
	// Handoff は同じカンバンを複数の機械で持ち回るときの取り決めである（設計 3-77 / 3-77b / 3-77c）。
	Handoff TrackerProviderHandoffConfig `yaml:"handoff"`
}

// TrackerProviderHandoffConfig は、同じカンバンを複数の機械が見張るときに
// 「どの機械が1件を処理するか」を決めるための設定である（設計 3-77 / 3-77b / 3-77c）。
//
// **担当は issue の担当者（assignee）で持ち、期限は hold のコメントで持つ。**
// カンバンに新しい欄は足さない。
//
// **1台でしか動かしていなくても、この設定は効く。**担当者のいない issue には必ず入札の
// コメントを1件書き、締め切りを待ってから自分を担当者に加える。
// **待ちたくない場合は BidWindowMs を 0 にする**（締め切りを待たずに勝者を決める）。
type TrackerProviderHandoffConfig struct {
	// BidWindowMs は入札を締め切るまでの待ち時間（ミリ秒）である。**既定は3分。**
	//
	// **数えはじめるのは「入札が1件も無い issue へ最初の入札が入った時刻」である**
	// （その issue のいちばん古い入札のコメントの時刻）。**自分が書いた時刻ではない。**
	// 同じコメントの列を読んだ機械は同じ締め切りに行き着くので、勝者も一致する。
	//
	// **巡回の間隔（`polling.interval_ms`。既定30秒）より十分長く取ること。**
	// 位相がずれている機械も、締め切りまでに6回は巡回できる。
	BidWindowMs int `yaml:"bid_window_ms"`
	// IdleTimeoutMs は、担当者の最後の進捗報告からこれだけ経つと担当を外す長さ（ミリ秒）である。
	// **既定は18時間。**
	//
	// **数えるのは `ProgressMarker` の印が付いたコメントの最終更新日時である**（設計 5-3k）。
	// **担当者が書いたコメント全部ではない。**エージェントも continuo も人間も同じ
	// GitHub アカウントで投稿するので、全部を数えると**人間が無関係なコメントを1件書いただけで
	// 時計が18時間先へ延び、黙り込んだエージェントを永久に見つけられなくなる。**
	//
	// **印の付いたコメントが1件も無いあいだは、担当を取った時刻（hold のコメント）から数える。**
	// 進捗を書き続けている機械は担当を外されないので、hold のコメントは1件で足りる。
	//
	// **18時間の意味。**終業時に機械を落とした人が翌朝に再開すれば、そのまま続けられる長さである。
	IdleTimeoutMs int `yaml:"idle_timeout_ms"`
	// ProgressIntervalMs は、エージェントに進捗報告を書かせる間隔（ミリ秒）である。**既定は1時間。**
	//
	// **この値は continuo が使うのではなく、送る文面へ埋めてエージェントへ渡す**
	// （設計 5-3n。`{{.progress_interval_minutes}}`）。
	// **エージェントが実際にその間隔で書くかは、エージェント次第である。**
	// continuo が測っているのは `IdleTimeoutMs` のほうだけである。
	//
	// **`IdleTimeoutMs` より短くすること。**長いと、エージェントが指示どおりに書いていても
	// **書く前に担当が外れる。**検査で弾く。
	//
	// **0 以下にはできない。**0 にすると「間隔0分ごとに書け」という文面が送られる。
	// 進捗報告そのものをやめさせたい利用者は、本文でそう書けばよい。
	ProgressIntervalMs int `yaml:"progress_interval_ms"`
	// RecheckIntervalMs は、走っている最中に担当を確かめ直す間隔（ミリ秒）である。**既定は1時間。**
	//
	// **担当が自分でなくなっていたら、その turn の終わりで止める。push しない**（設計 3-77c）。
	// **0 以下なら確かめ直さない。**
	RecheckIntervalMs int `yaml:"recheck_interval_ms"`
	// FiveHourMarginPercent は5時間の枠のうち、人間が自分で使うぶんとして残しておく割合（%）である
	// （continuo は使わない）。
	//
	//	5時間余裕値 = 100 − 5時間の使用率 − FiveHourMarginPercent
	//
	// **余裕値が 0 以下になったら入札しない**（処理する余裕が無いという意味である）。
	// **1以上なら、走っている run も切り上げさせて `failure_state` へ戻し、担当が自分の issue にも着手しない**
	// （issue #262。設計 3-27a）。**0 の期間では切り上げない**（使用率100%まで使う）。
	// **0 も含めるのは人間の決定である**（2026-09-06。issue #173）。マージンをちょうど食い潰した
	// 状態から着手すると、人間のための取り置きへ食い込む。
	FiveHourMarginPercent int `yaml:"five_hour_margin_percent"`
	// WeeklyMarginPercent は1週間の枠のうち、人間が自分で使うぶんとして残しておく割合（%）である
	// （continuo は使わない。issue #262）。**1以上なら、走っている run も切り上げさせ、担当が自分の issue にも着手しない。**
	// 行き先は `failure_state` だが、リセットまでが `rate_limit.weekly_wait_limit_minutes` を超えるなら担当を手放す（設計 3-27a）。
	//
	//	1週間余裕値 = 100 − 1週間の使用率 − WeeklyMarginPercent
	//
	// **1週間の使用率は、1週間全体の枠とモデル別の枠のうち、いちばん大きいものを採る。**
	// **モデル別の枠は最初から返ってくる**（issue #199）。使っていなければ使用率0で返るので、
	// 最大を採れば、使っていない枠は自動的に判定へ効かない。
	WeeklyMarginPercent int `yaml:"weekly_margin_percent"`
	// WeeklyMarginPercentByDaysUntilReset は、1週間の枠のリセットまでの残り日数ごとに
	// `WeeklyMarginPercent` を上書きする表である（issue #324）。**キーは残り日数（1〜7）、値は %。**
	//
	// **残り日数は、その1週間の枠の `resets_at` までの残りを24時間単位で切り上げた数である**
	// （`handoff.DaysUntilReset`）。今が金曜 03:00 で、リセットが金曜 09:00 なら、残り6時間なので 1 を使う。
	// **全体の枠（`weekly_all`）とモデル別の枠（`weekly_scoped`）は、それぞれ自分のリセット時刻で数える**
	// （`handoff.Margins.WeeklyFor`）。
	//
	// **書いていない日と、その枠のリセット時刻が分からないとき**（写しが無い・`resets_at` が null・
	// `rate_limit.source: none`）は `WeeklyMarginPercent` を使う。**書かなければ nil で、今までどおりである。**
	//
	// **キーは 1〜`MaxWeeklyMarginDaysUntilReset`、値は0以上100未満**（`validateHandoff`）。
	//
	// **リセット時刻はアカウントごとに違う。**同じ表を書いた機械どうしでも、同じ瞬間のマージンは
	// リセットの近い機械ほど小さくなりうる。リセットの近い機械に使い切らせるのが、この表の狙いである。
	//
	// **値の無い日の行（`1:` だけ）は起動しない**（`WeeklyMarginTable` の `UnmarshalYAML`）。
	WeeklyMarginPercentByDaysUntilReset WeeklyMarginTable `yaml:"weekly_margin_percent_by_days_until_reset"`
	// OnAssigneeGate は、担当者が付いていて着手できないとき（1人でも2人以上でも）の扱いである
	// （issue #134 / #136 / #140）。想定する値は
	// OnAssigneeGateWarnAndComment（既定）と OnAssigneeGateWarnOnly の2つだけである。
	//
	// **名前に `human` を入れていない。**この設定は案内を投稿する直前の1箇所で見るので、
	// **人間が付けた担当（1人）と、担当者が2人以上の両方に効く。**
	//
	// **記録とダッシュボードには一切効かない。**`warn_only` にしても
	// WARN の1行とダッシュボードの表はそのまま出る。止まるのは issue への書き込みだけである。
	OnAssigneeGate string `yaml:"on_assignee_gate"`
}

// MaxWeeklyMarginDaysUntilReset は、`weekly_margin_percent_by_days_until_reset` のキー（リセットまでの残り日数）の
// 最大である（issue #324）。1週間の枠の残りは7日を超えない。**この1か所が持つ。**`internal/handoff` の
// `MaxDaysUntilReset` もこれを使う（config は handoff を読めないので、こちらに置く）。
const MaxWeeklyMarginDaysUntilReset = 7

// OnAssigneeGateWarnAndComment は、担当者が付いていて着手できないときに
// WARN を出し、issue へも1回だけ書く値である（issue #134 / #136 / #140）。**既定である。**
const OnAssigneeGateWarnAndComment = "warn_and_comment"

// OnAssigneeGateWarnOnly は、WARN とダッシュボードには出すが、
// issue へは1バイトも書かない値である（issue #134 / #136 / #140）。
const OnAssigneeGateWarnOnly = "warn_only"

// TrackerConfig は GitHub Projects v2 のカンバンをどう見るかを決める。
type TrackerConfig struct {
	// Kind はトラッカーの種別である。想定する値は "github_projects_v2" のみ。
	Kind string `yaml:"kind"`
	// Provider は GitHub Projects v2 アダプタ固有の設定である。
	Provider TrackerProviderConfig `yaml:"provider"`
	// Comments は continuo とエージェントのあいだのコメントの取り決めである（マーカー）。
	Comments TrackerCommentsConfig `yaml:"comments"`
	// RequiredLabels は dispatch の条件になる必須ラベルである。空なら制約なし。
	RequiredLabels []string `yaml:"required_labels"`
	// ActiveStates は「作業中の状態」である。In Progress を必ず含めること（3-10）。
	ActiveStates []string `yaml:"active_states"`
	// TerminalStates は「完了」を意味する状態である。In Review を含めてはならない（3-9 / 3-10）。
	TerminalStates []string `yaml:"terminal_states"`
	// RunningState は dispatch したときに書き込む先の状態である（設計 3-16 の段2）。
	// active_states に含まれている必要がある。含まれていないと、dispatch した直後に
	// 自分の worker を候補から外してしまう（設計 3-10）。
	RunningState string `yaml:"running_state"`
	// DispatchState は取り残された issue を戻す先の状態である。
	DispatchState string `yaml:"dispatch_state"`
	// FailureState は打ち切り・失敗のときに落とす先の状態である（4-1）。
	FailureState string `yaml:"failure_state"`
	// DirectChatState は「人間が pane で直接エージェントと話している」状態である（3-83）。
	//
	// **この Status のあいだ、continuo はその run に手を出さない。**turn を送らず、
	// 表明（`status_signal_prefix` の1行）も読まず、Status も動かさず、stall 検知の
	// 対象にもせず、**pane を閉じず worktree も消さない。**
	// `active_states` へ戻すと、**同じ pane・同じセッションのまま**続きの指示を送る。
	//
	// **既定は `"Direct Chat"` である。**標準機能なので、既定に名前が入っている。
	// **空にすると、この機能は一切効かない。**
	//
	// **この名前だけは、カンバンに実在することを起動時に要求しない**
	// （`RequiredBoardStates` が `KnownStates` から差し引く）。**要求すると、
	// その選択肢をまだ作っていない全利用者の continuo が起動しなくなる。**
	// **綴りの取り違えは起動時には捕まらない。**`continuo doctor` の
	// `Status の名前` が `!` で知らせる。
	//
	// **`active_states` / `terminal_states` / `running_state` / `dispatch_state` /
	// `failure_state` / `status_signal_map` の遷移先 / `cleanup.on_states` と
	// 重ならないことを `Validate` が起動前に要求する**（3-83）。
	// **`automated_state_rewrite` のキーとの重なりは、既存の検査が先に弾く**
	// （`validateAutomatedStateRewrite`。`KnownStates` に入った名前はキーにできない）。
	DirectChatState string `yaml:"direct_chat_state"`
	// VerifyStatesEvery は Status の選択肢名を照合する間隔（巡回の回数）である（設計 3-6）。
	// 毎巡回では行わない。選択肢名が変わるのは人間がカンバンを触ったときだけなので、
	// 20 巡回に1回で足りる。0 なら起動時の1回だけ行う。
	VerifyStatesEvery int `yaml:"verify_states_every"`
	// UnknownStateGraceMs は「continuo が知らない Status」を見つけてから worker を止めるまでに
	// 置く猶予（ミリ秒）である（設計 3-50）。
	//
	// **エージェントが turn の最後に表明を書けば、continuo が正しい Status へ戻す。**
	// turn の途中で殺すと、その表明が読まれずに捨てられる。だから turn が動いている間は
	// この長さだけ待ち、turn の終わりの表明を読んでから判断する。
	//
	// **0 以下なら猶予を置かない**（見つけた巡回でそのまま止める）。
	// **turn が動いていなければ猶予は使わない**（待っても表明は出てこない）。
	UnknownStateGraceMs int `yaml:"unknown_state_grace_ms"`
	// AutomatedStateRewrite は、カンバンの組み込みの自動化が動かした Status を、
	// continuo が意図した Status へ戻すための対応表である（設計 3-54）。
	//
	// **キーが「自動化が書いた Status」、値が「戻す先の Status」。**
	// 例: `{"In Progress": "AI In Progress"}`。
	//
	// **キーの Status へ動いたら、書いた主体を見ずに戻す**（設計 3-54。issue #299）。
	// **人間がキーの Status へ動かしたときも戻す。**GitHub は Status の変更イベントを
	// 記録しないことがあり（設計 2-6）、「自動化と読めたときだけ戻す」では、
	// 記録が無い回に、対応表に書いてあっても worker を止めてしまう。
	// **止めたい人間は `tracker.failure_state` の Status へ動かす。**
	// **戻すのは、走っている run の issue だけである。1つの run・1つの Status につき3回まで**
	// （設計 3-56）。
	//
	// **既定は空である。**書かなければ挙動は変わらないので、既存の WORKFLOW.md をそのまま使える。
	// **キーをここに書いても、その Status が「知っている Status」になるわけではない**
	// （知っている Status は active_states などに書かれたものだけである。設計 3-50）。
	//
	// **キーは、設定のどこにも名前が出てこない Status でなければならない。**
	// 書き戻しを引くのは「continuo が知らない Status」になったときだけなので、
	// **既に名前の出てくる Status をキーにすると、その行は1度も効かない。**
	// **値（戻す先）は active_states に入っていなければならない。**
	// 戻した先が作業中の Status でないと、書き戻した直後に run が終わるか worktree が消える。
	// **どちらも `Validate` が起動前に弾く**（設計 3-54）。
	AutomatedStateRewrite map[string]string `yaml:"automated_state_rewrite"`
	// StatusSignalPrefix は、エージェントが応答に書く表明の印である（3-25）。
	// continuo は turn が終わったと判定したあと transcript を読み、
	// この印で始まる行を探して、続く値を StatusSignalMap で引いて Status を動かす。
	// 本体は last_assistant_message を使わない（印のあとに道具を呼ぶと落ちるため）。
	// `continuo hook` だけが、決まり以外の値をその場で差し戻すために読む（issue #274）。
	// **この2つは設定の読み直しでは変わらない。**issue ごとのディレクトリの
	// status-signal.json へ、着手のときと run を引き継ぐときに書く。
	StatusSignalPrefix string `yaml:"status_signal_prefix"`
	// StatusSignalMap は表明の値と Status の対応である（3-25）。
	// キーは表明の値（"review" / "blocked" / "working" など）、値は動かす先の Status 名である。
	// 値が nil（YAML の null）なら「その表明では Status を動かさない」を意味するため、
	// 「対応が無い（キーそのものが無い）」と区別できるようポインタで持つ。
	StatusSignalMap map[string]*string `yaml:"status_signal_map"`
}

// PollingConfig は巡回の間隔を決める。
type PollingConfig struct {
	// IntervalMs は巡回の間隔（ミリ秒）である。
	IntervalMs int `yaml:"interval_ms"`
}

// WorkspaceConfig は worktree の置き場所と身元ファイルの名前を決める。
//
// **置き場所の中の並べ方は gwq の4階層に固定である**（`<root>/<ホスト>/<owner>/<repo>/<branch>`。3-22）。
// 並べ方を選ぶ設定キーは持たない。値を見て処理を変える経路が無いので、
// 設定として置いても「書いた値と違う並べ方になる」ことしか起こらない。
type WorkspaceConfig struct {
	// Root は worktree を置く置き場所である。チルダは展開する（5-5）。
	Root string `yaml:"root"`
	// IdentityFile は worktree の身元を書くファイルの名前である（3-18）。
	IdentityFile string `yaml:"identity_file"`
	// OnBrokenWorktree は、身元を確かめられない worktree を見つけたときの振る舞いである（3-49）。
	//
	//	OnBrokenWorktreeStop … 起動を止める（既定）
	//	OnBrokenWorktreeSkip … その worktree だけ飛ばして起動を続ける
	//
	// **どちらでも worktree は1バイトも消さない。**消すのは人間が
	// `continuo abandon --force` を打ったときだけである。
	OnBrokenWorktree string `yaml:"on_broken_worktree"`
}

// workspace.on_broken_worktree に書ける値である（3-49）。
const (
	// OnBrokenWorktreeStop は、壊れた worktree を1件でも見つけたら起動を止める。**既定である。**
	//
	// **止めることで被害の悪化を防ぎ、壊れていることを早く知れる。**続けると、
	// その issue はカンバン上で running_state のまま誰にも触られず、
	// **人間が気づくのは何時間も後になる。**
	OnBrokenWorktreeStop = "stop"
	// OnBrokenWorktreeSkip は、壊れた worktree をログに出して飛ばし、起動を続ける。
	//
	// **1件の壊れた worktree で他の issue まで止めたくない環境向けである。**
	OnBrokenWorktreeSkip = "skip"
)

// WorkspaceHooksConfig は worktree のライフサイクルに沿って呼ぶ外部コマンドを決める。
// いずれのコマンド文字列も null（未設定）を許す。null のときはそのフェーズで何も実行しない。
type WorkspaceHooksConfig struct {
	// AfterCreate は worktree を作った直後に実行するコマンドである。失敗したら致命として扱う。
	AfterCreate *string `yaml:"after_create"`
	// BeforeRun は Claude Code を起動する直前に実行するコマンドである。失敗したら致命として扱う。
	// 走るのは dispatch 1回（エージェントの試行1回）につき1度であって、turn ごとではない（SPEC.md 5.3.4）。
	BeforeRun *string `yaml:"before_run"`
	// AfterRun はエージェントの試行が終わったあとに実行するコマンドである。失敗しても記録して続ける。
	// 成功・失敗・時間切れ・中断のいずれでも走る。turn ごとではなく dispatch 1回につき1度である（SPEC.md 5.3.4）。
	AfterRun *string `yaml:"after_run"`
	// BeforeRemove は worktree を消す直前に実行するコマンドである。失敗しても記録して続ける。
	BeforeRemove *string `yaml:"before_remove"`
	// TimeoutMs は各コマンドの実行時間の上限（ミリ秒）である。
	// **0 以下は受理しない。**無人運用では、hook が固まったまま返らないことに誰も気づけない。
	TimeoutMs int `yaml:"timeout_ms"`
}

// AgentConfig は同時実行数・turn 数・引き継ぎ回数の上限を決める。
type AgentConfig struct {
	// MaxConcurrentAgents は同時に走らせる Claude Code の数の上限である。
	MaxConcurrentAgents int `yaml:"max_concurrent_agents"`
	// MaxConcurrentAgentsByState は状態ごとの上限である。空なら MaxConcurrentAgents にフォールバックする。
	//
	// **引かれるのは tracker.running_state（既定 "In Progress"）ただ1つである。**
	// これから dispatch する候補は running_state の枠を消費するものとして数えるため、
	// それ以外の Status 名を書いても参照されない（設計 3-16 の段-1）。
	//
	// **0 以下の値は起動時に弾く。**`In Progress: 0` と書くと空きスロットの判定が常に偽になり、
	// カンバン全体の dispatch が永久に止まる。無人運用では、止まっていることに誰も気づけない。
	MaxConcurrentAgentsByState map[string]int `yaml:"max_concurrent_agents_by_state"`
	// MaxDispatchTurns は continuo が指示を送った回数の上限である（3-14）。
	//
	// **`SPEC.md` 5.3.5 の `max_turns` とは数えるものが違うので、同じ名前を使わない。**
	// 仕様の `max_turns` は「1つの worker セッション内でのコーディングエージェントの turn 数」だが、
	// continuo が数えるのは「continuo が指示を送った回数」である。Claude Code が
	// subagent の完了通知などで自分に投入した turn は数えない。
	MaxDispatchTurns int `yaml:"max_dispatch_turns"`
	// MaxTakeover は再起動をまたいで引き継いだ回数の上限である（3-4 / 3-18）。
	MaxTakeover int `yaml:"max_takeover"`
	// MaxRetryBackoffMs は指数バックオフの上限（ミリ秒）である。
	MaxRetryBackoffMs int `yaml:"max_retry_backoff_ms"`
	// MaxRetries は stall や異常終了に対するリトライ回数の上限である。
	// 尽きたら tracker.failure_state へ落とす。0 ならリトライしない。
	MaxRetries int `yaml:"max_retries"`
	// RelayTrustedComments は、人間が issue に書いたコメントを、次に Claude Code を起動したときの
	// 最初のメッセージの末尾に付けて渡すかである（設計 3-85。issue #246）。**既定は true。**
	//
	// **渡すのは、continuo が最後に Claude Code を閉じた記録（`<!-- continuo:closed -->`）より後に、
	// OWNER / MEMBER / COLLABORATOR が書いた、AI の目印の無いコメントだけである。**
	// `auto` の判定役は user メッセージにある人間の意図しか許可として数えず、`gh` で読んだ
	// issue のコメントは道具の結果として取り除く。**渡さないと、コメントで出した許可が判定役に届かない。**
	//
	// **効くのは `claude.permission_mode` が `auto` で、`tracker.comments.self_marker` が空でないときだけである**
	// （`relayEnabled`）。self_marker が空だと、continuo 自身のコメントが人間のコメントとして渡る。
	//
	// **走行中には読み直さない**（`Reloadable` に入れない）。変えたら continuo を再起動する。
	RelayTrustedComments bool `yaml:"relay_trusted_comments"`
}

// ClaudePermissionsConfig は Claude Code の許可リストである。
// permission_mode が dontAsk のとき、許可リストの外は全部拒否される（3-11）。
// auto のときは、**この一覧のうち道具を丸ごと許す規則は落とされる**（3-11）。
// シェルのコマンドは判定役（classifier）へ回り、保護対象パスへの書き込みは
// **許可の規則に当たっていても判定役へ回る**。**deny は auto でも効く**（実測。3-11）。
type ClaudePermissionsConfig struct {
	// Allow は許可するツール・コマンドのパターンである。
	Allow []string `yaml:"allow"`
	// Deny は明示的に拒否するパターンである。
	Deny []string `yaml:"deny"`
}

// ClaudePermissionModeAuto は permission_mode の「判定役が実行の前に確かめる」である。
//
// **保護対象パス**（`.claude` 配下と `.mcp.json`）**への書き込みと、シェルのコマンドが
// 判定役へ回る**（公式の permission modes の表。2026-09-09 に取得）。
// **判定役は issue のコメントを読まない。**判定役への要求から道具の結果は取り除かれ
// （公式の permission modes のページ。2026-09-18 に取得）、**issue のコメントは `gh` の出力、
// つまり道具の結果として届く。**2026-09-18 に実測でも確かめた。
// **例外は、continuo が最初のメッセージ（user メッセージ）の末尾に付けて渡した人間のコメントである**
// （`agent.relay_trusted_comments`。設計 3-85。issue #246）。それは判定役が人間の意図として読む。
// **`Bash` のように道具を丸ごと許す規則は、このモードに入るときに落とされる。**
// `Bash(npm test)` のような狭い規則は残る（同じページ）。
const ClaudePermissionModeAuto = "auto"

// ClaudePermissionModeDontAsk は permission_mode の「許可の一覧の外は確認せずに拒否する」である。
//
// **入力を待たないことが保証される唯一のモードである**（公式 *"the session never waits for input"*）。
// **そのぶん、保護対象パスへの書き込みは何をしても通らない**（3-11 の実測）。
const ClaudePermissionModeDontAsk = "dontAsk"

// ClaudePermissionModes は permission_mode に書ける値の全部である。
// **起動時の検査はこの一覧だけを見る**（validateClaude）。
//
// **公開する。**検査は test/internal/config という別の package にあり、
// 非公開だと期待値をそこへ書き写すことになる。
var ClaudePermissionModes = []string{
	ClaudePermissionModeAuto,
	ClaudePermissionModeDontAsk,
}

// ClaudeToolGateModeOff は tool_gate.mode の「掛けない」である。
const ClaudeToolGateModeOff = "off"

// ClaudeToolGateModeOn は tool_gate.mode の「issue の出どころに関わらず掛ける」である。
const ClaudeToolGateModeOn = "on"

// ClaudeToolGateModePublicOnly は tool_gate.mode の「公開リポジトリの issue にだけ掛ける」である。
//
// **公開リポジトリかどうかを取れなかった issue にも掛ける**（3-64）。
// 分からないものを「公開ではない」と決めない。
const ClaudeToolGateModePublicOnly = "public_only"

// ClaudeToolGateModes は tool_gate.mode に書ける値の全部である。
// **起動時の検査はこの一覧だけを見る**（validateClaudeToolGate）。
var ClaudeToolGateModes = []string{
	ClaudeToolGateModeOff,
	ClaudeToolGateModeOn,
	ClaudeToolGateModePublicOnly,
}

// ClaudeToolGateConfig は、エージェントが叩こうとした道具を Claude Code の中の
// 判定モデルに見せて、危ないものを呼び出しの前に断らせる仕掛けの設定である（3-64）。
//
// **実体は issue ごとの settings.json に足す `PreToolUse` の `type: "prompt"` の hook である。**
// 判定は Claude Code が内部で1回だけモデルを呼んで行い、`{"ok": false, "reason": "…"}` が
// 返ると、その道具の呼び出しが断られる。
//
//	"PreToolUse": [
//	  { "matcher": "Bash", "hooks": [ { "type": "prompt",
//	      "continueOnBlock": true, "prompt": "…$ARGUMENTS…" } ] }
//	]
//
// **既定では `model` を書かない。**受け付ける名前の一覧が公式文書に無いためである
// （Model のコメントを見よ）。書くのは利用者が自分の手元で試したときだけである。
//
// **`continueOnBlock` を必ず真にする。**偽だと、断った時点で turn がそこで終わる
// （公式文書の Response schema。2026-08-29 に確認）。無人で回している continuo では、
// エージェントが断りを読んで自分でやり直せなければ、そこで作業が止まる。
type ClaudeToolGateConfig struct {
	// Mode は判定を掛ける範囲である。ClaudeToolGateModes のどれかを書く。
	//
	//	off          … 掛けない（既定）
	//	on           … いつでも掛ける
	//	public_only  … 公開リポジトリの issue にだけ掛ける
	//
	// **既定を off にする理由。**
	// この判定は hook の入力の JSON だけを見る。**人間が issue のコメントで許可を出しても通らない**
	// （`auto` の判定役は、continuo が最初のメッセージに付けて渡したコメントなら読むが（設計 3-85）、
	// この判定はそれも見ない。設計 3-11）。
	// 担当中のリポジトリへの起票まで断る誤判定が実測で19回出た。
	// **公開リポジトリの issue が誰でも書けることは変わらない**ので、掛けたい人は
	// public_only か on を書く（SECURITY.md の「使う前に減らせる危険」）。
	Mode string `yaml:"mode"`
	// Model は判定させるモデルである。**既定は空である**（設計 3-64）。
	// 空なら settings.json へ `model` を書かず、Claude Code の既定の速いモデルに任せる。
	//
	// **綴りは検査しない。**受け付ける名前を決めているのは Claude Code であり、
	// 公式文書は "Model to use for evaluation. Defaults to a fast model"
	// （判定に使うモデル。既定は速いモデル）としか書いていない。**一覧がこちらに無い。**
	// **通らない名前を書いたときにどう倒れるかも確かめていない。**だから既定では書かない。
	Model string `yaml:"model"`
	// Tools は判定に回す道具の名前である。空なら全部の道具に掛ける。
	//
	// **書いた名前はそのまま hook の matcher になる。**複数書くと `Bash|Write` のように
	// 縦棒でつないだ1つの matcher になる。
	Tools []string `yaml:"tools"`
}

// ClaudeHookBridgeConfig は turn 終了検知の実体である hook の届け方を決める（3-12）。
//
// **届け方は `--settings` で外部の設定ファイルを指す経路に固定である**（設計 3-12）。
// 届け方を選ぶ設定キーは持たない。"worktree_local"（worktree に
// .claude/settings.local.json を置く）は、置き場所・.git/info/exclude への登録・
// 片付けの仕様がどこにも無いので実装していない。
type ClaudeHookBridgeConfig struct {
	// Listen は hook を受ける socket の絶対パスである。null なら 3-23 の探索順で決める。
	Listen *string `yaml:"listen"`
}

// ClaudeConfig は Claude Code の起動方法を決める。
type ClaudeConfig struct {
	// Kind は herdr に渡す agent の種別である。
	Kind string `yaml:"kind"`
	// PermissionMode は Claude Code の権限モードである。ClaudePermissionModes のどれかを書く（3-11）。
	// **既定は "auto"。**"dontAsk" を選べば、いままでどおり入力を待たない。
	PermissionMode string `yaml:"permission_mode"`
	// Permissions は許可・拒否リストである。**auto でも deny は効く**（3-11 の実測）。
	Permissions ClaudePermissionsConfig `yaml:"permissions"`
	// Env は Claude Code の起動時に渡す環境変数である。値は展開しない（5-5）。
	Env map[string]string `yaml:"env"`
	// PollWaitMs は agent.wait 1回あたりの待ち時間（ミリ秒）である（3-2）。
	// turn の待ち受けを短く切り、経過時間を continuo 側で数えるためのもの。
	// herdr に「待ちの時計を止める」手段が無いので、枠待ちの間を数えないためにこの形にする。
	PollWaitMs int `yaml:"poll_wait_ms"`
	// SettleMs は、待つ処理が残っていない Stop（background_tasks が空、または Artifact の監視だけ。
	// 3-2）を受けてから turn の終わりと確定するまでの猶予（ミリ秒）である（1-3 / 3-2）。
	// その Stop は turn の途中にも発火するため、
	// この時間のあいだ <task-notification> で始まる UserPromptSubmit が来ないことを確かめる。
	// 観測できた4件はいずれも 0.035 秒以内だったが上限は測れていない。運用のログで決め直す。
	SettleMs int `yaml:"settle_ms"`
	// WaitUntil は herdr agent prompt --wait に渡す状態の一覧である（3-2）。
	// blocked を外すと、権限の確認で止まった turn を拾えず時間切れまで待つことになる。
	//
	// **綴りは起動時に検査する。**受け付けるのは herdr の AgentStatus の値
	// （idle / working / blocked / done / unknown）だけである。herdr はこの文字列を
	// そのまま受け取るので、綴りを間違えても起動は通り、turn の終わりを拾えないまま
	// 時間切れまで待つことになる。
	WaitUntil []string `yaml:"wait_until"`
	// TurnTimeoutMs は turn が動いている間に許す「無音の間隔」の上限（ミリ秒）である。
	//
	// **turn の総実行時間の上限ではない。**`SPEC.md` 10.6 が
	// *"maximum silence interval while a turn stream is active; each app-server output
	// resets it, so it is not a total turn runtime cap"*（turn の流れが動いている間の
	// 最大の沈黙の間隔。app-server の出力ごとにリセットされる。総実行時間の上限ではない）
	// と定めている。1回の指示に数時間かかることは普通にあるので、総時間で測ってはならない。
	//
	// **continuo には app-server が無い。**「app-server の出力」に相当するのは
	// **herdr の `agent_status` が `working` であること**である（3-21。issue #173）。
	// **hook がこの時間だけ来なかった時点で `agent_status` を1回読む。`working` なら何時間かかっても待ち続け、`working` でなければ打ち切る。**
	//
	// **pane の `revision`（画面の版）では測らない。**herdr が増やすのは端末タイトルの本文が
	// 変わったときだけで、**continuo の pane では issue の識別子で固定されるので永久に動かない**
	// （実測。docs/spec/turn_end_detect_mechanizm.md の 3-2）。
	//
	// **0 以下で打ち切りを行わない**（`SPEC.md` 8.4 の
	// *"If stall_timeout_ms <= 0, skip stall detection entirely"* に合わせる）。
	TurnTimeoutMs int `yaml:"turn_timeout_ms"`
	// HookBridge は turn 終了検知の実体である hook の届け方を決める。
	HookBridge ClaudeHookBridgeConfig `yaml:"hook_bridge"`
	// ToolGate は危ない道具の呼び出しを判定モデルに断らせる仕掛けの設定である（3-64）。
	ToolGate ClaudeToolGateConfig `yaml:"tool_gate"`
}

// HerdrWorktreeConfig は herdr を介した worktree の作り方を決める。
type HerdrWorktreeConfig struct {
	// CreateViaHerdr は herdr に worktree を workspace として開かせるかどうかである（3-22）。
	CreateViaHerdr bool `yaml:"create_via_herdr"`
	// BranchTemplate は branch 名のテンプレートである。区切りにスラッシュを使う（3-22）。
	//
	// **このキーに効く展開は1つだけである。**テンプレートの変数展開
	// （`text/template` の `{{...}}` を issue の値に置き換える。internal/workspace の
	// RenderBranch が行う）は受けるが、**設定値の環境変数の展開（`${NAME}`）は受けない。**
	// 5-5 の展開規則を適用しないキーである。
	BranchTemplate string `yaml:"branch_template"`
	// Base は派生元の branch 名である。null ならトラッカーが返す既定 branch を使う。
	Base *string `yaml:"base"`
}

// HerdrConfig は herdr の socket API との接続方法と worktree の作り方を決める。
type HerdrConfig struct {
	// Socket は herdr の socket API のパスである。チルダ・環境変数を展開する（5-5）。
	Socket string `yaml:"socket"`
	// Protocol は herdr の socket API の版である。起動時に照合して合わなければ止める。
	Protocol int `yaml:"protocol"`
	// ReadTimeoutMs は herdr の socket API の応答を待つ上限（ミリ秒）である。
	//
	// **`SPEC.md` 5.3.5 の `codex.read_timeout_ms` に相当するが、相手は app-server ではなく
	// herdr である**（設計 8-1）。continuo は app-server を持たないので、この時間で測るのは
	// 「herdr の socket が JSON を返してくるまで」だけである。
	//
	// **待ちを伴う呼び出しには適用しない**（agent の起動は StartupTimeoutMs、
	// turn の待ち受けは claude.turn_timeout_ms。「read_timeout_ms 一本ですべてを
	// 打ち切ってはならない」。設計 8-1）。
	ReadTimeoutMs int `yaml:"read_timeout_ms"`
	// StartupTimeoutMs は herdr の agent 起動を待つ時間の上限（ミリ秒）である。
	//
	// **`SPEC.md` 5.3.5 の `codex.startup_timeout_ms` に相当するが、相手は app-server ではなく
	// herdr である**（設計 8-1）。agent.start は実測で検知まで既定30秒かかるため、
	// ReadTimeoutMs（既定5秒）では必ず足りない。
	StartupTimeoutMs int `yaml:"startup_timeout_ms"`
	// Worktree は herdr を介した worktree の作り方である。
	Worktree HerdrWorktreeConfig `yaml:"worktree"`
}

// NamingConfig は識別子の正規化の挙動を決める（3-7）。
type NamingConfig struct {
	// WarnOnInformationLoss は正規化で情報が落ちたときに警告を出すかどうかである。
	WarnOnInformationLoss bool `yaml:"warn_on_information_loss"`
}

// CleanupConfig は worktree と branch の後始末の挙動を決める（3-9）。
type CleanupConfig struct {
	// Enabled は後始末そのものを行うかどうかである。
	Enabled bool `yaml:"enabled"`
	// OnStates は片付けを始める状態の一覧である。「active でなくなった時点」ではなく、
	// この一覧に入った時点で片付ける（設計文書の矛盾を解消した結論。継続の記録は
	// docs/plans/continuo_impl.md の「実装を止める3件」を参照）。
	OnStates []string `yaml:"on_states"`
	// RequireCleanWorktree は未コミットの変更が残っていたら消さない、という条件である。
	RequireCleanWorktree bool `yaml:"require_clean_worktree"`
	// RequirePushed は push していない commit が残っていたら消さない、という条件である。
	RequirePushed bool `yaml:"require_pushed"`
	// DeleteBranch は branch も一緒に消すかどうかである。
	DeleteBranch bool `yaml:"delete_branch"`
	// SweepOnStartup は起動時に終了状態の worktree と孤児 branch を掃除するかどうかである。
	SweepOnStartup bool `yaml:"sweep_on_startup"`
}

// RateLimitConfig は Claude Code のレートリミット待機の挙動を決める（3-27。仕様の範囲外）。
type RateLimitConfig struct {
	// Source は使用率の値をどこから取るかである。"oauth_usage_api"（既定）か "statusline" か
	// "none" のどれか（issue #284）。
	//
	//	oauth_usage_api … Claude の usage APIを poll_interval_ms ごとに読む。
	//	                  usage API がどのエラーでも statusline取得へ切り替え、読めたら戻る。
	//	                  **この起動のあいだに1度も使用率を読めず、haiku に話しかけても値が
	//	                  届かなければ、statusline取得を止める**（API キーの機械で従量の課金を
	//	                  1回で止めるため）
	//	statusline      … continuo が起動する Claude Code のステータスラインが運ぶ使用率を、
	//	                  `continuo statusline` から `sl.sock` で受けて使う。値が古ければ、
	//	                  trust.repositories の信頼済みの clone の中で短い haiku を起動して取りに行く
	//	                  （statusline取得）。使用率が届くのは Pro / Max だけである（公式文書）
	//	none            … 使用率を読まず、枠の判定を行わない（stall 検知だけに頼る。3-27）。
	//	                  Pro / Max 以外の契約と API キーの人はこちらにする
	Source string `yaml:"source"`
	// TokenSource は usage API を読むための認証情報の出所である（3-27）。
	// **source が oauth_usage_api のときだけ使う。**
	//
	// 想定する値は3つである。
	//
	//	claude_credentials … `~/.claude/.credentials.json` を読む
	//	keychain           … macOS の Keychain を `security` で読む（**macOS でだけ選べる**）
	//	env                … 下の TokenEnv に書いた環境変数を読む
	//
	// **既定は OS で分かれる**（macOS は keychain。default.go の defaultRateLimitTokenSource）。
	// macOS の Claude Code は資格情報を Keychain に置き、ファイルは無いのが普通である。
	//
	// **読み取りだけで、書き換えない**（`~/.claude.json` を書き換えないという絶対制約に従う）。
	TokenSource string `yaml:"token_source"`
	// TokenEnv は TokenSource が "env" のときに読む環境変数の名前である（設計 3-27）。
	// "env" のとき必須。空だとどこからトークンを取ればよいか決まらない。
	TokenEnv string `yaml:"token_env"`
	// **`PauseAbovePercent` は消えた**（人間の決定。2026-09-06。issue #173）。
	//
	// **余裕値と同じことを2つの閾値で言っていて、使い分けができていなかった。**
	// **既定（マージン10）では、担当者のいない issue には余裕値が先に効くので、95%のこちらが効いていたのは、担当が自分の issue の着手だけだった（96%以上で、その巡回の着手を全部やめていた）。キーを消したので、96%以上でも担当が自分の issue は着手する。**（その後 issue #262 で、担当が自分の issue も、着手の前にレートリミットのマージンを見るようになった。設計 3-27a）
	// **仕事を取るかどうかを決めるのは `tracker.provider.handoff` の2つのマージンだけである**
	// （`internal/handoff/handoff.go` の `Evaluate`）。
	// **statusline取得を開くかの判定も同じ線を使う**（`statuslineFetchPointless`）。
	//
	// **`WORKFLOW.md` に残っている人は、起動時の検査が弾く**
	// （`internal/config/validate.go` の知らないキーの検査。移行の手順は
	// [docs/upgrading.md](../../docs/upgrading.md) にある）。
	// PollIntervalMs は usage API を読む間隔（ミリ秒）である（source が oauth_usage_api のとき。
	// 既定 300000 = 5分）。usage API が誤りのあいだは、次に試してよい時刻までの長さにもなる。
	PollIntervalMs int `yaml:"poll_interval_ms"`
	// RefreshIntervalMs は、入札に使ってよい使用率の値の古さの上限（ミリ秒）で、
	// statusline取得の間隔でもある（issue #284。既定 300000 = 5分）。
	//
	// **`polling.interval_ms` より長くすること。**source が statusline なら、短いと起動を止める。
	// source が oauth_usage_api なら起動は止めず、`polling.interval_ms` の2倍として扱う
	// （起動時に WARN を1回出す）。短いと巡回のたびに statusline取得が走る。
	// **走行中は読み直さない**（reload.go）。
	RefreshIntervalMs int `yaml:"refresh_interval_ms"`
	// WeeklyWaitLimitMinutes は1週間の枠が明けるのを待つ上限（分）である（設計 3-27。issue #197）。
	//
	// **単位は分である。**ミリ秒ではない（人間が「分数を指定できることとし」と決めた。2026-08-26）。
	// **既定は 300（5時間）。**
	//
	// **これを超えて待つことになる run は、リセットを待たずに、pane が止まってから担当を手放す。**worker を止め、
	// 自分の assignee を外し、`<!-- continuo:released -->` を1件書く（3-77c の引き渡し）。
	// **worktree は残す。カンバンの Status も動かさない。**
	//
	// **「何分待つか」ではない。**「**あと何分以内にリセットされるなら待つか**」の線である。
	// 判定は `リセット時刻 − いま > この値` で、**1週間の枠は最長7日先までリセットされない**ので、
	// **余裕が無くなった時点でこの式はたいてい真になる。**つまり**この分数ぶん待つことは、ほとんど無い**（手放すのは pane が止まってからで、下のとおり `claude.turn_timeout_ms` に縛られる）。
	// **それが人間の決定である**（2026-09-06。「待ってもリセットされない時は…止まったらすぐに担当を変更して」）。
	//
	// **実際に手放す時刻は、`claude.turn_timeout_ms` にも縛られる**（issue #173）。
	//
	//	既定（claude.turn_timeout_ms が正）… run が黙ってから claude.turn_timeout_ms（既定1時間）
	//	打ち切りを切っている（0以下）      … 余裕が無くなってから weekly_wait_limit_minutes（既定300分）
	//
	// **同じ `rate_limit` の設定でも、2つの機械で待ち時間が変わる。**
	// **既定の機械で「もっと早く手放したい」なら、見るのは `claude.turn_timeout_ms` のほうである。**
	// **実際に「この分数だけ待つ」ように働くのは、余裕の無い1週間の枠のうち
	// 1つでも `resets_at` を持たないときである。**
	// （`LatestResetForWaitLimit` は、1つでも読めなければ「読めない」と答える。
	// **1つも読めないときだけ、ではない。**）
	// （使っていない `weekly_scoped` の `resets_at` は `null` で返る。使い切ったときにどうなるかは測っていない。issue #199）。
	// **そのときは、余裕が無くなってからの経過がこの値を超えたら手放す。**
	//
	// **5時間の枠には効かない。**余裕の無い枠が `session` だけなら、いつまでも待つ
	// （**「使い切っている」ではない。**線は「余裕値が0以下」である。設計 3-27）
	// （2026-08-26 の人間の決定「5時間枠 → 待つ。担当は変えない」）。
	//
	// **0 なら上限を設けない**（負の値は起動時の検査が弾く）。**マージンを切って切り上げた run は、
	// 担当を手放さずに `failure_state` へ戻す**（issue #262。設計 3-27a）。`claude.turn_timeout_ms` と
	// `tracker.provider.handoff.recheck_interval_ms` と同じ向きである
	// （`idle_timeout_ms` の「0 なら既定へ倒す」とは逆なので、雛形のコメントで断っている）。
	//
	// **複数の機械で見張るなら `tracker.provider.handoff.idle_timeout_ms`（既定18時間）より
	// 短くすること。**長いと、別の機械が先に担当を外すので、この値は一度も効かない。
	// **弾かないのは、1台で動かしている人には他の機械がいないためである。**
	WeeklyWaitLimitMinutes int `yaml:"weekly_wait_limit_minutes"`
}

// TrustConfig はリポジトリの信頼確認をどう扱うかを決める（3-11 / 3-33 / 4-3）。
type TrustConfig struct {
	// RequireRepoTrusted は dispatch の前にリポジトリの信頼登録を検査するかどうかである。
	RequireRepoTrusted bool `yaml:"require_repo_trusted"`
	// OnUntrusted は未信頼のリポジトリを見つけたときの扱いである。想定する値は "skip_and_comment" のみ。
	OnUntrusted string `yaml:"on_untrusted"`
	// Repositories は `continuo trust` が信頼を登録してよいリポジトリの列挙である（3-33）。
	// 要素は "owner/repo" の形で書く。
	//
	// **人間が書いたものだけを対象にする。**`continuo init` はカンバンから拾った一覧をここへ
	// 並べるが、**要らない行を消すのは人間である。**カンバンは他人が編集できるので、
	// 拾った一覧をそのまま登録すると、issue を足せる人が信頼させるリポジトリを増やせてしまう。
	//
	// **statusline取得に使う clone を選ぶのにも読む**（issue #284。上から見て、手元に clone があり
	// 信頼されている最初の1つ）。dispatch の直前の検査は `~/.claude.json` を読むだけである（4-3）。
	// **走行中は読み直さない**ので、書き換えたら continuo を立て直すこと。
	Repositories []string `yaml:"repositories"`
}

// RestartConfig は再起動時に孤児となった実行中 issue をどう扱うかを決める（3-4）。
type RestartConfig struct {
	// OrphanRunningAction は "redispatch" / "to_dispatch_state" / "to_failure_state" のいずれかである。
	OrphanRunningAction string `yaml:"orphan_running_action"`
}

// ServerConfig は任意の HTTP ダッシュボードの起動を決める（SPEC.md 13.7 の任意拡張）。
type ServerConfig struct {
	// Port はサーバのポート番号である。null ならサーバを起動しない。
	Port *int `yaml:"port"`
}
