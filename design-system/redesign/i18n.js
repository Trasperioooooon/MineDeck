// 只引入建节点、图标和头像的纯前端工具。预览文档不加载应用入口，也没有后端。
import { h } from "../../internal/web/ui/js/core/dom.js";
import { icon } from "../../internal/web/ui/js/lib/icons.js";
import { avatar } from "../../internal/web/ui/js/lib/pixel16.js";

const names = { en: "English", "zh-CN": "简体中文", ja: "日本語", ko: "한국어", de: "Deutsch", fr: "Français" };
const codes = ["zh-CN", "en", "ja", "ko", "de", "fr"];

// 每行依次为中文、英文、日文、韩文、德文、法文。五语译文和语言入口新增文字仅供排版评审。
const words = {
  language: ["语言", "Language", "言語", "언어", "Sprache", "Langue"],
  auto: ["跟随系统", "System default", "システムに合わせる", "시스템 설정 사용", "Systemeinstellung", "Selon le système"],
  welcome: ["欢迎使用 MineDeck", "Welcome to MineDeck", "MineDeck へようこそ", "MineDeck에 오신 것을 환영합니다", "Willkommen bei MineDeck", "Bienvenue dans MineDeck"],
  about: ["Minecraft 开服工具", "Minecraft server manager", "Minecraft サーバー構築ツール", "Minecraft 서버 개설 도구", "Serververwaltung für Minecraft", "Gestion de serveurs Minecraft"],
  remote: ["手机远程管理", "Mobile remote management", "スマートフォンからのリモート管理", "모바일 원격 관리", "Fernverwaltung per Smartphone", "Gestion à distance sur mobile"],
  password: ["访问密码", "Access password", "アクセスパスワード", "접속 비밀번호", "Zugriffspasswort", "Mot de passe d’accès"],
  passwordNote: ["在主机的「设置 → 手机远程管理」里设置", "Set on the host under Settings → Mobile remote management", "ホストの「設定 → スマートフォンからのリモート管理」で設定します", "호스트의 설정 → 모바일 원격 관리에서 설정합니다", "Auf dem Host unter Einstellungen → Fernverwaltung per Smartphone festlegen", "À définir sur l’hôte dans Paramètres → Gestion à distance sur mobile"],
  wrong: ["密码错误", "Incorrect password", "パスワードが違います", "비밀번호가 올바르지 않습니다", "Falsches Passwort", "Mot de passe incorrect"],
  login: ["登录", "Sign in", "ログイン", "로그인", "Anmelden", "Se connecter"],
  settings: ["设置", "Settings", "設定", "설정", "Einstellungen", "Paramètres"],
  looks: ["外观", "Appearance", "外観", "모양", "Darstellung", "Apparence"],
  mode: ["主题模式", "Theme mode", "テーマモード", "테마 모드", "Designmodus", "Mode du thème"],
  light: ["浅色", "Light", "ライト", "라이트", "Hell", "Clair"],
  dark: ["深色", "Dark", "ダーク", "다크", "Dunkel", "Sombre"],
  dirty: ["有未保存的修改", "Unsaved changes", "未保存の変更があります", "저장하지 않은 변경 사항", "Ungespeicherte Änderungen", "Modifications non enregistrées"],
  changes: ["当前页面有 3 项修改尚未保存。", "There are 3 unsaved changes on this page.", "このページに未保存の変更が 3 件あります。", "이 페이지에 저장하지 않은 변경 사항이 3개 있습니다.", "Auf dieser Seite sind 3 Änderungen noch nicht gespeichert.", "Cette page contient 3 modifications non enregistrées."],
  defer: ["保存或放弃修改后切换至 {lang}。", "The language will switch to {lang} once you save or discard your changes.", "変更を保存または破棄した後に {lang} に切り替わります。", "변경 사항을 저장하거나 취소하면 언어가 {lang}(으)로 변경됩니다.", "Nach dem Speichern oder Verwerfen der Änderungen wird auf {lang} umgestellt.", "La langue passera à «\u202f{lang}\u202f» après l’enregistrement ou l’abandon des modifications."],
  cancel: ["取消", "Cancel", "キャンセル", "취소", "Abbrechen", "Annuler"],
  discard: ["不保存", "Don’t save", "保存しない", "저장 안 함", "Nicht speichern", "Ne pas enregistrer"],
  save: ["保存", "Save", "保存", "저장", "Speichern", "Enregistrer"],

  netStep: ["配置联机与访问", "Configure connectivity and access", "接続とアクセスの設定", "연결 및 접근 설정", "Verbindung und Zugriff einrichten", "Configurer la connexion et l’accès"],
  previous: ["上一步", "Back", "戻る", "이전", "Zurück", "Précédent"],
  create: ["创建服务器", "Create server", "サーバーを作成", "서버 만들기", "Server erstellen", "Créer le serveur"],
  import: ["导入并创建", "Import and create", "インポートして作成", "가져와서 만들기", "Importieren und erstellen", "Importer et créer"],
  creating: ["正在创建…", "Creating…", "作成中…", "만드는 중…", "Wird erstellt…", "Création en cours…"],
  importing: ["正在导入…", "Importing…", "インポート中…", "가져오는 중…", "Wird importiert…", "Importation en cours…"],
  node: ["请先选择节点", "Select a node first", "先にノードを選択してください", "먼저 노드를 선택하세요", "Zuerst einen Knoten auswählen", "Sélectionnez d’abord un nœud"],
  step: ["第 {i} 步，共 {n} 步", "Step {i} of {n}", "ステップ {i} / {n}", "{n}단계 중 {i}단계", "Schritt {i} von {n}", "Étape {i} sur {n}"],

  terms: ["用户服务协议与免责声明", "Terms of service and disclaimer", "利用規約および免責事項", "서비스 이용 약관 및 면책 조항", "Nutzungsbedingungen und Haftungsausschluss", "Conditions d’utilisation et clause de non-responsabilité"],
  agree: ["我已阅读并同意上述《用户服务协议与免责声明》及 Minecraft EULA", "I have read and agree to the terms of service and disclaimer above and the Minecraft EULA", "上記の利用規約および免責事項と Minecraft EULA を読み、同意します", "위 서비스 이용 약관 및 면책 조항과 Minecraft EULA를 읽고 동의합니다", "Ich habe die obigen Nutzungsbedingungen, den Haftungsausschluss und die Minecraft EULA gelesen und stimme ihnen zu", "J’ai lu et j’accepte les conditions d’utilisation et la clause de non-responsabilité ci-dessus ainsi que le contrat de licence Minecraft EULA"],
  required: ["请先同意上述协议", "Accept the terms above first", "先に上記の規約に同意してください", "먼저 위 약관에 동의하세요", "Bitte zuerst den Bedingungen zustimmen", "Acceptez d’abord les conditions ci-dessus"],
  quit: ["不同意并退出", "Decline and exit", "同意せずに終了", "동의하지 않고 종료", "Ablehnen und beenden", "Refuser et quitter"],
  begin: ["同意并开始使用", "Agree and get started", "同意して使用を開始", "동의하고 시작", "Zustimmen und starten", "Accepter et commencer"],
  sources: ["下载源", "Download source", "ダウンロード元", "다운로드 소스", "Downloadquelle", "Source de téléchargement"],
  fastest: ["自动（推荐）", "Automatic (recommended)", "自動（推奨）", "자동(권장)", "Automatisch (empfohlen)", "Automatique (recommandé)"],
  mirrors: ["仅国内镜像", "Mirrors in China only", "中国国内ミラーのみ", "중국 내 미러만", "Nur Spiegelserver in China", "Miroirs en Chine uniquement"],
  official: ["仅官方源", "Official sources only", "公式のみ", "공식 소스만", "Nur offizielle Quellen", "Sources officielles uniquement"],
  folder: ["服务器存放文件夹", "Server folder", "サーバーの保存フォルダー", "서버 저장 폴더", "Speicherordner für Server", "Dossier de stockage des serveurs"],
  security: ["建议将 MineDeck 加入 Windows 安全中心排除项", "We recommend adding MineDeck to Windows Security exclusions", "Windows セキュリティの除外項目に MineDeck を追加することをお勧めします", "Windows 보안의 제외 항목에 MineDeck을 추가하는 것이 좋습니다", "Es wird empfohlen, MineDeck zu den Ausschlüssen in Windows-Sicherheit hinzuzufügen", "Nous recommandons d’ajouter MineDeck aux exclusions de Sécurité Windows"],
  exe: ["将 MineDeck.exe 加入排除项", "Exclude MineDeck.exe", "MineDeck.exe を除外する", "MineDeck.exe를 제외 항목에 추가", "MineDeck.exe ausschließen", "Exclure MineDeck.exe"],
  frp: ["使用 OpenFrp 或樱花穿透开设隧道", "Use OpenFrp or Sakura Frp for tunnels", "OpenFrp または Sakura Frp でトンネルを作成", "OpenFrp 또는 Sakura Frp로 터널 만들기", "Tunnel über OpenFrp oder Sakura Frp einrichten", "Créer des tunnels avec OpenFrp ou Sakura Frp"],
  permission: [
    "加入后，Windows 安全中心将不再扫描选中的位置，服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。如果安装了其他杀毒软件，需在该软件中单独设置。\n之后可在「设置 → 存储位置」中加入或撤销。",
    "Windows Security will stop scanning the selected locations. Servers, server software, mods and modpacks will still be scanned as usual. This action requires administrator privileges. A Windows PowerShell confirmation window will open. Configure other antivirus software separately.\nYou can add or remove exclusions later in Settings → Storage.",
    "追加すると、Windows セキュリティは選択した場所をスキャンしなくなります。サーバー、サーバー本体、MOD、MOD パックは通常どおりスキャンされます。この操作には管理者権限が必要で、Windows PowerShell の確認画面が開きます。他のウイルス対策ソフトでは別途設定してください。\n後で「設定 → 保存場所」で追加または解除できます。",
    "추가하면 Windows 보안에서 선택한 위치를 더 이상 검사하지 않습니다. 서버, 서버 코어, 모드 및 모드팩은 계속 검사합니다. 관리자 권한이 필요하며 Windows PowerShell 확인 창이 열립니다. 다른 백신 프로그램은 별도로 설정해야 합니다.\n나중에 설정 → 저장 위치에서 추가하거나 해제할 수 있습니다.",
    "Windows-Sicherheit prüft die ausgewählten Speicherorte anschließend nicht mehr. Server, Serverkerne, Mods und Modpacks werden weiterhin wie gewohnt geprüft. Dieser Vorgang erfordert Administratorrechte. Ein Bestätigungsfenster von Windows PowerShell wird geöffnet. Andere Antivirenprogramme müssen separat eingerichtet werden.\nAusschlüsse lassen sich später unter Einstellungen → Speicherort hinzufügen oder entfernen.",
    "Sécurité Windows ne vérifiera plus les emplacements sélectionnés. Les serveurs, logiciels serveur, mods et modpacks seront toujours analysés. Cette opération nécessite des droits d’administration. Une fenêtre de confirmation Windows PowerShell s’ouvrira. Configurez séparément tout autre antivirus installé.\nVous pourrez ajouter ou retirer ces exclusions dans Paramètres → Stockage."
  ],
  idle: ["未加入", "Not excluded", "未追加", "추가되지 않음", "Nicht ausgeschlossen", "Non exclu"],
  skip: ["跳过", "Skip", "スキップ", "건너뛰기", "Überspringen", "Ignorer"],
  exclude: ["加入排除项", "Add exclusions", "除外項目に追加", "제외 항목에 추가", "Ausschlüsse hinzufügen", "Ajouter aux exclusions"],
  start: ["开始使用", "Get started", "使用を開始", "시작하기", "Erste Schritte", "Commencer"],

  ai: ["AI（可选）", "AI (optional)", "AI（オプション）", "AI(선택 사항)", "KI (optional)", "IA (facultative)"],
  tools: ["外部 AI 工具", "External AI tools", "外部 AI ツール", "외부 AI 도구", "Externe KI-Werkzeuge", "Outils d’IA externes"],
  usage: ["用量与权限", "Usage and permissions", "使用量と権限", "사용량 및 권한", "Nutzung und Berechtigungen", "Utilisation et autorisations"],
  pending: ["128 项操作待确认", "128 actions awaiting confirmation", "128 件の操作が確認待ちです", "확인 대기 중인 작업 128개", "128 Aktionen warten auf Bestätigung", "128 opérations en attente de confirmation"],
  downloads: ["下载与网络", "Downloads and network", "ダウンロードとネットワーク", "다운로드 및 네트워크", "Downloads und Netzwerk", "Téléchargements et réseau"],
  world: ["世界与备份", "World and backups", "ワールドとバックアップ", "월드 및 백업", "Welt und Sicherungen", "Monde et sauvegardes"],
  addons: ["插件和模组", "Plugins and mods", "プラグインと MOD", "플러그인 및 모드", "Plugins und Mods", "Extensions et mods"],
  scheduled: ["定时任务", "Scheduled tasks", "スケジュールタスク", "예약 작업", "Geplante Aufgaben", "Tâches planifiées"],
  jvm: ["启动与内存", "Startup and memory", "起動とメモリ", "시작 및 메모리", "Start und Arbeitsspeicher", "Démarrage et mémoire"],
  raw: ["全部配置", "All settings", "すべての設定", "전체 설정", "Alle Einstellungen", "Tous les paramètres"],
  running: ["运行中", "Running", "稼働中", "실행 중", "In Betrieb", "En cours"],
  stopping: ["停止中", "Stopping", "停止中", "중지 중", "Wird gestoppt", "Arrêt en cours"],
  stopped: ["已停止", "Stopped", "停止済み", "중지됨", "Gestoppt", "À l’arrêt"],
  launch: ["启动", "Start", "起動", "시작", "Starten", "Démarrer"],
  stop: ["停止", "Stop", "停止", "중지", "Stoppen", "Arrêter"],
  restart: ["重启", "Restart", "再起動", "다시 시작", "Neu starten", "Redémarrer"],
  console: ["控制台", "Console", "コンソール", "콘솔", "Konsole", "Console"],
  players: ["在线人数", "Players online", "オンライン人数", "접속 인원", "Spieler online", "Joueurs en ligne"],
  uptime: ["运行时间", "Uptime", "稼働時間", "가동 시간", "Betriebszeit", "Durée de fonctionnement"],
  pin: ["收藏", "Pin", "お気に入り", "즐겨찾기", "Anheften", "Épingler"],
  more: ["更多操作", "More actions", "その他の操作", "추가 작업", "Weitere Aktionen", "Autres actions"],
  copy: ["复制公网地址", "Copy public address", "公開アドレスをコピー", "공인 주소 복사", "Öffentliche Adresse kopieren", "Copier l’adresse publique"],
  copyValue: ["复制", "Copy", "コピー", "복사", "Kopieren", "Copier"],
  copied: ["已复制", "Copied", "コピーしました", "복사됨", "Kopiert", "Copié"],
  lan: ["局域网", "Local network", "ローカルネットワーク", "로컬 네트워크", "Lokales Netzwerk", "Réseau local"],
  broadcast: ["在局域网列表中显示", "Show in the LAN list", "LAN 一覧に表示", "LAN 목록에 표시", "In der LAN-Liste anzeigen", "Afficher dans la liste du réseau local"],
  localAddr: ["局域网联机地址", "LAN address", "LAN 接続アドレス", "LAN 접속 주소", "Adresse im lokalen Netzwerk", "Adresse de connexion locale"],
  publicAddr: ["公网联机地址", "Public address", "公開接続アドレス", "공인 접속 주소", "Öffentliche Verbindungsadresse", "Adresse de connexion publique"],
  own: ["自建 frps", "Self-hosted frps", "自前の frps", "자체 호스팅 frps", "Selbst gehosteter frps", "frps auto-hébergé"],
  warn: ["有模组要求 Java 25，这台服务器现在是 Java 21", "Some mods require Java 25. This server uses Java 21.", "Java 25 が必要な MOD があります。このサーバーは現在 Java 21 を使用しています", "일부 모드에는 Java 25가 필요합니다. 이 서버는 현재 Java 21을 사용합니다.", "Einige Mods erfordern Java 25. Dieser Server verwendet derzeit Java 21.", "Certains mods nécessitent Java 25. Ce serveur utilise actuellement Java 21."],
  impact: [
    "这只是提醒，不影响导入结果。装着这样的模组启动可能失败或部分功能不工作；要换的话到「设置 → 启动与内存」里选（MineDeck 可以自动下载便携版），也可以先保持现状。",
    "This warning does not affect the import. These mods may prevent startup or disable some features. Change Java in Settings → Startup and memory (MineDeck can download a portable version automatically) or keep the current version for now.",
    "この注意はインポート結果に影響しません。これらの MOD があると起動に失敗したり、一部の機能が使えなかったりする場合があります。「設定 → 起動とメモリ」で Java を変更するか、現状を維持できます。MineDeck はポータブル版を自動でダウンロードできます。",
    "이 알림은 가져오기 결과에 영향을 주지 않습니다. 해당 모드 때문에 시작에 실패하거나 일부 기능이 작동하지 않을 수 있습니다. 설정 → 시작 및 메모리에서 Java를 바꾸거나 현재 버전을 유지할 수 있습니다. MineDeck에서 포터블 버전을 자동으로 다운로드할 수 있습니다.",
    "Dieser Hinweis ändert nichts am Importergebnis. Mit diesen Mods kann der Start fehlschlagen oder es können Funktionen ausfallen. Unter Einstellungen → Start und Arbeitsspeicher können Sie Java wechseln oder vorerst die aktuelle Version behalten. MineDeck kann eine portable Version automatisch herunterladen.",
    "Cet avertissement ne change pas le résultat de l’importation. Ces mods peuvent empêcher le démarrage ou le fonctionnement de certaines fonctionnalités. Vous pouvez changer de version de Java dans Paramètres → Démarrage et mémoire (MineDeck peut télécharger une version portable automatiquement) ou conserver la version actuelle."
  ],
  java: ["更换 Java", "Change Java", "Java を変更", "Java 변경", "Java wechseln", "Changer de version de Java"],
  selected: ["已选 2 项", "2 items selected", "2 件選択中", "2개 선택됨", "2 Elemente ausgewählt", "2 éléments sélectionnés"],
  select: ["选择", "Select", "選択", "선택", "Auswählen", "Sélectionner"],
  download: ["下载", "Download", "ダウンロード", "다운로드", "Herunterladen", "Télécharger"],
  copyTo: ["复制到…", "Copy to…", "コピー先…", "복사 위치…", "Kopieren nach…", "Copier vers…"],
  moveTo: ["移动到…", "Move to…", "移動先…", "이동 위치…", "Verschieben nach…", "Déplacer vers…"],
  zip: ["压缩为 zip", "Compress to zip", "zip に圧縮", "zip으로 압축", "Als ZIP komprimieren", "Compresser en zip"],
  delete: ["删除", "Delete", "削除", "삭제", "Löschen", "Supprimer"],
  clear: ["取消选择", "Clear selection", "選択解除", "선택 해제", "Auswahl aufheben", "Désélectionner"],
  deleteTwo: ["删除 2 项？", "Delete 2 items?", "2 件を削除しますか？", "2개 항목을 삭제하시겠습니까?", "2 Elemente löschen?", "Supprimer 2 éléments ?"],
  trash: ["将移入「最近删除」，可在其中恢复。", "Moved to Recently deleted, where you can restore them.", "「最近削除した項目」に移動します。そこから復元できます。", "‘최근 삭제’로 이동하며 그곳에서 복원할 수 있습니다.", "Die Elemente werden nach „Zuletzt gelöscht“ verschoben und können dort wiederhergestellt werden.", "Les éléments seront placés dans «\u202fSuppressions récentes\u202f», où vous pourrez les restaurer."],
  uploading: ["文件正在上传", "Upload in progress", "ファイルのアップロード中", "파일 업로드 중", "Dateien werden hochgeladen", "Envoi de fichiers en cours"],
  leaveNote: ["离开此页将取消尚未传完的文件，已传完的文件会保留。", "Leaving this page cancels unfinished uploads. Completed files are kept.", "このページを離れると未完了のアップロードはキャンセルされます。完了したファイルは残ります。", "이 페이지를 나가면 완료되지 않은 업로드는 취소됩니다. 이미 업로드된 파일은 유지됩니다.", "Beim Verlassen dieser Seite werden laufende Uploads abgebrochen. Bereits hochgeladene Dateien bleiben erhalten.", "Si vous quittez cette page, les envois inachevés seront annulés. Les fichiers déjà envoyés seront conservés."],
  leave: ["离开", "Leave", "離れる", "나가기", "Verlassen", "Quitter"],
  stay: ["继续上传", "Continue upload", "アップロードを続ける", "업로드 계속", "Upload fortsetzen", "Poursuivre l’envoi"],
  restore: ["还原备份", "Restore backup", "バックアップを復元", "백업 복원", "Sicherung wiederherstellen", "Restaurer une sauvegarde"],
  summary: ["停止「{name}」，再把世界还原到备份 {file}", "Stop “{name}”, then restore the world from backup {file}", "「{name}」を停止し、バックアップからワールドを復元します。対象のバックアップは {file}", "‘{name}’ 서버를 중지하고 다음 백업에서 월드를 복원합니다. {file}", "„{name}“ stoppen und die Welt aus folgender Sicherung wiederherstellen: {file}", "Arrêter «\u202f{name}\u202f», puis restaurer le monde à partir de la sauvegarde {file}"],
  warning: ["停止：在线的 128 人会掉线；当前世界会被备份覆盖（还原前会自动再备份一次）", "Stopping will disconnect 128 online players. The backup will overwrite the current world. An automatic backup will be made first.", "停止するとオンラインの 128 人が切断されます。現在のワールドはバックアップで上書きされます（復元前に自動バックアップが作成されます）。", "중지하면 접속 중인 128명의 연결이 끊어집니다. 백업으로 현재 월드를 덮어씁니다. 복원 전에 자동 백업이 생성됩니다.", "Beim Stoppen werden 128 Spieler getrennt. Die Sicherung überschreibt die aktuelle Welt. Vor der Wiederherstellung wird automatisch eine weitere Sicherung erstellt.", "L’arrêt déconnectera les 128 joueurs en ligne. La sauvegarde remplacera le monde actuel. Une nouvelle sauvegarde sera créée automatiquement avant la restauration."],
  ack: ["我已查看上述改动，确认执行此危险操作", "I have reviewed the changes above and confirm this dangerous action", "上記の変更を確認し、この危険な操作の実行に同意します", "위 변경 사항을 검토했으며 이 위험한 작업의 실행을 확인합니다", "Ich habe die obigen Änderungen geprüft und bestätige die Ausführung dieser gefährlichen Aktion", "J’ai examiné les modifications ci-dessus et je confirme l’exécution de cette opération dangereuse"],
  reject: ["拒绝", "Reject", "拒否", "거부", "Ablehnen", "Refuser"],
  execute: ["确认执行", "Confirm action", "実行を確認", "실행 확인", "Ausführung bestätigen", "Confirmer l’exécution"],
  params: ["查看具体参数", "View parameters", "パラメーターを表示", "매개변수 보기", "Parameter anzeigen", "Afficher les paramètres"],
};

