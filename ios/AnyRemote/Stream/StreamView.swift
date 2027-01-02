import UniformTypeIdentifiers
import AVFoundation
import Combine
import SwiftUI

/// A computer window, full screen, to watch and operate.
struct StreamView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage(StreamPip.autoKey) private var backgroundPip = false
    @StateObject private var session: StreamSession
    @State private var typing = false
    @State private var typingBump = 0
    @State private var voiceCardOpen = false
    @State private var skydive = false
    /// 说话: the phone's microphone as the computer's, until it is stopped.
    @StateObject private var mic = LiveMicrophone()
    @State private var askMic = false
    @StateObject private var voice = VoiceInput()
    /// A second window shown below the first (split screen), and whether it's the one being
    /// operated (keys, typing, files go to the active pane).
    @State private var split: StreamSession?
    @State private var splitComputer: AppModel?
    @State private var splitActive = false
    @State private var homeScreenHelp = false
    @State private var voiceToggleTick = 0
    @State private var titleBrieflyShown = true
    /// What the bottom row shows in place of its buttons (应用, 显示, 鼠标, 快捷键), or none.
    @State private var panel: StreamPanel?

    /// This window's app on its own: a link that opens straight into it.
    private var appLink: RemoteAppLink {
        let h = model.connection.host
        return RemoteAppLink(hostID: h.hostID, hostName: h.hostname, appID: session.target.app.id, appName: session.target.app.name)
    }

    private var waitingForPicture: Bool {
        scenePhase == .active && model.connection.answers && session.needsPicture &&
            !session.inPip && !model.lockOpening && model.snapshot?.host.screenLocked != true &&
            model.snapshot?.host.screenRecordingGranted != false &&
            !lockCovers && model.streamFailure == nil && !windowGone(session)
    }

    private var active: StreamSession { splitActive ? (split ?? session) : session }

    @AppStorage(GestureHint.key) private var hintSeen = false
    /// The first desktop ever seen, once there is a picture to use.
    private var hints: Bool {
        !hintSeen && !session.inPip && session.target.isDesktop && session.pointer && session.hasPicture && split == nil
            && !lockCovers && busyText(session) == nil
    }

    /// Where speech goes: pure AI chat apps auto-submit; AI IDEs and desktop let the user choose
    /// one-tap insert vs send (and toggle default auto-submit in options).
    private var voiceTarget: VoiceInput.Target {
        _ = voiceToggleTick
        let t = active.target
        if t.isDesktop {
            let submit = VoiceInput.autoSubmit(forAppID: VoiceInput.desktopAppID, default: false)
            return .window(t.window.windowID, submit: submit, toggleAppID: VoiceInput.desktopAppID)
        }
        let app = model.snapshot?.apps.first(where: { $0.id == t.app.id }) ?? t.app
        let submit = VoiceInput.autoSubmit(for: app)
        let toggleApp = app.effectiveWindowVoice == "type" ? app.id : nil
        return .window(t.window.windowID, submit: submit, toggleAppID: toggleApp)
    }

    init(target: StreamTarget, model: AppModel) {
        _session = StateObject(wrappedValue: StreamSession(target: target, model: model))
    }

    var body: some View {
        VStack(spacing: 0) {
            if let host = model.snapshot?.host, PermissionBanner.needed(host) {
                PermissionBanner(host: host, compact: true)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
            }
            StreamWorkspace(allowSidebar: !skydive && !session.inPip && split == nil && !mic.active) {
                VStack(spacing: 0) {
                    pane(session, isActive: !splitActive)
                    if let split {
                        if let peer = splitComputer {
                            ComputerPane(peer: peer, session: split, active: $splitActive, typing: $typing, close: closeSplit)
                                .id(ObjectIdentifier(split))
                        } else {
                            pane(split, isActive: splitActive)
                        }
                    }
                }
                .overlay(alignment: .bottom) {
                    if !skydive, voiceCardOpen || voice.phase != .idle {
                        VoiceOverlayCard(voice: voice, target: voiceTarget) {
                            voice.cancel()
                            voiceCardOpen = false
                        }
                        .padding(.horizontal, 12)
                        .padding(.bottom, 10)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                }
                .animation(.spring(response: 0.3, dampingFraction: 0.85), value: voiceCardOpen || voice.phase != .idle)
                .onChange(of: voice.phase) { old, new in
                    if case .working = old, new == .idle {
                        voiceCardOpen = false
                    }
                }
            } controls: {
                VStack(spacing: 0) {
                    if mic.active { LiveMicStatus(mic: mic) }
                    // Keep the controls on the trailing edge when the landscape layout allows it.
                    Group {
                        if skydive {
                            SkydiveBar(mic: mic, askMic: $askMic) { skydive = false }
                        } else {
                            StreamControls(session: session, active: active, voice: voice, voiceCardOpen: $voiceCardOpen, mic: mic, askMic: $askMic, skydive: $skydive, typing: $typing, typingBump: $typingBump, panel: $panel,
                                           status: connectionText, appLink: appLink, homeScreenHelp: $homeScreenHelp,
                                           below: split?.target.window.windowID, otherHost: splitComputer?.connection.host.hostID,
                                           openComputer: openComputer, floating: false) { t in
                                if let t { openSplit(t) } else { closeSplit() }
                            } back: {
                                backButton
                            }
                        }
                    }
                    .background { DirectTyping(session: active, active: $typing, bump: typingBump).frame(width: 1, height: 1).opacity(0.01) }
                }
            }
        }
        .overlay(alignment: .top) {
            if let up = model.upload { UploadCapsule(upload: up).padding(.top, 52) }
            else if let n = model.gotNotice { ClipCapsule(text: n + "，在「会话」里", symbol: "tray.and.arrow.down").padding(.top, 52) }
            else if let n = model.clipNotice { ClipCapsule(text: n).padding(.top, 52) }
        }
        .animation(.spring(response: 0.35), value: model.upload != nil)
        .animation(.spring(response: 0.35), value: model.clipNotice)
        .animation(.spring(response: 0.35), value: model.gotNotice)
        .overlay {
            if hints { GestureHintCard(arrow: false) { hintSeen = true }.ignoresSafeArea().transition(.opacity) }
        }
        .animation(.easeOut(duration: 0.2), value: hints)
        .background(Color.black)
        .preferredColorScheme(.dark) // the phone's own status bar above the picture, light on black
        .sheet(isPresented: $model.unlockSheet) { UnlockSheet() }
        .sheet(isPresented: $homeScreenHelp) {
            HomeScreenHelp(link: appLink, icon: model.icons[session.target.app.id])
                .presentationDetents([.medium, .large])
        }
        .preferredColorScheme(.dark)
        .modelPrompts(when: true)
        .connectFeedback($feedback)
        .onAppear {
            SystemOrientation.apply(session.orientationPref)
            session.pip?.setEnabled(backgroundPip)
            session.start()
        }
        .onChange(of: backgroundPip) { _, enabled in session.pip?.setEnabled(enabled) }
        .task(id: waitingForPicture) {
            guard waitingForPicture else { return }
            await recoverPicture()
        }
        .onChange(of: session.needsPicture) { _, pending in
            if !pending { model.streamFailure = nil }
        }
        .onReceive(NotificationCenter.default.publisher(for: NetworkWatch.routeChanged)) { _ in
            guard scenePhase == .active, session.running, !session.inPip else { return }
            if model.streamFailure == Self.pictureTimeout { model.streamFailure = nil }
            session.expectPicture()
        }
        .task(id: "\(session.target.id)-\(split?.target.id ?? 0)-\(session.titlePref.rawValue)") {
            guard session.titlePref == .auto else { return }
            titleBrieflyShown = true
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.25)) {
                titleBrieflyShown = false
            }
        }
        .modifier(LiveMicPrompts(mic: mic, ask: $askMic))
        .onDisappear {
            SystemOrientation.apply(nil)
            mic.stop()
            voice.cancel()
            closeSplit()
            session.stop()
            session.pip?.setEnabled(false)
        }
        .onChange(of: typing) { _, up in
            active.keyboardUp = up
            if !up, panel != .keys { active.command = false }
        }
        .onChange(of: splitActive) { _, _ in
            session.command = false
            split?.command = false
            if splitComputer != nil {
                voice.cancel()
                voiceCardOpen = false
                mic.stop()
                skydive = false
            }
        }
        .onChange(of: panel) { _, now in if now != .keys, !typing { active.command = false } } // ⌘ isn't seen any more
        .onChange(of: model.textBoxClicked.count) { _, _ in
            // Tapped into a text box on the computer: bring up the keyboard to type into it,
            // unless dictating (tapping a text box while dictating just moves the computer's cursor).
            guard !(splitComputer != nil && splitActive), !skydive, !voiceCardOpen, voice.phase == .idle else { return }
            let w = model.textBoxClicked.window
            if w == session.target.window.windowID {
                splitActive = false
                typing = true
                typingBump &+= 1
                session.textFocusTick &+= 1
            } else if splitComputer == nil, w == split?.target.window.windowID {
                splitActive = true
                typing = true
                typingBump &+= 1
                split?.textFocusTick &+= 1
            }
        }
        .onChange(of: model.connection.phase) { old, new in
            if new != .connected { mic.stop() }
            if new == .connected, old != .connected { resumeAll() }
        }
        .onChange(of: model.snapshot?.host.screenLocked ?? false) { wasLocked, locked in
            if wasLocked, !locked { resumeAll() } // unlocked: the picture starts again
        }
        .onChange(of: blockedBy) { _, _ in blockedClosed = "" } // it is said again the next time
        .onChange(of: scenePhase) { _, phase in
            // Leaving the app gives the computer its window back; coming back takes it again.
            switch phase {
            case .background:
                voice.cancelRecording()
                split?.stop(away: true)
                if session.running, session.pip?.goesOn() == true { return } // in 画中画
                session.stop(away: true)
            case .active:
                if model.streamFailure == Self.pictureTimeout { model.streamFailure = nil }
                session.cameBack()
                if !session.running { session.start() }
                if split?.running == false { split?.start() } // after the first: it runs alongside
            default: break
            }
        }
    }

    private static var pictureTimeout: String {
        say("已连接，但还没收到画面。", "Connected, but no picture has arrived.")
    }

    @MainActor private func recoverPicture() async {
        await PictureRecovery.run(pending: { waitingForPicture && session.running }) { action in
            switch action {
            case .keyframe:
                model.refreshState()
                model.core?.requestWindowKeyframe(Int64(session.target.window.windowID))
            case .restart:
                resumeAll()
            case .manual:
                model.streamFailure = Self.pictureTimeout
            }
        }
    }

    /// The first window resumes, then the second alongside it (the first one's start replaces all).
    private func resumeAll() {
        model.streamFailure = nil
        if session.pip?.away == true { return } // the session sees to it
        session.resume()
        if splitComputer == nil { split?.resume() }
    }

    /// One window of the page: its picture, and in split screen a border on the active one and a
    /// button to close the second.
    @ViewBuilder
    private func pane(_ s: StreamSession, isActive: Bool) -> some View {
        let busy = busyText(s)
        let gone = windowGone(s)
        ZStack(alignment: .topTrailing) {
            RemoteScreen(session: s, pointerPicture: model.pointerPicture)
            if isActive, s.controlMode == .joystick, s.hasPicture, !s.inPip, !lockCovers, busy == nil, !gone {
                sessionJoystick(s, visible: model.pointerVisible)
            }
            if s === session, s.hasPicture, !lockCovers {
                NetworkStatusOverlay(session: s, pinned: networkPinned)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            if lockCovers {
                if !s.hasPicture, s.target.isDesktop { backdrop }
            } else if !gone, s === session, s.needsPicture, model.connection.answers, let failure = model.streamFailure {
                VStack(spacing: 14) {
                    Text(failure).font(.subheadline)
                    if let help = model.snapshot?.host.desktopPermissionHelp { Text(help).font(.footnote) }
                    Button(say("重试画面", "Retry picture")) {
                        model.streamFailure = nil
                        model.refreshState()
                        resumeAll()
                    }.buttonStyle(.borderedProminent)
                }
                .multilineTextAlignment(.center)
                .foregroundStyle(.white)
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color.black.opacity(0.75))
                .contentShape(Rectangle())
                .onTapGesture {}
            } else if busy == nil, !gone, !s.hasPicture, let host = model.snapshot?.host, host.screenLocked || model.lockOpening || !host.screenRecordingGranted {
                noPicture(host)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background { if s.target.isDesktop { backdrop } }
            } else if s.inPip, busy == nil, !gone {
                pipPlaceholder(s)
            }
            ZStack {
                if lockCovers {
                    ZStack {
                        Rectangle().fill(.ultraThinMaterial).environment(\.colorScheme, .dark)
                        Color.black.opacity(0.4)
                        LockPage(asks: isActive) { s.keyboardUp = $0 } // no new size for the computer's screen
                    }
                    .contentShape(Rectangle())
                    .onTapGesture { typing = false } // not the picture's
                    .transition(.opacity)
                }
            }
            .animation(LockMotion.fading, value: lockCovers)
            ZStack {
                if let busy {
                    // Over an old picture, or none: takes the touches meant for it, which would do nothing.
                    ZStack {
                        if !s.hasPicture, let was = s.before {
                            Before(picture: was)
                        } else if !s.hasPicture, s.target.isDesktop {
                            backdrop
                        }
                        // Switching usually takes a moment only: no spinner flashes over it.
                        Waiting(at: s.before != nil && !s.hasPicture ? 0.8 : 0) {
                            Color.black.opacity(0.35)
                            VStack(spacing: 12) {
                                HStack(spacing: 10) {
                                    if !model.gaveUp { ProgressView().tint(.white).accessibilityHidden(true) }
                                    Text(busy).font(.subheadline.weight(.medium)).foregroundStyle(.white)
                                        .multilineTextAlignment(.center)
                                }
                                .padding(.horizontal, 18).padding(.vertical, 12)
                                .background(.ultraThinMaterial, in: Capsule())
                                .accessibilityElement(children: .combine)
                                if model.gaveUp {
                                    Button("重新连接") { model.reconnectPicked() }
                                        .buttonStyle(.borderedProminent).buttonBorderShape(.capsule)
                                }
                                if (model.stuck && model.connection.phase != .connected) || model.gaveUp {
                                    FeedbackLink(color: .white) { feedback = true }
                                        .padding(.horizontal, 14)
                                        .background(.black.opacity(0.45), in: Capsule())
                                }
                            }
                            .padding(.horizontal, 16)
                        }
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {}
                    .transition(.opacity)
                }
            }
            .animation(s.inPip ? nil : LockMotion.fading, value: busy)
            ZStack {
                if gone {
                    ZStack {
                        Color.black.opacity(0.7)
                        VStack(spacing: 14) {
                            Text("窗口已关闭").font(.headline).foregroundStyle(.white)
                            Button("返回") { if s === split { closeSplit() } else { dismiss() } }
                                .buttonStyle(.borderedProminent).buttonBorderShape(.capsule)
                        }
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {}
                    .transition(.opacity)
                }
            }
            .animation(LockMotion.fading, value: gone)
            ZStack {
                if isActive, s.hasPicture, !lockCovers, !gone, busy == nil, !blockedBy.isEmpty, blockedBy != blockedClosed {
                    InputBlockedNotice(window: blockedBy) { blockedClosed = blockedBy }
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                        .transition(.opacity)
                }
            }
            .animation(LockMotion.fading, value: blockedBy == blockedClosed)
            let showTitle = !s.inPip && !lockCovers && busy == nil && !gone && (
                session.titlePref == .pinned || (session.titlePref == .auto && titleBrieflyShown)
            )
            if split == nil, showTitle {
                let title = s.target.window.title.isEmpty ? s.target.app.name : s.target.window.title
                if !title.isEmpty {
                    Text(title)
                        .font(.caption.weight(.medium))
                        .foregroundStyle(.white.opacity(0.88))
                        .lineLimit(1)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 3)
                        .background(Color.black.opacity(0.55), in: Capsule())
                        .padding(.top, 6)
                        .padding(.horizontal, 96)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                        .allowsHitTesting(false)
                        .transition(.opacity)
                }
            }
            if split != nil {
                RoundedRectangle(cornerRadius: 4)
                    .stroke(isActive ? Color.accentColor : Color.clear, lineWidth: 2)
                    .allowsHitTesting(false)
                if s === split {
                    Button {
                        closeSplit()
                    } label: {
                        Image(systemName: "xmark").font(.system(size: 12, weight: .bold)).frame(width: 26, height: 26)
                    }
                    .glassButtonStyle()
                    .buttonBorderShape(.circle)
                    .padding(6)
                    .accessibilityLabel("关闭下半屏")
                } else if showTitle {
                    Text(splitComputer == nil ? s.target.app.name : model.connection.host.hostname)
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 8).padding(.vertical, 3)
                        .background(.ultraThinMaterial, in: Capsule())
                        .padding(6)
                        .allowsHitTesting(false)
                }
            }
        }
        .simultaneousGesture(TapGesture().onEnded {
            // Touching a pane makes it the one keys and typing go to.
            if split != nil { splitActive = (s === split) }
        })
    }

    private func openComputer(_ computer: StateSnapshot) {
        guard let peer = AppModel(splitFrom: model, computer: computer) else {
            model.alert = "这台电脑已断开，请重新连接"
            return
        }
        guard let display = peer.preferredDisplay(computer.displays) else {
            peer.core?.closeSplit()
            return
        }
        closeSplit()
        let next = StreamSession(target: .desktop(display), model: peer, alongside: true)
        splitComputer = peer
        split = next
        splitActive = true
        next.start()
    }

    /// Split screen: another window of the computer below this one, both live.
    private func openSplit(_ target: StreamTarget) {
        closeSplit()
        let s = StreamSession(target: target, model: model, alongside: true)
        split = s
        splitActive = true
        s.start()
        model.markSeen(window: target.window.windowID)
    }

    private func closeSplit() {
        panel = nil
        split?.stop()
        splitComputer?.core?.closeSplit()
        splitComputer = nil
        split = nil
        splitActive = false
    }

    @AppStorage(NetworkStatus.pinnedKey) private var networkPinned = false
    @State private var feedback = false
    @State private var blockedClosed = "" // whose notice was closed

    private var backButton: some View {
        Button {
            dismiss()
        } label: {
            BarIcon(symbol: "chevron.left")
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel(session.mode == .reflow ? (session.target.isDesktop ? "返回并还原屏幕" : "返回并还原窗口") : "返回")
    }

    private var connectionText: String {
        if model.connection.answers {
            var parts = [model.route(short: true)]
            if let st = model.streamStats, st.fps > 0 {
                // The picture: how long a frame takes to arrive (and decode here), how many come,
                // and how big each is — enough to tell what makes it lag.
                if let ms = st.responseMs {
                    parts.append("操作约 \(Int((ms + session.decodeMs).rounded())) ms")
                } else if let ms = st.frameMs {
                    parts.append("画面 \(Int((ms + session.decodeMs).rounded())) ms")
                }
                let shownFPS = session.decodedFPS > 0 ? session.decodedFPS : (st.recvFPS ?? st.fps)
                parts.append("\(Int(shownFPS.rounded())) fps")
                parts.append(st.kbPerFrame < 10 ? String(format: "%.1f KB", st.kbPerFrame) : "\(Int(st.kbPerFrame)) KB")
            } else if let ms = model.streamStats?.networkMs(control: model.rttMs) {
                parts.append("\(ms) ms")
            }
            return parts.joined(separator: " · ")
        }
        return model.gaveUp ? "连接已断开" : model.connectionProgressText
    }

    /// The computer's own picture, out of focus, until its desktop comes.
    @ViewBuilder
    private var backdrop: some View {
        if let img = model.cardPicture(model.connection.host.hostID) {
            Color.clear
                .overlay { Image(uiImage: img).resizable().scaledToFill().blur(radius: 24, opaque: true).opacity(0.45) }
                .clipped()
                .allowsHitTesting(false)
        }
    }

    private func pipPlaceholder(_ s: StreamSession) -> some View {
        ZStack {
            Color.black
            if s.target.isDesktop {
                backdrop
                Color.black.opacity(0.55).allowsHitTesting(false)
            }
            VStack(spacing: 10) {
                Image(systemName: "pip")
                    .font(.system(size: 32, weight: .light))
                    .foregroundStyle(.white.opacity(0.42))
                Text("正在画中画中显示")
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.white.opacity(0.72))
                if scenePhase == .active, s.pip?.away != true {
                    Text("轻点画面返回")
                        .font(.caption)
                        .foregroundStyle(.white.opacity(0.42))
                }
            }
            .padding(.bottom, 40)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .contentShape(Rectangle())
        .onTapGesture { s.pip?.toggle() }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("正在画中画中显示")
        .accessibilityHint("轻点退出画中画并回到画面")
        .accessibilityAddTraits(.isButton)
    }

    /// The computer is locked: the lock goes over the picture, and stays while it starts again.
    private var lockCovers: Bool {
        guard model.connection.phase == .connected, let host = model.snapshot?.host else { return false }
        return host.sessionDisconnected || (host.os == "windows" && host.screenLocked) || host.canUnlock && (host.screenLocked || model.lockOpening)
    }

    /// The window that keeps the computer from taking the mouse and keys.
    private var blockedBy: String { model.snapshot?.host.inputBlockedBy ?? "" }

    /// The window was closed on the computer.
    private func windowGone(_ s: StreamSession) -> Bool {
        !lockCovers && model.connection.answers && model.goneWindows.contains(s.target.window.windowID)
    }

    /// What the picture waits for: the computer to answer, the first picture, or its windows going into place.
    private func busyText(_ s: StreamSession) -> String? {
        if lockCovers { return nil }
        if !model.connection.answers { return connectionText }
        if windowGone(s) { return nil }
        if !s.hasPicture {
            if s === session && model.streamFailure != nil { return nil }
            if let host = model.snapshot?.host, host.screenLocked || model.lockOpening || !host.screenRecordingGranted { return nil }
            return "正在接收画面…"
        }
        return s.arranging ? "正在调整窗口…" : nil
    }

    /// Why no picture comes from the computer.
    @ViewBuilder
    private func noPicture(_ host: HostInfo) -> some View {
        VStack(spacing: 12) {
            if host.screenLocked || model.lockOpening {
                LockPage(asks: false)
            } else {
                Image(systemName: "exclamationmark.shield.fill").font(.largeTitle).foregroundStyle(.orange)
                Text("电脑没有开启屏幕录制权限")
                Text("在电脑的「系统设置 › 隐私与安全性 › 屏幕录制」里打开 SnowRemote")
                    .font(.footnote).foregroundStyle(Color.secondary).multilineTextAlignment(.center)
            }
        }
        .foregroundStyle(Color.white)
        .padding(32)
    }
}

