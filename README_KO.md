[English](README.md) | [简体中文](README_ZH.md) | [日本語](README_JA.md) | 한국어 | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck 로고">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">설치 과정과 사전 환경 구성 없이 단일 파일로 실행하는 Minecraft: Java Edition 서버 배포·관리 도구</p>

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

MineDeck은 Windows용 포터블 Minecraft: Java Edition 로컬 서버 배포 및 관리 도구입니다. 단일 실행 파일 `MineDeck.exe` 하나로 Java 런타임과 서버 코어 자동 설치, 모드팩·월드 가져오기, 터널링, 오프라인 오류 진단, 선택형 AI 보조 기능까지 통합 관리할 수 있습니다.

> **UI 언어 안내**: 현재 프로그램 인터페이스는 **중국어 간체만 지원**합니다.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck 서버 목록 화면"></p>

## 핵심 특징

- **단일 실행 파일, 사전 설치 불필요**: 설치 프로그램이나 별도의 Java 설치 없이 빈 폴더에 `MineDeck.exe`만 넣어 바로 실행합니다. 데이터는 실행 폴더 안에 보관되며 시스템 환경 변수를 건드리지 않습니다.
- **12종 서버 코어 및 Java 자동 구성**: Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist(구 Banner), Velocity, Waterfall을 지원하며(Minecraft 1.12.2~최신 정식 버전, 26.x 포함) 버전에 맞는 포터블 Java를 자동으로 준비합니다.
- **모드팩·월드 가져오기 및 기기 간 이전**: Modrinth·CurseForge 모드팩과 서버팩 가져오기, 기존 월드로 서버 생성 및 월드 교체, 로컬 기존 서버 가져오기, `.mdpack` 패키지를 통한 타 PC 이전을 지원합니다.
- **일상 운영과 자동 복구**: 색상 콘솔, `server.properties` 및 프록시 설정 편집, 온라인 월드 백업, 예약 작업, 충돌 시 자동 재시작 기능을 기본 제공합니다.
- **터널링과 원격 관리**: OpenFrp, SakuraFrp, 사용자 지정 `frps` 터널을 내장 관리하며 LAN 브로드캐스트, 비밀번호로 보호되는 LAN 웹 관리, 로컬 HTTP API와 웹훅을 지원합니다.
- **오프라인 진단과 선택형 BYOK AI**: AI 설정 없이도 13가지 주요 구동 오류를 로컬에서 진단합니다. 본인의 API 키나 로컬 Ollama를 연동할 때만 AI 어시스턴트, 인게임 `@AI`, AI 컴패니언, MCP 인터페이스가 활성화됩니다.

## 다운로드 및 빠른 시작

1. [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest)에서 정식 버전(`Latest`)의 `MineDeck.exe`를 내려받아 전용 빈 폴더에 넣습니다.
2. `MineDeck.exe`를 실행합니다. 상용 코드 서명이 없어 Windows SmartScreen 경고가 뜨면 **추가 정보 → 실행**을 선택하거나 소스 코드에서 직접 빌드하세요.
3. **새 서버 만들기**(`新建服务器`)에서 서버 코어, Minecraft 버전, 빌드를 고르고 Minecraft EULA에 동의해 생성합니다. Java와 코어 설치가 끝나면 **시작**(`启动`)을 눌러 서버를 엽니다.
4. 같은 LAN에서는 `호스트 LAN IP:포트`로 접속할 수 있으며, 외부 접속은 마법사 마지막 단계나 서버 상세 화면의 **멀티플레이**(`联机`) 탭에서 터널을 설정해 공개 주소를 공유하면 됩니다.

## 시스템 요구 사항

- **운영체제**: Windows 10 / 11 (64비트, 정식 버전 기준). 음악 공유의 앱별 오디오 캡처는 Windows 11이 필요하며, Windows 10에서는 시스템 전체 오디오 캡처만 지원합니다.
- **실행 환경**: Java 사전 설치 불필요. 데스크톱 창은 Microsoft Edge WebView2를 사용하며, 미설치 시 기본 브라우저로 자동 전환됩니다.
- **인터페이스 언어**: 중국어 간체 전용.
- **네트워크 및 선택형 키**: 서버 및 런타임 다운로드에 인터넷 연결이 필요합니다. CurseForge 모드 자동 다운로드에는 CurseForge API 키가, AI 기능에는 제공업체 API 키 또는 로컬 Ollama가 필요합니다.

## 문서 및 링크

- **전체 README**: [English](README.md) / [简体中文](README_ZH.md) (상세 기능, 소스 빌드 방법, 베타 미리보기 포함)
- **공식 문서 센터**: [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/) (영어) / [minedeck.cn/docs/](https://minedeck.cn/docs/) (중국어 간체)
- **릴리스 페이지**: [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (정식 `Latest` 및 테스트용 `Pre-release`)
- **이슈 제보**: [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) (API 키, 토큰 등 민감한 정보는 절대 공개하지 마세요)

## 라이선스 및 고지 사항

- **메인 프로그램(v3.2.5 이상)**: [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`). v3.2.4 이하 버전은 MIT 라이선스([docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt))가 적용됩니다.
- **동봉 모드**: 컴패니언 모드(`companion/`, 서드파티 고지: [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md))와 음성 브리지 모드(`bridge/voicechat/`)는 MIT 라이선스를 따릅니다.
- **내장 글꼴**: 포함된 Geist, Geist Mono, Noto Sans SC 서브셋은 [SIL Open Font License 1.1](https://openfontlicense.org/)([`internal/web/ui/fonts/`](internal/web/ui/fonts/))이 적용됩니다.
- **OpenFrp 고지**: OpenFrp 연동 기능은 [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC)를 기반으로 구현되었습니다. 본 프로젝트는 커뮤니티에서 개발하며, OpenFrp 공식 팀은 노드 장애 외의 기술 지원을 제공하지 않습니다.
