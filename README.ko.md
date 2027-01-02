<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · **한국어** · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**내 컴퓨터와 AI를 주머니 속에.**

데스크톱 화면이 스마트폰 비율에 맞춰 자동으로 재구성되어 두 손가락 확대가 필요 없습니다. 단일 앱 창, 상주 터미널, Claude Code와 Codex를 어디서나 자연스럽게 이어서 제어하세요.<br />
20개 이상의 AI 음성 입력, 승인 대기 세션 상단 고정, 에이전트 설치 없는 SSH / VNC / RDP 서버 연결을 지원합니다.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[공식 사이트](https://snowremote.com/en/) · [빠른 시작](#빠른-시작) · [릴리스](https://github.com/SuInk/snowremote/releases/latest) · [빌드 가이드](./docs/build.md) · [변경 로그](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Mac Studio 화면 미리보기, 시스템 상태 및 실행 중인 터미널을 보여주는 데스크톱 앱" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="스마트폰에서 Claude Code 테스트 결과를 확인하고 음성으로 답장하는 화면" /></a>
</p>

## 빠른 시작

### ① 다운로드 및 설치

제어할 호스트 컴퓨터와 컨트롤러(스마트폰 또는 다른 컴퓨터) 양쪽에 SnowRemote를 설치하세요. 아래 링크에서 [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) 최신 정식 버전을 바로 내려받을 수 있습니다:

| 플랫폼 | 다운로드 | 요구 사항 및 참고 |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; 서명 및 공증 완료, `Applications`로 드래그 |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; 설치 프로그램 실행 후 첫 실행 시 방화벽 허용 |
| **Windows 7 (호환 버전)** | [64비트](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32비트](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7 호환 설치 프로그램; 32비트 버전은 내장 터미널을 제외하며 화면 지연이 발생할 수 있습니다 |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 및 Wayland 지원 (GNOME, KDE 등) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); 정식 서명 APK, 덮어쓰기 업데이트 지원 |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; IPA는 사이드로드 서명 필요 |

<sub>데스크톱 앱은 컨트롤러와 호스트 서비스를 함께 내장하며 앱 내 자동 업데이트를 지원합니다. 스마트폰과 태블릿은 컨트롤러로 동작합니다. 모든 설치 파일의 SHA-256 체크섬은 [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json)에서 확인할 수 있습니다.</sub>

- **macOS 권한**: Mac을 원격 제어하려면 첫 실행 시 **시스템 설정 → 개인정보 보호 및 보안**에서 **화면 기록**과 **손쉬운 사용**을 허용하세요.
- **Linux 설치 및 데스크톱 세션**: 패키지 관리자(`sudo apt install ./snowremote-linux-*.deb` 또는 `sudo dnf install ./snowremote-linux-*.rpm`)로 설치합니다. X11을 지원하며, Wayland에서는 로그인된 데스크톱 세션에서 호스트를 실행하세요(GNOME / KDE Plasma는 데스크톱 포털 공유, Sway는 `grim` 및 `wtype` 필요). 자세한 내용은 [Wayland 안내](./docs/wayland.md#english)를 참고하세요.
- **iOS 사이드로딩**: TestFlight 대신 [IPA 패키지](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa)를 내려받아 [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/), [Sideloadly](https://sideloadly.io/)로 서명해 설치할 수 있습니다.

### ② 컴퓨터 찾기 및 승인

- **같은 Wi-Fi에서**: 스마트폰의 **컴퓨터** 탭에서 자동 검색된 컴퓨터를 탭합니다. 양쪽 화면의 6자리 확인 코드가 일치하는지 확인한 뒤 컴퓨터에서 **허용**을 누르면 연결되며 이후 자동으로 기억됩니다.
- **여러 기기 자동 신뢰 / 외부 네트워크 직결**: 선택적으로 SnowRemote 계정에 로그인(동일 계정 기기 자동 신뢰)하거나 페어링 코드로 연결할 수 있습니다. 외부 네트워크에서는 내장 **Tailscale**(다중 계정 및 Headscale 지원) 또는 **WireGuard**로 중계 없이 직접 연결하세요.

> [!TIP]
> Tailscale, 화면 분할, MCP 활용법은 [고급 사용 가이드](./docs/usage.md)를 참고하세요.

## 주요 활용 시나리오

| 시나리오 | 사용 방법 |
| --- | --- |
| 스마트폰 화면에 맞춘 데스크톱, 핀치 줌 불필요 | 원격 화면을 스마트폰·iPad 세로/가로 비율에 맞춰 자동 조정(모니터 없는 Mac도 가상 디스플레이 생성)하고 종료 시 원래대로 복원합니다. 입력창을 탭하면 모바일 키보드가 바로 열립니다. |
| 자리를 비운 사이 실행 중인 작업과 AI 이어하기 | 호스트 터미널은 1 MiB 링 버퍼로 상주해 네트워크가 잠시 끊겨도 유지됩니다. Claude, Codex, Cursor 등 20개 이상의 AI에 음성으로 바로 말하고 승인 대기 세션을 상단에서 확인하세요. |
| 단일 앱 창만 보거나 컴퓨터 두 대를 화면 분할 | 원하는 앱 창 하나만 스트리밍하거나 전체 데스크톱으로 전환하고, 두 대의 컴퓨터를 분할 화면에 나란히 띄워 탭한 쪽에 바로 입력할 수 있습니다. |
| Mac 트랙패드 제스처 및 Android-Windows 제어 | Mac 트랙패드 두 손가락 스크롤·핀치 줌·페이지 스와이프를 지원하며, Android에서 Windows 제어 시 프라이버시 블랙 스크린(`Ctrl+Shift+F11` 해제)과 [스마트폰 마이크 공유](./docs/live-microphone.md)를 제공합니다. |
| 스마트폰에서 PC 게임 조작 | 모바일 게임 시점 모드, 가상 조이스틱, 사용자 지정 플로팅 키 및 프리셋 레이아웃을 지원합니다. |
| SnowRemote 미설치 서버 관리 | 주소와 인증 정보만으로 **SSH**(실시간 Linux 리소스 모니터 포함), **VNC**, **RDP**에 바로 연결할 수 있습니다. |
| 로컬 웹 서버 모바일 프리뷰 및 파일 전송 | 원격 `localhost:3000`, `5173` 포트를 암호화 채널로 스마트폰 브라우저에 포워딩하고, 사진·파일 전송과 양방향 클립보드 동기화(이미지 이어받기 지원)를 원탭으로 처리합니다. |
| 로컬 AI 도구의 안전한 원격 터미널 제어 | *설정 → MCP*에서 허용할 컴퓨터와 SSH 호스트만 선택해 로컬 에이전트가 터미널 기록 조회와 명령 실행을 수행하도록 합니다. [권한 가이드](./docs/terminal-mcp.md) |

## 연결 및 무인 운영

**외부에서 연결하기**: 가능한 경우 LAN 직접 경로를 우선 사용하며, 외부 네트워크에서는 내장 **Tailscale** 또는 **WireGuard**로 직접 연결합니다. 수동 연결 기본 포트는 TCP `24946`, LAN 검색은 mDNS(`_snowremote._tcp`)와 UDP `24947`(구버전 `7891` 호환)을 사용합니다.

**네트워크 끊김 및 잠금 화면**: 데스크톱 클라이언트는 자동 재시도하고 모바일 앱은 포그라운드 복귀 즉시 재연결합니다. 호스트 서비스와 터미널 프로세스가 살아 있는 한 동일한 세션으로 돌아오며, 잠긴 화면도 원격 화면 안에서 시스템 비밀번호로 바로 잠금 해제할 수 있습니다.

**재부팅 이후**: 덮어쓰기 업데이트 후에도 자동 시작 설정이 유지됩니다. 데스크톱 앱과 Windows 작업은 사용자 로그인 후 시작되며 Linux는 기존 systemd 사용자 서비스를 유지합니다.

**보안 및 접근 제어**: 기기별 키와 종단간 암호화(**X25519 + ML-KEM-768 / mTLS 1.3**)로 인증합니다. 동일 계정 기기는 자동 신뢰되며 새로운 LAN 기기는 컴퓨터 측 승인이 필요합니다. 기기를 분실한 경우 **기기 연결**에서 즉시 제거하세요.

**구버전 AnyRemote에서 업그레이드하시나요?** 기존 앱 데이터를 유지한 채 그대로 덮어쓰기 설치하세요(먼저 로그아웃하거나 삭제·초기화하지 마세요). 기존 기기 신뢰 관계와 설정이 자동으로 이전되며, 업그레이드 후 연결을 확인한 뒤 기존 AnyRemote 앱을 삭제해 주세요.

## 개발 참여

데스크톱 앱은 Go와 [MyGo](https://github.com/egoist/mygo)로 제작되었으며, iOS([SwiftUI](./ios/))와 Android([Compose](./android/))는 [Go 모바일 코어](./mobilecore/)를 공유합니다. 저장소 루트에서 다음 명령으로 데스크톱 앱을 빌드하고 실행할 수 있습니다:

```sh
go mod download
make build
./bin/snowremote
```

[빌드 가이드](./docs/build.md) · [기여 가이드](./CONTRIBUTING.en.md) · [기술 지원](https://snowremote.com/support#en)

## 문서

| 문서 | 내용 |
| --- | --- |
| [빌드 가이드](./docs/build.md) | macOS, Windows, Linux, iOS, Android 빌드 및 테스트 패키지 안내 |
| [고급 사용 가이드](./docs/usage.md) | Tailscale, 기기 간 화면 분할, MCP, Skydive |
| [원격 터미널 MCP](./docs/terminal-mcp.md) | 컴퓨터/SSH 접근 범위 설정, 연동 예시 및 권한 철회 |
| [라이브 마이크](./docs/live-microphone.md) | 기기 간 음성 입력 전달 및 권한 안내 |
| [Wayland 원격 제어](./docs/wayland.md#english) | GNOME, KDE Plasma 및 Sway의 Wayland 요구 사항과 설정 |

## 라이선스

SnowRemote 자체 소스 코드는 [Limited Redistribution License (SuInk)](./LICENSE)를 따릅니다. 비상업적 개인 사용, 수정 및 자체 배포는 허용되지만 수정본의 공개 재배포는 금지됩니다. 제5조(NO CLAUDE)에 따라 Anthropic 및 계열사에 대한 라이선스는 제외되며, 일반 사용자는 허용된 목적으로 Claude 또는 Claude Code를 계속 사용할 수 있습니다.

[서드파티 오픈소스 고지](./THIRD_PARTY_NOTICES.md)