/// The phone's own keyboard, typing straight into the computer's window: no text box of its own.
/// Letters go as they're typed; Chinese and other input methods go once a word is chosen; delete,
/// return and the caret moved by sliding on the space bar are the computer's.
@MainActor protocol TypingTarget: AnyObject {
    var commandChanges: Published<Bool>.Publisher { get }
    func key(_ name: String, modifiers: [String])
    func type(_ text: String, submit: Bool)
    func handleHardwareKey(usage: UIKeyboardHIDUsage, isDown: Bool, typing: Bool, hasComposingText: Bool) -> Bool
    func releasePhysicalModifiers()
}

extension StreamSession: TypingTarget {
    var commandChanges: Published<Bool>.Publisher { $command }
}

struct DirectTyping: UIViewRepresentable {
    let session: any TypingTarget
    @Binding var active: Bool
    var bump: Int = 0

    func makeUIView(context: Context) -> KeyCatcher {
        let v = KeyCatcher()
        v.useCaretSentinel = true
        v.allowsFocus = active
        v.onResign = {
            if context.coordinator.active.wrappedValue {
                context.coordinator.active.wrappedValue = false
            }
        }
        return v
    }

    func updateUIView(_ v: KeyCatcher, context: Context) {
        context.coordinator.active = $active
        context.coordinator.follow(session, v)
        let bumped = bump != context.coordinator.lastBump
        context.coordinator.lastBump = bump
        v.setTyping(active, forceAcquire: bumped)
    }

    func makeCoordinator() -> Coordinator { Coordinator(active: $active) }

    @MainActor final class Coordinator {
        var active: Binding<Bool>
        var lastBump = 0
        private weak var session: (any TypingTarget)?
        private var command: AnyCancellable?
        init(active: Binding<Bool>) { self.active = active }

        func follow(_ s: any TypingTarget, _ v: KeyCatcher) {
            guard s !== session else { return }
            session = s
            v.onText = { [weak s] t in s?.type(t, submit: false) }
            v.onKey = { [weak s] k in s?.key(k, modifiers: []) }
            v.onHardwareKey = { [weak s] usage, down, composing in
                s?.handleHardwareKey(usage: usage, isDown: down, typing: true, hasComposingText: composing) ?? false
            }
            v.onReleaseHardwareKeys = { [weak s] in s?.releasePhysicalModifiers() }
            command = s.commandChanges.removeDuplicates().sink { [weak v] on in v?.letters(on) }
        }
    }
}

/// A text field nobody sees: it hands each finished piece of text on and stays empty.
final class KeyCatcher: UITextField, UITextFieldDelegate {
    var onText: ((String) -> Void)?
    var onKey: ((String) -> Void)?
    var onHardwareKey: ((UIKeyboardHIDUsage, Bool, Bool) -> Bool)?
    var onReleaseHardwareKeys: (() -> Void)?
    var onResign: (() -> Void)?
    /// Only allow becoming first responder while DirectTyping wants the keyboard up.
    /// Prevents UIKit from auto-restoring a ghost keyboard when a modal picker (photos/files) dismisses.
    var allowsFocus = true
    /// Tracks whether this field actually became first responder during the current typing session,
    /// so a stale keyboardDidHide from a dismissing system picker cannot cancel a pending refocus.
    private var hasAcquiredFocus = false
    private var focusRetryWork: DispatchWorkItem?
    /// Keeps an invisible zero-width-space buffer centered around the caret so third-party iOS
    /// keyboards (e.g. WeType / Sogou / Baidu / Gboard) that use `adjustTextPosition(byCharacterOffset:)`
    /// can slide the remote computer's cursor left and right.
    var useCaretSentinel = false
    private static let sentinelChar: Character = "\u{200B}"
    private static let sentinelHalf = 8
    private static let sentinel = String(repeating: "\u{200B}", count: 16)
    private var updatingSentinel = false

    override var canBecomeFirstResponder: Bool { allowsFocus && super.canBecomeFirstResponder }

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? { nil }

    override var selectedTextRange: UITextRange? {
        didSet {
            guard useCaretSentinel, !updatingSentinel, slide == nil, markedTextRange == nil,
                  text == Self.sentinel, let r = selectedTextRange, r.isEmpty else { return }
            let pos = offset(from: beginningOfDocument, to: r.start)
            let delta = pos - Self.sentinelHalf
            guard delta != 0 else { return }
            resetSentinel()
            let key = delta < 0 ? "left" : "right"
            for _ in 0..<abs(delta) {
                onKey?(key)
            }
        }
    }

    private func resetSentinel() {
        guard useCaretSentinel else {
            text = ""
            return
        }
        updatingSentinel = true
        text = Self.sentinel
        if let pos = position(from: beginningOfDocument, offset: Self.sentinelHalf) {
            selectedTextRange = textRange(from: pos, to: pos)
        }
        updatingSentinel = false
    }

