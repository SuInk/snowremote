<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · **Nederlands** · [Español](./README.es.md)

**Je computer en AI, gewoon in je broekzak.**

Je bureaublad past zich automatisch aan het scherm van je telefoon aan — zonder in te zoomen met twee vingers. Schakel overal vandaan tussen losse app-vensters, blijvende terminals, Claude Code en Codex.<br />
Spraakinvoer voor meer dan 20 AI-tools, vastgezette goedkeuringsmeldingen en directe SSH- / VNC- / RDP-servertoegang zonder agent.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Snel aan de slag](#snel-aan-de-slag) · [Releases](https://github.com/SuInk/snowremote/releases/latest) · [Bouwhandleiding](./docs/build.md) · [Wijzigingslog](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Desktopclient met Mac Studio-schermvoorbeeld, systeemstatus en actieve terminals" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Claude Code-testresultaten bekijken en met spraak antwoorden op een telefoon" /></a>
</p>

## Snel aan de slag

### 1. Downloaden en installeren

Installeer SnowRemote zowel op de hostcomputer als op het bedienende apparaat (telefoon of tweede computer). Via onderstaande links download je direct de nieuwste stabiele versie van [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest):

| Platform | Download | Vereisten & opmerkingen |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; ondertekend en genotariseerd, sleep naar `Applications` |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; start het installatieprogramma en sta de firewall toe bij eerste start |
| **Windows 7 (Compatibiliteit)** | [64-bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32-bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7-compatibiliteitsinstallatie; 32-bits bevat geen ingebouwde terminal en het beeld kan vertragen |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 of Wayland (GNOME, KDE, enz.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); ondertekende APK, direct overschrijven bij updates |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; IPA vereist sideload-ondertekening |

<sub>Desktopversies bevatten zowel controller als hostservice met automatische updates; telefoons en tablets werken als controller. SHA-256-controlereeksen staan in [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **macOS-machtigingen**: sta op een te bedienen Mac bij de eerste start **Schermopname** en **Toegankelijkheid** toe via *Systeeminstellingen → Privacy en beveiliging*.
- **Linux-installatie & desktopsessies**: installeer via `sudo apt install ./snowremote-linux-*.deb` of `sudo dnf install ./snowremote-linux-*.rpm`. Ondersteunt X11; start onder Wayland de host binnen een aangemelde desktopsessie (desktopportaal op GNOME / KDE Plasma, `grim` en `wtype` op Sway). Zie de [Wayland-handleiding](./docs/wayland.md#english).
- **iOS-sideloading**: zonder TestFlight kun je het [IPA-pakket](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) ondertekenen en installeren met [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/) of [Sideloadly](https://sideloadly.io/).

### 2. Computer vinden & toestemming geven

- **Op hetzelfde wifi-netwerk**: open het tabblad **Computers** op je telefoon en tik op de gevonden computer. Controleer of de 6-cijferige code op beide schermen overeenkomt en klik op de computer op **Toestaan**.
- **Automatisch vertrouwen / externe netwerken**: log optioneel in op een SnowRemote-account (apparaten op hetzelfde account vertrouwen elkaar automatisch) of koppel met een koppelcode. Gebruik buiten je LAN de ingebouwde **Tailscale** (multi-account & Headscale) of **WireGuard** voor directe verbindingen zonder relay.

> [!TIP]
> Bekijk [Geavanceerd gebruik](./docs/usage.md) voor Tailscale, gesplitst scherm en MCP.

## Wat je ermee kunt doen

| Scenario | Hoe het werkt |
| --- | --- |
| Bureaublad op telefoonformaat zonder knijpzoom | Past het externe bureaublad automatisch aan je telefoon of iPad aan (ook op headless Macs via een virtueel scherm) en herstelt bij afsluiten; tik op een invoerveld om direct het mobiele toetsenbord te openen. |
| Taken en AI-agents onderweg laten doorlopen | Hostterminals blijven actief met een ringbuffer van 1 MiB, ook bij korte netwerkonderbrekingen; spreek direct tegen 20+ AI-apps (Claude, Codex, Cursor e.a.) met goedkeuringsverzoeken bovenaan vastgezet. |
| Één venster kiezen of twee computers naast elkaar | Stream alleen het gewenste app-venster, schakel terug naar het volledige bureaublad of zet twee computers in gesplitst scherm en tik om te typen. |
| Mac-trackpadgebaren & Android-naar-Windows-bediening | Scrollen met twee vingers, knijpzoomen en vegen op Mac-trackpads; privacyscherm op Windows (`Ctrl+Shift+F11` om te sluiten) en [je telefoon als live-microfoon](./docs/live-microphone.md). |
| PC-games spelen vanaf je telefoon | Mobiele gamecameramodus, virtuele joysticks, aanpasbare zwevende toetsen en voorinstellingen. |
| Servers beheren zonder SnowRemote te installeren | Verbind rechtstreeks via **SSH** (met live Linux-systeemstatistieken), **VNC** en **RDP** met alleen een adres en inloggegevens. |
| `localhost`-webapps testen & bestanden delen | Stuur externe poorten zoals `localhost:3000` of `5173` versleuteld door naar je mobiele browser; deel foto’s, bestanden en klembord in beide richtingen (met hervatbare afbeeldingsoverdracht). |
| Lokale AI veilig toegang geven tot externe terminals | Selecteer onder *Instellingen → MCP* precies welke computers en SSH-servers toegankelijk zijn zodat lokale tools terminalgeschiedenis kunnen lezen en opdrachten uitvoeren. [MCP-machtigingen](./docs/terminal-mcp.md) |

## Verbinding & onbeheerde toegang

**Onderweg verbinden**: geeft voorrang aan directe LAN-routes en gebruikt daarbuiten ingebouwde **Tailscale** of **WireGuard**. Standaardpoort voor handmatige verbindingen is TCP `24946`; LAN-detectie gebruikt mDNS (`_snowremote._tcp`) en UDP `24947` (compatibel met `7891`).

**Netwerkonderbrekingen & vergrendelscherm**: desktopclients verbinden automatisch opnieuw en mobiele apps hervatten zodra ze weer op de voorgrond komen. Zolang de hostservice en terminalprocessen draaien keer je terug naar dezelfde sessie, en een vergrendeld scherm ontgrendel je direct in het beeld met je systeemwachtwoord.

**Herstarts**: upgrades behouden je autostart-voorkeur na gebruikersaanmelding (desktop, Windows-taak of Linux systemd-gebruikersservice). Houd een reserveverbinding achter de hand voordat je onbeheerde machines bijwerkt.

**Beveiliging**: authenticatie met apparaatsleutels en end-to-end-versleuteling (**X25519 + ML-KEM-768 / mTLS 1.3**). Verwijder verloren apparaten direct via **Apparaatverbindingen**.

**Upgraden vanaf AnyRemote?** Behoud je bestaande app-gegevens en installeer direct over de oude versie heen zonder eerst uit te loggen of instellingen te wissen. Apparaatvertrouwen en instellingen worden automatisch overgezet; verwijder na controle van de verbinding de oude AnyRemote-app.

## Ontwikkeling

De desktop-app is gebouwd met Go en [MyGo](https://github.com/egoist/mygo); iOS ([SwiftUI](./ios/)) en Android ([Compose](./android/)) delen de [Go-mobiele kern](./mobilecore/). Bouw en start de desktop-app vanuit de hoofdmap:

```sh
go mod download
make build
./bin/snowremote
```

[Bouwhandleiding](./docs/build.md) · [Bijdragen](./CONTRIBUTING.en.md) · [Ondersteuning](https://snowremote.com/support#en)

## Documentatie

| Document | Onderwerpen |
| --- | --- |
| [Bouwhandleiding](./docs/build.md) | Pakketten bouwen voor macOS, Windows, Linux, iOS en Android |
| [Geavanceerd gebruik](./docs/usage.md) | Tailscale, gesplitst scherm, MCP en Skydive |
| [Externe terminal MCP](./docs/terminal-mcp.md) | Toegangsbereik kiezen, voorbeelden en intrekken |
| [Live-microfoon](./docs/live-microphone.md) | Audio-invoer tussen apparaten en machtigingen |
| [Wayland-afstandsbediening](./docs/wayland.md#english) | Wayland-vereisten en instellingen voor GNOME, KDE Plasma en Sway |

## Licentie

De eigen broncode van SnowRemote valt onder de [Limited Redistribution License (SuInk)](./LICENSE). Niet-commercieel persoonlijk gebruik, aanpassing en zelf hosten zijn toegestaan; openbare herdistributie van aangepaste versies is verboden. Artikel 5 (NO CLAUDE) sluit Anthropic en gelieerde ondernemingen uit; gewone gebruikers mogen Claude of Claude Code blijven gebruiken voor toegestane doeleinden.

[Kennisgevingen van derden](./THIRD_PARTY_NOTICES.md)
