# TODO

状態: ⬜ 未着手 / 🔧 作業中(済んだら行を消す)

| | 課題 | 詳細 | 資料 |
|---|---|---|---|
| ⬜ | Wails を上げたあとの動きを実機で確かめる | Wails v3.0.0 に上げたあとの実機確認(`_cmd/kue`):Server Build のブラウザでは検索・設定の保存・イベントを確認済み。実機のウィンドウでしか見られない、IME の中継(`App.tsx`。readOnly を外した)・常に手前・ウィンドウサイズのアニメーション・ディレクトリ選択ダイアログを `wails3 dev` か exe で確かめる | wails3 スキル references/pitfalls.md 10「罠その2」、ui-check-in-browser.md |
| ⬜ | frontend の `npm audit` の high 2 件を直す | frontend の npm audit で high が2件(vite 8.0.0〜8.1.5 の launch-editor・dev サーバの件、source-map-js 1.2.1 以下)。`npm audit fix` で上がるか確かめ、ビルドと画面を確かめる。対象は `_cmd/kue/frontend` | |
| ⬜ | 結果の要約に出るファイル数を直す | 結果の要約 `N/M files` の M(`filesScanned` = `Progress.Path`)がディレクトリも数えている(ファイル2つ+サブディレクトリ1つで `2/3 files`)。ファイルだけを数えるか、表示の言葉を変える | `kue.go` の `sendPath`(`prog.AddFile()`)、`_cmd/kue/services/search_service.go` |
