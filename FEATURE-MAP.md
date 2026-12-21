# Mimamori 機能地図

## 目的

この文書は、曖昧なバグ報告を受けたエージェントが、報告文面から実際のコマンド・出力・内部処理へたどり着き、現行コードで再現条件を組み立てられるようにするための機能地図です。README の説明文を写すのではなく、機能と識別子を現行の Go コードから起こします。

## 現行の約束（地図の前提）

- Mimamori はサブコマンドを持たない単一の CLI です。利用者の入口は `mimamori [options]` で、実装の入口は `main.go` の `main` → `run` → `runWithEnv` です。
- 対象はプライベート IPv4 LAN です。機器収集・ポートスキャン・SSDP 応答の受け入れでは `netip.Addr.Is4` と `netip.Addr.IsPrivate` を使います。
- 永続化する利用者データはローカルの機器履歴 JSON だけです。既定パスは `baseline.DefaultPath` が作る OS ユーザー設定ディレクトリ直下の `Mimamori/devices.json` です。
- アプリケーション固有の設定ファイルやアプリケーション固有の環境変数はありません。環境変数としては、言語検出用の `LANGUAGE`・`LC_ALL`・`LC_MESSAGES`・`LANG` と、既定履歴パスを決める OS 標準の `XDG_CONFIG_HOME`・`HOME`・`APPDATA` が関係します。
- 出力言語カタログは `en`、`ja`、`zh-Hans`、`zh-Hant`、`es`、`pt`、`fr`、`de`、`ru`、`ko`、`id` です。正確な一覧は `i18n.Supported` です。
- 終了コードは `0`（danger なし）、`2`（danger あり）、`1`（フラグ・動作エラー、履歴保存失敗、履歴読込不可、または確認対象なし）です。判定は `exitCode` です。

## 見方

各表の列は次の意味です。

- **機能**: 利用者から見える振る舞い、またはバグ再現で追う必要がある内部機能。
- **到達方法**: どのコマンド・操作・出力でその機能に届くか。
- **識別子**: 再現・検索に使えるコマンド名、フラグ名、関数名、型名、定数名、ファイルパス。リポジトリ内ファイルのパスはリポジトリ直下からの相対パスです。`/proc/net/arp` のような OS 上のパスはホスト上の絶対パスです。

「検査 ID」は JSON の `findings[].id` と翻訳カタログのキーです。`message`・`fix` は言語ごとに変わるため、バグ報告の突き合わせでは原則として `findings[].id` を使います。

## 1. CLI と起動

| 機能 | 到達方法 | 識別子 |
|---|---|---|
| 通常の安全診断 | `mimamori` を引数なしで実行 | `main.go`: `main`, `run`, `runWithEnv`; 使用書式 `usage_header` |
| ヘルプ | `mimamori --help` または `mimamori -h` | Go `flag` パッケージの `flag.ErrHelp`; `flags.Usage`; `usage_header`, `flag_json`, `flag_lang`, `flag_state`, `flag_wait`, `flag_version` |
| バージョン表示 | `mimamori --version` | `--version`; `showVersion`; パッケージ変数 `version`; 出力 `Mimamori %s` |
| JSON 出力 | `mimamori --json` | `--json`; `jsonOutput`; `writeOutput`; `encoding/json.Encoder.SetIndent` |
| 言語指定 | 例: `mimamori --lang ja`, `--lang pt-BR`, `--lang zh_TW`, `--lang auto` | `--lang`; `language`; `resolveLanguage`; `i18n.Match`; `i18n.Detect`; 既定値 `auto` |
| 履歴ファイル指定 | 例: `mimamori --state ./devices.json` | `--state`; `statePath`; `baseline.Load`; `baseline.Save`; 空文字なら `baseline.DefaultPath` |
| UPnP 待ち時間指定 | 例: `mimamori --wait 5s` | `--wait`; `wait`; `ssdp.Discover(ctx, *wait, unicastCh)`; 既定値 `3*time.Second`; 負値は `wait_negative` でエラー |
| 位置引数の拒否 | `mimamori unexpected` | `flags.NArg()`; `unexpected_argument` |
| 起動時の案内 | テキスト出力時の stderr | `printScanningNotice`; `scanning_notice` |
| Windows でのコンソール待機 | Windows でダブルクリック等によりコンソール所有者が 1 プロセスのとき、結果表示後に Enter を待つ | `console.ShouldPause`; `press_enter`; `main` の `bufio.NewReader(os.Stdin).ReadString('\n')`; `--json` では待たない |
| Windows Quick Edit 無効化と復帰 | Windows コンソール実行中 | `console.DisableQuickEdit`; `quickEditMode`; `restoreOnInterrupt` |

サブコマンドはありません。`flags.NArg() != 0` の位置引数はすべてエラーです。

## 2. 環境変数・キーボード