    override init(frame: CGRect) {
        super.init(frame: frame)
        delegate = self
        autocorrectionType = .no
        autocapitalizationType = .none
        spellCheckingType = .no
        smartQuotesType = .no
        smartDashesType = .no
        smartInsertDeleteType = .no
        keyboardAppearance = .dark
        returnKeyType = .default
        tintColor = .clear
        textColor = .clear
        addTarget(self, action: #selector(changed), for: .editingChanged)
        NotificationCenter.default.addObserver(self, selector: #selector(keyboardDidHide), name: UIResponder.keyboardDidHideNotification, object: nil)
    }

    deinit {
        focusRetryWork?.cancel()
        NotificationCenter.default.removeObserver(self)
    }

    @objc private func keyboardDidHide() {
        // Keep SwiftUI's `typing` state synced if the system/third-party keyboard hid itself
        // after this field had actually acquired focus.
        if allowsFocus, hasAcquiredFocus, !isFirstResponder {
            allowsFocus = false
            hasAcquiredFocus = false
            focusRetryWork?.cancel()
            focusRetryWork = nil
            onResign?()
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    /// While ⌘ is held the keyboard is one of letters: pinyin's would keep the letter to choose a word.
    func letters(_ on: Bool) {
        let type: UIKeyboardType = on ? .asciiCapable : .default
        guard keyboardType != type else { return }
        if on, markedTextRange != nil {
            unmarkText()
            resetSentinel()
        }
        keyboardType = type
        if isFirstResponder { reloadInputViews() }
    }

    @objc private func changed() {
        guard !updatingSentinel else { return }
        // An input method still choosing (pinyin, say) has marked text: wait for the choice.
        guard markedTextRange == nil else { return }
        let raw = text ?? ""
        if useCaretSentinel {
            let typed = String(raw.filter { $0 != Self.sentinelChar })
            if !typed.isEmpty {
                resetSentinel()
                onText?(typed)
            } else if raw.count < Self.sentinel.count {
                let deleted = max(1, Self.sentinel.count - raw.count)
                resetSentinel()
                for _ in 0..<deleted { onKey?("backspace") }
            }
            return
        }
        guard !raw.isEmpty else { return }
        text = ""
        onText?(raw)
    }

    override func deleteBackward() {
        if markedTextRange != nil {
            super.deleteBackward()
            return
        }
        if useCaretSentinel {
            let raw = text ?? ""
            if raw.contains(where: { $0 != Self.sentinelChar }) {
                super.deleteBackward()
            } else {
                resetSentinel()
                onKey?("backspace")
            }
            return
        }
        if !(text ?? "").isEmpty {
            super.deleteBackward()
        } else {
            onKey?("backspace")
        }
    }

    // The space bar held and slid moves the caret. The field is empty, so there is nothing to move
    // it over here: it's the computer's that moves. In a word still being chosen, it's the word's.
    private var slide: CaretSlide?

    override func beginFloatingCursor(at point: CGPoint) {
        if markedTextRange != nil { super.beginFloatingCursor(at: point) } else { slide = CaretSlide(at: point) }
    }

    override func updateFloatingCursor(at point: CGPoint) {
        if let keys = slide?.move(to: point) {
            keys.forEach { onKey?($0) }
        } else if markedTextRange != nil {
            super.updateFloatingCursor(at: point)
        }
    }

    override func endFloatingCursor() {
        if slide == nil { super.endFloatingCursor() }
        slide = nil
        if useCaretSentinel, markedTextRange == nil { resetSentinel() }
    }

    func textFieldDidBeginEditing(_ textField: UITextField) {
        hasAcquiredFocus = true
        focusRetryWork?.cancel()
        focusRetryWork = nil
        if useCaretSentinel, markedTextRange == nil {
            resetSentinel()
        }
    }

    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        if markedTextRange == nil { onKey?("enter") }
        return false
    }

    /// SwiftUI can update this field while a photo is uploading, even mid-composition.
    /// Acquire a missing responder without restarting a live input session; when explicitly bumped
    /// by a fresh text-box tap or picker dismissal, retry briefly if UIKit is still finishing a modal dismiss.
    func setTyping(_ active: Bool, forceAcquire: Bool = false) {
        allowsFocus = active
        if !active {
            focusRetryWork?.cancel()
            focusRetryWork = nil
            hasAcquiredFocus = false
            onReleaseHardwareKeys?()
            if isFirstResponder { resignFirstResponder() }
        } else if !isFirstResponder {
            scheduleAcquireFocus(remaining: 8)
        } else if forceAcquire {
            DispatchQueue.main.async { [weak self] in
                guard let self, allowsFocus else { return }
                reloadInputViews()
            }
        }
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        let composing = markedTextRange != nil
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, true, composing) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesBegan(unhandled, with: event) }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        let composing = markedTextRange != nil
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, false, composing) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesEnded(unhandled, with: event) }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        let composing = markedTextRange != nil
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, false, composing) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesCancelled(unhandled, with: event) }
    }

    private func scheduleAcquireFocus(remaining: Int) {
        focusRetryWork?.cancel()
        let work = DispatchWorkItem { [weak self] in
            guard let self, allowsFocus, !isFirstResponder else { return }
            if becomeFirstResponder() {
                hasAcquiredFocus = true
                focusRetryWork = nil
            } else if remaining > 0 {
                scheduleAcquireFocusAfterDelay(remaining: remaining - 1)
            }
        }
        focusRetryWork = work
        DispatchQueue.main.async(execute: work)
    }

    private func scheduleAcquireFocusAfterDelay(remaining: Int) {
        focusRetryWork?.cancel()
        let work = DispatchWorkItem { [weak self] in
            guard let self, allowsFocus, !isFirstResponder else { return }
            if becomeFirstResponder() {
                hasAcquiredFocus = true
                focusRetryWork = nil
            } else if remaining > 0 {
                scheduleAcquireFocusAfterDelay(remaining: remaining - 1)
            }
        }
        focusRetryWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.12, execute: work)
    }

    func textFieldDidEndEditing(_ textField: UITextField) {
        hasAcquiredFocus = false
        if allowsFocus { onResign?() }
    }
}

/// A UIKit UIButton that builds its UIMenu on demand right when tapped and never replaces
/// `button.menu` during SwiftUI updates. This prevents iOS from reloading an open UIMenu
/// (which causes flickering and resets scroll position) while the stream view re-renders.
struct NativeMenuButton: UIViewRepresentable {
    let makeMenu: () -> UIMenu
    var accessibilityLabel: String? = nil

    func makeUIView(context: Context) -> LazyMenuUIButton {
        let b = LazyMenuUIButton(type: .custom)
        b.backgroundColor = .clear
        b.showsMenuAsPrimaryAction = true
        b.menu = UIMenu(children: [])
        b.menuBuilder = makeMenu
        b.accessibilityLabel = accessibilityLabel
        return b
    }

    func updateUIView(_ b: LazyMenuUIButton, context: Context) {
        b.menuBuilder = makeMenu
        if b.accessibilityLabel != accessibilityLabel {
            b.accessibilityLabel = accessibilityLabel
        }
    }
}

final class LazyMenuUIButton: UIButton {
    var menuBuilder: (() -> UIMenu)?

    override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                         configurationForMenuAtLocation location: CGPoint) -> UIContextMenuConfiguration? {
        UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            self?.menuBuilder?() ?? UIMenu(children: [])
        }
    }
}

/// How to give one app of the computer its own icon on the phone's home screen: a Shortcuts
/// action that opens it, added to the home screen. Long-pressing SnowRemote's icon lists recent
/// apps too.
struct HomeScreenHelp: View {
    let link: RemoteAppLink
    let icon: UIImage?
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    HStack(spacing: 14) {
                        Group {
                            if let icon { Image(uiImage: icon).resizable() } else { Image(systemName: "macwindow").font(.title) }
                        }
                        .frame(width: 52, height: 52)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(link.appName).font(.headline)
                            Text(link.hostName.isEmpty ? "电脑" : link.hostName).font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 4)
                }
                Section("变成主屏幕上的一个图标") {
                    step(1, "打开「快捷指令」，点右上角 +")
                    step(2, "搜索 SnowRemote，选「打开电脑上的应用」，应用选 \(link.appName)")
                    step(3, "点底部的分享按钮 →「添加到主屏幕」，可以改名字和图标")
                    Button {
                        openURL(URL(string: "shortcuts://create-shortcut")!)
                    } label: {
                        Label("打开快捷指令", systemImage: "square.2.layers.3d")
                    }
                }
                Section {
                    ShareLink(item: link.url) { Label("分享直达链接", systemImage: "link") }
                }
            }
            .navigationTitle("放到主屏幕")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
    }

    private func step(_ n: Int, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(n)").font(.subheadline.weight(.bold)).foregroundStyle(.tint).frame(width: 18)
            Text(text)
        }
    }
}

/// What a button of the row under a remote screen opens above it.
enum StreamPanel: Hashable { case apps, display, mouse, keys }

/// The row under a remote screen.
let streamRowHeight: CGFloat = 54

extension EnvironmentValues {
    @Entry var streamSidebarRoom: CGSize? = nil
}

enum SidebarLayout {
    static let verticalChrome: CGFloat = 20 // outer 4+4 + inner 6+6
    static let minSlotHeight: CGFloat = 40
    static let scrollSlotHeight: CGFloat = 44

    static func slotHeight(roomHeight: CGFloat, itemCount: Int) -> CGFloat {
        let total = max(1, itemCount + 2)
        return max(0, roomHeight - verticalChrome) / CGFloat(total)
    }

    static func scrolls(roomHeight: CGFloat, itemCount: Int) -> Bool {
        slotHeight(roomHeight: roomHeight, itemCount: itemCount) < minSlotHeight
    }
}

/// Keep the same remote surface and keyboard responder alive while the controls change edges.
struct StreamWorkspace<Picture: View, Controls: View>: View {
    var allowSidebar = true
    @ViewBuilder let picture: () -> Picture
    @ViewBuilder let controls: () -> Controls
    @Environment(\.verticalSizeClass) private var height
    @Environment(\.horizontalSizeClass) private var width

    var body: some View {
        GeometryReader { proxy in
            // A software keyboard can make a portrait phone's remaining area wider than tall.
            let side = allowSidebar && (height == .compact ||
                (width == .regular && proxy.size.width > proxy.size.height))
            let layout = side ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
            let barWidth = streamRowHeight + 12
            layout {
                picture().frame(maxWidth: .infinity, maxHeight: .infinity)
                controls()
                    .frame(width: side ? barWidth : nil)
                    .environment(\.streamSidebarRoom, side ? CGSize(
                        width: max(0, proxy.size.width - barWidth), height: proxy.size.height
                    ) : nil)
            }
        }
    }
}

/// The row under a terminal.
let controlRowHeight: CGFloat = 58

/// A button of the row under a terminal: a picture with its name under it.
struct BarButton: View {
    let symbol: String
    let name: String
    var on = false

    var body: some View {
        VStack(spacing: 3) {
            Image(systemName: symbol).font(.system(size: 19, weight: .semibold)).frame(height: 25)
            Text(name).font(.system(size: 12, weight: .medium)).lineLimit(1)
        }
        .foregroundStyle(on ? Color.accentColor : .white)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .contentShape(Rectangle())
    }
}

/// A choice in a panel over that row, lit when it is on.
struct PanelTile: View {
    let symbol: String
    let name: String
    var on = false

    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: symbol).font(.system(size: 20, weight: .semibold)).frame(height: 26)
            Text(name).font(.system(size: 12, weight: .medium)).lineLimit(1).minimumScaleFactor(0.8)
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 4)
        .frame(maxWidth: .infinity)
        .frame(height: 62)
        .contentShape(Rectangle())
    }
}

/// Native iOS button style for toggleable pill/key actions (Liquid Glass on iOS 26+, bordered on earlier iOS).
private struct NativeToggleButtonStyle: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View {
        if on {
            content.glassProminentButtonStyle()
        } else {
            content.panelButtonStyle()
        }
    }
}

/// Native iOS button style for 4-column grid tiles in 更多 / 定制工具栏.
private struct NativeTileButtonStyle: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View {
        content
            .modifier(NativeToggleButtonStyle(on: on))
            .buttonBorderShape(.roundedRectangle(radius: 16))
    }
}

/// The system picker can dismiss before or after the selected photos finish loading.
/// Resume an existing keyboard even on cancel. Otherwise only open it for a selection.
struct AttachmentFocus {
    let window: UInt32?
    private var resume: Bool
    private var closed = false

    init(window: UInt32? = nil, resume: Bool = false) {
        self.window = window
        self.resume = resume
    }

    mutating func selected() { resume = true }
    mutating func dismissed() { closed = true }
    var ready: UInt32? { closed && resume ? window : nil }
}

enum StreamOverlay: Equatable { case more, customize, windows(String), quality, size, split, files, choices(StreamPanel) }

/// The bottom of a remote screen, in one row: 返回, 更多 (everything not in the row, and 定制工具栏), then
/// the buttons 定制工具栏 put there, as it comes 应用 (the app shown, and the others to go to), 显示 (how
/// it shows, quality, sound), files, speech and the keyboard. What a button has to choose from opens
/// above the row, over the picture, whose size stays; the row stays too, the button lit.
struct StreamControls<Back: View>: ToolbarStyling {
    @EnvironmentObject private var model: AppModel
    @Environment(\.streamSidebarRoom) private var sidebarRoom
    @ObservedObject var session: StreamSession
    @ObservedObject var active: StreamSession
    @ObservedObject var voice: VoiceInput
    @Binding var voiceCardOpen: Bool
    @ObservedObject var mic: LiveMicrophone
    @Binding var askMic: Bool
    @Binding var skydive: Bool
    @Binding var typing: Bool
    @Binding var typingBump: Int
    @Binding var panel: StreamPanel?
    let status: String
    let appLink: RemoteAppLink
    @Binding var homeScreenHelp: Bool
    @State private var switching = false
    @State private var networkShown = false
    @AppStorage(StreamPip.autoKey) private var backgroundPip = false
    @AppStorage(NetworkStatus.pinnedKey) private var networkPinned = false
    /// What is open above the row.
    @State var over: StreamOverlay? = nil
    /// 分屏: the window in the lower half, and what puts one there (nil: closes it).
    let below: UInt32?
    let otherHost: String?
    let openComputer: (StateSnapshot) -> Void
    /// It is over the picture, not under it.
    let floating: Bool
    let onSplit: (StreamTarget?) -> Void
    @ViewBuilder var back: Back

    /// 分辨率, being typed.
    @State private var typingSize = false
    @State private var sizeWidth = ""
    @State private var sizeHeight = ""