// 引导正文与 pages/welcome/index.js 的 TERMS 对应。保留英文声明和强调段落。
const notice = "NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT.";
const articles = {
  "zh-CN": [
    "在下载、安装或使用 MineDeck（以下简称“本软件”）前，请仔细阅读本协议。*您点击同意或实际使用本软件，即视为您已充分理解并同意接受本协议的全部约束。*",
    "本软件为开源、免费的 Minecraft Java 版服务端部署与管理辅助工具，仅从 Mojang、PaperMC 等公开上游渠道获取服务端程序并在本地配置运行环境。*本软件不包含、不托管亦不分发任何游戏客户端，不修改游戏程序本体，亦不提供任何绕过或破解正版验证的功能。*",
    "*非官方声明与主体说明*：本软件为独立开源项目，由个人作者发起并由开源社区贡献者共同参与开发与维护；随迹（杭州）信息技术有限公司仅为其提供官网托管、合规备案及相关基础设施支持，不改变本软件的社区开源属性。本项目及上述各方与 Mojang Studios、Microsoft 及网易公司（中国大陆地区《我的世界》运营方）均无任何隶属、合作、赞助或授权关系。@ “Minecraft”及相关商标归其各自权利人所有。",
    "*第三方协议遵守*：使用本软件搭建与运行服务端，您须严格遵守 *Minecraft 最终用户许可协议（EULA）*、Microsoft 服务协议及上游服务端项目的相关条款。本软件仅适配国际 Java 版服务端架构，与中国版《我的世界》账号体系互不相通；如涉及中国版相关服务，请另行遵守网易用户协议。",
    "*正版合规与参数配置*：本项目强烈建议您使用正版授权账号并开启正版验证。本软件仅提供对服务端原生配置文件的标准参数管理接口，不对任何规避验证的行为提供支持或引导；是否调整离线模式等配置由您自行决定并独立承担全部法律与安全后果。",
    "*第三方服务与对外运营责任*：本软件不对其引导下载或接入的第三方服务端核心、运行环境及内网穿透工具的可用性、合法性与安全性作任何担保。当您通过公网映射或内网穿透向他人开放服务器时，您即作为该服务器的实际运营者，须独立遵守所在地法律法规（含网络安全、数据合规及未成年人保护相关规定），并对服务器内容与运营行为承担全部责任。",
    "*开源许可与责任限制*：本软件源代码遵循 *GNU AGPL-3.0* 协议按“现状（AS IS）”提供，不附带任何明示或默示担保；本协议不构成对 AGPL-3.0 所赋予源代码权利的额外限制。在法律允许的最大范围内，因使用或无法使用本软件引发的任何数据丢失、账号异常、设备故障或其他直接/间接损失，项目作者、全体社区贡献者及随迹（杭州）信息技术有限公司均不承担赔偿责任。"
  ],
  en: [
    "Please read this agreement carefully before downloading, installing or using MineDeck (the “Software”). *By clicking Agree or using the Software, you acknowledge that you fully understand and agree to be bound by all of these terms.*",
    "The Software is a free, open-source tool for deploying and managing Minecraft: Java Edition servers. It obtains server software only from public upstream sources such as Mojang and PaperMC and configures the runtime locally. *It does not include, host or distribute game clients, modify the game itself, or provide any way to bypass or defeat account authentication.*",
    "*Independence and contributors.* This independent open-source project was initiated by an individual and is developed and maintained with the open-source community. 随迹（杭州）信息技术有限公司 provides only website hosting, regulatory filing and related infrastructure support. This does not change the community nature of the project. Neither the project nor any of these parties is affiliated with, partnered with, sponsored or authorized by Mojang Studios, Microsoft or NetEase (operator of Minecraft in mainland China). @ “Minecraft” and related trademarks belong to their respective owners.",
    "*Third-party agreements.* When setting up and running a server, you must comply with the *Minecraft End User License Agreement (EULA)*, the Microsoft Services Agreement and the terms of upstream server projects. The Software supports only the international Java Edition server architecture. Accounts are separate from Minecraft China. For services related to that edition, also comply with the NetEase user agreement.",
    "*Licensed accounts and configuration.* We strongly recommend using a licensed account and enabling account authentication. The Software only manages standard settings in native server configuration files. It offers no assistance or guidance for evading authentication. You decide whether to change settings such as offline mode and bear all resulting legal and security consequences.",
    "*Third-party services and server operation.* The Software makes no guarantees about the availability, legality or security of third-party server software, runtimes or tunneling tools it helps you download or connect to. When you make a server available to others through public port mapping or tunneling, you operate that server. You must comply with local laws and regulations, including those on cybersecurity, data compliance and protection of minors, and take full responsibility for its content and operation.",
    "*Open-source license and limitation of liability.* The source code is provided AS IS under the *GNU AGPL-3.0*, without express or implied warranties. This agreement adds no restrictions on rights to the source code granted by the AGPL-3.0. To the fullest extent permitted by law, the author, community contributors and 随迹（杭州）信息技术有限公司 are not liable for data loss, account issues, device failure or any other direct or indirect loss arising from use of or inability to use the Software."
  ],
  ja: [
    "MineDeck（以下「本ソフトウェア」）をダウンロード、インストール、または使用する前に、本規約をよくお読みください。*同意をクリックするか、実際に本ソフトウェアを使用すると、本規約の全条項を十分に理解し、その拘束を受けることに同意したものとみなされます。*",
    "本ソフトウェアは Minecraft Java 版サーバーの構築と管理を支援する無料のオープンソースツールです。Mojang、PaperMC など公開された上流の配布元からのみサーバープログラムを取得し、ローカルで実行環境を構成します。*ゲームクライアントの同梱、ホスト、配布やゲーム本体の改変は行わず、正規認証の回避や解除の機能も提供しません。*",
    "*非公式プロジェクトと関係者*　本ソフトウェアは個人が立ち上げ、オープンソースコミュニティの貢献者と共同で開発、保守する独立したプロジェクトです。随迹（杭州）信息技术有限公司は公式サイトのホスティング、法令上の届出、関連インフラの支援のみを行い、コミュニティ主体の性質は変わりません。本プロジェクトと各関係者は、Mojang Studios、Microsoft、網易（中国本土での Minecraft 運営会社）のいずれとも系列、提携、協賛、許諾関係にありません。@ 「Minecraft」および関連商標はそれぞれの権利者に帰属します。",
    "*第三者の規約*　サーバーの構築と運用に際し、*Minecraft エンドユーザー使用許諾契約（EULA）*、Microsoft サービス規約および上流のサーバープロジェクトの規約を厳守してください。本ソフトウェアは国際版 Java サーバー専用で、中国版のアカウントとは互換性がありません。中国版のサービスを利用する場合は網易の利用規約にも従ってください。",
    "*正規利用と設定*　正規アカウントの使用と認証の有効化を強く推奨します。管理できるのはサーバー標準の設定ファイルのパラメーターのみです。認証回避の支援や案内は行いません。オフラインモードなどの設定変更はご自身で判断し、法的およびセキュリティ上の結果について全責任を負うものとします。",
    "*第三者サービスと運営責任*　本ソフトウェアを通じてダウンロードまたは接続する第三者のサーバー本体、実行環境、トンネルツールの可用性、合法性、安全性は保証しません。ポート転送やトンネルでサーバーを他者に公開した場合、利用者がその運営者となります。サイバーセキュリティ、データ管理、未成年者保護を含む所在地の法令を遵守し、コンテンツと運営に全責任を負ってください。",
    "*ライセンスと責任の制限*　ソースコードは *GNU AGPL-3.0* に基づき現状のまま（AS IS）提供され、明示または黙示の保証はありません。本規約は AGPL-3.0 が認めるソースコードの権利に追加の制限を課しません。法律が認める最大限の範囲で、作者、すべてのコミュニティ貢献者および随迹（杭州）信息技术有限公司は、本ソフトウェアの使用または使用不能によるデータ損失、アカウントの異常、機器の故障、その他の直接的・間接的損害に対し賠償責任を負いません。"
  ],
  ko: [
    "MineDeck(이하 ‘소프트웨어’)을 다운로드, 설치 또는 사용하기 전에 이 약관을 주의 깊게 읽어 주세요. *동의를 클릭하거나 소프트웨어를 실제로 사용하면 약관 전체를 충분히 이해하고 그 적용에 동의한 것으로 봅니다.*",
    "이 소프트웨어는 Minecraft Java Edition 서버 구축과 관리를 돕는 무료 오픈 소스 도구입니다. Mojang, PaperMC 등 공개된 상위 배포처에서만 서버 프로그램을 받아 로컬 실행 환경을 구성합니다. *게임 클라이언트를 포함하거나 호스팅 또는 배포하지 않으며 게임 자체를 수정하거나 정품 인증을 우회 또는 무력화하는 기능을 제공하지 않습니다.*",
    "*비공식 프로젝트 및 참여자*　개인이 시작하고 오픈 소스 커뮤니티 기여자들과 함께 개발하고 유지하는 독립 프로젝트입니다. 随迹（杭州）信息技术有限公司는 공식 사이트 호스팅, 법정 신고 및 관련 인프라만 지원하며 프로젝트의 커뮤니티 기반 오픈 소스 성격은 바뀌지 않습니다. 프로젝트와 위 관계자는 Mojang Studios, Microsoft, NetEase(중국 본토 Minecraft 운영사)와 소속, 제휴, 후원 또는 허가 관계가 없습니다. @ ‘Minecraft’와 관련 상표는 각 권리자에게 귀속됩니다.",
    "*제3자 약관 준수*　서버를 구축하고 운영할 때 *Minecraft 최종 사용자 사용권 계약(EULA)*, Microsoft 서비스 계약 및 상위 서버 프로젝트의 약관을 엄격히 준수해야 합니다. 국제 Java Edition 서버 구조만 지원하며 중국판 Minecraft와 계정이 호환되지 않습니다. 중국판 관련 서비스를 이용할 경우 NetEase 이용 약관도 준수해야 합니다.",
    "*정품 사용 및 설정*　정식 라이선스 계정과 정품 인증 사용을 강력히 권장합니다. 서버 기본 설정 파일의 표준 매개변수 관리 기능만 제공하며 인증 회피를 지원하거나 안내하지 않습니다. 오프라인 모드 등 설정 변경은 사용자가 결정하며 모든 법적 및 보안상 결과에 대해 전적으로 책임을 집니다.",
    "*제3자 서비스 및 운영 책임*　다운로드하거나 연결하도록 안내하는 제3자의 서버 코어, 실행 환경 및 터널 도구의 가용성, 적법성, 안전성을 보장하지 않습니다. 포트 매핑이나 터널을 통해 서버를 다른 사람에게 개방하면 사용자가 실제 운영자가 됩니다. 사이버 보안, 데이터 규정 준수, 미성년자 보호를 포함한 현지 법령을 준수하고 서버 콘텐츠 및 운영에 전적으로 책임을 져야 합니다.",
    "*오픈 소스 라이선스 및 책임 제한*　소스 코드는 *GNU AGPL-3.0*에 따라 있는 그대로(AS IS) 제공되며 명시적 또는 묵시적 보증이 없습니다. 이 약관은 AGPL-3.0이 부여한 소스 코드 권리에 추가 제한을 두지 않습니다. 법이 허용하는 최대 범위에서 작성자, 모든 커뮤니티 기여자 및 随迹（杭州）信息技术有限公司는 소프트웨어 사용 또는 사용 불가로 인한 데이터 손실, 계정 이상, 기기 고장이나 기타 직접적 또는 간접적 손해에 대해 배상 책임을 지지 않습니다."
  ],
  de: [
    "Lesen Sie diese Vereinbarung sorgfältig durch, bevor Sie MineDeck (die „Software“) herunterladen, installieren oder verwenden. *Wenn Sie auf „Zustimmen“ klicken oder die Software nutzen, gilt dies als Bestätigung, dass Sie alle Bestimmungen vollständig verstanden haben und sie als verbindlich akzeptieren.*",
    "Die Software ist ein kostenloses Open-Source-Werkzeug zum Einrichten und Verwalten von Servern für Minecraft: Java Edition. Sie bezieht die Serverprogramme ausschließlich aus öffentlichen Originalquellen wie Mojang und PaperMC und richtet die Laufzeitumgebung lokal ein. *Sie enthält, hostet und verbreitet keine Spielclients, verändert das Spiel selbst nicht und bietet keine Funktionen zum Umgehen oder Ausschalten der Echtheitsprüfung.*",
    "*Unabhängigkeit und Beteiligte.* Eine Privatperson hat dieses unabhängige Open-Source-Projekt ins Leben gerufen. An der Entwicklung und Pflege wirken Mitglieder der Open-Source-Community mit. 随迹（杭州）信息技术有限公司 unterstützt ausschließlich das Hosting der Website, die vorgeschriebenen Meldungen und die zugehörige Infrastruktur. Das Projekt bleibt ein gemeinschaftliches Open-Source-Projekt. Weder das Projekt noch die genannten Beteiligten sind mit Mojang Studios, Microsoft oder NetEase (dem Betreiber von Minecraft in Festlandchina) verbunden, arbeiten mit ihnen zusammen oder werden von ihnen gesponsert oder autorisiert. @ „Minecraft“ und verwandte Marken gehören ihren jeweiligen Rechteinhabern.",
    "*Vereinbarungen mit Dritten.* Bei Einrichtung und Betrieb eines Servers müssen Sie den *Minecraft-Endbenutzerlizenzvertrag (EULA)*, den Microsoft-Servicevertrag und die Bedingungen der jeweiligen Serverprojekte einhalten. Die Software unterstützt nur die Serverarchitektur der internationalen Java Edition. Die Konten sind mit der chinesischen Ausgabe von Minecraft nicht kompatibel. Für deren Dienste gilt zusätzlich die Nutzungsvereinbarung von NetEase.",
    "*Lizenz und Einstellungen.* Wir empfehlen ausdrücklich, ein lizenziertes Konto zu verwenden und die Echtheitsprüfung zu aktivieren. Die Software verwaltet nur Standardparameter der ursprünglichen Serverkonfiguration. Sie enthält weder Hilfestellungen noch Anleitungen zum Umgehen der Prüfung. Sie entscheiden selbst über Änderungen etwa am Offlinemodus und tragen allein sämtliche rechtlichen und sicherheitsbezogenen Folgen.",
    "*Dienste Dritter und Verantwortung für den Betrieb.* Für die Verfügbarkeit, Rechtmäßigkeit und Sicherheit von Serverprogrammen, Laufzeitumgebungen und Tunnelwerkzeugen Dritter, deren Download oder Anbindung die Software ermöglicht, wird keine Gewähr übernommen. Wenn Sie Ihren Server über Portfreigaben oder Tunnel anderen zugänglich machen, sind Sie dessen Betreiber. Sie müssen die örtlichen Gesetze und Vorschriften einschließlich der Vorgaben zu Cybersicherheit, Datenverarbeitung und Jugendschutz einhalten und tragen die volle Verantwortung für Inhalte und Betrieb.",
    "*Open-Source-Lizenz und Haftungsbeschränkung.* Der Quellcode wird unter der *GNU AGPL-3.0* im vorliegenden Zustand (AS IS) ohne ausdrückliche oder stillschweigende Gewährleistung bereitgestellt. Diese Vereinbarung schränkt die durch die AGPL-3.0 gewährten Rechte am Quellcode nicht weiter ein. Soweit gesetzlich zulässig, haften der Autor, alle Mitwirkenden der Community und 随迹（杭州）信息技术有限公司 nicht für Datenverluste, Kontoprobleme, Geräteschäden oder andere direkte oder indirekte Schäden infolge der Nutzung oder der Unmöglichkeit der Nutzung dieser Software."
  ],
  fr: [
    "Veuillez lire attentivement cet accord avant de télécharger, d’installer ou d’utiliser MineDeck (le «\u202flogiciel\u202f»). *En cliquant sur «\u202fAccepter\u202f» ou en utilisant le logiciel, vous reconnaissez avoir parfaitement compris et accepté l’intégralité des conditions de cet accord.*",
    "Ce logiciel libre et gratuit facilite le déploiement et la gestion de serveurs Minecraft: Java Edition. Il récupère les programmes serveur exclusivement auprès de sources publiques d’origine telles que Mojang et PaperMC, puis configure l’environnement d’exécution localement. *Il ne contient, n’héberge et ne distribue aucun client de jeu, ne modifie pas le jeu lui-même et ne permet pas de contourner ou de neutraliser l’authentification des comptes.*",
    "*Indépendance et intervenants.* Ce projet libre et indépendant a été lancé par un particulier. Des membres de la communauté participent à son développement et à sa maintenance. 随迹（杭州）信息技术有限公司 fournit uniquement l’hébergement du site officiel, une assistance aux formalités réglementaires et l’infrastructure associée. Le projet conserve son caractère libre et communautaire. Ni le projet ni les parties citées ne sont affiliés, associés, parrainés ou agréés par Mojang Studios, Microsoft ou NetEase, exploitant de Minecraft en Chine continentale. @ «\u202fMinecraft\u202f» et les marques associées appartiennent à leurs titulaires respectifs.",
    "*Accords de tiers.* Pour installer et exploiter un serveur, vous devez respecter le *contrat de licence utilisateur final de Minecraft (EULA)*, le contrat de services Microsoft et les conditions des projets serveur concernés. Le logiciel prend uniquement en charge l’architecture serveur de l’édition Java internationale. Les comptes ne sont pas compatibles avec l’édition chinoise de Minecraft. Pour les services de cette édition, respectez également le contrat utilisateur de NetEase.",
    "*Licence et configuration.* Nous recommandons vivement l’utilisation d’un compte sous licence et l’activation de l’authentification. Le logiciel permet uniquement de gérer les paramètres standard des fichiers de configuration natifs du serveur. Il ne fournit aucune aide ni instruction pour contourner cette vérification. Vous décidez de modifier ou non des paramètres tels que le mode hors ligne et assumez seul toutes les conséquences juridiques et les risques de sécurité qui en découlent.",
    "*Services tiers et responsabilité de l’exploitation.* Le logiciel n’offre aucune garantie quant à la disponibilité, la légalité ou la sécurité des programmes serveur, environnements d’exécution et outils de tunnel tiers dont il facilite le téléchargement ou la connexion. Lorsque vous ouvrez un serveur à d’autres personnes par redirection de ports ou par tunnel, vous en devenez l’exploitant. Vous devez respecter la réglementation locale, notamment en matière de cybersécurité, de traitement des données et de protection des mineurs. Vous assumez l’entière responsabilité du contenu et de l’exploitation du serveur.",
    "*Licence libre et limitation de responsabilité.* Le code source est fourni en l’état (AS IS) sous licence *GNU AGPL-3.0*, sans garantie expresse ou implicite. Cet accord ne restreint pas davantage les droits sur le code source accordés par l’AGPL-3.0. Dans toute la mesure permise par la loi, l’auteur, les contributeurs de la communauté et 随迹（杭州）信息技术有限公司 déclinent toute responsabilité en cas de perte de données, de problème de compte, de panne matérielle ou de tout autre dommage direct ou indirect résultant de l’utilisation du logiciel ou de l’impossibilité de l’utiliser."
  ]
};