| 機能 | 到達方法 | 識別子 |
|---|---|---|
| 言語自動検出 | `--lang` を省略、または `--lang auto` | `i18n.Detect`; `LANGUAGE`（`:` 区切りを順に評価）、`LC_ALL`、`LC_MESSAGES`、`LANG`; 空なら `systemLocale` |
| Linux 上の Wi-Fi コマンド出力固定 | Linux で Wi-Fi 暗号化を確認したとき | `withLCAllC`; 子プロセス環境の `LC_ALL=C`（Mimamori 自身の設定入力ではない） |
| 既定履歴パスの基準ディレクトリ | `--state` 省略時 | `os.UserConfigDir`; Unix 系では `XDG_CONFIG_HOME` または `HOME`、macOS では `HOME`、Windows では `APPDATA` |
| Enter で終了 | Windows の対象コンソールで表示後に Enter | `press_enter`; `console.ShouldPause` |

アプリケーション固有の `MIMAMORI_*` 環境変数はありません。キーボードショートカットもありません。対話入力は上記 Enter のみです。

## 3. 実行パイプライン

| 段階 | 到達方法 | 識別子 |
|---|---|---|
| フラグ解析と言語決定 | 全実行 | `registerRunFlags`; `preLanguage`; `resolveLanguage` |
| 近隣テーブル読込 | 通常診断の並行処理 | `lan.ReadARP`; `lan.ParseARP`; `lan.Neighbor` |
| 既定ゲートウェイ検出 | 通常診断の並行処理 | `lan.DefaultGateway`; `lan.ParseLinuxRoute`; `lan.ParseBSDRoute`; `lan.ParseWindowsRoute` |
| SSDP/UPnP 検出 | 通常診断の並行処理。`--wait` が待ち時間 | `ssdp.Discover`; `ssdp.ParseResponse`; マルチキャスト `239.255.255.250:1900`; ゲートウェイへのユニキャスト |
| Wi-Fi 暗号化確認 | 通常診断の並行処理 | `wifi.Current`; `wifi.Security`; `wifi.Open`, `wifi.WEP`, `wifi.WPA1orTKIP`, `wifi.Modern`, `wifi.Unknown` |
| スキャン範囲決定 | ゲートウェイと近隣テーブルが取れたとき | `scanScope`; `homePrefixes`; `homeNeighbors`; `lan.LocalPrefixes`; `lan.SweepHosts` |
| 生存確認と TCP スキャン | 通常診断 | `probe.Alive`（ポート 80、700ms、128 workers）、`probe.Scan`（700ms、128 workers）、`scanPorts`, `maxScanHosts` = 1024 |
| 機器名解決 | 機器一覧作成時 | `lookupDeviceNames`; `mdns.ReverseNames`; `netbios.Names`; `mergeDeviceNames`; `deviceName`; `sanitizeName` |
| サービス確認 | TCP スキャン後 | `runMarkers`; `serviceMarkers`; `portMarker`; `keepIfConfirmed` |
| ルーター記述とポート転送取得 | UPnP/IGD が見つかったとき | `fetchDescriptions`; `ssdp.FetchDescription`; `fetchPortMappings`; `ssdp.PortMappings`; `routerUPnPIP` |
| 履歴読込と観測更新 | findings 生成前 | `loadHistory`; `baseline.Load`; `Store.Observe` |
| 履歴 pruning と保存 | 出力成功後 | `Store.Prune`; `baseline.Save`; `shouldSaveHistory` |
| 検出結果生成 | 通常診断 | `makeFindings`; `markAnonymousFTP`; `wifiFindings`; `gatewaySpoofFindings`; `vulnerableUPnPStackFindings`; `report.Sort` |
| 出力 | 通常診断 | `writeOutput`; `renderText`; JSON は `output` 型 |
| 終了コード決定 | 通常診断 | `exitCode`; `report.Status`; `report.Score` |

スキャン対象ポートは `scanPorts` に固定列挙されています。

```text
23, 2323, 21, 5900, 5555, 445, 554, 8554, 1883, 1984, 5000, 1880,
6052, 2375, 8123, 2376, 8080, 7125, 80, 8581, 8384, 9091, 8888,
11434, 8443
```

## 4. テキスト出力画面