    @State private var pickingPhotos = false
    @State private var pickingFiles = false
    @State private var pickerFocus = AttachmentFocus()

    private func close() {
        panel = nil
        over = nil
    }

    /// The picture is turned: the words here turn with it, where they are.
    private var turned: Bool { session.pictureTurned }

    var body: some View {
        StreamToolbar(typing: $typing, panel: $panel, over: $over, command: $active.command,
                      controlMode: $active.controlMode, os: active.hostOS, viewport: session.viewport,
                      turned: turned, floating: floating, useful: useful, key: active.key,
                      rightClick: { active.click(at: active.cursor, button: 1) },
                      doubleClick: { active.doubleClick(at: active.cursor) },
                      joystickAction: $active.joystickAction,
                      leftStickKeys: $active.leftStickKeys,
                      joystickSpeed: $active.joystickSpeed,
                      back: { back }, appFace: { barFace(on: false) },
                      extraButton: button, extraRow: moreRow, extraPanel: { AnyView(nativePanel($0)) })
        .onChange(of: ObjectIdentifier(active)) { _, _ in
            pickerFocus = AttachmentFocus()
            close()
        }
        .onChange(of: typing) { _, up in
            if up { pickerFocus = AttachmentFocus() }
        }
        .sheet(isPresented: $switching) { SwitcherSheet(current: session.target) }
        .sheet(isPresented: $networkShown) { NetworkStatusSheet(session: session) }
        .alert("分辨率", isPresented: $typingSize) {
            TextField("宽", text: $sizeWidth).keyboardType(.numberPad)
            TextField("高", text: $sizeHeight).keyboardType(.numberPad)
            Button("取消", role: .cancel) {}
            Button("好") { if let s = ScreenSize(sizeWidth, sizeHeight) { session.size = s } }
                .disabled(ScreenSize(sizeWidth, sizeHeight) == nil)
        } message: {
            Text("宽和高都在 \(String(ScreenSize.sides.lowerBound)) 到 \(String(ScreenSize.sides.upperBound)) 之间")
        }
        .modifier(AttachPicker(photos: $pickingPhotos, files: $pickingFiles) { urls in
            guard !urls.isEmpty, active.hostID == session.hostID, model.connection.host.hostID == session.hostID else { return }
            model.send(files: urls, pasteInto: active.target.window.windowID)
            pickerFocus.selected()
        })
        .task(id: pickingPhotos || pickingFiles) {
            guard !pickingPhotos, !pickingFiles else { return }
            // The binding can turn false before UIKit finishes dismissing the sheet.
            guard pickerFocus.window != nil else { return }
            do { try await Task.sleep(for: .milliseconds(350)) } catch { return }
            pickerFocus.dismissed()
        }
        .onChange(of: pickerFocus.ready) { _, window in
            guard let window else { return }
            pickerFocus = AttachmentFocus()
            if window == active.target.id {
                typing = true
                typingBump &+= 1
            }
        }
    }

    /// Has something to do on this screen.
    private func useful(_ item: StreamBarItem) -> Bool {
        if active.hostID != session.hostID {
            return [.keys, .split, .keyboard, .enter, .mouse, .rightClick].contains(item)
        }
        let desktop = session.target.isDesktop
        switch item {
        case .privacy: return desktop
        case .home, .share: return !desktop
        case .pip: return false
        case .skydive: return false
        case .microphone: return false
        case .voice:
            if mic.active { return false } // one use of the microphone at a time
            if model.snapshot?.host.windowVoice == true { return true }
            if desktop { return false }
            let app = model.snapshot?.apps.first(where: { $0.id == session.target.app.id }) ?? session.target.app
            return app.effectiveWindowVoice != nil
        default: return true
        }
    }

    @ViewBuilder
    private func nativePanel(_ what: StreamOverlay) -> some View {
        switch what {
        case .windows(let id): windowsPanel(id)
        case .quality: qualityPanel
        case .size: sizePanel
        case .split: splitPanel
        case .files: StreamFilesMenu(pick: openPicker) { items in close(); model.pasteImage(items) }
        case .choices(.apps): appsPanel
        case .choices(.display): displayPanel
        default: EmptyView()
        }
    }

    /// One of them, as a compact icon tile in 更多.
    @ViewBuilder
    private func moreRow(_ item: StreamBarItem) -> some View {
        switch item {
        case .apps: doTile(item) { switchApps() }
        case .split: doTile(item, stays: true) { over = .split }
        case .files: doTile(item, stays: true) { over = .files }
        case .skydive: doTile(item) {
            typing = false
            skydive = true
        }
        case .microphone: doTile(item) { askMic = true }
        case .voice: doTile(item, on: voiceCardOpen || voice.phase != .idle) { voiceCardOpen = true }
        case .quality: doTile(item, stays: true) { over = .quality }
        case .pip: doTile(item, on: session.inPip) { session.pip?.toggle() }
        case .sound:
            Button { model.soundOn.toggle() } label: {
                PanelTile(symbol: model.soundOn ? "speaker.wave.2" : "speaker.slash", name: item.title, on: model.soundOn)
            }
            .modifier(NativeTileButtonStyle(on: model.soundOn))
        case .privacy:
            Button { session.privacy.toggle() } label: {
                PanelTile(symbol: session.privacy ? "eye.slash" : "eye", name: item.title, on: session.privacy)
            }
            .modifier(NativeTileButtonStyle(on: session.privacy))
        case .network: doTile(item, on: networkPinned) { networkShown = true }
        case .home: doTile(item) { homeScreenHelp = true }
        case .display, .mouse, .keys, .keyboard, .enter, .rightClick: EmptyView()
        case .share:
            ShareLink(item: appLink.url) { PanelTile(symbol: item.symbol, name: item.title) }
                .modifier(NativeTileButtonStyle(on: false))
        }
    }