// 每个子场景只保留影响横向尺寸和操作可达性的区域。高度是截取范围，宽度由真实 iframe 视口决定。
const scenes = [
  ["语言入口", "globe", { welcome: "首次引导", login: "登录页", appearance: "设置 → 外观", dirty: "未保存" }],
  ["向导底栏", "arrowRight", { wizard: "新建与导入" }],
  ["协议与权限", "shield", { terms: "首次协议", update: "协议更新", permission: "权限说明" }],
  ["导航与服务器", "server", { side: "两处侧栏", home: "首页卡片", head: "详情页头" }],
  ["联机与操作", "list", { network: "联机双栏", segment: "分段选择", task: "任务警告", files: "批量操作", upload: "上传时关窗", assistant: "助手确认" }],
];
const plans = {
  welcome: [entry, 490, 390, "页首先选语言", "协议之前放地球图标与语言自称，选错后仍能辨认。展开列表更直观，但会把协议推到下方。", "展开全部自称"],
  login: [entry, 510, 440, "表单顶部", "键盘弹起时，语言入口、标题和表单一起滚动，登录键固定在底部。", "展开全部自称"],
  appearance: [entry, 460, 400, "外观第一项", "沿齿轮、调色板、地球图标找回语言。菜单首项可恢复跟随系统。", "展开全部自称"],
  dirty: [unsaved, 380, 320, "保留草稿，推迟应用", "保留已有的离开确认。只在保存成功或明确放弃后应用目标语言，取消则保留原语言和草稿。"],
  wizard: [wizard, 232, 180, "放不下时步骤点另起一行", "按实际点击区判断。放得下时沿用一行，发生重叠时让步骤点独占一行，保留两个按钮的左右位置。", "放不下时按钮分行"],
  terms: [onboard, 600, 760, "正文滚动，操作固定", "协议、下载源和同意开关可滚动。拒绝与同意留在底部，按可用宽度换行，不要求先读到底。"],
  update: [onboard, 600, 760, "保留退出入口", "更新协议沿用同一操作区，省去首次配置。未打开同意开关时，也可以直接拒绝并退出。"],
  permission: [onboard, 570, 760, "长标题与路径折行", "空间不足时才增高。悬停或点信息图标查看权限与扫描范围。"],
  side: [sidebars, 460, 370, "保留 200 px 侧栏", "保留待确认数字。分类名放不下时按内容增高，窄屏仍可横滑。"],
  home: [home, 520, 350, "名称最多两行", "收藏和更多保持在右上角。名称超出两行时可悬停查看全文。三个等宽区域容不下文字时，状态才独占一行。"],
  head: [header, 370, 285, "长地址按需折行", "保留启停和复制键的位置。地址放不下时只在冒号后断行，端口与右方括号相连。"],
  network: [network, 480, 400, "保留联机双栏", "开关标签按需折行。IPv6 只在冒号后断行，保留完整端口和复制键。"],
  segment: [sourcePanel, 360, 290, "空间不足时纵排", "先按原有分段分配宽度。任一选项的内容放不下时才纵排，保留字号和点击区。"],
  task: [task, 465, 330, null, "任务警告 · 上版已核对六语及 320、360、390、768、1024、1280 px。文件名可折行，悬停或点标题查看说明。"],
  files: [files, 550, 490, "工具栏按需折行", "工具按钮按实际空间换行，相邻点击区分开。文件名保持单行，悬停看全名。可恢复的删除沿用现有确认框。"],
  upload: [upload, 390, 335, null, "上传时关窗 · 上版已核对六语及 320、360、390、768、1024、1280 px。保留离开和继续上传两项操作。"],
  assistant: [assistant, 530, 500, null, "助手确认 · 上版已核对六语及 320、360、390、768、1024、1280 px。保留完整对象、后果、危险操作开关和拒绝键。"],
};
const widths = [320, 360, 390, 768, 1024, 1280];
const contentChoices = { long: "极长内容", short: "普通内容" };
const options = {
  wizard: { flow: { four: "新建 4 步", three: "新建 3 步", import: "导入整合包" }, phase: { normal: "普通", disabled: "禁用", busy: "提交中" } },
  login: { form: { normal: "普通", failed: "密码错误", keyboard: "错误 + 键盘" } },
  head: { status: { stopping: "停止中", running: "运行中", stopped: "已停止" } },
};
for (const scene of ["home", "head", "network", "task", "files", "assistant"]) {
  options[scene] = { content: contentChoices, ...options[scene] };
}
const query = new URLSearchParams(location.search);
function param(key, valid, fallback) {
  return valid.includes(query.get(key)) ? query.get(key) : fallback;
}
const state = {
  scene: param("scene", Object.keys(plans), "wizard"),
  lang: param("lang", Object.keys(names), "de"),
  w: Number(param("w", widths.map(String), "360")),
  theme: param("theme", ["light", "dark"], "light"),
};
for (const group of Object.values(options)) {
  for (const [key, choices] of Object.entries(group)) state[key] = param(key, Object.keys(choices), Object.keys(choices)[0]);
}
const $ = id => document.getElementById(id);
const div = (cls, ...kids) => h("div", { class: cls }, ...kids);
const span = (cls, ...kids) => h("span", { class: cls }, ...kids);
const ic = name => h("span", { html: icon(name) }).firstElementChild;
const txt = key => words[key][codes.indexOf(state.lang)];
const button = (cls, props, ...kids) => h("button", { type: "button", class: cls, ...props }, ...kids);
const action = (key, cls = "", props) => button("k-btn " + cls, props, txt(key));
const glyph = (name, label, cls = "k-btn-ico", props) => button(cls, { "aria-label": label, title: label, ...props }, ic(name));
const logo = () => h("img", { class: "wl-logo", src: "../../internal/web/ui/img/logo-48.png", alt: "", width: 48, height: 48 });
const narrow = () => state.w < 1024;
const report = message => { $("feedback").textContent = message; };
// 两组地址都取自文档专用网段。
const samples = {
  short: {
    names: ["Aurora", "Fjord", "Vale"],
    address: "192.0.2.8:25565",
    local: "192.0.2.7:25565",
    archive: "world.zip",
    mod: "biomes.jar",
  },
  long: {
    names: ["AuroraValley-CrossRegion-Survival-2026", "Fjord", "Étoile du Nord — 雪原と森"],
    address: "[2001:db8:85a3:1234:5678:8a2e:370:7334]:25565",
    local: "[2001:db8:1:2::42]:25565",
    archive: "AuroraValley-2026-12-28-before-world-upgrade-with-all-dimensions-and-player-inventories-0000000000000428.zip",
    mod: "international_world_generation_extended_biome_compatibility_patch_neoforge_1.21.1_20261228_release_candidate_7.jar",
  },
};
const sample = () => samples[state.content];