| 画面・行 | 到達方法 | 識別子 |
|---|---|---|
| タイトルとバージョン | テキスト出力（`--json` なし） | `renderText`; `title`; `version` |
| 安全スコア | テキスト出力 | `score`; `report.Score`; 100 点から `Finding.Points` を減点し 0〜100 に制限 |
| 状態 | テキスト出力 | `safe`, `caution`, `danger`; `report.Status` |
| 確認できた項目 | テキスト出力 | `checked_devices`, `checked_ports`, `checked_forwards`, `checked_wifi`, `checked_sep`; `checkedSummary` |
| 不完全な可能性の案内 | 一部確認が失敗したとき | `incomplete`; `incomplete_notice`; `finishRun` の stderr 警告 |
| Windows 位置情報権限の案内 | Windows で Wi-Fi セキュリティ読取に位置情報権限が必要なとき | `wifi.ErrLocationPermission`; `WiFiLocationRequired`; `wifi_location_notice` |
| 機器数と新規機器数 | テキスト出力 | `device_counts`; `deviceOutput.New` |
| 前回確認からの日数 | 既存履歴があり初回でないとき | `lastCheckLine`; `daysSinceLastCheck`; `last_check_today`, `last_check_day`, `last_check_days`; `baseline.Store.LastRun` |
| 初回学習の案内 | 既存履歴として読めなかった実行 | `first_run` |
| 履歴利用不可の案内 | 履歴を読めず保存もできないとき | `history_unavailable`; `historyLoadUnavailable` |
| 問題なし | findings が空 | `no_problems` |
| 対処が必要なこと | findings がある | `findings_heading`; `Finding.Message`; `Finding.Fix`; `points_recovered` |
| 機器一覧 | 常時のテキスト出力 | `devices_heading`; `deviceOutput.IP`, `MAC`, `Name`; 新規は `new_badge` |
| ルーター表示名 | ゲートウェイ機器 | `router` |
| プライベート Wi-Fi アドレス表示名 | ランダム化 MAC と判定された unnamed 機器 | `randomized_device`; `lan.IsRandomizedMAC` |

## 5. JSON 出力

`mimamori --json` で stdout に整形済み JSON を 1 オブジェクト出力します。型は `main.go` の `output`、`checkedSummary`、`deviceOutput`、および `internal/report/report.go` の `Finding` です。

| キー | 型・意味 | 識別子 |
|---|---|---|
| `version` | 文字列。ビルド済みバイナリのバージョン | `output.Version`; パッケージ変数 `version` |
| `score` | 数値。0〜100 | `output.Score`; `report.Score` |
| `status` | `safe` / `caution` / `danger` | `output.Status`; `report.Status` |
| `first_run` | 真偽値。既存履歴として読めなかったか（未作成・破損・読込エラー） | `output.FirstRun` |
| `incomplete` | 真偽値。一部確認が失敗したか | `output.Incomplete` |
| `history_unavailable` | 真偽値。履歴を読めず保存もしない状態。該当時のみ出力 | `output.HistoryUnavailable`; `historyLoadUnavailable` |
| `wifi_location_required` | 真偽値。Windows 位置情報権限が必要な状態。該当時のみ出力 | `output.WiFiLocationRequired`; `wifi.ErrLocationPermission` |
| `checked` | 実行できた確認のオブジェクト | `output.Checks`; `checkedSummary` |
| `checked.ports` | ポート確認を実行できたか | `checkedSummary.Ports` |
| `checked.port_forwards` | ルーターのポート転送一覧を取得できたか | `checkedSummary.PortForwards` |
| `checked.wifi` | Wi-Fi 暗号化を判定できたか | `checkedSummary.WiFi` |
| `gateway` | 既定ゲートウェイ IPv4。不明なら空文字列 | `output.Gateway`; `gatewayString` |
| `devices` | 機器配列 | `output.Devices`; `deviceOutput` |
| `devices[].ip` | 機器 IPv4 | `deviceOutput.IP` |
| `devices[].mac` | 近隣テーブルで分かった MAC。不明なら空文字列 | `deviceOutput.MAC` |
| `devices[].name` | 表示名 | `deviceOutput.Name`; `deviceName` |
| `devices[].new` | 新規機器か | `deviceOutput.New`; `newDeviceFindingID` |
| `findings` | 検出結果配列 | `output.Findings`; `report.Finding`; `report.Sort` |
| `findings[].id` | 検査 ID | `report.Finding.ID` |
| `findings[].level` | `caution` / `danger` | `report.Level` |
| `findings[].points` | 減点数 | `report.Finding.Points` |
| `findings[].ip` | 関連機器 IP。該当時のみ | `report.Finding.IP` |
| `findings[].device` | 関連機器名。該当時のみ | `report.Finding.Device` |
| `findings[].port` | 関連ポート。該当時のみ | `report.Finding.Port` |
| `findings[].message` | 言語化された説明文 | `report.Finding.Message`; `i18n.T` |
| `findings[].fix` | 言語化された対処文 | `report.Finding.Fix`; `i18n.T` |

## 6. 警告・標準エラー出力

通常結果は stdout、進行案内・警告・フラグエラーは stderr です。`warning:` で始まる運転時警告はコード上の英語リテラルで、利用者向けの案内・エラーは `i18n.T` により言語化されます。

