import AVKit
import CoreMedia
import UIKit

/// 画中画: the computer's picture in the system's small window, over other apps. The Android app
/// has the same (PictureInPicture.kt).
///
/// What the system shows there is a layer of video samples. One lies under the picture on screen
/// (RemoteScreenUIView), with a picture now and then to start from; while the window is up it gets
/// every one.
@MainActor
final class StreamPip: NSObject {
    static let supported = AVPictureInPictureController.isPictureInPictureSupported()
    /// UserDefaults key for automatically starting PiP when leaving the app.
    nonisolated static let autoKey = "streamAutoPip"
    /// As many pixels across as the small window needs.
    nonisolated static let maxWidth = 1280

    let layer = AVSampleBufferDisplayLayer()
    private(set) var on = false
    private(set) var enabled: Bool
    /// The app is in the background, or hasn't come back from it yet.
    private(set) var away = false
    /// The small window opened or closed.
    var changed: (() -> Void)?
    /// It closed, or never opened, with the app in the background: nobody watches any more.
    var left: (() -> Void)?
    /// The phone was locked (true) or unlocked with the small window up.
    var locked: ((Bool) -> Void)?

    private(set) var controller: AVPictureInPictureController?
    private var opening: Task<Void, Never>? // or closing: see wait
    /// Its button that brings the app back was tapped.
    private var returning = false
    /// How long coming back to the app may take, in seconds.
    var patience = 4.0
    private var last: Picture?
    private var feed = PipFeed()
    private var format: CMVideoFormatDescription?
    private var watches: [NSObjectProtocol] = []

    init(enabled: Bool = UserDefaults.standard.object(forKey: StreamPip.autoKey) as? Bool ?? true) {
        self.enabled = enabled
        super.init()
        layer.videoGravity = .resizeAspect
        for (name, lock) in [(UIApplication.protectedDataWillBecomeUnavailableNotification, true), (UIApplication.protectedDataDidBecomeAvailableNotification, false)] {
            watches.append(NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self, self.on, self.away else { return }
                    self.locked?(lock)
                }
            })
        }
    }

    deinit { watches.forEach(NotificationCenter.default.removeObserver) }

    // MARK: - Opening and closing

    /// From the first picture on, leaving the app opens the small window too (unless turned off).
    private func prepare() {
        guard enabled, controller == nil else { return }
        useAudio()
        let c = AVPictureInPictureController(contentSource: .init(sampleBufferDisplayLayer: layer, playbackDelegate: self))
        c.delegate = self
        c.requiresLinearPlayback = true // live: nothing to skip to
        c.canStartPictureInPictureAutomaticallyFromInline = true
        controller = c
    }

    /// The system opens the window only for an app that plays: with 声音 off nothing else says so.
    private func useAudio() {
        let s = AVAudioSession.sharedInstance()
        guard s.category != .playback, s.category != .playAndRecord, s.category != .record else { return }
        try? s.setCategory(.playback, options: .mixWithOthers)
    }

    func toggle() {
        guard enabled, let controller else { return } // no picture yet
        if on { return controller.stopPictureInPicture() }
        useAudio()
        try? AVAudioSession.sharedInstance().setActive(true)
        if let last { enqueue(last) }
        controller.startPictureInPicture()
    }

    /// Detach the source too: a pending system transition can outlive the setting change.
    func setEnabled(_ value: Bool) {
        guard enabled != value else { return }
        enabled = value
        guard !value else { return }
        let leaving = away && (on || opening != nil)
        away = false
        opening?.cancel()
        opening = nil
        returning = false
        if let old = controller {
            controller = nil
            old.canStartPictureInPictureAutomaticallyFromInline = false
            old.delegate = nil
            old.stopPictureInPicture()
            old.contentSource = nil
        }
        last = nil
        format = nil
        feed = PipFeed()
        layer.sampleBufferRenderer.flush(removingDisplayedImage: true, completionHandler: nil)
        set(false)
        if leaving { left?() }
    }

    /// The app goes to the background: whether the picture goes on in the small window. That may
    /// take a moment to open; `left` says when it didn't.
    func goesOn() -> Bool {
        guard enabled else { return false }
        away = true
        returning = false // 恢复 was tapped, then the app left while the window was still closing
        if on || opening != nil { return true }
        guard let controller, controller.isPictureInPicturePossible else { return false }
        wait(1.5)
        return true
    }

    /// Neither the small window nor the app in front by then: nobody watches.
    private func wait(_ seconds: Double) {
        opening?.cancel()
        opening = Task { [weak self] in
            try? await Task.sleep(for: .seconds(seconds))
            guard let self, !Task.isCancelled else { return }
            self.opening = nil
            if !self.on, self.away { self.left?() }
        }
    }

    /// The app is in front again: the picture goes back to its place.
    func cameBack() {
        guard away else { return }
        away = false
        returning = false
        opening?.cancel()
        opening = nil
        if on { controller?.stopPictureInPicture() }
    }

    // MARK: - Pictures

    func show(_ picture: Picture) {
        guard enabled else { return }
        last = picture
        prepare()
        if feed.take(size: picture.size, at: CACurrentMediaTime(), on: on) { enqueue(picture) }
    }

    private func enqueue(_ picture: Picture) {
        guard let buffer = picture.pixels() else { return }
        if format.map({ !CMVideoFormatDescriptionMatchesImageBuffer($0, imageBuffer: buffer) }) ?? true {
            format = nil
            CMVideoFormatDescriptionCreateForImageBuffer(allocator: nil, imageBuffer: buffer, formatDescriptionOut: &format)
        }
        guard let format else { return }
        var timing = CMSampleTimingInfo(duration: .invalid, presentationTimeStamp: CMClockGetTime(CMClockGetHostTimeClock()), decodeTimeStamp: .invalid)
        var made: CMSampleBuffer?
        CMSampleBufferCreateReadyWithImageBuffer(allocator: nil, imageBuffer: buffer, formatDescription: format, sampleTiming: &timing, sampleBufferOut: &made)
        guard let sample = made else { return }
        if let all = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: true) as? [NSMutableDictionary] {
            all.first?[kCMSampleAttachmentKey_DisplayImmediately] = true
        }
        let r = layer.sampleBufferRenderer
        if r.status == .failed || r.requiresFlushToResumeDecoding { r.flush() }
        r.enqueue(sample)
    }

    private func set(_ now: Bool) {
        guard on != now else { return }
        on = now
        changed?()
    }

    // MARK: - What the system says

    func opens() {
        guard enabled else { return }
        opening?.cancel()
        opening = nil
        returning = false
        if let last { enqueue(last) } // a still screen sends no other
        set(true)
    }

    func returns() { returning = true }

    func closed() {
        set(false)
        guard away else { return }
        // Coming back to the app takes a moment, and may not happen: it can be left again on the way.
        if returning { wait(patience) } else { left?() }
    }
}