function toggle(label, on = false, changed) {
  return button("k-sw", { role: "switch", "aria-label": label, "aria-checked": String(on),
    onclick(e) {
      const sw = e.currentTarget;
      const checked = sw.getAttribute("aria-checked") !== "true";
      sw.setAttribute("aria-checked", String(checked));
      changed?.(checked);
    } });
}
function selectedGroup(cls, buttons) {
  const group = div(cls, buttons);
  buttons.forEach(b => b.addEventListener("click", () => {
    for (const item of buttons) {
      item.classList.toggle("is-on", item === b);
      item.setAttribute("aria-pressed", String(item === b));
    }
  }));
  return group;
}

function article() {
  const parts = articles[state.lang].map((line, i) => {
    const content = line.split("*").map((s, n) => {
      if (n % 2) return h("b", { class: i === 0 ? "wl-em" : "", text: s });
      if (!s.includes("@")) return s;
      const [before, after] = s.split("@");
      return [before, h("i", { lang: "en", text: notice }), after];
    });
    return h(i < 2 ? "p" : "li", null, content);
  });
  return div("wl-col wl-terms", h("h2", { class: "wl-h", text: txt("terms") }),
    div("wl-scroll-wrap", h("div", { class: "wl-tx", tabindex: "0", "aria-label": txt("terms") },
      parts[0], parts[1], h("ol", null, parts.slice(2)))));
}