| 出力 | 到達方法 | 識別子 |
|---|---|---|
| スキャン開始案内 | テキスト出力の通常診断開始時 | `printScanningNotice`; `scanning_notice` |
| 近隣テーブル読込・再読込警告 | `lan.ReadARP` 失敗時 | `warning: cannot read the neighbor table`; `warning: cannot refresh the neighbor table` |
| 既定ゲートウェイ警告 | `lan.DefaultGateway` 失敗時 | `warning: cannot find the default gateway` |
| インターフェース一覧警告 | `lan.LocalPrefixes` 失敗時 | `warning: cannot list network interfaces` |
| UPnP 検出警告 | `ssdp.Discover` 失敗時 | `warning: UPnP discovery failed` |
| Wi-Fi 判定警告 | `wifi.Current` 失敗時 | `warning: cannot determine Wi-Fi security`; `wifi.ErrLocationPermission` |
| UPnP 記述警告 | `fetchDescriptions` の一部失敗時 | `warning: cannot read a device description`; `stripUnsafeRunes` |
| ポート転送一覧警告 | `fetchPortMappings` 失敗時 | `warning: cannot read the router's port forwarding list`; `portMappingWarning` |
| 履歴パス警告 | `baseline.DefaultPath` 失敗時 | `warning: cannot determine state path` |
| 壊れた履歴の隔離警告 | `baseline.Quarantine` 成功・失敗時 | `warning: corrupt device history moved to`; `warning: corrupt device history could not be moved to`; `baseline.ErrInvalidJSON` |
| 履歴読込・保存警告 | `baseline.Load` / `baseline.Save` 失敗時 | `warning: cannot read device history`; `warning: cannot save device history`; `historyLoadUnavailable` |
| 出力書込警告 | stdout への書込失敗時 | `warning: cannot write output`; `warning: cannot write JSON output`; `writeOutput` |
| 不完全結果警告 | 一部確認が失敗し、未表示または JSON 出力のとき | `warning: some checks could not run; this result may be incomplete`; `finishRun`; `incomplete` |
| 確認対象なしエラー | 機器も UPnP 応答も開放ポートもなく、Wi-Fi finding もないとき | `printNoDeviceError`; `no_devices_notice`; 終了コード 1 |
| フラグエラー | 未知フラグ、位置引数、不正言語、負の `--wait` | Go `flag` パッケージ; `unexpected_argument`; `invalid_lang`; `wait_negative`; 終了コード 1 |

## 7. 機器発見・名前解決

| 機能 | 到達方法 | 識別子 |
|---|---|---|
| 近隣テーブルから機器収集 | 通常診断 | `lan.ReadARP`; `lan.ParseARP`; `Neighbor.IP`; `Neighbor.MAC` |
| 既定ゲートウェイを機器として追加 | 通常診断 | `lan.DefaultGateway`; `collectHosts`; `gatewayIP` |
| サブネット sweep | 既定ゲートウェイが有効で、そのゲートウェイを含むローカル IPv4 プレフィックスが分かるとき | `scanSweepHosts`; `lan.SweepHosts`; /24 より広い場合は /24 に制限、/31・/32 のプレフィックスは sweep しない |
| SSDP 応答から機器収集 | `--wait` の間応答を受けたとき | `ssdp.Discover`; `ssdp.Response`; `withoutLocalResponses` |
| 開放ポート応答から機器収集 | TCP スキャンで応答があったとき | `probe.Scan`; `deviceHosts` |
| 重複排除と上限 | 機器収集全体 | `collectHosts`; `mergeHosts`; `maxScanHosts` = 1024 |
| mDNS 逆引き名 | 機器名解決 | `mdns.ReverseNames`; `mdns.ParsePTRAnswer` |
| NetBIOS 名 | 機器名解決 | `netbios.Names`; `netbios.ParseNodeStatus` |
| UPnP friendly name / manufacturer / model | SSDP 記述 XML が読めたとき | `ssdp.Description`; `ssdp.Device.FriendlyName`; `Manufacturer`; `ModelName`; `fetchDescriptions` |
| 名前の無害化 | すべての表示名 | `sanitizeName`; `stripUnsafeRunes`; 制御文字・Bidi 制御等を除去し空白正規化、64 rune に制限 |
| ランダム化 MAC 判定 | 新規機器と表示名 | `lan.IsRandomizedMAC`; `new_device_private`; `randomized_device` |

OS ごとの入力元は、`lan.ReadARP` が Linux では `/proc/net/arp`、Windows では `arp -a`、その他では `arp -an` を使い、`lan.DefaultGateway` が Linux では `/proc/net/route`、Windows では `route print -4 0.0.0.0`、その他では `route -n get default` を使います。

## 8. ポート・サービス検査

サービス確認は `runMarkers` が `serviceMarkers` を並行実行します。多くの確認は TCP 接続が開いていただけでは確定せず、`internal/<service>` の確認関数が真を返した候補だけを残します。SMB1・VNC・ADB は負の疑似ポート（`smb1Port` = -445、`vncNoAuthPort` = -5900、`adbNoAuthPort` = -5555）で確認済み状態を表し、出力ポート番号へ戻すとき `originalPort` を使います。VNC・ADB で認証なしが確認された候補は疑似ポートへ置き換わるため、同じポートに `vnc_open` / `adb_open` と `vnc_noauth` / `adb_noauth` が併存しません。SMB1 が確認できない TCP 445 は findings から落とします。

