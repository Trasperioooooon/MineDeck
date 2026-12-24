[English](README.md) | [简体中文](README_ZH.md) | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | Français

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="Logo MineDeck">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">De la création de votre serveur Minecraft: Java Edition à la connexion de vos amis, gérez tout dans une seule application sous Windows et Linux</p>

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

Avec MineDeck, une seule application suffit pour créer ou importer un serveur, permettre à vos amis de le rejoindre, effectuer des sauvegardes et résoudre les problèmes. MineDeck v3.5.0 permet d'héberger des serveurs Minecraft: Java Edition en local sous Windows et Linux. La version Windows est distribuée sous forme d'exécutable portable unique (`MineDeck.exe`). La version Linux fonctionne sans interface graphique et se gère depuis un navigateur. MineDeck installe automatiquement Java et les noyaux serveur et prend en charge les tunnels NAT, l'importation de modpacks et de mondes ainsi que le diagnostic local au démarrage. Vous pouvez aussi utiliser l'assistance IA avec votre propre clé API.

> **Langue de l'interface** : L'interface du logiciel est actuellement disponible **uniquement en chinois simplifié**.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="Liste des serveurs dans MineDeck"></p>

## Points clés

- **Exécutable portable, zéro prérequis** : Aucun installateur ni Java préinstallé requis. Instances, runtimes portables, sauvegardes et paramètres restent dans le dossier du programme sans modifier vos variables d'environnement système. Sous Debian ou Ubuntu, la version Linux s'installe comme service systemd et se gère depuis un navigateur, sans installation préalable de Java.
- **12 noyaux serveur et Java automatisé** : Prend en charge Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist (ex-Banner), Velocity et Waterfall de Minecraft 1.12.2 à la dernière version officielle (26.x incluse), avec téléchargement isolé de Java selon la version. En mode automatique, MineDeck mesure le débit des sources disponibles avant de télécharger Java.
- **Tunnels et gestion à distance** : Gestion intégrée d'OpenFrp, SakuraFrp et de serveurs `frps` personnalisés, diffusion LAN, accès web LAN protégé par mot de passe, API HTTP locale et webhooks.
- **Modpacks, mondes et migration** : Import direct de modpacks Modrinth et CurseForge ainsi que de packs serveur prêts à l'emploi, création ou remplacement de monde à partir d'une sauvegarde, reprise de dossiers serveur existants et transfert entre machines via `.mdpack`. Vous pouvez aussi créer un serveur à partir d'une archive ZIP contenant le client Minecraft complet pour PCL ou HMCL.
- **Diagnostic hors ligne et IA facultative** : MineDeck reconnaît localement 13 catégories d'erreurs de démarrage. Enregistrez plusieurs fournisseurs dans les paramètres de l'IA et passez de l'un à l'autre. Choisissez le serveur et le modèle dans l'assistant. Les fonctions `@AI` en jeu et les compagnons IA utilisent le même fournisseur.
- **Exploitation quotidienne et sécurité** : Console colorisée en temps réel, éditeur visuel de `server.properties` et des configurations proxy, gestion et transfert de fichiers, sauvegardes à chaud, tâches planifiées et redémarrage automatique après plantage. La restauration remplace uniquement le monde. Avant l'arrêt de Windows, MineDeck enregistre les mondes et arrête les serveurs.
- **Serveurs cloud et appareils mobiles** : Depuis l'application Windows, gérez MineDeck sur un serveur Linux distant par URL et mot de passe ou via un tunnel SSH. L'interface web adopte une seule colonne sur les écrans étroits des téléphones et tablettes.
- **Outils d'IA externes** : Les outils connectés via MCP utilisent leurs propres modèles. Sous Windows, vous pouvez ajouter MineDeck aux outils compatibles en un clic.
- **Actualités** : Sur la page `资讯`, recherchez des présentations de mods et de plugins, des sélections thématiques et des guides de création de serveurs.
- **Rapports de panne anonymisés et retours** : Vérifiez leur contenu avant de les envoyer depuis MineDeck, sans compte GitHub.

## Téléchargement et démarrage rapide

Téléchargez la version adaptée à votre système sur [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest).

- **Windows** : Placez `MineDeck.exe` dans un dossier vide dédié et lancez-le. Si Windows SmartScreen affiche un avertissement en raison de l'absence de signature commerciale, choisissez **Informations complémentaires → Exécuter quand même** ou compilez le programme depuis les sources.
- **Linux** : Vérifiez la somme SHA-256 de l'archive correspondant à votre architecture, puis décompressez-la. Dans le dossier extrait, exécutez successivement `sudo bash install.sh`, `sudo minedeck setup` et `sudo systemctl restart minedeck`. Ouvrez la page de gestion dans le navigateur. Le [guide d'installation](https://minedeck.cn/docs/getting-started/linux-install/) (en chinois) décrit aussi les modes d'accès et les mises à jour.

1. **Création et démarrage du serveur** : Cliquez sur **Nouveau serveur** (`新建服务器`), sélectionnez le noyau, la version de Minecraft et le build, acceptez l'EULA de Minecraft puis lancez le serveur avec **Démarrer** (`启动`) une fois l'installation terminée.
2. **Connexion des joueurs** : En réseau local, connectez-vous via `IP-LAN:port`. Pour inviter des joueurs à distance, configurez un tunnel dans l'assistant ou l'onglet **En ligne** (`联机`) et partagez l'adresse publique.

## Configuration requise

- **Système d'exploitation** : MineDeck prend en charge Windows 10 / 11 (64 bits) et Debian / Ubuntu avec systemd (`amd64` / `arm64`). Le partage de musique est réservé à Windows. La capture par application nécessite Windows 11. Windows 10 ne capture que le son global du système.
- **Environnement** : Java préinstallé non requis. Sous Windows, l'interface utilise Microsoft Edge WebView2 et bascule automatiquement vers votre navigateur par défaut si WebView2 est absent.
- **Langue de l'interface** : Chinois simplifié uniquement pour le moment.
- **Réseau et clés optionnelles** : Connexion Internet requise pour télécharger les serveurs et runtimes Java. Une clé API CurseForge est nécessaire pour le téléchargement automatique des mods CurseForge. L'IA intégrée utilise votre propre clé API ou Ollama en local. Sous Linux, les adresses locales des services d'IA sont bloquées par défaut.

## Documentation et liens

- **README complet** : [English](README.md) / [简体中文](README_ZH.md) (fonctionnalités détaillées et compilation depuis les sources)
- **Documentation** : [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/) (anglais) / [minedeck.cn/docs/](https://minedeck.cn/docs/) (chinois simplifié)
- **Versions** : [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (versions stables `Latest` et préversions `Pre-release`)
- **Retours et bugs** : [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) (ne publiez jamais de clés API, jetons ou identifiants)

## Licence et mentions

- **Application principale (dès v3.2.5)** : [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`). Les versions v3.2.4 et antérieures restent sous licence MIT ([docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)).
- **Mods inclus** : Le mod compagnon (`companion/`, mentions tierces dans [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)) et le mod passerelle audio (`bridge/voicechat/`) restent sous licence MIT.
- **Polices embarquées** : Les sous-ensembles Geist, Geist Mono et Noto Sans SC sont distribués sous [SIL Open Font License 1.1](https://openfontlicense.org/) ([`internal/web/ui/fonts/`](internal/web/ui/fonts/)).
- **Mention OpenFrp** : L'intégration OpenFrp s'appuie sur [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC). Ce projet est développé par la communauté ; l'équipe officielle d'OpenFrp n'assure aucun support technique en dehors des incidents liés aux nœuds.