function welcomeHead() {
  return div("wl-head", logo(), div("wl-ht", h("h1", { text: txt("welcome") }), h("p", { text: txt("about") })));
}
function dialog(title, content, buttons, width = 380) {
  const panel = div("k-dlg", div("k-dlg-col", div("k-dlg-head", div("k-dlg-title", title)), content),
    div("k-dlg-acts", buttons));
  panel.style.width = width + "px";
  return panel;
}
function systemLanguage() {
  let traditional = false;
  for (const tag of navigator.languages || [navigator.language]) {
    const lang = tag.toLowerCase().split("-")[0];
    if (lang === "zh") {
      if (/-(hant|tw|hk|mo)\b/i.test(tag)) { traditional = true; continue; }
      return "zh-CN";
    }
    if (Object.hasOwn(names, lang)) return lang;
  }
  return traditional ? "zh-CN" : "en";
}
function languagePicker(variant) {
  if (!variant) return null;
  const choice = (language, label) => button("pick-item", {
    lang: language, "aria-pressed": String(language === state.lang),
    onclick: () => change("lang", language || systemLanguage()),
  }, language === state.lang ? ic("check") : null, label);
  const list = div("pick-list", choice(null, txt("auto")), Object.entries(names).map(([lang, name]) => choice(lang, name)));
  if (variant === 2) return list;
  const open = button("k-btn pick-open", { "aria-label": txt("language") + " · " + names[state.lang],
    "aria-haspopup": "dialog", onclick() {
      menu.showModal();
      menu.querySelector('[aria-pressed="true"]').focus();
    } }, ic("globe"), names[state.lang], ic("chevronDown"));
  const menu = h("dialog", { class: "pick-menu", "aria-label": txt("language"),
    onclick: e => { if (e.target === menu) menu.close(); } }, list);
  return div("pick", open, menu);
}

function entry(variant) {
  const picker = languagePicker(variant);
  if (state.scene === "welcome") {
    return div("entry-welcome", picker, welcomeHead(), div("wl-pnl", article()));
  }
  if (state.scene === "login") {
    const bad = state.form !== "normal";
    const brand = span("lg-brand", logo(), span("", "MineDeck " + txt("remote")));
    const field = div("k-field" + (bad ? " is-bad" : ""), div("k-field-lb", txt("password")),
      h("div", { class: "k-field-box", onclick: e => e.currentTarget.querySelector("input").focus() },
        h("input", { class: "k-field-in", readonly: true, "aria-label": txt("password"),
        value: bad ? "••••••••" : "", autocomplete: "off" })),
      div("k-field-note" + (bad ? " is-bad" : ""), txt(bad ? "wrong" : "passwordNote")));
    const box = dialog(brand, field, action("login", "k-btn-pri"), 360);
    if (picker) box.querySelector(".k-dlg-col").prepend(picker);
    return div("center login", box);
  }
  const mode = selectedGroup("sa-seg", ["auto", "light", "dark"].map((key, i) =>
    button(i ? "" : "is-on", { "aria-pressed": String(!i) }, ic(["monitor", "sun", "moon"][i]), span("", txt(key)))));
  return div("entry-looks", div("path", ic("gear"), txt("settings"), ic("chevronRight"), ic("palette"), txt("looks")),
    div("st-cp", div("sa-col", picker && div("sa-f", div("sa-lb", txt("language")), picker),
      div("sa-f", div("sa-lb", txt("mode")), mode))));
}

function unsaved(variant) {
  const target = state.lang === "en" ? "zh-CN" : "en";
  const [before, after] = txt("defer").split("{lang}");
  const apply = () => change("scene", "appearance", variant ? { lang: target } : {});
  return div("center", dialog(txt("dirty"), div("k-dlg-body", txt("changes"),
    variant ? h("p", { class: "defer" }, before, h("strong", { lang: target, text: names[target] }), after) : null), [
    action("cancel", "", { onclick: () => change("scene", "appearance") }),
    action("discard", "k-btn-sdg", { onclick: apply }), action("save", "k-btn-pri k-fk", { onclick: apply })]));
}

// 末步与 shell/dock.js 一致。返回键有箭头，创建和导入键均为 wbtn-plain。
function wizard() {
  const importing = state.flow === "import";
  const count = state.flow === "four" ? 4 : 3;
  const busy = state.phase === "busy";
  const blocked = state.phase === "disabled";
  const label = importing ? (busy ? "importing" : "import") : (busy ? "creating" : "create");
  const dots = Array.from({ length: count }, (_, i) => button("wnav-dot wnav-dot-pick" + (i + 1 === count ? " on" : ""), {
    "aria-label": txt("step").replace("{i}", i + 1).replace("{n}", count),
    "aria-current": i + 1 === count ? "step" : null, disabled: busy,
  }));
  const nav = div("wnav-in",
    button("wbtn wbtn-back", { "aria-disabled": String(busy) }, span("wbtn-lbl", ic("chevronRight"), txt("previous"))),
    div("wnav-dots", dots),
    button("wbtn wbtn-next wbtn-plain", { "aria-disabled": String(busy || blocked), "aria-busy": String(busy),
      title: blocked ? txt("node") : null }, span("wbtn-lbl", txt(label))));
  return div("wizard", h("h2", { text: txt("netStep") }), blocked ? div("blocked", txt("node")) : null, div("wnav", nav));
}

function fields() {
  const buttons = ["fastest", "mirrors", "official"].map((key, i) =>
    button("k-seg-opt" + (i === 0 ? " is-on" : ""), { "aria-pressed": String(!i) }, span("", txt(key))));
  return div("wl-col wl-fields",
    div("wl-f", div("wl-lb", span("", txt("sources"))), selectedGroup("k-seg", buttons)),
    div("wl-f", div("wl-lb", span("", txt("folder"))), div("wl-pb", ic("folder"), span("wl-pt", "MineDeck/servers"))));
}
function sourcePanel() {
  return div("center", div("wl-pnl is-fit source-only", fields()));
}
function onboard() {
  const permission = state.scene === "permission";
  const back = action(permission ? "skip" : "quit", "", { "data-exit": true });
  const next = action(permission ? "exclude" : "begin", "");
  back.className = "wl-b wl-b-quit";
  next.className = "wl-b wl-b-next";
  const nav = div("wl-nav", div("wl-in", back, next));
  let page;
  if (permission) {
    const info = glyph("info", txt("permission"), "wl-sinfo", { title: null, "data-help": txt("permission") });
    const update = () => {
      const off = !page.querySelector('[aria-checked="true"]');
      next.textContent = txt(off ? "start" : "exclude");
      back.hidden = off;
    };
    const row = (key, path) => div("wl-tg", toggle(txt(key), key === "exe", update),
      span("wl-at", txt(key)), span("wl-dp", path));
    page = div("wl-page is-mv", div("wl-head", h("h1", { class: "wl-q", text: txt("security") })),
      div("wl-pnl is-fit wl-df", row("exe", "MineDeck.exe"), row("frp", "runtimes/frpc、cache/frpc"),
        div("wl-steps wl-dfs", ic("lock"), span("wl-dft", txt("idle")), span("k-sp"), info)));
  } else {
    next.setAttribute("aria-disabled", "true");
    const sw = toggle(txt("agree"), false, on => {
      next.setAttribute("aria-disabled", String(!on));
      bar.classList.remove("is-bad");
    });
    const [pre, post] = txt("agree").split("Minecraft EULA");
    const bar = div("wl-agree", sw, span("wl-at", pre, h("a", { role: "link", tabindex: "0", text: "Minecraft EULA" }), post),
      span("wl-msg", txt("required")));
    next.addEventListener("click", () => {
      if (sw.getAttribute("aria-checked") === "false") {
        bar.classList.add("is-bad");
        sw.focus();
      }
    });
    page = div("wl-page", welcomeHead(), div("wl-pnl", article(), state.scene === "terms" ? fields() : null, bar));
  }
  return div(permission ? "onboard" : "onboard agreement", page, nav);
}

function sidebar(isSettings) {
  const prefix = isSettings ? "st" : "in";
  const tabClass = isSettings ? "st-nav-item" : "in-tab";
  const tab = (key, symbol, active = false) => button(tabClass + (active ? " is-on" : ""),
    { "aria-current": active && "page" }, ic(symbol), span("", txt(key)));
  const subs = (...keys) => div(prefix + "-subs", keys.map((key, i) =>
    button(prefix + "-sub" + (i ? "" : " is-on"), { "aria-current": i === 0 && "page" }, span("", txt(key)),
      key === "tools" ? h("span", { class: "st-cnt", text: 128, title: txt("pending"), "aria-label": txt("pending") }) : null)));
  return isSettings
    ? div("st-nav k-side", tab("downloads", "globe"), tab("ai", "sparkle", true), subs("tools", "usage"), tab("remote", "phone"), tab("looks", "palette"))
    : div("in-snav k-side", tab("world", "map"), tab("addons", "plug"), tab("scheduled", "clock"), tab("settings", "gear", true), subs("jvm", "raw"));
}
function sidebars() {
  return div("side-pair", sidebar(true), sidebar(false));
}
function badge(status, cls) {
  const color = { stopping: "is-warm", stopped: "is-off", running: "is-ok" }[status];
  return span(cls + " " + color, h("i", { "aria-hidden": "true" }), txt(status));
}
function serverAction(key, symbol, cls = "", disabled = false) {
  return button("k-btn " + cls, { "aria-disabled": String(disabled) }, ic(symbol), span("", txt(key)));
}
function copyAddress(className = "k-btn-ico", symbol = "copy", value = sample().address) {
  const btn = glyph(symbol, txt(value === sample().address ? "copy" : "copyValue"), className, {
    "data-copy": true,
    onclick() {
      btn.replaceChildren(ic("check"));
      btn.setAttribute("aria-label", txt("copied"));
      report("模拟复制完整地址　" + value);
    }
  });
  return btn;
}
function tools(home) {
  return div(home ? "hm-tools" : "in-cb in-tools", glyph("star", txt("pin"), home ? "hm-pin" : "in-rb"),
    glyph("more", txt("more"), home ? "hm-more" : "in-rb"));
}
function headAvatar(core) {
  return h("span", { html: avatar(core) }).firstElementChild;
}
function home() {
  const stat = (key, value) => div("", div("hm-stats-k", txt(key)), div("hm-stats-v" + (key === "players" ? " is-ok" : ""), value));
  const cards = ["fabric", "paper", "vanilla"].map((core, i) => {
    const status = i === 1 ? "running" : "stopping";
    const name = sample().names[i];
    const title = div("hm-title", div("hm-nm-row", button("hm-lc-nm", { title: name }, name)),
      div("hm-meta", ["Fabric", "Paper", "Vanilla"][i] + " · 1.21.1"));
    const st = badge(status, "hm-stbr");
    return h("article", { class: "hm-lc", "data-core": core },
      div("hm-cover", headAvatar(core), title, tools(true)),
      div("hm-inner", div("hm-stats", stat("players", [[128, 32, 8][i], h("small", { text: "/200" })]), stat("uptime", ["12:34", "3:12", "0:56"][i])),
        div("hm-acts", serverAction("console", "console", "hm-act-btn"), st,
          serverAction("stop", "stop", "k-btn-sdg hm-act-btn", status === "stopping"),
          copyAddress("k-btn k-btn-ghost k-btn-ico-round hm-act-copy", "globe"))));
  });
  return div("hm-page", div("hm-live", cards));
}
function header() {
  const { names: [name], address } = sample();
  const status = state.status;
  const off = status === "stopped";
  const addr = span("in-addr" + (status === "running" ? "" : " is-off"),
    button("in-addr-go", { title: address }, ic("globe"), span("in-addr-v", address)), copyAddress());
  const stats = [
    button("in-cb in-kv is-go", {}, div("in-kv-k", txt("players")), div("in-kv-v is-ok", "128", h("small", { text: "/200" }))),
    div("in-cb in-kv", div("in-kv-k", txt("uptime")), div("in-kv-v", "12:34"))
  ];
  return div("in-page", div("in-head",
    h("div", { class: "in-cover", "data-core": "fabric" }, headAvatar("fabric"),
      div("in-title", h("div", { class: "in-nm", text: name, title: name }), div("in-meta", "Fabric · 1.21.1")), off ? null : stats, tools(false)),
    div("in-acts", badge(status, "in-stbr"), serverAction("restart", "refresh", "", status !== "running"),
      serverAction(off ? "launch" : "stop", off ? "play" : "stop", off ? "in-btn-go" : "k-btn-sdg"), addr, span("k-sp"))));
}