| 検査 | 到達方法 | 検査 ID（level/points） | 識別子 |
|---|---|---|---|
| Telnet 開放 | TCP 23 または 2323 が開放。同一 host では 1 件 | `telnet_open`（danger/25） | `scanPorts`; `makeFindings`; `markUnchanged` |
| FTP 開放 | TCP 21 が開放 | `ftp_open`（caution/8） | `ftp_open`; `anonymousFTPHosts` |
| FTP anonymous ログイン | TCP 21 で anonymous 応答を確認 | `ftp_anonymous`（danger/25） | `ftp.Anonymous`; `ftp.ReadReply`; `markAnonymousFTP` |
| VNC 開放 | TCP 5900 が開放 | `vnc_open`（caution/8） | `portFindings` |
| VNC 認証なし | TCP 5900 で RFB security type None を確認 | `vnc_noauth`（danger/25） | `markUnauthenticatedVNC`; `vnc.NoAuth`; `vnc.ParseVersion`; `vncNoAuthPort` |
| ADB 開放 | TCP 5555 が開放 | `adb_open`（caution/8） | `portFindings` |
| ADB 認証なし | TCP 5555 で認証なし接続を確認 | `adb_noauth`（danger/25） | `markUnauthenticatedADB`; `adb.NoAuth`; `adb.ParseHeader`; `adbNoAuthPort` |
| SMB1 有効 | TCP 445 で SMB1 negotiate を確認 | `smb1_enabled`（caution/8） | `markSMB1`; `smb.SMB1Enabled`; `smb.ParseNegotiateResponse`; `smb1Port` |
| MQTT anonymous | TCP 1883 で匿名接続を確認 | `mqtt_anonymous`（caution/8） | `markUnauthenticatedMQTT`; `mqtt.Anonymous`; `mqtt.ParseConnack` |
| RTSP 認証なし | TCP 554 または 8554 で認証なし DESCRIBE を確認。同一 host では 1 件 | `rtsp_noauth`（caution/8） | `markUnauthenticatedRTSP`; `rtsp.Unauthenticated`; `rtsp.ParseDescribeResponse` |
| go2rtc 認証なし | TCP 1984 | `go2rtc_noauth`（danger/25） | `markUnauthenticatedGo2RTC`; `go2rtc.Unauthenticated`; `go2rtc.ParseAPIInfo` |
| Frigate 認証なし | TCP 5000 | `frigate_noauth`（danger/25） | `markUnauthenticatedFrigate`; `frigate.Unauthenticated`; `frigate.ParseStats` |
| Node-RED 認証なし | TCP 1880 | `nodered_noauth`（danger/25） | `markUnauthenticatedNodeRED`; `nodered.Unauthenticated`; `nodered.ParseSettings` |
| ESPHome 認証なし | TCP 6052 | `esphome_noauth`（danger/25） | `markUnauthenticatedESPHome`; `esphome.Unauthenticated`; `esphome.ParseDevices` |
| Docker API 認証なし | TCP 2375 | `docker_noauth`（danger/25） | `markUnauthenticatedDocker`; `docker.Unauthenticated`; `docker.ParseVersion` |
| Docker TLS でクライアント証明書検証なし | TCP 2376 | `docker_tls_noverify`（danger/25） | `docker.UnauthenticatedTLS` |
| Home Assistant onboarding 開放 | TCP 8123 | `homeassistant_onboarding`（danger/25） | `markOpenHomeAssistantOnboarding`; `homeassistant.UserStepOpen`; `homeassistant.ParseOnboarding` |
| Zigbee2MQTT 認証なし | TCP 8080 | `zigbee2mqtt_noauth`（danger/25） | `markUnauthenticatedZigbee2MQTT`; `zigbee2mqtt.Unauthenticated`; `zigbee2mqtt.ParseMessage` |
| Moonraker 認証なし | TCP 7125 | `moonraker_noauth`（danger/25） | `markUnauthenticatedMoonraker`; `moonraker.Unauthenticated`; `moonraker.ParseInfo` |
| Homebridge 認証なし | TCP 8581 | `homebridge_noauth`（danger/25） | `markUnauthenticatedHomebridge`; `homebridge.Unauthenticated`; `homebridge.ParseSettings` |
| Syncthing 認証なし | TCP 8384 | `syncthing_noauth`（danger/25） | `markUnauthenticatedSyncthing`; `syncthing.Unauthenticated`; `syncthing.ParseMeta` |
| Transmission 認証なし | TCP 9091 | `transmission_noauth`（danger/25） | `markUnauthenticatedTransmission`; `transmission.Unauthenticated`; `transmission.ParseConflict` |
| Jupyter 認証なし | TCP 8888 | `jupyter_noauth`（danger/25） | `markUnauthenticatedJupyter`; `jupyter.Unauthenticated`; `jupyter.ParseStatus` |
| Ollama 開放 | TCP 11434 | `ollama_open`（caution/8） | `markOpenOllama`; `ollama.Open`; `ollama.ParseRoot`; `ollama.ParseVersion` |
| code-server 認証なし | TCP 8443 | `codeserver_noauth`（danger/25） | `markUnauthenticatedCodeServer`; `codeserver.Unauthenticated`; `codeserver.ParseHealth`; `codeserver.LoginRedirectsHome` |
| Tasmota 認証なし | TCP 80 の Web 応答を Tasmota と確認 | `tasmota_noauth`（danger/25） | `markUnauthenticatedWeb`; `classifyUnauthenticatedWeb`; `tasmota.Probe`; `tasmota.ParsePage` |
| Shelly 認証なし | TCP 80 の Web 応答を Shelly と確認 | `shelly_noauth`（danger/25） | `shelly.Unauthenticated`; `shelly.ParseInfo` |
| WLED 認証なし | TCP 80 の Web 応答を WLED と確認 | `wled_noauth`（danger/25） | `wled.Unauthenticated`; `wled.ParseInfo` |
| Pi-hole 認証なし | TCP 80 の Web 応答を Pi-hole と確認 | `pihole_noauth`（danger/25） | `pihole.Unauthenticated`; `pihole.ParseAuth` |