/// Which pictures the small window's layer gets while it isn't up: one now and then, and each new shape.
struct PipFeed {
    private var size = CGSize.zero
    private var at: CFTimeInterval = 0

    mutating func take(size now: CGSize, at time: CFTimeInterval, on: Bool) -> Bool {
        guard on || now != size || time - at >= 1 else { return false }
        size = now
        at = time
        return true
    }
}

extension StreamPip: @preconcurrency AVPictureInPictureControllerDelegate {
    func pictureInPictureControllerWillStartPictureInPicture(_ c: AVPictureInPictureController) {
        guard c === controller, enabled else { return c.stopPictureInPicture() }
        opens()
    }

    func pictureInPictureController(_ c: AVPictureInPictureController, failedToStartPictureInPictureWithError error: Error) {
        guard c === controller else { return }
        NSLog("[pip] %@", error.localizedDescription)
        set(false)
        if away { left?() }
    }

    func pictureInPictureController(_ c: AVPictureInPictureController, restoreUserInterfaceForPictureInPictureStopWithCompletionHandler done: @escaping (Bool) -> Void) {
        guard c === controller else { return done(false) }
        returns()
        done(true) // the remote screen is still there
    }

    func pictureInPictureControllerDidStopPictureInPicture(_ c: AVPictureInPictureController) {
        if c === controller { closed() }
    }
}

extension StreamPip: AVPictureInPictureSampleBufferPlaybackDelegate {
    /// What the computer shows can't be paused.
    nonisolated func pictureInPictureController(_ c: AVPictureInPictureController, setPlaying playing: Bool) {
        DispatchQueue.main.async { c.invalidatePlaybackState() }
    }

    nonisolated func pictureInPictureControllerTimeRangeForPlayback(_ c: AVPictureInPictureController) -> CMTimeRange {
        CMTimeRange(start: .negativeInfinity, duration: .positiveInfinity) // live
    }

    nonisolated func pictureInPictureControllerIsPlaybackPaused(_ c: AVPictureInPictureController) -> Bool { false }

    nonisolated func pictureInPictureController(_ c: AVPictureInPictureController, didTransitionToRenderSize size: CMVideoDimensions) {}

    nonisolated func pictureInPictureController(_ c: AVPictureInPictureController, skipByInterval interval: CMTime, completion: @escaping () -> Void) { completion() }
}