function detail(content) {
  return div("in-page", div("in-body", div("in-cp", content)));
}
function network() {
  const { address, local } = sample();
  const lan = div("np-lanp", div("np-lh", ic("wifi"), span("np-lh-title", txt("lan")),
    div("np-lh-right", span("k-sw-row", toggle(txt("broadcast"), true), span("k-sw-lbl", txt("broadcast"))))),
    div("np-lbody", span("np-lb", txt("localAddr")), div("np-bigaddr", span("np-bigaddr-mono", local), copyAddress("k-btn-ico", "copy", local))));
  const own = div("np-lanp np-frpp is-on", div("np-lh", span("k-sw-row", toggle(txt("own"), true), span("k-sw-lbl", txt("own")))),
    div("np-lbody", span("np-lb", txt("publicAddr")), div("np-bigaddr", span("np-bigaddr-mono", address), copyAddress())));
  return detail(div("np-root", div("np-lan-split", lan, own)));
}
function task() {
  const title = h("div", { class: "tk-wt", role: "button", tabindex: "0", "data-help": txt("impact") }, ic("warn"), span("", txt("warn")));
  const warning = div("tk-wb", title, h("ul", { class: "tk-wi" }, h("li", { class: "tk-mono", text: sample().mod })),
    div("tk-wa", action("java", "k-btn-sm")));
  return div("tk-page", div("tk-panel", div("tk-col", div("tk-warn-list", warning))));
}
function files() {
  const items = [sample().archive, sample().mod];
  const acts = div("fm-acts", span("fm-seln", txt("selected")),
    [["download", "download"], ["copy", "copyTo"], ["moveTo", "moveTo"], ["archive", "zip"], ["trash", "delete"]].map(
      ([name, key]) => glyph(name, txt(key), "k-btn-ico fm-ib" + (key === "delete" ? " is-dgr" : ""))),
    span("fm-vr"), glyph("x", txt("clear"), "k-btn-ico fm-ib"));
  const rows = items.map(name => div("fm-row is-on",
    span("fm-cbw", glyph("check", txt("select") + " " + name, "fm-cb is-on")), span("fm-ic", ic("doc")),
    div("fm-nmw", h("span", { class: "fm-nm", title: name, text: name })),
    span("fm-sz", "128 MB"), span("fm-tm", "12-28 15:40"), glyph("more", txt("more"), "fm-more")));
  const box = dialog(txt("deleteTwo"), div("k-dlg-body", txt("trash")),
    [action("cancel", "k-fk"), action("delete", "k-btn-dgr")], 344);
  return div("file-preview", detail([div("fm-top", acts), rows]), div("center", box));
}
function upload() {
  return div("center", dialog(txt("uploading"), div("k-dlg-body", txt("leaveNote")),
    [action("leave", "k-btn-sdg"), action("stay", "k-btn-pri k-fk")]));
}
function assistant() {
  const { names: [name], archive } = sample();
  const summary = txt("summary").replace("{name}", name).replace("{file}", archive);
  const approve = action("execute", "k-btn-dgr", { "aria-disabled": "true" });
  const sw = toggle(txt("ack"), false, checked => approve.setAttribute("aria-disabled", String(!checked)));
  approve.addEventListener("click", () => {
    if (approve.getAttribute("aria-disabled") === "true") sw.focus();
  });
  const body = div("as-dk-body", div("as-dk-who", name),
    div("as-dk-sum", summary),
    div("as-dk-warn", ic("warn"), span("", txt("warning"))));
  const params = div("file-name", "inst = " + name, h("br"), "file = " + archive, h("br"), "stopFirst = true");
  params.hidden = true;
  body.append(params);
  const head = div("as-dk-hd", span("as-dk-ic is-danger", ic("warn")), span("as-dk-title", txt("restore")),
    glyph("doc", txt("params"), "k-btn-ico as-dk-args-btn", { onclick: () => { params.hidden = !params.hidden; } }),
    h("small", { class: "as-dk-pos", text: "1 / 128" }));
  return div("center", div("as-dock", div("as-dk is-danger", head,
    h("div", { class: "k-scroll card-body", tabindex: "0" }, body),
    div("as-sw-wrap", sw, span("as-sw-txt", txt("ack"))),
    div("as-dk-ft", div("as-acts", action("reject", "k-btn-ghost k-fk"), approve)))));
}

// 说明独立于正文，悬停时显示，点击可固定，Esc 或点别处收起。
function attachHelp(doc) {
  let tip, pinned;
  function hide() {
    tip?.remove();
    tip = pinned = null;
  }
  function show(anchor, pin) {
    hide();
    pinned = pin ? anchor : null;
    tip = h("div", { class: "k-tip is-on" + (pin ? " pinned" : ""), role: "tooltip", text: anchor.dataset.help });
    doc.body.append(tip);
    const rect = anchor.getBoundingClientRect();
    const { clientWidth, clientHeight } = doc.documentElement;
    const top = rect.top - tip.offsetHeight - 8;
    tip.style.left = Math.max(8, Math.min(clientWidth - tip.offsetWidth - 8, rect.left)) + "px";
    tip.style.top = Math.max(8, top >= 8 ? top : Math.min(rect.bottom + 8, clientHeight - tip.offsetHeight - 8)) + "px";
  }
  doc.addEventListener("pointerover", e => {
    const anchor = e.target.closest("[data-help]");
    if (anchor && !pinned?.isConnected && !anchor.contains(e.relatedTarget)) show(anchor, false);
  });
  doc.addEventListener("pointerout", e => {
    const anchor = e.target.closest("[data-help]");
    if (anchor && !pinned && !anchor.contains(e.relatedTarget)) hide();
  });
  doc.addEventListener("click", e => {
    if (tip?.contains(e.target)) return;
    const anchor = e.target.closest("[data-help]");
    if (anchor && anchor !== pinned) show(anchor, true);
    else hide();
  });
  doc.addEventListener("keydown", e => {
    if (tip && e.key === "Escape") { hide(); e.stopImmediatePropagation(); }
  });
  doc.addEventListener("scroll", e => { if (e.target !== tip) hide(); }, true);
}

// 所有坐标取自预览文档。外层 iframe 的 transform 不参与内部布局和点击区计算。
const controlSelector = "button,input,[role=button],[role=link],[role=switch]";
const computed = el => el.ownerDocument.defaultView.getComputedStyle(el);
function hitBox(el) {
  const rect = (el.closest(".k-field-box") || el).getBoundingClientRect();
  const box = { left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom };
  if (el.matches(".wnav-dot,.k-btn-ico,.k-sw,.fm-cb")) {
    const before = el.ownerDocument.defaultView.getComputedStyle(el, "::before");
    if (before.position === "absolute" && before.content !== "none" && before.pointerEvents !== "none") {
      const style = el.ownerDocument.defaultView.getComputedStyle(el);
      const borders = [style.borderLeftWidth, style.borderRightWidth, style.borderTopWidth, style.borderBottomWidth];
      for (const [index, edge] of Object.keys(box).entries()) {
        const inset = Math.min(0, (parseFloat(before[edge]) || 0) + parseFloat(borders[index]));
        box[edge] += edge === "left" || edge === "top" ? inset : -inset;
      }
    }
  }
  return { ...box, width: box.right - box.left, height: box.bottom - box.top };
}

function minimum(el, token, touch) {
  const floor = touch ? 30 : 0;
  let w = floor, h = floor;
  if (el.matches(".wbtn,.wl-b")) h = token("h-nav");
  else if (el.matches(".k-sw")) { w = token("w-switch"); h = token("h-switch"); }
  else if (el.matches(".k-btn-ico,.fm-more,.wl-sinfo")) w = h = token("h-chip");
  else if (el.matches(".k-btn-sm,.in-addr-go")) h = token("h-chip");
  else if (el.matches(".k-btn-ico-round")) w = h = token("h-btn");
  else if (el.matches(".k-field-in")) h = token("h-field");
  else if (el.matches(".k-seg-opt,.sa-seg > button")) h = token("h-field") - 2 * token("sp-4");
  else if (el.matches(".st-sub,.in-sub")) h = token("h-pill");
  else if (el.matches(".k-btn,.pick-item,.st-nav-item,.in-tab")) h = token("h-btn");
  return [Math.max(floor, w), Math.max(floor, h)];
}
const round = value => Math.round(value * 10) / 10;
const describe = el => (el.getAttribute("aria-label") || el.textContent.trim() || el.className || el.localName).slice(0, 34);

// scrollWidth 无法识别居中后从左侧裁掉的文字。单独比较直接文本行和子节点与容器的边界。
// 可滚动的轴保留原有行为。仅测量可见标记，按钮的透明扩展区单独计算。
function overflowOf(el, style = computed(el)) {
  if (!el.clientWidth || !el.clientHeight || el.matches("body,.wnav-dot,.k-sw,.k-btn-ico,.fm-cb,.wnav-dots,input,.k-tip")) return "";
  // 截取区与滚动视口只规定可看见的范围。内部文字、按钮仍逐项检查。
  if (el.parentElement === el.ownerDocument.body || el.matches(".center,.k-dlg,.k-dlg-col,.wl-scroll-wrap,.wl-tx,.card-body,.tk-warn-list,.k-side")) return "";
  if (el.matches(".fm-nm[title],.two-lines[title]") && el.title === el.textContent) return "";
  const allowX = /auto|scroll/.test(style.overflowX);
  const allowY = /auto|scroll/.test(style.overflowY);
  const rect = el.getBoundingClientRect();
  let dx = !allowX && style.overflowX !== "visible" ? el.scrollWidth - el.clientWidth : 0;
  let dy = !allowY && style.overflowY !== "visible" ? el.scrollHeight - el.clientHeight : 0;
  const check = (box, text) => {
    if (!allowX) dx = Math.max(dx, rect.left - box.left, box.right - rect.right);
    if (!allowY && !text) dy = Math.max(dy, rect.top - box.top, box.bottom - rect.bottom);
  };
  for (const child of el.childNodes) {
    if (child.nodeType === 3 && child.data.trim()) {
      const range = el.ownerDocument.createRange();
      range.selectNodeContents(child);
      for (const line of range.getClientRects()) check(line, true);
      if (!allowY) dy = Math.max(dy, el.scrollHeight - el.clientHeight);
    } else if (child.nodeType === 1 && child.getClientRects().length) {
      const cs = el.ownerDocument.defaultView.getComputedStyle(child);
      if (["absolute", "fixed"].includes(cs.position) || cs.display === "inline" || child.matches(".lg-brand")) continue;
      check(child.getBoundingClientRect(), false);
    }
  }
  const errors = [];
  const tolerance = plans[el.ownerDocument.documentElement.dataset.scene][3] ? 1 : 2;
  if (dx > tolerance) errors.push("横向 " + round(dx));
  if (dy > tolerance) errors.push("纵向 " + round(dy));
  return errors.join(" / ");
}

function audit(doc) {
  const view = doc.defaultView;
  const style = view.getComputedStyle(doc.documentElement);
  const token = name => parseFloat(style.getPropertyValue("--" + name));
  const touch = doc.documentElement.hasAttribute("data-narrow");
  const groups = { "溢出": [], "重叠": [], "点击区不足": [] };
  const root = doc.querySelector("dialog[open]") || doc.body;
  const hits = [];
  doc.querySelectorAll("[data-fault]").forEach(el => el.removeAttribute("data-fault"));
  const elements = [root, ...root.querySelectorAll("*:not(svg,svg *)")].filter(el => el.getClientRects().length);
  for (const el of elements.reverse()) {
    const cs = view.getComputedStyle(el);
    if (cs.visibility === "hidden" || (cs.display === "inline" && !el.matches("[role=link]"))) continue;
    const excess = overflowOf(el, cs);
    if (excess && !groups["溢出"].some(problem => el.contains(problem.el))) {
      groups["溢出"].push({ el, message: describe(el) + "　" + excess });
    }
    if (!el.matches(controlSelector)) continue;
    const box = hitBox(el);
    const [w, h] = minimum(el, token, touch);
    if (box.width < w - 0.1 || box.height < h - 0.1) {
      groups["点击区不足"].push({ el, message: describe(el) + "　" + round(box.width) + " × " + round(box.height)
        + "，" + (w ? "至少 " + w + " × " + h : "高度至少 " + h) });
    }
    // 滚动正文与固定操作区各自裁切，不能把滚到固定区背后的按钮算成重叠。
    const area = el.closest(".wl-page,.wl-in,.k-dlg-col,.k-dlg-acts,.k-side,.card-body");
    for (const prev of hits) {
      if (area !== prev.area) continue;
      const x = Math.min(prev.box.right, box.right) - Math.max(prev.box.left, box.left);
      const y = Math.min(prev.box.bottom, box.bottom) - Math.max(prev.box.top, box.top);
      if (x > 0.1 && y > 0.1) {
        groups["重叠"].push({ el, other: prev.el, message: describe(el) + " / " + describe(prev.el) + "　" + round(x) + " × " + round(y) });
      }
    }
    hits.push({ el, box, area });
  }
  for (const problem of groups["点击区不足"]) problem.el.dataset.fault = "size";
  for (const problem of [...groups["溢出"], ...groups["重叠"]]) {
    problem.el.dataset.fault = "error";
    if (problem.other) problem.other.dataset.fault = "error";
  }
  return groups;
}

