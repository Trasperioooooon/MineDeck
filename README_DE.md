[English](README.md) | [简体中文](README_ZH.md) | [日本語](README_JA.md) | [한국어](README_KO.md) | Deutsch | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck-Logo">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">Deinen Server für Minecraft: Java Edition einrichten, verwalten und Freunde mitspielen lassen – alles in einem Programm für Windows und Linux</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="Aktuelle stabile Version" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="GitHub Releases Downloads" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="Lizenz" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">Download</a> ·
  <a href="https://minedeck.cn/en/">Website (EN)</a> ·
  <a href="https://minedeck.cn/en/docs/">Dokumentation (EN)</a>
</p>

Mit MineDeck kannst du Server erstellen oder importieren, Freunden den Zugang ermöglichen, Backups anlegen und Fehler beheben – ohne zusätzliche Programme. MineDeck v3.5.0 unterstützt den lokalen Betrieb von Servern für Minecraft: Java Edition unter Windows und Linux. Die Windows-Version besteht aus einer einzelnen portablen Datei (`MineDeck.exe`). Die Linux-Version läuft ohne grafische Oberfläche und wird im Browser verwaltet. MineDeck richtet Java und den Server automatisch ein und unterstützt NAT-Tunnel, den Import von Modpacks und Welten sowie lokale Startdiagnosen. Optional kannst du die KI-Funktionen mit deinem eigenen API-Schlüssel nutzen.

> **Hinweis zur Oberfläche**: Die Programmoberfläche ist derzeit **ausschließlich auf vereinfachtem Chinesisch** verfügbar.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="Übersicht der Serverliste in MineDeck"></p>

## Highlights

- **Eine Datei, keine Vorbedingungen**: Kein Installer und kein vorinstalliertes Java nötig. Alle Server, portablen Laufzeiten, Backups und Einstellungen bleiben im Programmordner, ohne System-Umgebungsvariablen zu verändern. Unter Debian oder Ubuntu lässt sich die Linux-Version ohne vorinstalliertes Java als systemd-Dienst installieren und im Browser verwalten.
- **12 Server-Kerne & automatische Java-Verwaltung**: Unterstützt Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist (ehemals Banner), Velocity und Waterfall ab Minecraft 1.12.2 bis zur aktuellen Version (inkl. 26.x) inklusive isolierter Java-Laufzeiten. Im Automatikmodus misst MineDeck vor dem Java-Download die Geschwindigkeit der verfügbaren Quellen.
- **Tunneling & Fernverwaltung**: Integrierte Verwaltung für OpenFrp, SakuraFrp und eigene `frps`-Server, LAN-Broadcast, passwortgeschützte LAN-Weboberfläche sowie lokale HTTP-API und Webhooks.
- **Modpacks, Welten & Server-Migration**: Importiert Modrinth- und CurseForge-Modpacks sowie fertige Serverpakete, startet Server aus bestehenden Welten, übernimmt vorhandene Serverordner und überträgt Instanzen per `.mdpack`-Archiv auf andere Rechner. Du kannst auch einen Server aus einem ZIP-Archiv mit dem vollständigen Minecraft-Client für PCL oder HMCL erstellen.
- **Offline-Diagnose und optionale KI**: MineDeck erkennt 13 häufige Startfehler lokal. In den KI-Einstellungen kannst du mehrere Anbieter speichern und wechseln. Im Assistenten wählst du Server und Modell aus. Auch `@AI` im Spiel und KI-Begleiter nutzen den aktiven Anbieter.
- **Alltagsbetrieb & Absicherung**: Farbige Live-Konsole, visueller Editor für `server.properties` und Proxy-Konfigurationen, Dateiverwaltung mit Texteditor und Dateiübertragung, Online-Backups, Zeitpläne sowie automatischer Neustart nach Abstürzen. Beim Wiederherstellen wird nur die Welt ersetzt. Vor dem Herunterfahren von Windows speichert MineDeck die Welten und stoppt die Server.
- **Cloud-Server und Mobilgeräte**: Im Windows-Fenster verwaltest du MineDeck auf Linux-Servern per URL und Zugangspasswort oder über einen SSH-Tunnel. Auf schmalen Smartphone- und Tablet-Bildschirmen erscheint die Weboberfläche einspaltig.
- **Externe KI-Tools**: Über MCP verbundene Tools verwenden ihre eigenen Modelle. Unter Windows kannst du MineDeck mit einem Klick zu unterstützten Tools hinzufügen.
- **Neuigkeiten**: Auf der Seite `资讯` kannst du Beiträge zu Mods und Plugins, thematische Sammlungen und Anleitungen zur Servereinrichtung durchsuchen.
- **Anonymisierte Fehlerberichte und Feedback**: Du kannst Berichte und Feedback vor dem Absenden in MineDeck prüfen. Ein GitHub-Konto ist dafür nicht erforderlich.

