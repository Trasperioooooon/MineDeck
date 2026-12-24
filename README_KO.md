[English](README.md) | [简体中文](README_ZH.md) | [日本語](README_JA.md) | 한국어 | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck 로고">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">서버 개설부터 친구들의 접속까지 프로그램 하나로. Minecraft: Java Edition 서버 구축·관리 도구 (Windows · Linux 지원)</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="최신 정식 버전" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="누적 다운로드" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="라이선스" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">다운로드</a> ·
  <a href="https://minedeck.cn/en/">공식 웹사이트 (영어)</a> ·
  <a href="https://minedeck.cn/en/docs/">문서 센터 (영어)</a>
</p>

MineDeck 하나로 서버 생성과 가져오기부터 멀티플레이 설정, 백업, 문제 해결까지 모두 할 수 있습니다. v3.5.0은 Windows와 Linux에서 Minecraft: Java Edition 서버를 로컬로 운영할 수 있도록 지원합니다. Windows 버전은 단일 실행 파일 `MineDeck.exe` 하나로 설치 없이 사용할 수 있습니다. Linux 버전은 별도 창 없이 실행되며 브라우저에서 관리합니다. Java 런타임과 서버 코어를 자동으로 설치하며 터널링, 모드팩·월드 가져오기, 오프라인 오류 진단을 지원합니다. AI 보조 기능은 선택 사항입니다.

> **UI 언어 안내**: 현재 프로그램 인터페이스는 **중국어 간체만 지원**합니다.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck 서버 목록 화면"></p>

## 핵심 특징

- **단일 실행 파일, 사전 설치 불필요**: 설치 프로그램이나 별도의 Java 설치 없이 빈 폴더에 `MineDeck.exe`만 넣어 바로 실행합니다. 데이터는 실행 폴더 안에 보관되며 시스템 환경 변수를 건드리지 않습니다. Linux 버전도 Java를 미리 설치할 필요 없이 Debian 또는 Ubuntu에 systemd 서비스로 설치하고 브라우저에서 관리할 수 있습니다.
- **12종 서버 코어 및 Java 자동 구성**: Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist(구 Banner), Velocity, Waterfall을 지원하며(Minecraft 1.12.2~최신 정식 버전, 26.x 포함) 버전에 맞는 포터블 Java를 자동으로 준비합니다. 자동 모드에서는 Java를 내려받기 전에 각 다운로드 경로의 속도를 측정합니다.
- **터널링과 원격 관리**: OpenFrp, SakuraFrp, 사용자 지정 `frps` 터널을 내장 관리하며 LAN 브로드캐스트, 비밀번호로 보호되는 LAN 웹 관리, 로컬 HTTP API와 웹훅을 지원합니다.
- **모드팩·월드 가져오기 및 기기 간 이전**: Modrinth·CurseForge 모드팩과 서버팩 가져오기, 기존 월드로 서버 생성 및 월드 교체, 로컬 기존 서버 가져오기, `.mdpack` 패키지를 통한 타 PC 이전을 지원합니다. PCL이나 HMCL의 게임 폴더 전체를 압축한 ZIP 파일로도 서버를 만들 수 있습니다.
- **오프라인 진단과 선택형 AI**: 13가지 주요 시작 오류를 로컬에서 진단합니다. AI 설정에서 여러 제공업체를 등록하고 전환할 수 있으며, AI 어시스턴트에서 서버와 모델을 선택합니다. 인게임 `@AI`와 AI 컴패니언도 같은 제공업체를 사용합니다.
- **일상 운영과 자동 복구**: 색상 콘솔, `server.properties` 및 프록시 설정 편집, 서버 파일 관리, 온라인 월드 백업, 예약 작업, 충돌 시 자동 재시작 기능을 기본 제공합니다. 백업을 복원할 때는 월드만 교체합니다. Windows 종료 시에는 먼저 월드를 저장하고 서버를 중지합니다.
- **클라우드 서버와 모바일 관리**: Windows 앱에서 관리 URL과 접속 비밀번호 또는 SSH 터널로 원격 Linux 서버의 MineDeck에 연결합니다. 스마트폰이나 태블릿의 좁은 화면에서는 관리 페이지가 한 열로 표시됩니다.
- **외부 AI 도구**: MCP로 연결한 외부 도구는 자체 모델을 사용합니다. Windows에서는 지원되는 도구에 클릭 한 번으로 MineDeck을 추가할 수 있습니다.
- **소식**: `资讯` 페이지에서 서버용 모드와 플러그인 소개, 주제별 추천, 서버 구축 가이드를 검색할 수 있습니다.
- **익명화된 장애 보고서와 피드백**: 앱에서 내용을 확인한 뒤 직접 제출할 수 있습니다. GitHub 계정은 필요하지 않습니다.