// 比较控件的可见边界。伪元素扩展的命中范围由点击区和重叠检查处理。
function geometry(doc) {
  const boxes = new Map();
  const occurrences = new Map();
  for (const el of doc.querySelectorAll(controlSelector + ",.hm-stbr,.in-stbr,.wl-pb,.k-field-box")) {
    if (!el.getClientRects().length || computed(el).visibility === "hidden") continue;
    const label = el.matches(".k-field-box") ? describe(el.querySelector("input")) + "（输入框）" : describe(el);
    const key = el.localName + "/" + (el.classList[0] || "") + "/" + label;
    const index = (occurrences.get(key) || 0) + 1;
    occurrences.set(key, index);
    const { left, top, width, height } = el.getBoundingClientRect();
    boxes.set(key + "/" + index, { label: label + (index > 1 ? " #" + index : ""), left, top, width, height });
  }
  return boxes;
}
function differences(current, proposal) {
  const changes = [];
  for (const id of new Set([...current.keys(), ...proposal.keys()])) {
    const a = current.get(id), b = proposal.get(id);
    if (!a || !b) {
      changes.push((a ? "缺少 " : "新增 ") + (a || b).label);
      continue;
    }
    const delta = [];
    for (const [field, axis] of [["left", "x"], ["top", "y"], ["width", "宽"], ["height", "高"]]) {
      const d = Math.round((b[field] - a[field]) * 100) / 100;
      if (d) delta.push(axis + (d > 0 ? "+" : "") + d);
    }
    if (delta.length) changes.push(b.label + "　" + delta.join(" "));
  }
  return changes;
}
function checkGeometry(spec = state) {
  return spec.lang === "zh-CN" && (!options[spec.scene]?.content || spec.content === "short");
}
function showGeometry() {
  if (!checkGeometry() || enlarged >= 0 || variantCount() === 1) return;
  const current = geometry(panels[0].frame.contentDocument);
  for (const panel of panels.slice(1, variantCount())) {
    const changes = differences(current, geometry(panel.frame.contentDocument));
    panel.comparison.replaceChildren(...(changes.length
      ? [h("b", { text: changes.length + " 个控件有差异" }), ...changes.map(text => h("p", { text }))]
      : [h("b", { text: "与现在一致" }), " · " + current.size + " 个控件"]));
    panel.comparison.classList.toggle("changed", changes.length > 0);
    panel.comparison.tabIndex = changes.length ? 0 : -1;
  }
}

function distances(doc) {
  const dots = doc.querySelector(".wnav-dots");
  if (dots) {
    const left = doc.querySelector(".wbtn-back").getBoundingClientRect();
    const right = doc.querySelector(".wbtn-next").getBoundingClientRect();
    const d = dots.getBoundingClientRect();
    if (d.bottom <= Math.max(left.top, right.top) || d.top >= Math.min(left.bottom, right.bottom)) {
      const gap = right.top - Math.max(d.bottom, left.bottom);
      if (right.top >= left.bottom) return "提交键与上一行净距 " + round(gap) + " px";
      return "点与按钮行净距 " + round(Math.min(left.top, right.top) - d.bottom) + " px";
    }
    const gap = (a, b) => round(a) + " / " + round(b) + " px";
    return "左 / 右净距 " + gap(d.left - left.right, right.left - d.right)
      + "　含点击区 " + gap(hitBox(dots.firstElementChild).left - left.right, right.left - hitBox(dots.lastElementChild).right);
  }
  const exit = doc.querySelector("[data-exit]:not([hidden])");
  if (exit) {
    const b = exit.getBoundingClientRect();
    return exit.textContent + (b.top < 0 || b.bottom > doc.documentElement.clientHeight ? " · 需滚动" : " · 当前可见");
  }
  const sides = doc.querySelectorAll(".side-pair .k-side");
  if (sides.length) return "设置 / 详情　" + Array.from(sides, el => el.clientWidth).join(" / ") + " px";
  return "";
}

// CSSOM 只公开字体栈。先验证本机字体文件可用，再用画布比较实际栈与该字体对样字的栅格化结果。
const fontSamples = {
  ja: ["日本語・設定", ["Yu Gothic UI", "YuGothicUI-Regular"], ["Hiragino Sans", "HiraginoSans-W3"], ["Noto Sans CJK JP", "NotoSansCJKjp-Regular"]],
  ko: ["한국어 설정", ["Malgun Gothic", "MalgunGothic"], ["Apple SD Gothic Neo", "AppleSDGothicNeo-Regular"], ["Noto Sans CJK KR", "NotoSansCJKkr-Regular"]],
};
async function fontLabel(doc) {
  const lang = doc.documentElement.lang;
  if (!fontSamples[lang]) return lang === "zh-CN" ? "MD Noto Sans SC · MD Geist" : "MD Geist · 缺字优先回退到系统西文字体";
  const [sample, ...fonts] = fontSamples[lang];
  const view = doc.defaultView;
  const canvas = doc.createElement("canvas");
  canvas.width = 360;
  canvas.height = 64;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  const raster = family => {
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.font = "400 36px " + family;
    ctx.fillText(sample, 0, 46);
    return ctx.getImageData(0, 0, canvas.width, canvas.height).data;
  };
  const actual = raster(view.getComputedStyle(doc.body).fontFamily);
  for (const [name, postscript] of fonts) {
    const face = new view.FontFace("SampleFace", 'local("' + name + '"),local("' + postscript + '")');
    try {
      await face.load();
      doc.fonts.add(face);
      const candidate = raster("SampleFace, monospace");
      if (actual.some(Boolean) && candidate.every((v, i) => v === actual[i])) return sample + " · " + name;
    } catch { /* 字体缺失或浏览器不允许读取本机字体。 */ }
    finally { doc.fonts.delete(face); }
  }
  return sample + " · 系统回退，无法确定字体名";
}

const compare = $("compare");
const panels = [];
let enlarged = -1;
let revision = 0;
let detected = "";

function choiceBar(root, key, entries) {
  const controls = entries.map(([value, label, symbol]) =>
    button("choice", { "data-key": key, "data-value": value, lang: key === "lang" ? value : null,
      "aria-pressed": String(state[key] === value), onclick: () => change(key, value) },
      symbol ? ic(symbol) : null, label));
  root.replaceChildren(...controls);
}
function currentGroup() {
  return scenes.findIndex(([, , subs]) => Object.hasOwn(subs, state.scene));
}
function controls() {
  const index = currentGroup();
  const [title, , subs] = scenes[index];
  $("heading").textContent = title;
  $("options").replaceChildren();
  const add = (key, entries) => {
    const bar = div("choices");
    choiceBar(bar, key, Object.entries(entries));
    $("options").append(bar);
  };
  if (Object.keys(subs).length > 1) add("scene", subs);
  for (const [key, entries] of Object.entries(options[state.scene] || {})) add(key, entries);
  document.querySelectorAll("[data-key]").forEach(btn => {
    btn.setAttribute("aria-pressed", String(btn.dataset.value === String(state[btn.dataset.key])));
  });
  [...$("scenes").children].forEach((btn, i) => btn.setAttribute("aria-pressed", String(index === i)));
  $("reason").replaceChildren(h("strong", { text: plans[state.scene][3] ? "推荐 A" : "无需改动" }), plans[state.scene][4]);
}
function change(key, value, extra = {}) {
  const focus = document.activeElement;
  const old = focus?.dataset.key;
  Object.assign(state, { [key]: value }, extra);
  if (key === "scene" || enlarged >= variantCount()) enlarged = -1;
  const url = new URL(location.href);
  url.search = new URLSearchParams(state);
  history.replaceState(null, "", url);
  render();
  if (old && !focus.isConnected) {
    document.querySelector('[data-key="' + old + '"][aria-pressed="true"]')?.focus({ preventScroll: true });
  }
}

function context() {
  const ref = {
    320: [-2, -23, -30, 4, -39, -39],
    360: [18, -3, -10, 24, -19, -19],
    390: [33, 12, 5, 39, -4, -4],
  };
  const notes = [state.w + " px · " + (narrow() ? "窄屏，点击区至少 30 × 30" : "桌面，按控件令牌检查"), detected];
  if (state.scene === "wizard" && state.flow === "four" && state.phase === "normal" && ref[state.w]) {
    notes.push("§4.2 原测右净距 " + ref[state.w][codes.indexOf(state.lang)] + " px，负数表示重叠");
  }
  if (state.scene === "login" && state.form === "keyboard") notes.push("键盘模拟 · 剩余高度 320 px");
  if (state.scene === "files") notes.push("列表与确认框分开展示");
  if (state.scene === "side") notes.push("设置在前，详情在后");
  if (state.scene === "dirty") notes.push("当前列展示已有的离开确认");
  if (state.scene === "permission") notes.push("Windows 页面 · 窄屏仅作压力测试");
  $("context").textContent = notes.join("　·　");
}

function results(panel) {
  const doc = panel.frame.contentDocument;
  const groups = audit(doc);
  panel.counts.replaceChildren(...Object.entries(groups).map(([name, list]) => {
    let next = 0;
    return button("metric", { disabled: !list.length, onclick() {
      const issue = list[next];
      issue.el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
      report(panel.title.textContent + " · " + name + " " + (next + 1) + "/" + list.length + "　" + issue.message);
      next = (next + 1) % list.length;
    } }, name, h("b", { text: list.length }));
  }));
  panel.distance.textContent = distances(doc);
}

function variantCount(scene = state.scene) {
  if (!plans[scene][3]) return 1;
  return plans[scene][5] ? 3 : 2;
}
function fit() {
  const focus = enlarged >= 0;
  compare.classList.toggle("enlarged", focus);
  const visible = variantCount();
  const height = previewHeight();
  // 横向短条在大视口上下对照，窄屏和较高的面板左右对照。保留每一列的原始测量宽度。
  const size = (w, h) => Math.min(1, w / state.w, h / height);
  const across = size(compare.clientWidth / visible - 36, compare.clientHeight - 132);
  const down = size(compare.clientWidth - 270, compare.clientHeight / visible - 32);
  compare.classList.toggle("stacked", !focus && compare.clientWidth > 650 && down > across && state.w >= 768);
  for (const [i, p] of panels.entries()) {
    p.card.hidden = i >= visible || (focus && i !== enlarged);
    if (p.card.hidden) continue;
    const k = focus ? 1 : Math.max(0.1, size(p.stage.clientWidth, p.stage.clientHeight));
    p.space.style.width = state.w * k + "px";
    p.space.style.height = height * k + "px";
    p.frame.style.transform = "scale(" + k + ")";
    p.zoom.textContent = focus ? "返回对照" : Math.round(k * 100) + "%";
    p.zoom.title = focus ? "返回对照" : "单独查看原尺寸";
    p.zoom.setAttribute("aria-label", p.zoom.title + " · " + p.title.textContent);
  }
}

function previewHeight() {
  if (state.scene === "login" && state.form === "keyboard") return 320;
  return plans[state.scene][narrow() ? 1 : 2];
}

// 先使用原布局，等字体就绪再检查文字、图标和按钮实际占用的空间。
function adjustSegments(doc) {
  for (const group of doc.querySelectorAll(".k-seg,.sa-seg")) {
    const clipped = Array.from(group.children).some(item => {
      const cs = computed(item);
      const range = doc.createRange();
      range.selectNodeContents(item.querySelector("span"));
      const ico = item.querySelector(".ico");
      const width = range.getBoundingClientRect().width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight)
        + (ico ? ico.getBoundingClientRect().width + parseFloat(cs.columnGap) : 0);
      // 窄屏下载源按字数分宽，不能把每一项都当作三分之一。
      return width > item.getBoundingClientRect().width + 1;
    });
    if (clipped) group.classList.add("vertical");
  }
}

function adjustWizard(bar) {
  const back = bar.querySelector(".wbtn-back");
  const next = bar.querySelector(".wbtn-next");
  const dots = bar.querySelector(".wnav-dots");
  const collide = hitBox(back).right > hitBox(dots.firstElementChild).left
    || hitBox(next).left < hitBox(dots.lastElementChild).right;
  if (collide || overflowOf(back) || overflowOf(next)) bar.classList.add("needs-wrap");
}