TCP 80 は汎用 HTTP としては報告せず、`classifyUnauthenticatedWeb` が `tasmota`、`shelly`、`wled`、`pihole` のいずれかと確認した場合だけ findings に残します。

## 9. Wi-Fi 検査

| 検査 | 到達方法 | 検査 ID（level/points） | 識別子 |
|---|---|---|---|
| パスワードなし Wi-Fi | 実行している PC の接続先を確認 | `wifi_open`（danger/25） | `wifiFindings`; `wifi.Current`; `wifi.Open` |
| WEP | 実行している PC の接続先を確認 | `wifi_wep`（danger/25） | `wifi.WEP` |
| WPA1/TKIP | 実行している PC の接続先を確認 | `wifi_weak`（caution/8） | `wifi.WPA1orTKIP` |
| Windows 位置情報不足 | Windows で `netsh` 出力または WLAN API から権限不足を判定 | JSON `wifi_location_required` | `wifi.ErrLocationPermission`; `NetshNeedsLocation`; `currentWLAN` |

OS ごとの取得経路は `wifi.Current` にあります。macOS は `system_profiler SPAirPortDataType -json`、Linux は `nmcli` と必要時 `wpa_cli`、Windows は WLAN API または `netsh wlan show interfaces` です。パーサ識別子は `ParseMacOS`、`ParseNmcli`、`ParseWPACli`、`NmcliAllowsTKIP`、`ParseNetsh` です。

## 10. UPnP・ポート転送検査

| 検査 | 到達方法 | 検査 ID（level/points） | 識別子 |
|---|---|---|---|
| ルーター UPnP 有効 | IGD を示す SSDP 応答または記述を検出 | `router_upnp`（caution/5） | `routerUPnPIP`; `ssdp.IsGateway`; `Device.IsIGD`; `isUPnPIGDResponse` |
| UPnP ポート転送あり | IGD の WAN connection service から有効な mapping を取得 | `port_forward`（caution/3） | `fetchPortMappings`; `ssdp.PortMappings`; `PortMapping`; `Device.WANConnections` |
| 危険ポートの転送 | TCP で、`RemoteHost` が空・`*`・`0.0.0.0` のいずれかの mapping が危険内部ポートを転送 | `port_forward_risky`（danger/20） | `riskyPortForward` |
| カメラ系ポートの転送 | risky mapping の内部ポートが 554/8554/37777/34567 | `forward_camera`（danger/20） | `makeFindings`; `riskyPortForward` |
| データベース系ポートの転送 | risky mapping の内部ポートが 1433/3306/5432/6379/9200/27017 | `forward_database`（danger/20） | `makeFindings`; `riskyPortForward` |
| 脆弱な UPnP スタック | SSDP `Server` ヘッダーから既知の古い部品を検出 | `upnp_stack_vulnerable`（caution/8、ゲートウェイなら danger/15） | `vulnerableUPnPStackFindings`; `vulnerableUPnPComponent`; `portableSDKVersionPattern`; `intelSDKPattern`; `miniupnpdVersionPattern` |

`riskyPortForward` が危険とみなす内部ポートは次の通りです。

```text
21, 22, 23, 135, 139, 445, 554, 8554, 1883, 1880, 1984, 2323,
2375, 3389, 5555, 5800, 5900, 1433, 3306, 5432, 6379, 9200,
27017, 34567, 37777
```

`vulnerableUPnPComponent` の判定は、Portable SDK for UPnP devices / libupnp が 1.6.21 未満、Intel SDK for UPnP devices はすべて、MiniUPnPd が 1.4 未満です。ポート転送は `InternalClient` + `ExternalPort` ごとにまとめ、より点数の高い分類を優先します。

## 11. 新規機器・ARP spoofing 兆候

| 検査 | 到達方法 | 検査 ID（level/points） | 識別子 |
|---|---|---|---|
| 新規機器 | `first_run` でない実行で履歴にない MAC を観測 | `new_device`（caution/3） | `Store.Observe`; `newDeviceFindingID` |
| ランダム化 MAC の新規機器 | `first_run` でない実行で履歴にない randomized MAC を観測 | `new_device_private`（caution/3） | `lan.IsRandomizedMAC`; `newDeviceFindingID` |
| ゲートウェイと同じ MAC を持つ別 IP | 近隣テーブルにゲートウェイ MAC と同じユニキャスト MAC を持つ別のプライベート IPv4 がある | `gateway_spoof`（caution/8） | `gatewayNeighbors`; `gatewaySpoofFindings`; `normalizeSpoofMAC` |