## 다운로드 및 빠른 시작

[GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest)에서 운영체제에 맞는 파일을 내려받습니다.

- **Windows**: `MineDeck.exe`를 전용 빈 폴더에 넣고 실행합니다. 상용 코드 서명이 없어 Windows SmartScreen 경고가 뜨면 **추가 정보 → 실행**을 선택하거나 소스 코드에서 직접 빌드하세요.
- **Linux**: 시스템 아키텍처에 맞는 압축 파일의 SHA-256을 확인합니다. 압축을 푼 폴더에서 `sudo bash install.sh`, `sudo minedeck setup`, `sudo systemctl restart minedeck`을 차례로 실행하고 브라우저에서 관리 페이지를 엽니다. 접속 및 업데이트 방법은 [설치 안내서](https://minedeck.cn/docs/getting-started/linux-install/)(중국어 간체)를 참조하세요.

1. **서버 생성 및 시작**: **새 서버 만들기**(`新建服务器`)에서 서버 코어, Minecraft 버전, 빌드를 고르고 Minecraft EULA에 동의해 생성합니다. Java와 코어 설치가 끝나면 **시작**(`启动`)을 눌러 서버를 엽니다.
2. **플레이어 접속**: 같은 LAN에서는 `호스트 LAN IP:포트`로 접속할 수 있으며, 외부 접속은 마법사 마지막 단계나 서버 상세 화면의 **멀티플레이**(`联机`) 탭에서 터널을 설정해 공개 주소를 공유하면 됩니다.

## 시스템 요구 사항

- **지원 운영체제**: Windows 10 / 11(64비트)과 systemd를 사용하는 Debian / Ubuntu(`amd64` / `arm64`)를 지원합니다. 음악 공유는 Windows에서만 지원합니다. Windows 11에서는 앱별 오디오를, Windows 10에서는 시스템 전체 오디오만 캡처할 수 있습니다.
- **실행 환경**: Java 사전 설치 불필요. Windows 버전은 Microsoft Edge WebView2를 사용하며, 미설치 시 기본 브라우저로 자동 전환됩니다.
- **인터페이스 언어**: 중국어 간체 전용.
- **네트워크 및 선택형 키**: 서버 및 런타임 다운로드에 인터넷 연결이 필요합니다. CurseForge 모드 자동 다운로드에는 CurseForge API 키가, 내장 AI 기능에는 제공업체 API 키 또는 로컬 Ollama가 필요합니다. Linux 버전은 기본적으로 로컬 AI 서비스에 대한 연결을 차단합니다.

## 문서 및 링크

- **전체 README**: [English](README.md) / [简体中文](README_ZH.md) (상세 기능, 소스 빌드 방법 포함)
- **공식 문서 센터**: [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/) (영어) / [minedeck.cn/docs/](https://minedeck.cn/docs/) (중국어 간체)
- **릴리스 페이지**: [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (정식 `Latest` 및 테스트용 `Pre-release`)
- **이슈 제보**: [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) (API 키, 토큰 등 민감한 정보는 절대 공개하지 마세요)

## 라이선스 및 고지 사항

- **메인 프로그램(v3.2.5 이상)**: [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`). v3.2.4 이하 버전은 MIT 라이선스([docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt))가 적용됩니다.
- **동봉 모드**: 컴패니언 모드(`companion/`, 서드파티 고지: [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md))와 음성 브리지 모드(`bridge/voicechat/`)는 MIT 라이선스를 따릅니다.
- **내장 글꼴**: 포함된 Geist, Geist Mono, Noto Sans SC 서브셋은 [SIL Open Font License 1.1](https://openfontlicense.org/)([`internal/web/ui/fonts/`](internal/web/ui/fonts/))이 적용됩니다.
- **OpenFrp 고지**: OpenFrp 연동 기능은 [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC)를 기반으로 구현되었습니다. 본 프로젝트는 커뮤니티에서 개발하며, OpenFrp 공식 팀은 노드 장애 외의 기술 지원을 제공하지 않습니다.