function adjustHome(doc) {
  for (const card of doc.querySelectorAll(".hm-lc")) {
    const actions = card.querySelector(".hm-acts");
    if (Array.from(actions.children).some(el => overflowOf(el))) actions.classList.add("needs-wrap");
    const stats = card.querySelector(".hm-stats");
    const multiLine = Array.from(stats.querySelectorAll(".hm-stats-k")).some(el =>
      el.getBoundingClientRect().height > parseFloat(computed(el).lineHeight) + 1);
    if (multiLine || Array.from(stats.children).some(el => overflowOf(el))) stats.classList.add("needs-wrap");
  }
}

// 断点只加在 IPv6 的组之间。连续冒号和最后一组与 ]:端口各自保留为整体。
function addressParts(value) {
  const end = value.indexOf("]:");
  if (end < 0) return [value];
  const parts = value.slice(0, end).match(/[^:]*:+|[^:]+$/g);
  parts[parts.length - 1] += value.slice(end);
  return parts;
}
function adjustAddresses(doc) {
  const row = doc.querySelector(".in-acts");
  if (row && overflowOf(row)) row.classList.add("needs-wrap");
  for (const el of doc.querySelectorAll(".in-addr-v,.np-bigaddr-mono")) {
    const range = doc.createRange();
    range.selectNodeContents(el);
    if (range.getClientRects().length < 2 && el.scrollWidth <= el.clientWidth + 1) continue;
    const parts = addressParts(el.textContent);
    if (parts.length < 2) continue;
    el.replaceChildren(...parts.flatMap((part, i) => i ? [h("wbr"), span("", part)] : [span("", part)]));
    el.classList.add("break-address");
    row?.classList.add("needs-wrap");
  }
}

// 只重新分配透明区。保留后绘制的按钮原有的点击优先级，在行外补足原始面积。
function adjustFileToolbar(toolbar) {
  if (overflowOf(toolbar)) toolbar.classList.add("needs-wrap");
  const items = Array.from(toolbar.querySelectorAll(".fm-ib"), el => ({
    el, rect: el.getBoundingClientRect(), hit: hitBox(el)
  }));
  for (const [i, { el, rect, hit }] of items.entries()) {
    const next = items[i + 1];
    const below = items.find(item => item.rect.top >= rect.bottom);
    const above = items.some(item => item.rect.bottom <= rect.top);
    let { left, right, top, bottom } = hit;
    if (next && next.rect.top < rect.bottom) right = Math.min(right, next.hit.left);
    if (below) bottom = Math.min(bottom, below.hit.top);
    if (right === hit.right && bottom === hit.bottom) continue;
    const extra = Math.ceil(hit.width * hit.height / (right - left)) - (bottom - top);
    if (below) top -= extra;
    else if (above) bottom += extra;
    else { top -= extra / 2; bottom += extra / 2; }
    el.style.setProperty("--hit-top", top - rect.top + "px");
    el.style.setProperty("--hit-right", rect.right - right + "px");
    el.style.setProperty("--hit-bottom", rect.bottom - bottom + "px");
    el.style.setProperty("--hit-left", left - rect.left + "px");
    el.classList.add("separate");
  }
}

function adjustLayout(doc) {
  if (!doc.body.classList.contains("proposal")) return;
  const bar = doc.querySelector(".wnav-in");
  if (bar) adjustWizard(bar);
  adjustSegments(doc);
  for (const el of doc.querySelectorAll(".hm-lc-nm,.in-nm")) {
    if (el.scrollWidth > el.clientWidth + 1) el.classList.add("two-lines");
  }
  adjustHome(doc);
  for (const el of doc.querySelectorAll(".st-nav-item,.in-tab,.st-sub,.in-sub,.wl-tg,.np-lh,.in-kv,.k-dlg-acts")) {
    const clipped = overflowOf(el) || Array.from(el.children).some(item =>
      !item.matches(".k-sw,.ico") && (item.scrollWidth > item.clientWidth + 1 || item.getBoundingClientRect().height > el.clientHeight + 1));
    if (clipped) {
      el.style.setProperty("--original-height", el.getBoundingClientRect().height + "px");
      el.classList.add("needs-wrap");
    }
  }
  adjustAddresses(doc);
  const toolbar = doc.querySelector(".fm-top");
  if (toolbar) adjustFileToolbar(toolbar);
}
const previewHTML = '<!doctype html><html class="preview" data-scheme="nord" data-theme="light" data-accent="auto"><head><meta charset="utf-8"><link rel="stylesheet" href="i18n.css"></head><body></body></html>';
function mountPreview(frame, i) {
  frame.width = state.w;
  frame.height = previewHeight();
  void frame.offsetWidth;
  const doc = frame.contentDocument;
  const root = doc.documentElement;
  root.lang = state.lang;
  root.toggleAttribute("data-narrow", narrow());
  root.dataset.theme = state.theme;
  root.dataset.scene = state.scene;
  doc.body.className = ["current", "proposal a", "proposal b"][i];
  doc.body.replaceChildren(plans[state.scene][0](i));
  doc.body.scrollTop = 0;
  void doc.body.offsetWidth;
  return doc;
}
function layout(doc) {
  adjustLayout(doc);
  if (doc.documentElement.hasAttribute("data-narrow")) {
    for (const nav of doc.querySelectorAll(".k-side")) {
      const active = nav.querySelector(".st-sub.is-on,.in-sub.is-on");
      const item = active.getBoundingClientRect();
      nav.scrollLeft = item.left - nav.getBoundingClientRect().left + (item.width - nav.clientWidth) / 2;
    }
  }
}
async function paint(panel, i, version) {
  const [, , , recommended, , alternative] = plans[state.scene];
  panel.frame.title = panel.title.textContent = ["现在的排法", "A · " + recommended, "B · " + alternative][i];
  panel.counts.textContent = "测量中…";
  panel.distance.textContent = "";
  panel.comparison.replaceChildren();
  const doc = mountPreview(panel.frame, i);
  await doc.fonts.ready;
  if (version !== revision || panel.card.hidden) return;
  layout(doc);
  results(panel);
  if (i === (enlarged < 0 ? 0 : enlarged)) {
    const result = await fontLabel(doc).catch(() => "无法确定字体名");
    if (version === revision) { detected = result; context(); }
  }
}

function render() {
  const version = ++revision;
  document.documentElement.dataset.theme = state.theme;
  detected = "正在核对字体…";
  report("");
  controls();
  context();
  fit();
  const ready = panels.map((p, i) => {
    p.stage.scrollLeft = (p.stage.scrollWidth - p.stage.clientWidth) / 2;
    p.stage.scrollTop = 0;
    if (!p.card.hidden) return paint(p, i, version);
  });
  Promise.all(ready).then(() => {
    if (version === revision) showGeometry();
  }).catch(error => {
    if (version !== revision) return;
    report("测量失败 · " + error.message);
    console.error(error);
  });
  requestAnimationFrame(fit);
}

function createPanel(i) {
  const frame = h("iframe", { title: "布局预览" });
  const title = h("h3");
  const zoom = button("zoom", { onclick: () => { enlarged = enlarged === i ? -1 : i; render(); } });
  const counts = div("metrics");
  const distance = div("distance");
  const comparison = div("comparison");
  const space = div("space", frame);
  const stage = div("stage", space);
  const card = h("article", { class: "sample" + (i === 1 ? " suggested" : "") },
    div("caption", div("row", title, zoom), counts, distance, comparison), stage);
  const panel = { frame, title, zoom, counts, distance, comparison, space, stage, card };
  panels.push(panel);
  return new Promise(resolve => {
    frame.addEventListener("load", () => {
      const doc = frame.contentDocument;
      attachHelp(doc);
      const recheck = () => requestAnimationFrame(() => {
        if (!card.hidden) results(panel);
      });
      doc.addEventListener("click", e => {
        const btn = e.target.closest("button,a,[role=button]");
        if (btn && !btn.matches(".pick-open,.pick-item,.k-sw,.wl-sinfo,.k-seg-opt,.sa-seg button,.as-dk-args-btn,.tk-wt,[data-copy]")) {
          report("仅演示布局　" + describe(btn));
        }
        recheck();
      });
      doc.addEventListener("close", recheck, true);
      doc.addEventListener("scroll", () => { distance.textContent = distances(doc); }, true);
      doc.addEventListener("keydown", e => {
        if ((e.key === "Enter" || e.key === " ") && e.target.matches("[role=button],a[role=link]")) {
          e.preventDefault();
          e.target.click();
        }
        if (e.key !== "Escape" || doc.querySelector("dialog[open]")) return;
        if (state.scene === "dirty") change("scene", "appearance");
        else if (state.scene === "upload") report("模拟选择　" + txt("stay"));
        else if (enlarged >= 0) zoom.click();
      });
      resolve();
    }, { once: true });
    frame.srcdoc = previewHTML;
    compare.append(card);
  });
}

// 汇总与单页共用样本、布局和检查器。只复用一个测量视口，关闭对话框即停止。
function casesFor(scene) {
  let cases = [{ scene, theme: state.theme }];
  for (const [key, values] of Object.entries(options[scene] || {})) {
    cases = cases.flatMap(item => Object.keys(values).map(value => ({ ...item, [key]: value })));
  }
  return cases.flatMap(item => codes.flatMap(lang => widths.map(w => ({ ...item, lang, w }))));
}
function mountProbe(frame, i, spec) {
  // 只在同步建节点时使用样本的选项，等待字体期间保留评审页的选择。
  const saved = { ...state };
  try {
    Object.assign(state, spec);
    return mountPreview(frame, i);
  } finally {
    Object.assign(state, saved);
  }
}
function summaryRow(label, index, count, issues) {
  const cells = issues.map(items => {
    if (!items.length) return h("td", { text: 0 });
    const first = items[0];
    return h("td", null, button("metric", {
      title: names[first.lang] + " · " + first.w + " px",
      onclick: () => {
        $("summary").close();
        change("scene", first.scene, first);
      }
    }, items.length));
  });
  $("totals").append(h("tr", null, h("td", { text: label }), h("td", { text: ["现在", "A", "B"][index] }),
    h("td", { text: count }), cells, index ? null : h("td", { text: "—" })));
}
async function scan() {
  const dialog = $("summary");
  const frame = h("iframe", { class: "probe", title: "尺寸测量", tabindex: "-1", "aria-hidden": "true" });
  const loaded = new Promise(resolve => frame.addEventListener("load", resolve, { once: true }));
  $("scan").disabled = true;
  $("totals").replaceChildren();
  $("progress").textContent = "正在准备测量…";
  dialog.showModal();
  frame.srcdoc = previewHTML;
  document.body.append(frame);
  try {
    await loaded;
    let count = 0;
    let last = performance.now();
    for (const [, , views] of scenes) {
      for (const [scene, label] of Object.entries(views)) {
        const cases = casesFor(scene);
        const rows = Array.from({ length: variantCount(scene) }, (_, i) => i ? [[], [], [], []] : [[], [], []]);
        for (const spec of cases) {
          if (!dialog.open) return;
          let baseline;
          for (const [i, issues] of rows.entries()) {
            const doc = mountProbe(frame, i, spec);
            await doc.fonts.ready;
            if (!dialog.open) return;
            layout(doc);
            Object.values(audit(doc)).forEach((list, n) => { if (list.length) issues[n].push(spec); });
            if (checkGeometry(spec)) {
              if (i === 0) baseline = geometry(doc);
              else if (differences(baseline, geometry(doc)).length) issues[3].push(spec);
            }
          }
          count++;
          if (performance.now() - last > 40) {
            $("progress").textContent = "正在检查" + label + " · 已完成 " + count + " 组";
            await new Promise(requestAnimationFrame);
            last = performance.now();
          }
        }
        rows.forEach((issues, i) => summaryRow(label, i, cases.length, issues));
      }
    }
    $("progress").textContent = (state.theme === "dark" ? "深色" : "浅色") + " · 六语 × 六档宽度及各状态，共 " + count + " 组";
  } catch (error) {
    $("progress").textContent = "检查中止 · " + error.message;
    console.error(error);
  } finally {
    frame.remove();
    $("scan").disabled = false;
  }
}

async function init() {
  await Promise.all([0, 1, 2].map(createPanel));
  $("scan").addEventListener("click", scan);
  $("close-summary").addEventListener("click", () => $("summary").close());
  scenes.forEach(([label, symbol, subs]) => {
    $("scenes").append(button("scene", { onclick: () => change("scene", Object.keys(subs)[0]) }, ic(symbol), label));
  });
  choiceBar($("languages"), "lang", Object.entries(names));
  choiceBar($("widths"), "w", widths.map(w => [w, w]));
  choiceBar($("themes"), "theme", [["light", "浅色", "sun"], ["dark", "深色", "moon"]]);
  render();
  const observer = new ResizeObserver(fit);
  observer.observe(compare);
  for (const p of panels) observer.observe(p.stage);
}
init();
