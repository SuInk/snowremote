<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · **Español**

**Tu ordenador y tu IA, directamente en el bolsillo.**

Tu escritorio se adapta automáticamente a la pantalla del móvil, sin tener que pellizcar para ampliar. Salta entre ventanas individuales, terminales persistentes, Claude Code y Codex estés donde estés.<br />
Dictado por voz para más de 20 herramientas de IA, avisos de aprobación fijados arriba y conexión directa a servidores SSH / VNC / RDP sin instalar agentes.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Sitio web](https://snowremote.com/en/) · [Inicio rápido](#inicio-rápido) · [Versiones](https://github.com/SuInk/snowremote/releases/latest) · [Guía de compilación](./docs/build.md) · [Cambios](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Cliente de escritorio mostrando vista previa de Mac Studio, estado del sistema y terminales activos" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Revisando resultados de Claude Code y respondiendo por voz desde el móvil" /></a>
</p>

## Inicio rápido

### 1. Descarga e instalación

Instala SnowRemote tanto en el ordenador anfitrión como en el dispositivo controlador (móvil u otro ordenador). Todos los enlaces descargan directamente la última versión estable desde [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest):

| Plataforma | Descarga | Requisitos y notas |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; firmado y notarizado, arrastrar a `Applications` |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; ejecutar el instalador y permitir el firewall al iniciar |
| **Windows 7 (Compatibilidad)** | [64 bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32 bits](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Instalador de compatibilidad para Windows 7; la versión de 32 bits no incluye terminal integrado y la imagen puede tener latencia |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 o Wayland (GNOME, KDE, etc.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); APK firmado, actualización directa encima |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; el IPA requiere firma mediante sideload |

<sub>Las versiones de escritorio incluyen controlador y servicio anfitrión con actualizaciones automáticas; móviles y tabletas actúan como controladores. Las sumas SHA-256 se publican en [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **Permisos en macOS**: para controlar un Mac de forma remota, habilita **Grabación de pantalla** y **Accesibilidad** en *Ajustes del Sistema → Privacidad y seguridad* al abrirlo por primera vez.
- **Instalación en Linux y sesiones gráficas**: instala con `sudo apt install ./snowremote-linux-*.deb` o `sudo dnf install ./snowremote-linux-*.rpm`. Compatible con X11; en Wayland, inicia el anfitrión dentro de una sesión gráfica activa (portal de escritorio en GNOME / KDE Plasma, `grim` y `wtype` en Sway). Consulta la [guía de Wayland](./docs/wayland.md#english).
- **Sideload en iOS**: si no usas TestFlight, descarga el [paquete IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) e instálalo con [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/) o [Sideloadly](https://sideloadly.io/).

### 2. Encontrar y autorizar el ordenador

- **En la misma red Wi-Fi**: abre la pestaña **Ordenadores** en el móvil y toca el equipo detectado. Comprueba que el código de 6 dígitos coincide en ambas pantallas y pulsa **Permitir** en el ordenador.
- **Confianza entre dispositivos / redes externas**: inicia sesión opcionalmente con una cuenta SnowRemote (confianza mutua automática) o vincula mediante código de emparejamiento. Fuera de tu red local, usa **Tailscale** integrado (multicuenta y Headscale) o **WireGuard** en conexión directa sin relés.

> [!TIP]
> Consulta el [uso avanzado](./docs/usage.md) para Tailscale, pantalla dividida y MCP.

## Qué puedes hacer

| Escenario | Cómo funciona |
| --- | --- |
| Escritorio adaptado al móvil sin ampliar con dos dedos | Ajusta dinámicamente el escritorio remoto a la proporción de tu móvil o iPad (incluso en Macs sin monitor mediante pantalla virtual) y lo restaura al salir; tocar un campo de texto abre el teclado móvil al instante. |
| Seguir tareas largas y agentes de IA fuera de casa | Los terminales persisten con un búfer circular de 1 MiB ante cortes de red; dicta por voz a más de 20 apps de IA (Claude, Codex, Cursor…) con sesiones pendientes de aprobación fijadas arriba. |
| Ver una sola ventana o dividir pantalla entre dos equipos | Transmite únicamente la ventana que necesitas, vuelve al escritorio completo o coloca dos ordenadores juntos en pantalla dividida. |
| Gestos de trackpad en Mac y control Android a Windows | Desplazamiento con dos dedos, pellizco y deslizamiento entre páginas en trackpad de Mac; cortina negra de privacidad en Windows (`Ctrl+Shift+F11` para salir) y [móvil como micrófono en vivo](./docs/live-microphone.md). |
| Jugar en PC desde el móvil | Modo cámara de juego móvil, joysticks virtuales, botones flotantes personalizables y distribuciones predefinidas. |
| Administrar servidores sin instalar SnowRemote | Conéctate directamente por **SSH** (con monitor de recursos Linux en vivo), **VNC** y **RDP** indicando solo dirección y credenciales. |
| Probar webs `localhost` en el móvil y compartir archivos | Reenvía puertos como `localhost:3000` o `5173` por el canal cifrado al navegador del móvil; envía fotos, archivos y portapapeles en ambos sentidos con un toque (con reanudación de imágenes). |
| Dar acceso seguro a terminales remotos mediante MCP | Autoriza únicamente los ordenadores y servidores SSH elegidos en *Ajustes → MCP* para que tus herramientas locales consulten el historial y ejecuten comandos. [Guía de permisos MCP](./docs/terminal-mcp.md) |

## Conectividad y acceso desatendido

**Conexión fuera de casa**: prioriza rutas LAN directas cuando están disponibles y utiliza **Tailscale** o **WireGuard** integrados para conexiones directas entre redes. Puerto manual predeterminado: TCP `24946`; descubrimiento LAN mediante mDNS (`_snowremote._tcp`) y UDP `24947` (compatible con `7891`).

**Cortes de red y pantalla bloqueada**: el cliente de escritorio reintenta automáticamente y la app móvil reconecta al volver a primer plano. Mientras el servicio anfitrión y los terminales sigan activos volverás a la misma sesión, y podrás desbloquear equipos bloqueados introduciendo la contraseña del sistema directamente en la vista remota.

**Reinicios**: las actualizaciones conservan el inicio automático tras el inicio de sesión del usuario (escritorio, tarea de Windows o servicio systemd en Linux). Mantén una vía de acceso alternativa antes de actualizar equipos desatendidos.

**Seguridad**: autenticación mediante claves por dispositivo y cifrado de extremo a extremo (**X25519 + ML-KEM-768 / mTLS 1.3**). Si pierdes un dispositivo, elimínalo de inmediato en **Conexiones de dispositivos**.

**¿Actualizas desde AnyRemote?** Conserva los datos actuales e instala directamente encima sin cerrar sesión ni borrar la configuración antes. La confianza entre dispositivos y los ajustes se migran automáticamente; tras comprobar que la conexión funciona, recuerda desinstalar la antigua app AnyRemote.

## Desarrollo

La aplicación de escritorio está construida con Go y [MyGo](https://github.com/egoist/mygo); iOS ([SwiftUI](./ios/)) y Android ([Compose](./android/)) comparten el [núcleo móvil en Go](./mobilecore/). Compila e inicia la app de escritorio desde la raíz del repositorio:

```sh
go mod download
make build
./bin/snowremote
```

[Guía de compilación](./docs/build.md) · [Contribuir](./CONTRIBUTING.en.md) · [Soporte](https://snowremote.com/support#en)

## Documentación

| Documento | Contenido |
| --- | --- |
| [Guía de compilación](./docs/build.md) | Compilación para macOS, Windows, Linux, iOS y Android |
| [Uso avanzado](./docs/usage.md) | Tailscale, pantalla dividida, MCP y Skydive |
| [Terminal remoto MCP](./docs/terminal-mcp.md) | Selección de equipos/SSH, ejemplos y revocación |
| [Micrófono en vivo](./docs/live-microphone.md) | Entrada de audio entre dispositivos y permisos |
| [Control remoto en Wayland](./docs/wayland.md#english) | Requisitos y configuración de Wayland en GNOME, KDE Plasma y Sway |

## Licencia

El código propio de SnowRemote se distribuye bajo la [Limited Redistribution License (SuInk)](./LICENSE). Se permite el uso personal no comercial, la modificación y el autodespliegue; queda prohibida la redistribución pública de versiones modificadas. La cláusula 5 (NO CLAUDE) excluye a Anthropic y sus filiales, mientras que los usuarios habituales pueden seguir utilizando Claude o Claude Code para los fines permitidos.

[Avisos de terceros](./THIRD_PARTY_NOTICES.md)