## 12. 機器履歴ファイル（baseline）

### 置き場所と到達方法

| 機能 | 到達方法 | 識別子 |
|---|---|---|
| 既定履歴パス | `--state` 省略時 | `baseline.DefaultPath`; `os.UserConfigDir`; `Mimamori/devices.json` |
| 任意履歴パス | `mimamori --state PATH` | `statePath`; `baseline.Load`; `baseline.Save` |
| 履歴読込 | 通常診断の findings 生成前 | `loadHistory`; `baseline.Load` |
| 履歴更新 | MAC が分かる報告対象機器ごと | `Store.Observe` |
| 履歴保存 | 出力成功後。初回は 1 台以上観測できた場合のみ | `shouldSaveHistory`; `baseline.Save` |
| 古い randomized MAC の削除 | 保存直前 | `Store.Prune`; `lan.IsRandomizedMAC`; 30 日（`30*24*time.Hour`） |
| 壊れた履歴の隔離 | JSON 等として不正な履歴を読んだとき | `baseline.ErrInvalidJSON`; `baseline.Quarantine`; `historyLoadQuarantined` |
| 履歴不可時の継続 | 読込失敗・隔離失敗 | `historyLoadUnavailable`; JSON `history_unavailable` |

OS ごとの具体パスは `os.UserConfigDir` に従います。Windows は `%APPDATA%\Mimamori\devices.json`、macOS は `~/Library/Application Support/Mimamori/devices.json`、Linux などの Unix 系 OS は `$XDG_CONFIG_HOME/Mimamori/devices.json`（`XDG_CONFIG_HOME` が空なら `~/.config/Mimamori/devices.json`）です。

### JSON 形式

`baseline.Store` と `baseline.Seen` がそのまま JSON キーを定義します。

履歴の `version` は履歴形式版であり、CLI `--version` や JSON 出力トップレベルの `version`（バイナリの版）とは別物です。

```json
{
  "version": 1,
  "devices": {
    "aa:bb:cc:dd:ee:ff": {
      "first_seen": "2025-01-02T03:04:05Z",
      "last_seen": "2025-01-02T04:05:06Z",
      "last_ip": "192.168.1.2",
      "name": "Camera"
    }
  },
  "last_check": "2025-01-02T04:05:06Z"
}
```

| キー | 意味 | 識別子 |
|---|---|---|
| `version` | 履歴形式版。読込時は 0 と 1 を受け入れ、0 は 1 に正規化。それ以外は unsupported として `ErrInvalidJSON` | `Store.Version`; `baseline.Load` |
| `devices` | MAC を期待する文字列をキーとする機器マップ。読込時に trim + lowercase へ正規化するが、MAC 書式そのものは検証しない。重複 key はより新しい `last_seen` を残し最古の `first_seen` を維持 | `Store.Devices`; `baseline.Load` |
| `devices.<mac>.first_seen` | 初回観測時刻 | `Seen.FirstSeen` |
| `devices.<mac>.last_seen` | 最終観測時刻。`Observe` は後戻りさせない（時計ずれで未来値が残っても `first_seen` 未満にせず、未来値自体は不正として拒否しない） | `Seen.LastSeen` |
| `devices.<mac>.last_ip` | 最後に観測した IP | `Seen.LastIP` |
| `devices.<mac>.name` | 分かっている機器名。空の場合は省略可能 | `Seen.Name` |
| `last_check` | 最後に診断した時刻 | `Store.LastCheck`; `Store.LastRun` |

読込時の不正条件には、JSON parse 失敗、トップレベル `null`、unsupported version、正規化後に空になる device key が含まれます。`devices` が `null` の履歴は空マップとして受け入れます。保存は `json.MarshalIndent`、0600 の一時ファイル、atomic rename、新規作成する親ディレクトリ 0700、ディレクトリ sync で行い、末尾要素が symlink なら `followLinks` でリンク先を更新します。壊れた履歴は `PATH.corrupt`、既にある場合は `PATH.corrupt.1` から `PATH.corrupt.99` までの名前へ退避します。

## 13. 内部モジュール対応表

