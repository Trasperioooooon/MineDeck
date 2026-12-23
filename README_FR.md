[English](README.md) | [简体中文](README_ZH.md) | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | Français

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="Logo MineDeck">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">Outil portable en un seul fichier, sans prérequis, pour déployer et gérer vos serveurs Minecraft: Java Edition</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="Dernière version stable" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="Téléchargements GitHub Releases" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="Licence" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">Télécharger</a> ·
  <a href="https://minedeck.cn/en/">Site officiel (EN)</a> ·
  <a href="https://minedeck.cn/en/docs/">Documentation (EN)</a>
</p>

MineDeck est un outil local de déploiement et d'administration de serveurs Minecraft: Java Edition sous Windows. Distribué sous forme d'exécutable portable unique (`MineDeck.exe`), il gère automatiquement l'installation de Java et des noyaux serveur, l'importation de modpacks et de mondes, les tunnels NAT, le diagnostic local au démarrage et une assistance IA optionnelle avec votre propre clé API.

> **Langue de l'interface** : L'interface du logiciel est actuellement disponible **uniquement en chinois simplifié**.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="Liste des serveurs dans MineDeck"></p>

## Points clés

- **Exécutable portable, zéro prérequis** : Aucun installateur ni Java préinstallé requis. Instances, runtimes portables, sauvegardes et paramètres restent dans le dossier du programme sans modifier vos variables d'environnement système.
- **12 noyaux serveur et Java automatisé** : Prend en charge Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist (ex-Banner), Velocity et Waterfall de Minecraft 1.12.2 à la dernière version officielle (26.x incluse), avec téléchargement isolé de Java selon la version.
- **Modpacks, mondes et migration** : Import direct de modpacks Modrinth et CurseForge ainsi que de packs serveur prêts à l'emploi, création ou remplacement de monde à partir d'une sauvegarde, reprise de dossiers serveur existants et transfert entre machines via `.mdpack`.
- **Exploitation quotidienne et sécurité** : Console colorisée en temps réel, éditeur visuel de `server.properties` et des configurations proxy, sauvegardes à chaud, tâches planifiées et redémarrage automatique après plantage.
- **Tunnels et gestion à distance** : Gestion intégrée d'OpenFrp, SakuraFrp et de serveurs `frps` personnalisés, diffusion LAN, accès web LAN protégé par mot de passe, API HTTP locale et webhooks.
- **Diagnostic hors ligne et IA optionnelle (BYOK)** : Détecte localement 13 catégories courantes d'échecs au démarrage sans accès Internet ni IA. L'assistant IA, `@AI` en jeu, les compagnons IA et l'interface MCP ne s'activent que si vous configurez votre propre clé API ou Ollama en local.

## Téléchargement et démarrage rapide

1. Téléchargez `MineDeck.exe` (`Latest`) depuis [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest) et placez-le dans un dossier vide dédié.
2. Lancez `MineDeck.exe`. Le binaire ne disposant pas de signature commerciale, Windows SmartScreen peut afficher un avertissement : choisissez **Informations complémentaires → Exécuter quand même**, ou compilez depuis le code source.
3. Cliquez sur **Nouveau serveur** (`新建服务器`), sélectionnez le noyau, la version de Minecraft et le build, acceptez l'EULA de Minecraft puis lancez le serveur avec **Démarrer** (`启动`) une fois l'installation terminée.
4. En réseau local, connectez-vous via `IP-LAN:port` ; pour inviter des joueurs à distance, configurez un tunnel dans l'assistant ou l'onglet **En ligne** (`联机`) et partagez l'adresse publique.

## Configuration requise

- **Système d'exploitation** : Windows 10 / 11 (64 bits) pour les versions stables. La capture audio par application pour le partage de musique nécessite Windows 11 (Windows 10 ne capture que l'audio global du système).
- **Environnement** : Java préinstallé non requis. L'interface utilise Microsoft Edge WebView2 et bascule automatiquement vers votre navigateur par défaut si WebView2 est absent.
- **Langue de l'interface** : Chinois simplifié uniquement pour le moment.
- **Réseau et clés optionnelles** : Connexion Internet requise pour télécharger les serveurs et runtimes Java. Une clé API CurseForge est nécessaire pour le téléchargement automatique des mods CurseForge ; les fonctions IA requièrent votre propre clé API ou Ollama en local.

## Documentation et liens

- **README complet** : [English](README.md) / [简体中文](README_ZH.md) (fonctionnalités détaillées, compilation depuis les sources et aperçu bêta)
- **Documentation** : [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/) (anglais) / [minedeck.cn/docs/](https://minedeck.cn/docs/) (chinois simplifié)
- **Versions** : [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (versions stables `Latest` et préversions `Pre-release`)
- **Retours et bugs** : [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) (ne publiez jamais de clés API, jetons ou identifiants)

## Licence et mentions

- **Application principale (dès v3.2.5)** : [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`). Les versions v3.2.4 et antérieures restent sous licence MIT ([docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)).
- **Mods inclus** : Le mod compagnon (`companion/`, mentions tierces dans [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)) et le mod passerelle audio (`bridge/voicechat/`) restent sous licence MIT.
- **Polices embarquées** : Les sous-ensembles Geist, Geist Mono et Noto Sans SC sont distribués sous [SIL Open Font License 1.1](https://openfontlicense.org/) ([`internal/web/ui/fonts/`](internal/web/ui/fonts/)).
- **Mention OpenFrp** : L'intégration OpenFrp s'appuie sur [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC). Ce projet est développé par la communauté ; l'équipe officielle d'OpenFrp n'assure aucun support technique en dehors des incidents liés aux nœuds.