    private func doTile(_ item: StreamBarItem, stays: Bool = false, on: Bool = false, _ f: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            if !stays { over = nil }
            f()
        } label: {
            PanelTile(symbol: item.symbol(os: active.hostOS), name: item.title, on: on)
        }
        .modifier(NativeTileButtonStyle(on: on))
    }

    // MARK: - Windows of one app

    @ViewBuilder
    private func windowsPanel(_ id: String) -> some View {
        if let app = model.snapshot?.apps.first(where: { $0.id == id }) {
            let list = app.windows
            VStack(spacing: 0) {
                panelBack("应用") { over = nil }
                if list.count > 6 { ScrollView { windowRows(app, list) }.frame(height: listHeight) } else { windowRows(app, list) }
            }
        }
    }

    private func windowRows(_ app: AppEntry, _ list: [WindowInfo]) -> some View {
        VStack(spacing: 0) {
            ForEach(list, id: \.windowID) { w in
                Button { go(app, w) } label: {
                    HStack(spacing: 12) {
                        appIcon(app, size: 32)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(w.title.isEmpty ? app.name : w.title).lineLimit(1)
                            if let n = w.minimized ? "已最小化" : w.otherSpace ? "在别的桌面" : nil {
                                Text(n).font(.footnote).foregroundStyle(Color.white.opacity(0.65))
                            }
                        }
                        Spacer(minLength: 8)
                        if !session.target.isDesktop, w.windowID == session.target.window.windowID {
                            Image(systemName: "checkmark").foregroundStyle(Color.accentColor).accessibilityLabel("正在看")
                        }
                    }
                    .frame(minHeight: 52)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.bouncyCard)
                if w.windowID != list.last?.windowID { Divider().overlay(Color.white.opacity(0.15)) }
            }
        }
    }

    /// To one window: on the desktop it comes to the front, else the picture goes to it.
    private func go(_ app: AppEntry, _ w: WindowInfo) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        close()
        if session.target.isDesktop { model.focus(w) } else if w.windowID != session.target.window.windowID { model.show(app, w) }
    }

    // MARK: - The buttons

    @ViewBuilder
    private func button(_ item: StreamBarItem) -> some View {
        switch item {
        case .apps:
            Button {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                switchApps()
            } label: {
                barFace(on: panel == .apps)
            }
            .glassButtonStyle()
            .accessibilityLabel("应用，正在看\(session.target.isDesktop ? "整个桌面" + (faceApp.map { "，最前面是 \($0.name)" } ?? "") : session.target.app.name)")
            .named(item.title)
        case .split: opens(.split, below == nil ? "rectangle.split.1x2" : "rectangle.split.1x2.fill", "分屏")
        case .files: opens(.files, "paperclip", "传文件")
        case .skydive: action(item.symbol, item.title) {
            skydive = true
        }
        case .microphone: action(item.symbol, item.title) { askMic = true }
        case .voice:
            let activeVoice = voiceCardOpen || voice.phase != .idle
            action(activeVoice ? "mic.fill" : "mic", "听写", on: activeVoice) {
                if activeVoice {
                    voice.cancel()
                    voiceCardOpen = false
                } else {
                    close()
                    voiceCardOpen = true
                }
            }
        case .quality: opens(.quality, item.symbol, item.title)
        case .pip: action(item.symbol, item.title, on: session.inPip) { session.pip?.toggle() }
        case .sound: action(model.soundOn ? "speaker.wave.2" : "speaker.slash", "声音", on: model.soundOn) { model.soundOn.toggle() }
        case .network: action(item.symbol, "网络", label: item.title, on: networkPinned) { networkShown = true }
        case .privacy: action(session.privacy ? "eye.slash" : "eye", "隐私", label: "隐私屏保", on: session.privacy) { session.privacy.toggle() }
        case .home: action("plus.app", "主屏幕", label: "放到主屏幕") { homeScreenHelp = true }
        case .share:
            ShareLink(item: appLink.url) { BarIcon(symbol: "square.and.arrow.up") }
                .glassButtonStyle()
                .accessibilityLabel("分享直达链接")
                .named("分享")
        case .display, .mouse, .keys, .keyboard, .enter, .rightClick: EmptyView() // shared controls
        }
    }

    /// 应用: compact icon-only 4-column grid above the bar so the keyboard stays open.
    private func switchApps() {
        let shown = panel == .apps
        over = nil
        panel = shown ? nil : .apps
    }

    /// A button whose choices open above the row; again, it closes them.
    private func opens(_ what: StreamOverlay, _ symbol: String, _ name: String) -> some View {
        action(symbol, name, on: over == what && panel == nil) {
            let shown = over == what && panel == nil
            close()
            if !shown { over = what }
        }
    }

    // MARK: - What a button opens

    /// A long list's height, scrolled in it.
    private var listHeight: CGFloat { turned ? max(150, session.viewport.width - 100) : 335 }

    /// As tall as what is in it, scrolled once that is more than most of the picture.
    private func scrolled(rows: Int, _ content: some View) -> some View {
        Group { if rows > 4 { ScrollView { content }.frame(height: listHeight) } else { content } }
    }

    // 应用: compact 4-column icon-only grid of open apps above the bar (keeps the keyboard open).
    // On the desktop an app comes to the front; on a window, the picture switches to the app's.
    private var appsPanel: some View {
        let current = session.target
        let apps = (model.snapshot?.apps ?? []).filter { !$0.windows.isEmpty }
        let total = apps.count + 1
        return VStack(spacing: 6) {
            scrolled(rows: (total + 3) / 4, LazyVGrid(columns: columns, spacing: 10) {
                ForEach(apps) { app in
                    let on = !current.isDesktop && app.id == current.app.id
                    appIconTile(appIcon(app, size: 44), on: on, count: app.windows.count) {
                        if app.windows.count > 1 { over = .windows(app.id) } else if let w = app.windows.first { go(app, w) }
                    }
                    .onAppear { model.needIcon(app.id) }
                    .accessibilityLabel(app.windows.count > 1 ? "\(app.name)，\(app.windows.count) 个窗口" : app.name)
                }
                Button {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    close()
                    switching = true
                } label: {
                    Image(systemName: "square.grid.2x2")
                        .font(.system(size: 20, weight: .semibold))
                        .foregroundStyle(.white.opacity(0.85))
                        .frame(width: 44, height: 44)
                        .background(Color.white.opacity(0.12), in: RoundedRectangle(cornerRadius: 11, style: .continuous))
                        .frame(maxWidth: .infinity)
                        .frame(height: 58)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.bouncy)
                .accessibilityLabel("全部应用")
            })
        }
    }

    private func appIconTile(_ icon: some View, on: Bool, count: Int = 1, _ f: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            f()
        } label: {
            icon
                .overlay(alignment: .topTrailing) {
                    if count > 1 {
                        Text("\(count)")
                            .font(.caption2.weight(.semibold).monospacedDigit())
                            .foregroundStyle(.white)
                            .padding(.horizontal, 5)
                            .frame(minWidth: 18, minHeight: 18)
                            .background(Color(white: 0.35), in: Capsule())
                            .offset(x: 6, y: -6)
                    }
                }
                .frame(maxWidth: .infinity)
                .frame(height: 58)
                .background(on ? Color.accentColor.opacity(0.28) : .clear, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(on ? Color.accentColor.opacity(0.75) : .clear, lineWidth: 1.5))
                .contentShape(Rectangle())
        }
        .buttonStyle(.bouncy)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    /// The app 应用 shows: the one looked at, or on the whole desktop the one in front there.
    private var faceApp: AppEntry? { session.target.isDesktop ? model.snapshot?.frontApp : session.target.app }

    /// 应用 in the bar: whose window is on screen, by its icon in its colors. The desktop with no window
    /// in front has a symbol like the buttons beside it.
    @ViewBuilder
    private func barFace(on: Bool) -> some View {
        if let app = faceApp {
            appIcon(app, size: 22).frame(width: 36, height: sidebarRoom != nil ? 26 : 36)
                .background(on ? Color.white.opacity(0.22) : .clear, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        } else {
            BarIcon(symbol: "dock.rectangle", on: on)
        }
    }

    @ViewBuilder
    private func appIcon(_ app: AppEntry, size: CGFloat) -> some View {
        if let img = model.icons[app.id] {
            Image(uiImage: img).resizable().scaledToFit().frame(width: size, height: size)
        } else {
            Text(String(app.name.prefix(1)))
                .font(.system(size: size * 0.5, weight: .semibold))
                .foregroundStyle(Color.white)
                .frame(width: size, height: size)
                .background(Color.white.opacity(0.16), in: RoundedRectangle(cornerRadius: size * 0.24, style: .continuous))
        }
    }

    // 屏幕: which of the computer's monitors is watched, or from a window the whole desktop; the desktops
    // beside this one; then how the picture fits and its quality, as edited. It stays open: what is picked shows behind it.
    private var displayPanel: some View {
        let desktop = session.target.isDesktop
        let displays = model.screens(model.snapshot?.displays ?? [])
        let host = model.snapshot?.host
        let spaces = host?.spaces == true
        let hostOS = host?.os
        let resizable = desktop && (hostOS == "darwin" || hostOS == "windows" || hostOS == "linux")
        let content = VStack(spacing: 0) {
            segments("显示方式", resizable ? PortraitMode.allCases : PortraitMode.general, $session.mode) { $0.title }.padding(.vertical, 8)
            if resizable, session.mode == .custom {
                detailRow("分辨率", session.size.title) { over = .size }
                Divider()
            }
            if (resizable || !desktop), session.mode == .reflow {
                settingRow(say("大小", "Size")) {
                    segments(say("大小", "Size"), ScreenRoom.allCases, $session.room) { room in
                        switch room {
                        case .large: return say(room.title, "Large")
                        case .medium: return say(room.title, "Medium")
                        case .wide: return say(room.title, "Wide")
                        }
                    }
                }
            }
            let landscapeNow = session.viewport.width > session.viewport.height || (session.viewport == .zero && session.turned)
            settingRow("方向") {
                segments("方向", [false, true], Binding(get: { landscapeNow }, set: { session.turn($0) })) { $0 ? "横" : "竖" }
            }
            let last = !spaces && displays.count < 2 && (desktop || displays.isEmpty)
            settingRow(say("画质", "Quality")) {
                segments(say("画质", "Quality"), StreamQuality.allCases, $session.quality) { $0.title }
            }
            settingRow(say("编码", "Codec")) {
                segments(say("编码", "Codec"), StreamCodecPref.allCases, $session.codecPref) { $0.shortTitle }
            }
            settingRow(say("帧率", "FPS")) {
                segments(say("帧率", "FPS"), StreamFPSPref.allCases, $session.fpsPref) { $0.shortTitle }
            }
            settingRow(say("顶部名称", "Top label"), last: session.pip == nil && last) {
                segments(say("顶部名称", "Top label"), StreamTitlePref.allCases, $session.titlePref) { $0.shortTitle }
            }
            if session.pip != nil {
                Toggle(isOn: $backgroundPip) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text("后台画中画")
                        Text(backgroundPip ? "切换 App 时用小窗继续看，关闭后暂停画面。" : "想边回消息边看电脑？开启后切换 App 会显示小窗。")
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .toggleStyle(.switch)
                .padding(.vertical, 8)
                if !last { Divider() }
            }
            if spaces, let host {
                let overview = host.os == "linux" ? "显示桌面" : "所有窗口"
                let hasList = host.canStepSpace && host.currentSpace > 0
                settingRow(overview, last: !host.canStepSpace && displays.count < 2 && (desktop || displays.isEmpty)) {
                    HStack(spacing: 8) {
                        if host.canStepSpace && !hasList {
                            spaceButton("切到左边的桌面", -1) { Image(systemName: "chevron.left") }
                        }
                        spaceButton(overview, 0) { Text(overview).font(.subheadline) }
                        if host.canStepSpace && !hasList {
                            spaceButton("切到右边的桌面", 1) { Image(systemName: "chevron.right") }
                        }
                    }
                }
                if hasList {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(1...host.spaceCount, id: \.self) { i in
                                let active = i == host.currentSpace
                                let note = i - 1 < host.spaceNames.count ? host.spaceNames[i - 1] : ""
                                Button {
                                    if !active { model.switchSpaceTo(i) }
                                } label: {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text("桌面 \(i)")
                                            .font(.subheadline.weight(active ? .semibold : .regular))
                                            .foregroundStyle(active ? .white : .white.opacity(0.9))
                                            .lineLimit(1)
                                        if !note.isEmpty {
                                            Text(note)
                                                .font(.caption2)
                                                .foregroundStyle(active ? .white.opacity(0.85) : .white.opacity(0.58))
                                                .lineLimit(1)
                                        }
                                    }
                                    .frame(maxWidth: 132, alignment: .leading)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, note.isEmpty ? 8 : 6)
                                    .background(active ? Color.accentColor : Color.white.opacity(0.12), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel(note.isEmpty ? "桌面 \(i)" : "桌面 \(i)，\(note)")
                                .accessibilityAddTraits(active ? .isSelected : [])
                            }
                        }
                        .padding(.vertical, 8)
                    }
                    if displays.count > 1 || (!desktop && !displays.isEmpty) { Divider() }
                }
            }
            if displays.count > 1 {
                scrolled(rows: displays.count, VStack(spacing: 0) {
                    ForEach(displays) { d in
                        // Its number changes on a Mac without a monitor.
                        let here = desktop && session.target.window.windowID == d.displayID
                        screenRow(model.displayLabel(d, in: displays), here: here) { if !here { model.streaming = .desktop(d) } }
                    }
                })
            } else if !desktop, let d = displays.first {
                screenRow("整个桌面", here: false) { model.streaming = .desktop(d) }
            }
        }
        return ViewThatFits(in: .vertical) {
            content
            ScrollView(.vertical, showsIndicators: false) { content }
                .frame(height: listHeight + 120)
        }
        .environment(\.colorScheme, .dark)
        .onAppear { if spaces { model.refreshState() } }
    }

    /// 分辨率, from 屏幕: the common ones, and one's own.
    private var sizePanel: some View {
        let own = !ScreenSize.common.contains(session.size)
        return VStack(spacing: 0) {
            panelBack("屏幕") { over = nil }
            ForEach(ScreenSize.common) { s in
                screenRow(s.title, here: session.size == s) { session.size = s }
                Divider()
            }
            screenRow(own ? "其他（\(session.size.title)）" : "其他…", here: own) {
                (sizeWidth, sizeHeight) = (String(session.size.width), String(session.size.height))
                typingSize = true
            }
        }
    }

    private func spaceButton(_ name: String, _ step: Int, @ViewBuilder _ label: () -> some View) -> some View {
        Button {
            if step == 0 { close() }
            model.switchSpace(step)
        } label: {
            label().lineLimit(1).fixedSize().frame(maxWidth: step == 0 ? .infinity : 28, minHeight: 20)
        }
        .panelButtonStyle()
        .accessibilityLabel(name)
    }

    /// One of the computer's screens, to go to.
    private func screenRow(_ name: String, here: Bool, _ f: @escaping () -> Void) -> some View {
        Button(action: f) {
            HStack {
                Text(name).lineLimit(1)
                Spacer(minLength: 8)
                if here { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.accentColor) }
            }
            .frame(minHeight: 46)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(here ? .isSelected : [])
    }

    private var qualityPanel: some View {
        VStack(spacing: 6) {
            segments(say("画质", "Quality"), StreamQuality.allCases, $session.quality) { $0.title }
            Text(session.quality.detail)
                .font(.footnote)
                .foregroundStyle(Color.white.opacity(0.65))
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.bottom, 4)
            Divider()
            settingRow(say("编码", "Codec")) {
                segments(say("编码", "Codec"), StreamCodecPref.allCases, $session.codecPref) { $0.shortTitle }
            }
            settingRow(say("帧率", "FPS"), last: true) {
                segments(say("帧率", "FPS"), StreamFPSPref.allCases, $session.fpsPref) { $0.shortTitle }
            }
        }
        .environment(\.colorScheme, .dark)
    }

    private func openPicker(photos: Bool) {
        close()
        pickerFocus = AttachmentFocus(window: active.target.id, resume: typing)
        typing = false
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        if photos { pickingPhotos = true } else { pickingFiles = true }
    }

    // 分屏: which window goes in the lower half.
    private var splitPanel: some View {
        let list = (model.snapshot?.apps ?? []).flatMap { app in
            app.windows.filter { $0.windowID != session.target.window.windowID }.map { (app: app, window: $0) }
        }
        let peers = model.retained.filter { !$0.displays.isEmpty }
        let rows = VStack(spacing: 0) {
            ForEach(peers, id: \.host.hostID) { peer in
                Button {
                    close()
                    openComputer(peer)
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: "desktopcomputer").frame(width: 32)
                        Text(model.computerNames[peer.host.hostID] ?? peer.host.hostname).lineLimit(1)
                        Spacer()
                        Text("整个桌面").font(.caption).foregroundStyle(.secondary)
                    }
                    .frame(minHeight: 52).contentShape(Rectangle())
                }
                .buttonStyle(.bouncyCard)
            }
            if peers.isEmpty && otherHost == nil {
                Text("先在电脑列表连接另一台电脑，即可跨设备分屏").font(.footnote).foregroundStyle(.secondary).padding(.vertical, 8)
            }
            ForEach(list, id: \.window.windowID) { e in
                Button {
                    close()
                    if e.window.minimized || e.window.otherSpace { model.focus(e.window) }
                    onSplit(StreamTarget(app: e.app, window: e.window))
                } label: {
                    HStack(spacing: 12) {
                        appIcon(e.app, size: 32)
                        Text(e.window.title.isEmpty || e.window.title == e.app.name ? e.app.name : "\(e.app.name) · \(e.window.title)").lineLimit(1)
                        Spacer(minLength: 8)
                        if otherHost == nil, e.window.windowID == below { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                    }
                    .frame(minHeight: 52)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.bouncyCard)
            }
        }
        return VStack(spacing: 0) {
            if below != nil {
                Button("关闭分屏") { close(); onSplit(nil) }.panelButtonStyle()
            }
            if list.count + peers.count > 5 { ScrollView { rows }.frame(height: listHeight) } else { rows }
        }
    }

}

/// Anchor the menu to the paperclip even when the user has reordered the toolbar.
private struct FileButtonAnchor: PreferenceKey {
    static var defaultValue: Anchor<CGPoint>? { nil }
    static func reduce(value: inout Anchor<CGPoint>?, nextValue: () -> Anchor<CGPoint>?) {
        value = nextValue() ?? value
    }
}

private struct StreamFilesMenu: View {
    let pick: (Bool) -> Void
    let paste: ([NSItemProvider]) -> Void

    var body: some View {
        VStack(spacing: 0) {
            option("photo.artframe", "照片或视频", photos: true)
            option("paperclip", "文件", photos: false)
            HStack {
                Text(say("图片到电脑", "Image to computer"))
                PasteButton(supportedContentTypes: [.image], payloadAction: paste)
            }.padding(.vertical, 8)
        }
        .padding(.vertical, 12)
        .padding(.horizontal, 24)
        .foregroundStyle(.white)
        .barGlass(RoundedRectangle(cornerRadius: 46, style: .continuous))
        .contentShape(Rectangle())
        .onTapGesture {} // Keep taps in the margins out of the remote desktop.
    }

    private func option(_ symbol: String, _ title: String, photos: Bool) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            pick(photos)
        } label: {
            HStack(spacing: 16) {
                Image(systemName: symbol)
                    .font(.system(size: 20, weight: .semibold))
                    .rotationEffect(.degrees(photos ? 0 : -45))
                    .frame(width: 44, height: 44)
                    .background(.white.opacity(0.10), in: Circle())
                    .accessibilityHidden(true)
                Text(title).font(.title3).lineLimit(1).minimumScaleFactor(0.75)
            }
            .frame(maxWidth: .infinity, minHeight: 68, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
    }
}

/// RDP and VNC negotiate desktop sizes directly with their servers.
struct DesktopControls: ToolbarStyling {
    @ObservedObject var session: RemoteDesktopSession
    @Binding var typing: Bool
    let back: () -> Void
    @State private var panel: StreamPanel?
    @State private var over: StreamOverlay?

    @State private var editingSize = false
    @State private var width = ""
    @State private var height = ""

    var body: some View {
        StreamToolbar(typing: $typing, panel: $panel, over: $over, command: $session.command,
                      controlMode: $session.controlMode, os: session.host.desktopOS, viewport: session.viewport,
                      turned: StreamSession.turns(session.turned, in: session.viewport), floating: false,
                      useful: { $0.availableOnRemoteDesktop }, key: session.key,
                      rightClick: { session.click(at: session.cursor, button: 1) },
                      doubleClick: { for _ in 0..<2 { session.click(at: session.cursor) } },
                      wheel: { session.send(["kind": "mouse_scroll", "delta_y": $0]) },
                      remoteDesktop: true,
                      enterPassword: {
                          guard !session.sendingPassword else { return }
                          typing = false
                          session.command = false
                          session.askingPassword = true
                      },
                      extraKeys: [StreamKey(label: "Ctrl+Alt+Del", name: "delete", modifiers: ["ctrl", "alt"])],
                      back: {
                          Button(action: back) { BarIcon(symbol: "chevron.left") }
                              .glassButtonStyle()
                              .buttonBorderShape(.circle)
                              .accessibilityLabel("返回")
                      }, appFace: { EmptyView() }, extraButton: { _ in EmptyView() },
                      extraRow: { _ in EmptyView() }, extraPanel: { what in
                          if what == .choices(.display) { displayPanel }
                      })
        .alert(say("自定义分辨率", "Custom resolution"), isPresented: $editingSize) {
            TextField(say("宽", "Width"), text: $width).keyboardType(.numberPad)
            TextField(say("高", "Height"), text: $height).keyboardType(.numberPad)
            Button(say("应用", "Apply")) {
                if let size = ScreenSize(width, height) { session.size = size }
            }.disabled(ScreenSize(width, height) == nil)
            Button(say("取消", "Cancel"), role: .cancel) {}
        } message: {
            Text(say("宽和高均为 560–1920 像素", "Each side must be 560–1920 pixels"))
        }
        .onChange(of: panel) { _, now in if now != .keys, !typing { session.command = false } }
        .onChange(of: typing) { _, up in if !up, panel != .keys { session.command = false } }
    }

