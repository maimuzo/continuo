# 担当が移ったときの終え方（「starting-run」の参照ファイル）

## 担当が移ったとき

担当の確かめ（どの push の前でも、「starting-run」の「分岐元を取り込み、読む」の段1 のスクリプト）で「担当が移りました」か「担当が外れました」と出たら、作業を続けず、次の道1 か道2 で終えます。continuo から「担当が移りました。commit して push し、…」と頼まれたときも、先にスクリプトを叩き、出た文で道を選びます。

- **`blocked` を出しません。**Status が `Blocked` へ動くと、新しい担当がこの issue を拾いません。
- continuo は、この turn が終わると欄を見て、pane を閉じ、push 済みなら worktree を片付けます。手元の判断票は worktree の git の管理ディレクトリに在り、片付けで消えます。

**道1.** 「いちばん新しい hold は自分のものです（push してよい）」と出たとき。新しい担当は、あなたの push を待ってから、remote の branch と issue のコメントから続けます。
道1 を既に済ませていれば（手元に commit していない変更も push していない commit も無く、続きの報告を issue へ書いてあれば）、もう一度貼らず書かずに、下の4 の `CONTINUO-STATUS: working` だけを書いて終わります（continuo から「担当が移りました。commit して push し、…」と頼まれたのが、済ませたあとのときです）。

1. 手元の変更を commit して push します（「implementing-and-pushing」の「commit して push する」の段0 と段2）
2. 手元の判断票を貼ります。開いた pull request が無ければ `TO=issue` で issue へ、在れば `TO=pr` で pull request へ、「posting-review-verdict」の「pull request ができる前の判断票」の `publish-verdict.sh` で貼ります（`TO=issue` は、開いた pull request が在ると何も貼りません）
3. 続きに要ること（どこまで進んだか・残りの作業・push した先端の短い hash・判断票のコメントの URL）を、「finishing-run」の「runの終了を宣言する」の段4 の報告として issue へ書きます
4. `CONTINUO-STATUS: working` で終えます

**道2.** 「自分のものではありません（push しない）」か「担当が外れました」と出たとき。新しい担当が既に始めているので、push するとその作業とぶつかります。

1. 手元の変更を commit します。push しません。判断票も貼りません
2. branch の名前と、commit の短い hash（`git rev-parse --short HEAD`）と、push していないことを、「finishing-run」の「runの終了を宣言する」の段4 の報告として issue へ書きます（新しい担当と人間が、そこから拾えます）
3. `CONTINUO-STATUS: working` で終えます

<!-- continuo-reference-end: starting-run/handover.md CONTINUO_PLUGIN_HASH -->
