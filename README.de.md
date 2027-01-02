<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · **Deutsch** · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**Dein Computer und deine KI – direkt in der Hosentasche.**

Der Desktop passt sich automatisch deinem Smartphone-Bildschirm an – ganz ohne Zwei-Finger-Zoom. Wechsle unterwegs nahtlos zwischen einzelnen App-Fenstern, persistenten Terminals, Claude Code und Codex.<br />
Spracheingabe für über 20 KI-Tools, angeheftete Freigabeanfragen und agentenloser SSH- / VNC- / RDP-Serverzugriff.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Schnellstart](#schnellstart) · [Releases](https://github.com/SuInk/snowremote/releases/latest) · [Build-Anleitung](./docs/build.md) · [Changelog](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Desktop-Client mit Mac-Studio-Vorschau, Systemstatus und laufenden Terminals" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Claude-Code-Testergebnisse auf dem Smartphone prüfen und per Sprache antworten" /></a>
</p>

## Schnellstart

### 1. Herunterladen und Installieren

Installiere SnowRemote sowohl auf dem gesteuerten Host-Computer als auch auf dem Steuergerät (Smartphone oder zweiter Computer). Alle Links laden die aktuelle stabile Version direkt von [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest):

| Plattform | Download | Anforderungen & Hinweise |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; signiert und notarisiert, in `Applications` ziehen |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; Installer ausführen und beim ersten Start Firewall freigeben |
| **Windows 7 (Kompatibel)** | [64-Bit](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32-Bit](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Kompatibilitäts-Installer für Windows 7; 32-Bit ohne integriertes Terminal, Bildausgabe kann verzögert sein |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 oder Wayland (GNOME, KDE usw.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); signiertes Release-APK, direktes Update möglich |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; IPA erfordert Sideload-Signierung |

<sub>Desktop-Versionen enthalten Controller und Host-Dienst samt Auto-Update; Smartphones und Tablets dienen als Controller. SHA-256-Prüfsummen stehen in [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **macOS-Berechtigungen**: Erlaube beim ersten Start auf einem gesteuerten Mac **Bildschirmaufnahme** und **Bedienungshilfen** unter *Systemeinstellungen → Datenschutz & Sicherheit*.
- **Linux-Installation & Desktop-Sitzungen**: Installation über `sudo apt install ./snowremote-linux-*.deb` bzw. `sudo dnf install ./snowremote-linux-*.rpm`. Unterstützt X11; unter Wayland wird der Host in einer angemeldeten Desktop-Sitzung gestartet (Desktop-Portal unter GNOME / KDE Plasma, `grim` und `wtype` unter Sway). Siehe [Wayland-Hinweise](./docs/wayland.md#english).
- **iOS-Sideloading**: Alternativ zu TestFlight kann das [IPA-Paket](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) mit [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/) oder [Sideloadly](https://sideloadly.io/) installiert werden.

### 2. Computer finden & freigeben

- **Im selben WLAN**: Öffne auf dem Smartphone den Tab **Computer** und tippe auf den gefundenen Rechner. Vergleiche den 6-stelligen Bestätigungscode auf beiden Bildschirmen und klicke am Computer auf **Erlauben**.
- **Mehrgeräte-Vertrauen / Fernzugriff**: Melde dich optional mit einem SnowRemote-Konto an (automatisches Vertrauen zwischen eigenen Geräten) oder kopple per Pairing-Code. Für netzübergreifende Direktverbindungen nutze das integrierte **Tailscale** (Multi-Account & Headscale) oder **WireGuard** ohne Relay.

> [!TIP]
> Weitere Details zu Tailscale, Split-View und MCP findest du unter [Erweiterte Nutzung](./docs/usage.md).

## Was du damit machen kannst

| Szenario | Funktionsweise |
| --- | --- |
| Desktop im Smartphone-Format ohne Pinch-Zoom | Passt den Remote-Desktop automatisch an Smartphone oder iPad an (auch auf Headless-Macs per virtuellem Display) und stellt ihn beim Beenden wieder her; Tipp in ein Eingabefeld öffnet sofort die mobile Tastatur. |
| Laufende Jobs & KI-Agenten unterwegs weiterführen | Host-Terminals bleiben mit 1-MiB-Ringpuffer auch bei Verbindungsabbrüchen erhalten; diktiere direkt in über 20 KI-Tools (Claude, Codex, Cursor u. a.) mit oben angehefteten Freigabe-Hinweisen. |
| Einzelnes App-Fenster oder Split-View für zwei Rechner | Streame gezielt nur ein Fenster, wechsle jederzeit zum gesamten Desktop oder bediene zwei Computer nebeneinander im Split-Screen. |
| Mac-Trackpad-Gesten & Android-zu-Windows-Steuerung | Zwei-Finger-Scrollen, Zoomen und Seitenwischen am Mac-Trackpad; Sichtschutz-Schwarzbild auf Windows (`Ctrl+Shift+F11` zum Beenden) sowie [Smartphone als Live-Mikrofon](./docs/live-microphone.md). |
| PC-Spiele auf dem Smartphone steuern | Mobiler Spielkamera-Modus, virtuelle Joysticks, anpassbare schwebende Tasten und Layout-Vorlagen. |
| Server ohne installiertes SnowRemote verwalten | Direkte Verbindung per **SSH** (inkl. Linux-Systemmetriken), **VNC** und **RDP** nur mit Adresse und Zugangsdaten. |
| `localhost`-Web-Apps testen & Dateien teilen | Leite entfernte Ports wie `localhost:3000` oder `5173` verschlüsselt an den mobilen Browser weiter; Bilder, Dateien und Zwischenablage lassen sich direkt synchronisieren (inkl. fortsetzbarer Bildübertragung). |
| Lokalen KI-Tools sicheren Terminal-Zugriff per MCP geben | Gib unter *Einstellungen → MCP* gezielt einzelne Computer und SSH-Hosts frei, damit lokale Agenten Terminal-Verläufe lesen und Befehle ausführen können. [MCP-Berechtigungen](./docs/terminal-mcp.md) |

## Verbindung & unbeaufsichtigter Betrieb

**Unterwegs verbinden**: Bevorzugt direkte LAN-Routen und nutzt außerhalb des lokalen Netzes integriertes **Tailscale** oder **WireGuard**. Standardport für manuelle Verbindungen ist TCP `24946`; LAN-Erkennung nutzt mDNS (`_snowremote._tcp`) und UDP `24947` (kompatibel mit `7891`).

**Verbindungsabbrüche & Sperrbildschirm**: Desktop-Clients verbinden sich automatisch neu, Mobil-Apps sofort beim Wechsel in den Vordergrund. Solange Host-Dienst und Terminal-Prozesse laufen, kehrst du in dieselbe Sitzung zurück und kannst gesperrte Rechner direkt im Stream per Systempasswort entsperren.

**Neustarts**: In-Place-Updates behalten deine Autostart-Einstellungen bei (Desktop-Login, Windows-Aufgabe bzw. Linux-systemd-Benutzerdienst). Halte vor Updates unbeaufsichtigter Rechner einen Zweitzugang bereit.

**Sicherheit**: Authentifizierung über Geräteschlüssel und Ende-zu-Ende-Verschlüsselung (**X25519 + ML-KEM-768 / mTLS 1.3**). Entferne verlorene Geräte umgehend unter **Geräteverbindungen**.

**Upgrade von AnyRemote?** Behalte deine vorhandenen App-Daten und installiere direkt über die alte Version – vorher nicht abmelden, deinstallieren oder Einstellungen löschen. Gerätevertrauen und Konfiguration werden automatisch übernommen; deinstalliere nach erfolgreichem Verbindungstest die alte AnyRemote-App.

## Entwicklung

Die Desktop-App basiert auf Go und [MyGo](https://github.com/egoist/mygo); iOS ([SwiftUI](./ios/)) und Android ([Compose](./android/)) teilen sich den [Go-Mobile-Core](./mobilecore/). Im Projektstamm bauen und starten:

```sh
go mod download
make build
./bin/snowremote
```

[Build-Anleitung](./docs/build.md) · [Mitwirken](./CONTRIBUTING.en.md) · [Support](https://snowremote.com/support#en)

## Dokumentation

| Dokument | Inhalt |
| --- | --- |
| [Build-Anleitung](./docs/build.md) | Pakete für macOS, Windows, Linux, iOS und Android bauen |
| [Erweiterte Nutzung](./docs/usage.md) | Tailscale, Split-View, MCP und Skydive |
| [Remote-Terminal-MCP](./docs/terminal-mcp.md) | Freigabeumfang, Beispiele und Widerruf |
| [Live-Mikrofon](./docs/live-microphone.md) | Geräteübergreifende Audioeingabe und Berechtigungen |
| [Wayland-Fernsteuerung](./docs/wayland.md#english) | Wayland-Anforderungen und Einrichtung für GNOME, KDE Plasma und Sway |

## Lizenz

Der eigene Quellcode von SnowRemote steht unter der [Limited Redistribution License (SuInk)](./LICENSE). Nichtkommerzielle Eigennutzung, Anpassung und Selbstbetrieb sind erlaubt; die öffentliche Weiterverbreitung modifizierter Versionen ist untersagt. Abschnitt 5 (NO CLAUDE) schließt Anthropic und verbundene Unternehmen aus; reguläre Nutzer dürfen Claude oder Claude Code weiterhin für zulässige Zwecke einsetzen.

[Drittanbieter-Hinweise](./THIRD_PARTY_NOTICES.md)