    private var displayPanel: some View {
        VStack(spacing: 0) {
            segments(say("显示方式", "Display"), PortraitMode.allCases, $session.mode) { mode in
                switch mode {
                case .reflow: return say(mode.title, "Phone")
                case .fitWidth: return say("跟随被控端", "Host")
                case .custom: return say("自定义", "Custom")
                }
            }.padding(.vertical, 6)
            if session.mode == .reflow {
                settingRow(say("大小", "Size")) {
                    segments(say("大小", "Size"), ScreenRoom.allCases, $session.room) { room in
                        switch room {
                        case .large: return say(room.title, "Large")
                        case .medium: return say(room.title, "Medium")
                        case .wide: return say(room.title, "Wide")
                        }
                    }
                }
            } else if session.mode == .custom {
                settingRow(say("分辨率", "Resolution")) {
                    Menu {
                        ForEach(ScreenSize.common) { size in
                            Button(size.title) { session.size = size }
                        }
                        Button(say("输入宽高…", "Enter size…")) {
                            typing = false
                            width = String(session.size.width)
                            height = String(session.size.height)
                            editingSize = true
                        }
                    } label: {
                        Label(session.size.title, systemImage: "chevron.up.chevron.down").frame(minHeight: 42)
                    }
                }
            }
            displayFeedback
            let landscapeNow = session.viewport.width > session.viewport.height || (session.viewport == .zero && session.turned)
            settingRow(say("方向", "Orientation")) {
                segments(say("方向", "Orientation"), [false, true], Binding(get: { landscapeNow }, set: { session.turn($0) })) {
                    $0 ? say("横", "Landscape") : say("竖", "Portrait")
                }
            }
            settingRow(say("缩放", "Zoom"), last: true) {
                HStack {
                    ForEach([100, 150, 200], id: \.self) { percent in
                        Button(percent == 100 ? say("适应", "Fit") : "\(percent)%") {
                            session.setZoom?(CGFloat(percent) / 100)
                            panel = nil
                        }.frame(maxWidth: .infinity, minHeight: 44)
                    }
                }.buttonStyle(.borderless)
            }
        }
    }

    @ViewBuilder private var displayFeedback: some View {
        let rdp = session.host.kind == "rdp"
        VStack(spacing: 4) {
            switch session.displayStatus {
            case "ok" where session.mode != .fitWidth:
                Text(say("已应用", "Applied") + " · \(session.requestedSize.0) × \(session.requestedSize.1)")
            case "pending": Text(say("正在调整分辨率…", "Adjusting resolution…"))
            case "unsupported": Text(rdp ? say("此服务器需重连才能调整分辨率", "Reconnect to request the new size")
                : say("服务器不支持调整此桌面的分辨率", "Server cannot resize this desktop"))
            case "denied": Text(say("服务器未接受该分辨率", "Resolution request declined"))
            case "timeout": Text(say("服务器未确认分辨率", "Resolution not confirmed"))
            case "invalid": Text(say("尺寸超出范围", "Size out of range"))
            default:
                if rdp && session.mode == .fitWidth { Text(say("保留当前会话分辨率", "Keep the session resolution")) }
            }
            if ["unsupported", "denied", "timeout"].contains(session.displayStatus) {
                Button(rdp ? say("重新连接并应用", "Reconnect and apply") : say("重试", "Retry")) {
                    if rdp { session.connect() } else { session.scheduleDisplay() }
                }.buttonStyle(.bordered)
            }
        }.font(.footnote)
    }
}

private protocol ToolbarStyling: View {}

private extension ToolbarStyling {
    var columns: [GridItem] { Array(repeating: GridItem(.flexible(), spacing: 8), count: 4) }

    func panelBack(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { Label(title, systemImage: "chevron.left") }
            .panelButtonStyle()
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
    }

    func panelRow(_ symbol: String, _ name: String, _ f: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            f()
        } label: {
            rowFace(symbol, name)
        }
        .buttonStyle(.plain)
    }

    func rowFace(_ symbol: String, _ name: String) -> some View {
        HStack(spacing: 12) {
            rowIcon(symbol)
            Text(name).lineLimit(1)
            Spacer(minLength: 0)
        }
        .frame(minHeight: 46)
        .contentShape(Rectangle())
    }

    /// A button that does one thing; lit while what it turns on is on.
    func action(_ symbol: String, _ name: String, label: String? = nil, on: Bool = false, _ f: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            f()
        } label: {
            BarIcon(symbol: symbol, on: on)
        }
        .glassButtonStyle()
        .accessibilityLabel(label ?? name)
        .accessibilityAddTraits(on ? .isSelected : [])
        .named(name)
    }

    /// One that opens more.
    func detailRow(_ name: String, _ value: String, symbol: String? = nil, _ f: @escaping () -> Void) -> some View {
        Button(action: f) {
            HStack(spacing: 12) {
                if let symbol { rowIcon(symbol) }
                Text(name).lineLimit(1).fixedSize()
                Spacer(minLength: 8)
                Text(value).foregroundStyle(.secondary).monospacedDigit().lineLimit(1).minimumScaleFactor(0.7)
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
            .frame(minHeight: 46)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    func rowIcon(_ symbol: String) -> some View {
        Image(systemName: symbol).font(.system(size: 17)).frame(width: 28).accessibilityHidden(true)
    }

    /// A name and its control, as in the system's settings.
    func settingRow(_ name: String, last: Bool = false, @ViewBuilder _ control: () -> some View) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Text(name).lineLimit(1).fixedSize().accessibilityHidden(true)
                Spacer(minLength: 0)
                control().frame(maxWidth: 260)
            }
            .frame(minHeight: 46)
            if !last { Divider() }
        }
    }

    func segments<T: Hashable>(_ name: String, _ all: [T], _ picked: Binding<T>, _ title: @escaping (T) -> String) -> some View {
        Picker(name, selection: picked) { ForEach(all, id: \.self) { Text(title($0)).tag($0) } }
            .pickerStyle(.segmented).labelsHidden()
            .sensoryFeedback(.selection, trigger: picked.wrappedValue)
    }
}

/// The same row, editor and input panels for all desktop protocols. The native stream supplies
/// additional controls (apps, files, audio, etc.) that need the SnowRemote host.
private struct StreamToolbar<Back: View, Face: View, ExtraButton: View, ExtraRow: View, ExtraPanel: View>: ToolbarStyling {
    @Binding var typing: Bool
    @Binding var panel: StreamPanel?
    @Binding var over: StreamOverlay?
    @Binding var command: Bool
    @Binding var controlMode: ControlMode
    let os: String?
    let viewport: CGSize
    let turned: Bool
    let floating: Bool
    let useful: (StreamBarItem) -> Bool
    let key: (String, [String]) -> Void
    let rightClick: () -> Void
    let doubleClick: () -> Void
    var wheel: ((Int) -> Void)? = nil
    var remoteDesktop = false
    var enterPassword: (() -> Void)? = nil
    var extraKeys: [StreamKey] = []
    var joystickAction: Binding<JoystickAction>? = nil
    var leftStickKeys: Binding<LeftStickKeys>? = nil
    var joystickSpeed: Binding<JoystickSpeed>? = nil
    @ViewBuilder let back: () -> Back
    @ViewBuilder let appFace: () -> Face
    @ViewBuilder let extraButton: (StreamBarItem) -> ExtraButton
    @ViewBuilder let extraRow: (StreamBarItem) -> ExtraRow
    @ViewBuilder let extraPanel: (StreamOverlay) -> ExtraPanel

    /// The row as edited (StreamBarLayout), and its editor.
    @AppStorage(StreamBarLayout.key) private var savedBar = ""
    @AppStorage("desktopRow") private var savedDesktopBar = ""
    @AppStorage(JoystickAction.key) private var joystickActionRaw = JoystickAction.dual.rawValue
    @AppStorage(JoystickAction.leftKeysKey) private var leftKeysRaw = LeftStickKeys.wasd.rawValue
    @AppStorage(JoystickSpeed.key) private var joystickSpeedRaw = JoystickSpeed.normal.rawValue
    /// 定制工具栏: the button tapped (moved with 左移, 右移), and the one being dragged.
    @State private var picked: StreamBarItem?
    @State private var held: StreamBarItem?
    @State private var drag = BarDrag()
    @State private var rowScroll = ScrollPosition()
    @GestureState private var dragging = false
    @Environment(\.verticalSizeClass) private var height

    /// What is above the row: an app's windows over 应用, which they were opened from.
    private var open: StreamOverlay? { over ?? panel.map { .choices($0) } }

    private func close() {
        panel = nil
        over = nil
    }

    @Environment(\.streamSidebarRoom) private var sidebarRoom