## Download & Schnellstart

Lade die passende Version von [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest) herunter.

- **Windows**: Lege `MineDeck.exe` in einen eigenen leeren Ordner und starte die Datei. Da die Datei keine kommerzielle Codesignatur besitzt, erscheint ggf. eine Windows-SmartScreen-Meldung – wähle **Weitere Informationen → Trotzdem ausführen** oder kompiliere direkt aus dem Quellcode.
- **Linux**: Vergleiche die SHA-256-Prüfsumme des Archivs für deine Architektur mit der veröffentlichten Prüfsumme und entpacke das Archiv. Führe im entpackten Ordner nacheinander `sudo bash install.sh`, `sudo minedeck setup` und `sudo systemctl restart minedeck` aus. Öffne die Verwaltungsseite im Browser. Die [Installationsanleitung](https://minedeck.cn/docs/getting-started/linux-install/) (Chinesisch) beschreibt auch den Zugriff und die Updates.

1. **Servereinrichtung und Start**: Klicke auf **Neuen Server erstellen** (`新建服务器`), wähle Kern, Minecraft-Version und Build, stimme der Minecraft-EULA zu und starte nach Abschluss der Einrichtung den Server über **Start** (`启动`).
2. **Spielerzugang**: Spieler im lokalen Netzwerk verbinden sich über `LAN-IP:Port`. Für externe Spieler lässt sich im Assistenten oder im Tab **Online** (`联机`) ein Tunnel einrichten.

## Systemanforderungen

- **Betriebssystem**: MineDeck unterstützt Windows 10 / 11 (64 Bit) und Debian / Ubuntu mit systemd (`amd64` / `arm64`). Musikfreigabe ist nur unter Windows verfügbar. Windows 11 unterstützt die Aufnahme einzelner Anwendungen, Windows 10 nur die des gesamten Systemtons.
- **Laufzeitumgebung**: Kein vorinstalliertes Java erforderlich. Das Windows-Fenster nutzt Microsoft Edge WebView2 und weicht automatisch auf den Standardbrowser aus, falls WebView2 fehlt.
- **Sprache der Oberfläche**: Derzeit nur vereinfachtes Chinesisch.
- **Netzwerk & optionale Schlüssel**: Internetzugang wird zum Herunterladen von Kernen und Java benötigt. Für automatische CurseForge-Downloads ist ein eigener CurseForge-API-Schlüssel erforderlich. Die integrierte KI nutzt einen eigenen API-Schlüssel oder lokales Ollama. Unter Linux sind lokale KI-Adressen standardmäßig gesperrt.

## Dokumentation & Links

- **Vollständige README**: [English](README.md) / [简体中文](README_ZH.md) (alle Funktionen und Build-Anleitung)
- **Dokumentation**: [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/) (Englisch) / [minedeck.cn/docs/](https://minedeck.cn/docs/) (Vereinfachtes Chinesisch)
- **Releases**: [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (stabile `Latest`- und Vorschau-`Pre-release`-Builds)
- **Feedback & Fehlerberichte**: [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) (bitte niemals API-Schlüssel oder Zugangsdaten öffentlich posten)

## Lizenz & Hinweise

- **Hauptanwendung (ab v3.2.5)**: [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`). Versionen bis einschließlich v3.2.4 stehen weiterhin unter der MIT-Lizenz ([docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)).
- **Begleit-Mods**: Die Companion-Mod (`companion/`, Drittanbieterhinweise in [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)) und die Voice-Chat-Bridge-Mod (`bridge/voicechat/`) stehen unter der MIT-Lizenz.
- **Eingebettete Schriftarten**: Die enthaltenen Geist-, Geist-Mono- und Noto-Sans-SC-Subsets unterliegen der [SIL Open Font License 1.1](https://openfontlicense.org/) ([`internal/web/ui/fonts/`](internal/web/ui/fonts/)).
- **OpenFrp-Hinweis**: Die OpenFrp-Integration basiert auf der [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC). Dieses Projekt wird von der Community entwickelt; OpenFrp leistet offiziellen Support ausschließlich für eigene Knotenprobleme.
