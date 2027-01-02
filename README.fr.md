<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · **Français** · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**Votre ordinateur et vos IA, directement dans votre poche.**

Votre bureau s’adapte automatiquement à l’écran de votre téléphone — sans zoomer à deux doigts. Passez d’une fenêtre unique à un terminal persistant, Claude Code ou Codex où que vous soyez.<br />
Saisie vocale pour plus de 20 outils IA, alertes d’approbation épinglées et accès direct aux serveurs SSH / VNC / RDP sans agent.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Site officiel](https://snowremote.com/en/) · [Démarrage rapide](#démarrage-rapide) · [Versions](https://github.com/SuInk/snowremote/releases/latest) · [Compilation](./docs/build.md) · [Notes de version](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Client bureau affichant l’aperçu d’un Mac Studio, l’état système et les terminaux actifs" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Suivi des tests Claude Code et réponse vocale sur téléphone" /></a>
</p>

## Démarrage rapide

### 1. Téléchargement et installation

Installez SnowRemote sur l’ordinateur hôte et sur l’appareil de contrôle (téléphone ou second ordinateur). Les liens ci-dessous téléchargent directement la dernière version stable depuis [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) :

| Plateforme | Téléchargement | Prérequis et notes |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+ ; signé et notarié, glisser dans `Applications` |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11 ; lancer l’installateur et autoriser le pare-feu au premier démarrage |
| **Windows 7 (Compatibilité)** | [64 bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32 bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Installateur de compatibilité Windows 7 ; la version 32 bits n’inclut pas le terminal intégré et l’affichage peut présenter de la latence |
| **Linux** | Ubuntu / Debian (`.deb`) : [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`) : [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 ou Wayland (GNOME, KDE, etc.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64) ; APK signé, mise à jour directe |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+ ; signature sideload requise pour l’IPA |

<sub>Les versions bureau intègrent le contrôleur et l’hôte avec mise à jour automatique ; les téléphones et tablettes servent de contrôleurs. Les empreintes SHA-256 figurent dans [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **Autorisations macOS** : pour contrôler un Mac à distance, autorisez **Enregistrement de l’écran** et **Accessibilité** dans *Réglages Système → Confidentialité et sécurité* au premier lancement.
- **Installation Linux et sessions graphiques** : installez le paquet via `sudo apt install ./snowremote-linux-*.deb` ou `sudo dnf install ./snowremote-linux-*.rpm`. Compatible X11 ; sous Wayland, lancez l’hôte dans une session graphique ouverte (portail bureau sous GNOME / KDE Plasma, `grim` et `wtype` sous Sway). Voir le [guide Wayland](./docs/wayland.md#english).
- **Sideload iOS** : hors TestFlight, téléchargez le [paquet IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) et installez-le avec [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/) ou [Sideloadly](https://sideloadly.io/).

### 2. Détecter et autoriser l’ordinateur

- **Sur le même Wi-Fi** : ouvrez l’onglet **Ordinateurs** sur le téléphone et touchez l’ordinateur détecté. Vérifiez que le code à 6 chiffres correspond sur les deux écrans, puis cliquez sur **Autoriser** sur l’ordinateur.
- **Confiance multi-appareils / réseaux distants** : connectez-vous en option à un compte SnowRemote (confiance mutuelle automatique) ou utilisez un code d’association. Hors réseau local, activez **Tailscale** intégré (multi-comptes et Headscale) ou **WireGuard** en connexion directe sans relais.

> [!TIP]
> Consultez l’[utilisation avancée](./docs/usage.md) pour Tailscale, l’écran scindé et MCP.

## Ce que vous pouvez faire

| Scénario | Fonctionnement |
| --- | --- |
| Bureau adapté au téléphone sans zoom manuel | Redimensionne dynamiquement le bureau distant au format de votre téléphone ou iPad (même sur un Mac sans écran via écran virtuel) et restaure l’affichage à la sortie ; toucher un champ ouvre le clavier mobile. |
| Suivre vos tâches longues et vos agents IA en déplacement | Les terminaux persistent avec un tampon circulaire de 1 Mio malgré les coupures réseau ; dictez directement vers plus de 20 outils IA (Claude, Codex, Cursor…) avec épinglage automatique des demandes d’approbation. |
| Cibler une seule fenêtre ou afficher deux ordinateurs | Diffusez uniquement la fenêtre voulue, revenez au bureau complet ou affichez deux machines côte à côte en écran scindé. |
| Gestes trackpad Mac et contrôle Android vers Windows | Défilement à deux doigts, pincement et balayage sur trackpad Mac ; écran noir de confidentialité sous Windows (`Ctrl+Shift+F11` pour quitter) et [téléphone utilisé comme micro](./docs/live-microphone.md). |
| Jouer sur PC depuis votre téléphone | Mode caméra jeu mobile, joysticks virtuels, touches flottantes personnalisables et dispositions prédéfinies. |
| Administrer des serveurs sans SnowRemote installé | Connexion directe en **SSH** (avec métriques Linux en direct), **VNC** et **RDP** avec une simple adresse et vos identifiants. |
| Tester un site `localhost` et transférer des fichiers | Redirigez `localhost:3000` ou `5173` via le canal chiffré vers le navigateur mobile ; envoyez images, fichiers et presse-papiers dans les deux sens (reprise des transferts d’images). |
| Donner accès aux terminaux distants via MCP | Sélectionnez précisément les ordinateurs et serveurs SSH autorisés dans *Réglages → MCP* pour permettre à vos outils IA locaux de lire l’historique et d’exécuter des commandes. [Guide MCP](./docs/terminal-mcp.md) |

## Connectivité et accès sans surveillance

**Hors du domicile** : priorité aux routes LAN directes disponibles, ou connexion directe inter-réseaux via **Tailscale** ou **WireGuard** intégré. Port manuel par défaut : TCP `24946` ; découverte LAN via mDNS (`_snowremote._tcp`) et UDP `24947` (compatible `7891`).

**Coupures réseau et écran verrouillé** : reconnexion automatique sur bureau et dès le retour au premier plan sur mobile. Tant que le service hôte et les terminaux tournent, vous retrouvez la session exacte — et pouvez déverrouiller l’écran distant directement avec le mot de passe système.

**Redémarrages** : les mises à jour conservent le démarrage automatique après ouverture de session utilisateur (bureau, tâche Windows ou service systemd Linux). Conservez un accès de secours avant de mettre à jour une machine distante sans surveillance.

**Sécurité** : authentification par clés d’appareil et chiffrement de bout en bout (**X25519 + ML-KEM-768 / mTLS 1.3**). Retirez immédiatement tout appareil perdu depuis **Connexions d’appareils**.

**Mise à niveau depuis AnyRemote ?** Conservez vos données existantes et installez directement par-dessus l’ancienne version sans vous déconnecter ni réinitialiser la configuration. Les relations de confiance et réglages sont migrés automatiquement ; une fois la connexion vérifiée, désinstallez l’ancienne application AnyRemote.

## Développement

L’application bureau utilise Go et [MyGo](https://github.com/egoist/mygo) ; iOS ([SwiftUI](./ios/)) et Android ([Compose](./android/)) partagent le [noyau mobile Go](./mobilecore/). Compilez et lancez l’application depuis la racine :

```sh
go mod download
make build
./bin/snowremote
```

[Guide de compilation](./docs/build.md) · [Contribuer](./CONTRIBUTING.en.md) · [Assistance](https://snowremote.com/support#en)

## Documentation

| Document | Contenu |
| --- | --- |
| [Guide de compilation](./docs/build.md) | Compilation macOS, Windows, Linux, iOS et Android |
| [Utilisation avancée](./docs/usage.md) | Tailscale, écran scindé, MCP et Skydive |
| [Terminal distant MCP](./docs/terminal-mcp.md) | Périmètre d’accès, exemples et révocation |
| [Microphone en direct](./docs/live-microphone.md) | Entrée audio distante et autorisations |
| [Contrôle à distance Wayland](./docs/wayland.md#english) | Prérequis et configuration Wayland pour GNOME, KDE Plasma et Sway |

## Licence

Le code propre de SnowRemote est distribué sous la [Limited Redistribution License (SuInk)](./LICENSE). L’usage personnel non commercial, la modification et l’auto-hébergement sont autorisés ; la redistribution publique de versions modifiées est interdite. L’article 5 (NO CLAUDE) exclut Anthropic et ses affiliés, tandis que les utilisateurs ordinaires peuvent utiliser Claude ou Claude Code pour les usages autorisés.

[Mentions tierces](./THIRD_PARTY_NOTICES.md)