    var body: some View {
        Group {
            if let room = sidebarRoom {
                sidebar(room)
            } else {
                bottomBar
            }
        }
        .environment(\.barTurned, turned)
        .animation(.easeOut(duration: 0.15), value: open)
        .onChange(of: typing) { _, on in if on { close() } } // the keyboard needs the room
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder private var sidebarItems: some View {
        if !remoteDesktop, typing, layout.hidden.contains(.keys) { keyChips }
        ForEach(shownItems) { rowButton($0) }
    }

    private func sidebar(_ room: CGSize) -> some View {
        Group(subviews: sidebarItems) { items in
            // Read the saved row from the bottom up. Back and More stay put even on overflow.
            let slot = SidebarLayout.slotHeight(roomHeight: room.height, itemCount: items.count)
            let scrolls = SidebarLayout.scrolls(roomHeight: room.height, itemCount: items.count)
            let fixedHeight = scrolls ? SidebarLayout.scrollSlotHeight : slot
            VStack(spacing: 0) {
                if !scrolls {
                    ForEach(items.reversed()) { item in item.frame(height: slot) }
                } else {
                    ScrollView(.vertical) {
                        VStack(spacing: 0) {
                            ForEach(items.reversed()) { item in item.frame(height: SidebarLayout.scrollSlotHeight) }
                        }
                    }
                    .defaultScrollAnchor(typing ? .top : .bottom)
                    .scrollIndicators(.hidden)
                }
                moreButton.frame(height: fixedHeight)
                back().named(say("返回", "Back")).frame(height: fixedHeight)
            }
        }
        .foregroundStyle(.white)
        .frame(width: streamRowHeight)
        .padding(.vertical, 6)
        .environment(\.inGlassBar, true)
        .barGlass(RoundedRectangle(cornerRadius: 26, style: .continuous))
        .padding(.horizontal, 6)
        .padding(.vertical, 4)
        .overlay(alignment: .trailing) {
            if let open {
                ZStack(alignment: .trailing) {
                    if open != .choices(.keys), open != .customize {
                        Color.clear.contentShape(Rectangle()).onTapGesture { close() }.accessibilityHidden(true)
                    }
                    if open == .files {
                        extraPanel(.files).frame(width: min(280, room.width)).padding(.trailing, 6)
                    } else {
                        VStack(spacing: 0) {
                            above(open)
                            if open == .customize { customRow }
                        }
                        .frame(width: min(560, room.width))
                    }
                }
                .frame(width: room.width, height: room.height, alignment: .trailing)
                .accessibilityAction(.escape, close)
                .padding(.trailing, streamRowHeight + 12)
            }
        }
    }

    private var bottomBar: some View {
        VStack(spacing: 0) {
        Group {
            if !remoteDesktop, typing, open == nil, layout.hidden.contains(.keys) {
                typingRow
            } else if over == .customize {
                customRow
            } else {
            // Side by side while they fit; with more buttons added than that, swiped through.
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 0) {
                    back().named("返回")
                    moreButton
                    ForEach(shownItems) { rowButton($0) }
                }
                HStack(spacing: 0) {
                    back().named("返回").frame(width: 42)
                    moreButton.frame(width: 42)
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 0) { ForEach(shownItems) { rowButton($0).frame(width: 46) } }
                    }
                }
            }
            .foregroundStyle(.white)
            .padding(.horizontal, 6)
            .frame(height: streamRowHeight)
            .environment(\.inGlassBar, true)
            .barGlass(Capsule())
            .background(Color.black.opacity(floating ? 0.7 : 0), in: Capsule()) // white on whatever is on the computer's screen
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            }
        }
        .overlay(alignment: .bottom) {
            // Swallow the dismissing tap before it reaches the remote picture. Shortcuts
            // stay open so they can be used in combination with clicks on the computer.
            if let open, open != .choices(.keys), open != .customize {
                Color.clear
                    .containerRelativeFrame([.horizontal, .vertical])
                    .contentShape(Rectangle())
                    .onTapGesture { close() }
                    .accessibilityHidden(true)
                    .padding(.bottom, streamRowHeight + 12)
            }
        }
        .overlayPreferenceValue(FileButtonAnchor.self) { anchor in
            if open == .files {
                GeometryReader { proxy in
                    let width = min(280, max(0, proxy.size.width - 24))
                    let center = anchor.map { proxy[$0].x } ?? 0 // from 更多 at the leading edge
                    let limit = max(0, (proxy.size.width - width) / 2 - 12)
                    extraPanel(.files)
                        .frame(width: width)
                        .quarterTurned(turned)
                        .offset(x: turned ? 0 : min(limit, max(-limit, center - proxy.size.width / 2)))
                        .padding(.bottom, streamRowHeight + 14)
                        .frame(width: proxy.size.width, height: proxy.size.height, alignment: .bottom)
                        .accessibilityAction(.escape, close)
                }
                .transition(.panel)
            }
        }
        .overlay(alignment: .bottom) {
            if let open, open != .files {
                above(open)
                    .accessibilityAction(.escape, close)
                    .padding(.bottom, streamRowHeight + 12)
            }
        }
        }
    }

    private var layout: StreamBarLayout { StreamBarLayout(saved: remoteDesktop ? savedDesktopBar : savedBar) }

    /// The row's buttons as edited, less those with nothing to do here. While typing, the button
    /// that puts the keyboard away is there even when hidden.
    private var shownItems: [StreamBarItem] {
        let l = layout
        return l.order.filter { useful($0) && (!l.hidden.contains($0) || ($0 == .keyboard && typing)) }
    }

    /// 更多: the others.
    private var otherItems: [StreamBarItem] {
        layout.hiddenItems.filter { useful($0) && !($0 == .keyboard && typing) }
    }

    /// A button of the row; held, it opens 定制工具栏 (the ones that open a menu open it instead).
    @ViewBuilder
    private func rowButton(_ item: StreamBarItem) -> some View {
        switch item {
        case .files: button(item).anchorPreference(key: FileButtonAnchor.self, value: .center) { $0 }
        case .share: button(item)
        default: button(item).simultaneousGesture(LongPressGesture(minimumDuration: 0.45).onEnded { _ in customize() })
        }
    }

    private var moreButton: some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            panel = nil
            over = over == .more ? nil : .more
        } label: {
            BarIcon(symbol: "square.grid.2x2", on: over == .more)
        }
        .glassButtonStyle()
        .accessibilityLabel(say("更多", "More"))
        .accessibilityAddTraits(over == .more ? .isSelected : [])
        .named(say("更多", "More"))
    }

    private func customize() {
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        panel = nil
        if remoteDesktop { typing = false }
        picked = nil
        over = .customize
    }

    private func change(_ f: (inout StreamBarLayout) -> Void) {
        var l = layout
        f(&l)
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        withAnimation(.easeOut(duration: 0.15)) {
            if remoteDesktop { savedDesktopBar = l.saved } else { savedBar = l.saved }
        }
    }

    /// So many places along the row, over those not shown on this screen; how many it went before the row's end.
    @discardableResult
    private func move(_ item: StreamBarItem, _ places: Int) -> Int {
        var l = shownItems
        guard let i = l.firstIndex(of: item) else { return 0 }
        let to = min(max(i + places, 0), l.count - 1)
        guard to != i else { return 0 }
        l.insert(l.remove(at: i), at: to)
        change { $0.rearrange(l) }
        return to - i
    }

    // MARK: - Above the row

    // Keep the selected panel out of the generic layout tree. Copying all of the
    // native panels into each ViewThatFits branch exhausted the iPhone main stack.
    private func panelContent(_ what: StreamOverlay) -> AnyView {
        switch what {
        case .more: return AnyView(morePanel)
        case .customize: return AnyView(customPanel)
        case .choices(.mouse): return AnyView(mousePanel)
        case .choices(.keys): return AnyView(keysPanel)
        default: return AnyView(extraPanel(what))
        }
    }

    @ViewBuilder
    private func above(_ what: StreamOverlay) -> some View {
        let content = panelContent(what)
        .foregroundStyle(.white)
        .environment(\.inGlassBar, true)
        .environment(\.barTurned, false) // turned as a whole
        .padding(.horizontal, 14)
        .padding(.vertical, what == .choices(.keys) ? 9 : 14)
        Group {
            if let room = sidebarRoom {
                let limit = max(1, room.height - (what == .customize ? streamRowHeight + 28 : 16))
                ScrollView { content }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(maxHeight: limit)
            } else if turned { // as tall as the phone is wide
                ViewThatFits(in: .vertical) {
                    content
                    ScrollView { content }
                }
            } else if height == .compact { // on its side: short panels hug content, tall ones scroll
                ViewThatFits(in: .vertical) {
                    content
                    ScrollView { content }.frame(maxHeight: max(180, min(250, viewport.height - 16)))
                }
            } else {
                content
            }
        }
        .frame(maxWidth: 560)
        .barGlass(RoundedRectangle(cornerRadius: 24, style: .continuous))
        .contentShape(Rectangle())
        .onTapGesture {} // between the buttons: not the picture's
        .quarterTurned(turned, room: turned ? CGSize(width: min(520, (typing ? 0.5 : 1) * viewport.height - 16), height: viewport.width - 16) : nil)
        .padding(.horizontal, 8)
        .padding(.bottom, 2)
        .fixedSize(horizontal: false, vertical: true)
        .animation(Bounce.panel, value: what) // from one to another it grows or shrinks
        .transition(.panel)
    }

    /// Everything with no button in the row, as compact icon tiles in a 4-column grid.
    private var morePanel: some View {
        let items = remoteDesktop ? otherItems : StreamBarItem.more(otherItems)
        let grid = LazyVGrid(columns: columns, spacing: 8) {
            ForEach(items) { item in
                moreRow(item)
            }
            Button(action: customize) {
                PanelTile(symbol: "slider.horizontal.3", name: say("定制工具栏", "Customize"))
            }
            .modifier(NativeTileButtonStyle(on: false))
        }
        let rows = CGFloat((items.count + 1 + 3) / 4)
        return VStack(spacing: 8) {
            if turned || rows <= 4 {
                grid
            } else {
                ScrollView { grid }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(height: min(rows * 78, max(235, viewport.height * 0.65)))
            }
        }
        .environment(\.colorScheme, .dark)
    }

    @ViewBuilder
    private func moreRow(_ item: StreamBarItem) -> some View {
        switch item {
        case .display: doRow(item) { panel = .display }
        case .mouse:
            Button {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                over = nil
                panel = .mouse
            } label: {
                PanelTile(
                    symbol: controlMode.symbol,
                    name: controlMode.title
                )
            }
            .modifier(NativeTileButtonStyle(on: false))
        case .keys: doRow(item) { panel = .keys }
        case .keyboard: doRow(item) { typing = true }
        case .enter: doRow(item) { key("enter", []) }
        case .rightClick: doRow(item, rightClick)
        default: extraRow(item)
        }
    }

    private func doRow(_ item: StreamBarItem, _ perform: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            over = nil
            perform()
        } label: {
            PanelTile(symbol: item.symbol(os: os), name: item.title)
        }
        .modifier(NativeTileButtonStyle(on: false))
    }

    // MARK: - 定制工具栏

    private var customPanel: some View {
        let shown = shownItems
        return VStack(spacing: 6) {
            HStack {
                Button(say("恢复默认", "Reset")) { picked = nil; change { $0 = .standard } }.panelButtonStyle()
                Spacer()
                Button(say("完成", "Done")) { over = nil }.fontWeight(.semibold).panelButtonStyle()
            }
            Text(otherItems.isEmpty ? say("全部工具均已添加至工具栏", "All tools are on the toolbar") : say("轻点工具将其添加到工具栏", "Tap a tool to add it to the toolbar"))
                .font(.footnote).foregroundStyle(Color.white.opacity(0.65)).frame(maxWidth: .infinity, alignment: .leading)
            LazyVGrid(columns: columns, spacing: 8) {
                ForEach(otherItems) { item in
                    Button { change { $0.append(item) } } label: {
                        PanelTile(symbol: item.symbol(os: os), name: item.title)
                            .overlay(alignment: .topTrailing) {
                                Image(systemName: "plus.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .green)
                                    .font(.system(size: 18)).padding(5)
                            }
                    }
                    .buttonStyle(.bouncy)
                    .accessibilityLabel("添加\(item.title)")
                }
            }
            Divider().overlay(Color.white.opacity(0.2))
            Group {
                if let p = picked, shown.contains(p) {
                    HStack(spacing: 8) {
                        customAction(say("左移", "Left")) { move(p, -1) }.disabled(p == shown.first)
                        customAction(say("右移", "Right")) { move(p, 1) }.disabled(p == shown.last)
                        customAction(say("移除", "Remove"), tint: Color(red: 1, green: 0.54, blue: 0.5)) { take(p) }
                    }
                } else {
                    Text(say("按住拖动调整顺序，或轻点工具移动与移除", "Drag to reorder, or tap a tool to move or remove it"))
                        .font(.footnote).foregroundStyle(Color.white.opacity(0.65)).multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: .infinity, minHeight: 44)
        }
    }

    private func customAction(_ name: String, tint: Color = .white, on: Bool = false, _ f: @escaping () -> Void) -> some View {
        Button(action: f) {
            Text(name).font(.subheadline).lineLimit(1).minimumScaleFactor(0.65).frame(maxWidth: .infinity, minHeight: 44)
                .background(on ? Color.accentColor : Color.white.opacity(0.16), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .contentShape(Rectangle())
        }
        .buttonStyle(CustomActionStyle(tint: tint))
    }

    private func take(_ item: StreamBarItem) {
        if picked == item { picked = nil }
        change { $0.hide(item) }
    }

    /// The row while it is changed: 返回 and 更多 stay, the others are tapped, dragged or taken away.
    private var customRow: some View {
        GeometryReader { g in
            let items = shownItems
            let room = g.size.width - 84
            let w = max(46, room / CGFloat(max(items.count, 1)))
            let swiped = w * CGFloat(items.count) > room + 1
            HStack(spacing: 0) {
                BarIcon(symbol: "chevron.left").named("返回").frame(width: 42).opacity(0.4).accessibilityHidden(true)
                BarIcon(symbol: "square.grid.2x2").named(say("更多", "More")).frame(width: 42).opacity(0.4).accessibilityHidden(true)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 0) {
                        ForEach(Array(items.enumerated()), id: \.element) { i, item in customButton(item, at: i, of: items.count, width: w) }
                    }
                    .contentShape(Rectangle())
                    // On the row, measured in what stays put: a button that changes places takes its own
                    // measure along, and went back and forth. Dragged at once; held first only where a
                    // drag swipes the row.
                    .gesture(DragGesture(minimumDistance: 6, coordinateSpace: .named(BarDrag.space))
                        .updating($dragging) { _, on, _ in on = true }
                        .onChanged { drag(from: $0.startLocation.x, to: $0.location.x, width: w) }, isEnabled: !swiped)
                    .gesture(HoldAndDrag(on: swiped, space: BarDrag.space) { drag(from: $0, to: $0, width: w) } ended: { letGo() })
                }
                .coordinateSpace(.named(BarDrag.space))
                .scrollPosition($rowScroll)
                .scrollDisabled(!swiped || held != nil)
                .onScrollGeometryChange(for: CGFloat.self) { $0.contentOffset.x } action: { _, x in
                    drag.scrolled = x
                    settle(width: w)
                }
                // Held at an end of the row, it brings the rest along.
                .task(id: held) {
                    while held != nil, !Task.isCancelled {
                        if let x = drag.scroll(room: room, content: w * CGFloat(items.count)) { rowScroll.scrollTo(x: x) }
                        try? await Task.sleep(for: .milliseconds(16))
                    }
                }
            }
            .frame(height: g.size.height)
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 6)
        .frame(height: streamRowHeight)
        .barGlass(Capsule())
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .onChange(of: dragging) { _, on in
            if !on { letGo() }
        }
    }

    private func letGo() { withAnimation(.easeOut(duration: 0.15)) { held = nil } }

    private func drag(from start: CGFloat, to x: CGFloat, width: CGFloat) {
        if held == nil {
            let items = shownItems
            let i = drag.pickUp(at: start, width: width)
            guard items.indices.contains(i) else { return }
            held = items[i]
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        }
        drag.finger = x
        settle(width: width)
    }

    /// Puts the held button where it is over.
    private func settle(width: CGFloat) {
        let items = shownItems
        guard let held, let i = items.firstIndex(of: held) else { return }
        let to = drag.place(from: i, count: items.count, width: width)
        if to != i { move(held, to - i) }
    }

    private func customButton(_ item: StreamBarItem, at i: Int, of count: Int, width: CGFloat) -> some View {
        Group {
            if item == .apps { appFace() } else { BarIcon(symbol: item.symbol(os: os)) }
        }
        .named(item.title)
        .frame(width: width, height: streamRowHeight - 4)
        .background(picked == item ? Color.accentColor : held == item ? Color.white.opacity(0.2) : .clear, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(item.title)
        .accessibilityAddTraits(picked == item ? [.isButton, .isSelected] : .isButton)
        .onTapGesture { picked = picked == item ? nil : item }
        .overlay(alignment: .topTrailing) {
            Button { take(item) } label: {
                Image(systemName: "minus.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .red)
                    .font(.system(size: 16)).frame(width: 20, height: 20, alignment: .topTrailing).contentShape(Rectangle())
            }
            .buttonStyle(.bouncyIcon)
            .accessibilityLabel("移除\(item.title)")
        }
        .accessibilityElement(children: .contain)
        // Under the finger, at once; the others make room.
        .offset(x: held == item ? drag.offset(at: i, count: count, width: width) : 0)
        .transaction { if held == item { $0.animation = nil } }
        .zIndex(held == item ? 1 : 0)
    }

    @ViewBuilder
    private func button(_ item: StreamBarItem) -> some View {
        switch item {
        case .display: tab(.display, item.symbol, item.title).named(item.title)
        case .mouse: tab(.mouse, controlMode.symbol, controlMode.title, name: controlMode.title).named(controlMode.title)
        case .keys: tab(.keys, item.symbol(os: os), "按键", name: item.title).named(item.title)
        case .keyboard:
            Button {
                typing.toggle()
            } label: {
                BarIcon(symbol: typing ? "keyboard.chevron.compact.down" : "keyboard")
            }
            .glassButtonStyle()
            .buttonBorderShape(.circle)
            .accessibilityLabel(typing ? "收起键盘" : "打开键盘")
            .named(typing ? say("收起", "Hide") : item.title)
        case .enter: action("return", item.title) { key("enter", []) }
        case .rightClick: action("contextualmenu.and.cursorarrow", item.title, rightClick)
        default: extraButton(item)
        }
    }

    private func tab(_ p: StreamPanel, _ symbol: String, _ label: String, name: String? = nil) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            over = nil
            if panel == p {
                panel = nil
            } else {
                panel = p
            }
        } label: {
            BarIcon(symbol: symbol, on: panel == p)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel(label)
        .accessibilityAddTraits(panel == p ? .isSelected : [])
    }

    // 鼠标 (whole desktop): a cursor moved like a trackpad, taps where the finger is, or a floating
    // virtual joystick; and the clicks a single tap can't give.
    private var mousePanel: some View {
        let actionBinding = joystickAction ?? Binding(
            get: { JoystickAction(rawValue: joystickActionRaw) ?? .dual },
            set: { joystickActionRaw = $0.rawValue }
        )
        let leftKeysBinding = leftStickKeys ?? Binding(
            get: { LeftStickKeys(rawValue: leftKeysRaw) ?? .wasd },
            set: { leftKeysRaw = $0.rawValue }
        )
        let speedBinding = joystickSpeed ?? Binding(
            get: { JoystickSpeed(rawValue: joystickSpeedRaw) ?? .normal },
            set: { joystickSpeedRaw = $0.rawValue }
        )
        let action = actionBinding.wrappedValue
        return VStack(spacing: 6) {
            segments(say("触控模式", "Touch mode"), ControlMode.allCases, $controlMode) { $0.title }
            if controlMode == .joystick {
                segments(
                    say("摇杆布局", "Layout"),
                    JoystickAction.allCases,
                    actionBinding
                ) { $0.title }
                if action == .dual {
                    segments(
                        say("左摇杆按键", "Left stick keys"),
                        LeftStickKeys.allCases,
                        leftKeysBinding
                    ) { $0.title }
                    DualStickEditor(landscape: sidebarRoom != nil)
                        .id(sidebarRoom != nil)
                }
                if action.hasRightStick {
                    segments(
                        say("指针速度", "Pointer speed"),
                        JoystickSpeed.allCases,
                        speedBinding
                    ) { $0.title }
                }
            }
            panelRow("contextualmenu.and.cursorarrow", say("右键", "Right click")) { rightClick() }
            Divider().padding(.leading, 40)
            panelRow("cursorarrow.click.2", say("双击", "Double click")) { doubleClick() }
            if let wheel {
                Divider().padding(.leading, 40)
                HStack {
                    panelRow("arrow.up", say("向上滚动", "Scroll up")) { wheel(-3) }
                    panelRow("arrow.down", say("向下滚动", "Scroll down")) { wheel(3) }
                }
            }
            Text(controlMode.hint(action: action))
                .font(.footnote).foregroundStyle(Color.white.opacity(0.65)).padding(.top, 4)
        }
    }

    /// The connected computer's own keys: ⌘ on a Mac, Ctrl on a PC.
    private var keys: [StreamKey] { StreamKey.all(os: os) + extraKeys }

    // 快捷键: single horizontal scrollable row of native buttons, stays open so keys can be pressed one after another.
    private var keysPanel: some View {
        HStack(spacing: 8) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    if let enterPassword {
                        Button(action: enterPassword) {
                            Label(say("锁屏密码", "Password"), systemImage: "key")
                                .font(.subheadline.weight(.medium)).lineLimit(1)
                        }
                        .modifier(NativeToggleButtonStyle(on: false))
                        .buttonBorderShape(.capsule)
                    }
                    ForEach(keys, id: \.label) { k in
                        let held = k.isCommand && command
                        Button { press(k) } label: {
                            Text(k.label)
                                .font(.subheadline.weight(.medium))
                                .lineLimit(1)
                                .frame(minWidth: 32, minHeight: 24)
                        }
                        .modifier(NativeToggleButtonStyle(on: held))
                        .buttonBorderShape(.capsule)
                        .accessibilityLabel(k.label == "⌘" ? "Command" : k.label)
                        .accessibilityAddTraits(held ? .isSelected : [])
                    }
                }
                .padding(.vertical, 2)
                .scrollTargetLayout()
            }
            .scrollTargetBehavior(.viewAligned)
            PanelCloseButton(action: close)
        }
    }

    /// The row while typing, unless 快捷键 have a button of their own: the keys, and 收起.
    private var typingRow: some View {
        HStack(spacing: 0) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 0) { keyChips }.padding(.horizontal, 10)
            }
            Divider().frame(height: 22)
            Button { typing = false } label: { BarIcon(symbol: "keyboard.chevron.compact.down").quarterTurned(turned) }
                .buttonStyle(.plain)
                .padding(.horizontal, 8)
                .accessibilityLabel("收起键盘")
        }
        .foregroundStyle(.white)
        .frame(height: turned ? 60 : 48)
        .clipShape(Capsule())
        .environment(\.inGlassBar, true)
        .barGlass(Capsule())
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
    }

    @ViewBuilder
    private var keyChips: some View {
        ForEach(keys, id: \.label) { k in
            let held = k.isCommand && command
            chip(k.label, selected: held) { press(k) }
                .background(held ? Color.accentColor : .clear, in: Capsule())
                .accessibilityLabel(k.label == "⌘" ? "Command" : k.label)
                .accessibilityAddTraits(held ? .isSelected : [])
        }
    }
    private func chip(_ title: String, selected: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            action()
        } label: {
            Text(title)
                .font(.system(.subheadline, design: .rounded).weight(.semibold))
                .padding(.horizontal, 6)
                .quarterTurned(turned)
                .frame(minWidth: 34, minHeight: 34)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain) // typed on: it stays put
        .buttonBorderShape(.capsule)
        .tint(selected ? .accentColor : .white)
    }

    /// ⌘ goes down for the next key, or up again.
    private func press(_ k: StreamKey) {
        if k.isCommand { command.toggle() } else { key(k.name, k.modifiers) }
    }
}