| 領域 | 主要ファイル | 主要識別子 |
|---|---|---|
| CLI 全体・findings 生成 | `main.go` | `runWithEnv`, `collectHosts`, `deviceHosts`, `makeFindings`, `writeOutput`, `exitCode` |
| フラグ | `lang_flags.go` | `registerRunFlags`, `preLanguage`, `runFlagValues` |
| スキャン範囲 | `home.go` | `homePrefixes`, `scanScope`, `scanSweepHosts`, `homeNeighbors` |
| サービス確認 orchestration | `markers.go` | `serviceMarkers`, `runMarkers`, `keepIfConfirmed`, `originalPort` |
| UPnP 補助 | `upnp.go` | `fetchDescriptions`, `fetchPortMappings`, `riskyPortForward`, `routerUPnPIP` |
| UPnP 脆弱部品 | `upnpstack.go` | `vulnerableUPnPStackFindings`, `vulnerableUPnPComponent` |
| ゲートウェイ spoof 兆候 | `spoof.go` | `gatewayNeighbors`, `gatewaySpoofFindings`, `normalizeSpoofMAC` |
| 自己 SSDP 応答除外 | `selfssdp.go` | `withoutLocalResponses` |
| 前回確認日表示 | `lastcheck.go` | `daysSinceLastCheck`, `lastCheckLine` |
| LAN/ARP/route | `internal/lan/` | `Neighbor`, `ReadARP`, `DefaultGateway`, `LocalPrefixes`, `SweepHosts`, `IsRandomizedMAC` |
| TCP スキャン | `internal/probe/probe.go` | `Open`, `Scan`, `Alive` |
| SSDP/UPnP | `internal/ssdp/` | `Discover`, `Response`, `Description`, `FetchDescription`, `PortMappings`, `AllowedLocation`, `ControlURL` |
| mDNS | `internal/mdns/mdns.go` | `ReverseNames`, `ParsePTRAnswer` |
| NetBIOS | `internal/netbios/netbios.go` | `Names`, `ParseNodeStatus` |
| Wi-Fi | `internal/wifi/` | `Current`, `Security`, `ParseMacOS`, `ParseNmcli`, `ParseWPACli`, `ParseNetsh`, `ErrLocationPermission` |
| レポート | `internal/report/report.go` | `Finding`, `Level`, `Score`, `Status`, `Sort` |
| 機器履歴 | `internal/baseline/` | `Store`, `Seen`, `Load`, `Save`, `Observe`, `Prune`, `LastRun`, `Quarantine`, `DefaultPath`, `ErrInvalidJSON` |
| 国際化 | `internal/i18n/` | `Detect`, `Match`, `T`, `Supported`, `CheckedDeviceCount`; 機能別 `catalog_*.go` |
| コンソール | `internal/console/` | `ShouldPause`, `DisableQuickEdit`, `restoreOnInterrupt` |
| サービスプローブ | `internal/adb/`, `internal/codeserver/`, `internal/docker/`, `internal/esphome/`, `internal/frigate/`, `internal/ftp/`, `internal/go2rtc/`, `internal/homeassistant/`, `internal/homebridge/`, `internal/jupyter/`, `internal/moonraker/`, `internal/mqtt/`, `internal/nodered/`, `internal/ollama/`, `internal/pihole/`, `internal/rtsp/`, `internal/shelly/`, `internal/smb/`, `internal/syncthing/`, `internal/tasmota/`, `internal/transmission/`, `internal/vnc/`, `internal/wled/`, `internal/zigbee2mqtt/` | 各 `Unauthenticated` / `Anonymous` / `NoAuth` / `Open` / `Probe` / `SMB1Enabled` / `UserStepOpen` と `Parse*` 関数 |

## 14. バグ再現の手がかり

- 出力の文言だけが分かる場合: 文言は `i18n.T` のカタログ値なので、まず `internal/i18n/catalog_*.go` を検索し、対応するキーから `main.go` の生成箇所へ戻ります。
- JSON の `id` が分かる場合: `portFindings`、`makeFindings`、`wifiFindings`、`markAnonymousFTP`、`gatewaySpoofFindings`、`vulnerableUPnPStackFindings` をこの順に検索すると生成条件に届きます。
- 機器が一覧に出ない場合: `lan.ReadARP`、`ssdp.Discover`、`probe.Scan`、`collectHosts`、`deviceHosts`、`scanScope` を確認します。プライベート IPv4 以外、`maxScanHosts` 超過、sweep 対象外インターフェースは候補から外れます。
- ポートが開いているのに finding が出ない場合: `runMarkers` 後の確認プローブが失敗した可能性があります。対象サービスの `internal/<service>` パッケージにある `Unauthenticated` 等と、root の `markUnauthenticated*` を確認します。
- 初回と 2 回目で挙動が違う場合: `baseline.Load` の `existed`、`firstRun`、`Store.Observe` の `isNew`、`newDeviceFindingID` を確認します。
- 履歴が残らない場合: `loadState`、`shouldSaveHistory`、`baseline.Save`、`baseline.Quarantine`、stderr の `warning:` を確認します。
- 定期実行で終わらない場合: Windows の `console.ShouldPause` と `--json` の有無を確認します。

## 確かめ方

### テスト/検証コマンド
```bash
go test ./...    # 全テスト（go.mod の Go バージョン以上が必要）
```
- `internal/mdns` と `internal/netbios` のテストは UDP の名前解決に依存する。ネットワークが制限された環境（サンドボックス等）ではこの2パッケージが失敗しうる（2026-12-21 に制限環境で実測）。それ以外の失敗は実欠陥として扱う。