extension View {
    /// The control row's one glass capsule, and its panels'.
    @ViewBuilder
    func barGlass(_ shape: some Shape) -> some View {
        if #available(iOS 26.0, *) {
            glassEffect(.regular, in: shape)
        } else {
            background(.ultraThinMaterial, in: shape)
        }
    }
}

private extension View {
    /// A control of the bottom row with its name under it, so the row reads without guessing.
    func named(_ name: String) -> some View { modifier(Named(name: name)) }
}

/// What was on the screen before a switch, until the next picture fades in over it.
private struct Before: UIViewRepresentable {
    let picture: Picture

    func makeUIView(context: Context) -> UIView {
        let v = UIView()
        v.backgroundColor = .black
        v.layer.contentsGravity = .resizeAspect
        v.layer.contents = picture.contents
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: UIView, context: Context) {}
}

/// Its content once it has been there for `at` seconds.
private struct Waiting<Content: View>: View {
    let at: Double
    @ViewBuilder let content: Content
    @State private var due = false

    var body: some View {
        ZStack { if at == 0 || due { content } }
            .task {
                try? await Task.sleep(for: .seconds(at))
                due = true
            }
    }
}

private struct Named: ViewModifier {
    let name: String
    @Environment(\.barTurned) private var turned
    @Environment(\.streamSidebarRoom) private var sidebarRoom

    func body(content: Content) -> some View {
        VStack(spacing: sidebarRoom != nil ? 1 : -3) {
            content
            Text(name)
                .font(.system(size: 9.5, weight: .medium))
                .foregroundStyle(Color.white.opacity(0.75))
                .lineLimit(1)
                .fixedSize()
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
        .quarterTurned(turned)
        .frame(maxWidth: .infinity)
    }
}

/// 左移, 右移 and 去掉: greyed where there is nowhere to go.
private struct CustomActionStyle: ButtonStyle {
    let tint: Color
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label.foregroundStyle(tint).opacity(enabled ? (configuration.isPressed ? 0.6 : 1) : 0.4)
    }
}

/// The desktop remains interactive. Dictation only changes this phone's draft.
private struct SkydiveBar: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var mic: LiveMicrophone
    @Binding var askMic: Bool
    @Environment(\.scenePhase) private var scene
    @StateObject private var voice = VoiceInput()
    @State private var draft = ""
    @State private var notice = ""
    @State private var busy = ""
    @State private var pressed: Date?
    @FocusState private var editing: Bool
    let close: () -> Void

    var body: some View {
        VStack(spacing: 4) {
            HStack(spacing: 10) {
                Button(action: close) { Image(systemName: "xmark").frame(width: 36, height: 40) }
                    .accessibilityLabel("收起 Skydive 控制栏，任务继续")
                Button("Skydive") { run("open") }
                    .font(.subheadline.bold()).disabled(!busy.isEmpty)
                    .accessibilityLabel("唤起 Skydive")
                Text(notice).font(.caption).lineLimit(3).frame(maxWidth: .infinity, alignment: .leading)
                Button("停止") {
                    editing = false
                    voice.cancel()
                    run("stop")
                }
                .buttonStyle(.borderedProminent).tint(.red).disabled(busy == "stop")
                .accessibilityLabel("停止 Skydive 任务")
            }
            HStack(spacing: 10) {
                TextField("给 Skydive 的指令", text: $draft, axis: .vertical)
                    .lineLimit(1...3).textFieldStyle(.roundedBorder).focused($editing)
                    .disabled(busy == "send")
                if !mic.active {
                    Image(systemName: pressed == nil ? "mic.fill" : "waveform")
                        .frame(width: 44, height: 44)
                        .background(pressed == nil ? Color.gray.opacity(0.35) : Color.red, in: Circle())
                        .gesture(DragGesture(minimumDistance: 0)
                            .onChanged { _ in
                                guard pressed == nil, voice.phase == .idle else { return }
                                pressed = Date()
                                notice = "松开转文字"
                                voice.start(model)
                            }
                            .onEnded { _ in
                                guard pressed != nil else { return }
                                pressed = nil
                                if case .recording = voice.phase {
                                    voice.send(to: .draft, core: model.core)
                                } else if voice.phase == .idle {
                                    voice.cancel()
                                    notice = "按住听写，松开转文字"
                                }
                            })
                        .accessibilityLabel("按住听写，松开转文字")
                        .accessibilityAddTraits(.isButton)
                        .accessibilityAction {
                            if case .recording = voice.phase { voice.send(to: .draft, core: model.core) }
                            else { voice.start(model) }
                        }
                }
                Button("发送") { editing = false; run("send") }
                    .buttonStyle(.borderedProminent)
                    .disabled(!busy.isEmpty || voice.phase != .idle || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(.horizontal, 12).padding(.bottom, 6)
        .onAppear { run("open") }
        .onDisappear { voice.cancel() }
        .onChange(of: scene) { _, phase in
            if phase == .background { pressed = nil; voice.cancel() }
        }
        .onChange(of: voice.heard) { _, words in
            if case .recording = voice.phase, !words.isEmpty { notice = words }
        }
        .onChange(of: voice.phase) { _, phase in
            switch phase {
            case .working(let message): notice = message
            case .typed(let words):
                draft += (draft.isEmpty ? "" : " ") + words
                notice = "核对后发送"
                voice.cancel()
            case .failed(let message, _):
                notice = message
                voice.cancel()
            default: break
            }
        }
    }

    private func run(_ action: String) {
        guard let core = model.core else { notice = "还没有连接电脑"; return }
        let text = action == "send" ? draft : ""
        busy = action
        notice = action == "open" ? "正在唤起…" : action == "stop" ? "正在停止…" : "正在发送…"
        Task {
            do {
                try await Task.detached { try core.skydive(action, text: text) }.value
                if action == "send", draft == text { draft = "" }
                guard busy == action else { return }
                notice = action == "open" ? "按住麦克风听写" : action == "stop" ? "已请求停止，请确认桌面" : "已发送"
            } catch {
                guard busy == action else { return }
                notice = error.localizedDescription
            }
            busy = ""
        }
    }
}

/// The lower desktop owns its frame sink and input connection. Window IDs
/// (including the main display ID) are only unique within one host.
private struct ComputerPane: View {
    @ObservedObject var peer: AppModel
    @ObservedObject var session: StreamSession
    @Binding var active: Bool
    @Binding var typing: Bool
    let close: () -> Void

    var body: some View {
        let locked = peer.snapshot?.host.screenLocked == true
        let live = peer.connection.answers && !locked
        ZStack(alignment: .topTrailing) {
            RemoteScreen(session: session, pointerPicture: peer.pointerPicture)
                .allowsHitTesting(live && session.hasPicture)
            if active, live, session.hasPicture, session.controlMode == .joystick {
                sessionJoystick(session, visible: peer.pointerVisible)
            }
            if !live || !session.hasPicture {
                ZStack {
                    Color.black
                    if !peer.connection.answers { Text("连接已断开") }
                    else if locked { Text("电脑已锁定，请切换到这台电脑解锁") }
                    else { ProgressView().tint(.white) }
                }
            }
            HStack {
                Text(peer.connection.host.hostname).font(.caption.weight(.medium)).lineLimit(1)
                Button(action: close) { Image(systemName: "xmark").frame(width: 28, height: 28) }
                    .accessibilityLabel("关闭下半屏")
            }
            .padding(.leading, 10).background(.ultraThinMaterial, in: Capsule()).padding(6)
        }
        .clipped()
        .overlay { Rectangle().strokeBorder(active ? Color.accentColor : .clear, lineWidth: 2).allowsHitTesting(false) }
        .simultaneousGesture(TapGesture().onEnded { if live { active = true } })
        .onChange(of: peer.textBoxClicked.count) { _, _ in
            if active && live {
                typing = true
                session.textFocusTick &+= 1
            }
        }
        .onChange(of: locked) { was, now in if was && !now { session.resume() } }
    }
}

@MainActor
private func sessionJoystick(_ s: StreamSession, visible: Bool) -> some View {
    let b = s.liveWindow.bounds
    let aspect = b.width > 0 && b.height > 0 ? CGFloat(b.width / b.height) : 1
    return GamePad(session: s, pointerVisible: visible) { turned, game in
        JoystickOverlay(
            turned: turned,
            aspect: aspect,
            action: s.joystickAction,
            leftKeys: Binding(get: { s.leftStickKeys }, set: { s.leftStickKeys = $0 }),
            speed: s.joystickSpeed,
            cursor: { s.cursor },
            onCursorMove: { p, dragging in
                s.cursor = p
                if dragging { s.mouseDrag(to: p) } else { s.mouseMove(to: p) }
            },
            onLeftClick: { s.click(at: s.cursor, button: 0) },
            onRightClick: { s.click(at: s.cursor, button: 1) },
            onDragBegin: { s.mouseDown(at: $0) },
            onDragEnd: { s.mouseUp(at: $0) },
            onScroll: { dy in s.scroll(at: s.cursor, dx: 0, dy: dy) },
            onKeyDown: { k, rep in
                if !game { s.keyHold(k, down: true, isRepeat: rep) }
                else if !rep { s.gamePress(k, down: true) }
            },
            onKeyUp: { k in
                if game { s.gamePress(k, down: false) } else { s.keyHold(k, down: false) }
            }
        )
    }
}
