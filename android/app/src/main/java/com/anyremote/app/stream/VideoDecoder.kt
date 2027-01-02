package com.anyremote.app.stream

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaCodec
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Process
import android.os.SystemClock
import android.util.Log
import android.view.Surface
import mobilecore.FrameSink

/// Takes a window's pictures from the core and puts them on a surface: HEVC and H.264 through the
/// phone's hardware decoder, JPEG (older computers) as bitmaps. Called on the core's goroutine.
class VideoDecoder(
    private val onSize: (width: Int, height: Int) -> Unit,
    private val onJpeg: (Bitmap) -> Unit,
    private val onBroken: () -> Unit, // a picture couldn't be decoded: ask for a keyframe
    private val onFrameRendered: (() -> Unit)? = null,
) : FrameSink {
    private data class QueuedFrame(val mime: String, val w: Int, val h: Int, val data: ByteArray, val isKey: Boolean)

    private val lock = Object()
    private val queueLock = Object()
    private val pending = ArrayDeque<QueuedFrame>()
    private var savedKey: QueuedFrame? = null
    private var hasSurface = false
    private var waitingForKeyframe = true
    private var lastKeyframeReqMs = 0L
    private var retryScheduled = false
    private val retryHandler = android.os.Handler(android.os.Looper.getMainLooper())
    private val retryTask = Runnable {
        synchronized(queueLock) { retryScheduled = false }
        if (!closed) requestKeyframeThrottled()
    }
    private var feeder: Thread? = null
    @Volatile private var closed = false

    private var surface: Surface? = null
    private var codec: MediaCodec? = null
    private var mime = ""
    private var width = 0
    private var height = 0
    private var drain: Thread? = null
    private var pts = 0L

    private val fpsLock = Object()
    private var fpsWindowStartNs = 0L
    private var fpsFrames = 0

    private fun noteRenderedFrame() {
        val nowNs = SystemClock.elapsedRealtimeNanos()
        synchronized(fpsLock) {
            lastRenderedAtNs = nowNs
            if (fpsWindowStartNs == 0L) {
                fpsWindowStartNs = nowNs
                fpsFrames = 1
            } else {
                fpsFrames += 1
                val elapsedNs = nowNs - fpsWindowStartNs
                if (elapsedNs >= 500_000_000L) {
                    measuredDecodedFps = fpsFrames * 1_000_000_000.0 / elapsedNs.toDouble()
                    fpsWindowStartNs = nowNs
                    fpsFrames = 0
                }
            }
        }
        onFrameRendered?.invoke()
    }

    private fun requestKeyframeThrottled() {
        if (closed) return
        val now = SystemClock.elapsedRealtime()
        var deferMs = 0L
        val allow = synchronized(queueLock) {
            if (!waitingForKeyframe || retryScheduled) {
                false
            } else {
                val wait = KEYFRAME_REQ_INTERVAL_MS - (now - lastKeyframeReqMs)
                if (wait <= 0L) {
                    lastKeyframeReqMs = now
                    true
                } else {
                    retryScheduled = true
                    deferMs = wait
                    false
                }
            }
        }
        if (allow) {
            onBroken()
        } else if (deferMs > 0L) {
            // Static desktops may send nothing else after a failed/dropped frame; defer the
            // keyframe request instead of dropping it inside the throttle window.
            retryHandler.postDelayed(retryTask, deferMs)
        }
    }

    private fun ensureFeederLocked() {
        if (feeder != null || closed) return
        feeder = Thread {
            runCatching { Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_DISPLAY) }
            while (!closed && !Thread.currentThread().isInterrupted) {
                val item = synchronized(queueLock) {
                    while (pending.isEmpty() && !closed) {
                        try {
                            queueLock.wait()
                        } catch (_: InterruptedException) {
                            return@Thread
                        }
                    }
                    if (closed) null else pending.removeFirst()
                } ?: break
                decode(item.mime, item.w, item.h, item.data, item.isKey)
            }
        }.apply {
            name = "anyremote-video-in"
            start()
        }
    }

    fun attach(s: Surface?) {
        synchronized(lock) {
            if (s === surface) return
            release()
            surface = s
        }
        var askKey = false
        synchronized(queueLock) {
            hasSurface = s != null
            pending.clear()
            val key = if (s != null) savedKey else null
            if (key != null) {
                waitingForKeyframe = false
                pending.addLast(key)
                ensureFeederLocked()
                queueLock.notifyAll()
            } else {
                waitingForKeyframe = true
                askKey = s != null
            }
        }
        if (askKey) onBroken() // a fresh surface without a buffered keyframe needs one to start from
    }

    /// The surface goes away: unless another took its place already.
    fun detach(s: Surface?) {
        var detached = false
        synchronized(lock) {
            if (s === surface) {
                release()
                surface = null
                detached = true
            }
        }
        if (detached) {
            synchronized(queueLock) {
                hasSurface = false
                savedKey = null
                pending.clear()
                waitingForKeyframe = true
            }
        }
    }

    fun reset() {
        synchronized(queueLock) {
            savedKey = null
            pending.clear()
            waitingForKeyframe = true
        }
    }

    fun close() {
        closed = true
        synchronized(queueLock) {
            hasSurface = false
            savedKey = null
            pending.clear()
            queueLock.notifyAll()
        }
        feeder?.interrupt()
        feeder = null
        synchronized(lock) {
            release()
            surface = null
        }
    }

    override fun onFrame(windowID: Long, codecId: Long, w: Long, h: Long, seq: Long, data: ByteArray) {
        when (codecId.toInt()) {
            CODEC_JPEG -> BitmapFactory.decodeByteArray(data, 0, data.size)?.let {
                onSize(it.width, it.height)
                onJpeg(it)
                noteRenderedFrame()
            }
            CODEC_H264, CODEC_HEVC -> {
                val hevc = codecId.toInt() == CODEC_HEVC
                val m = if (hevc) MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
                val isKey = isAnnexBKeyframe(data, hevc)
                var needKey = false
                synchronized(queueLock) {
                    if (closed) return
                    when {
                        isKey -> {
                            val frame = QueuedFrame(m, w.toInt(), h.toInt(), data, true)
                            savedKey = frame
                            pending.clear()
                            if (hasSurface) {
                                waitingForKeyframe = false
                                pending.addLast(frame)
                            } else {
                                waitingForKeyframe = true
                            }
                        }
                        waitingForKeyframe -> {
                            if (hasSurface) needKey = true
                            return@synchronized
                        }
                        pending.size >= MAX_PENDING_VIDEO -> {
                            pending.clear()
                            waitingForKeyframe = true
                            needKey = true
                        }
                        else -> pending.addLast(QueuedFrame(m, w.toInt(), h.toInt(), data, false))
                    }
                    if (pending.isNotEmpty()) {
                        ensureFeederLocked()
                        queueLock.notifyAll()
                    }
                }
                if (needKey) requestKeyframeThrottled()
            }
        }
    }

    private fun decode(m: String, w: Int, h: Int, data: ByteArray, isKey: Boolean) {
        synchronized(lock) {
            val s = surface ?: return
            if (codec == null || m != mime || w != width || h != height) {
                release()
                try {
                    fun buildFormat(vendorHints: Boolean) = MediaFormat.createVideoFormat(m, w, h).apply {
                        setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                        setInteger(MediaFormat.KEY_PRIORITY, 0)
                        // Room for a keyframe at the bitrate of a local network.
                        setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, maxOf(1 shl 20, w * h / 2))
                        if (vendorHints) {
                            // Max operating rate boosts VPU clocks so each picture decodes as fast as possible.
                            setInteger(MediaFormat.KEY_OPERATING_RATE, Short.MAX_VALUE.toInt())
                            // Vendor Codec2 / OMX zero-delay hints (Qualcomm, MediaTek, Exynos/Tensor, Unisoc, Kirin)
                            // reduce hardware output reorder buffering to 0 frames on SoCs that ignore KEY_LOW_LATENCY.
                            setInteger("vendor.qti-ext-dec-low-latency.enable", 1)
                            setInteger("vendor.qti-ext-dec-picture-order.enable", 1)
                            setInteger("vendor.mtk-ext-dec-low-latency.enable", 1)
                            setInteger("vendor.mtk.vdec.low.latency", 1)
                            setInteger("vdec-lowlatency", 1)
                            setInteger("vendor.sec-dec-output.delay", 0)
                            setInteger("vendor.rtc-ext-dec-low-latency.enable", 1)
                            setInteger("vendor.hisi-ext-low-latency-video-dec.video-scene-for-low-latency-req", 1)
                            setInteger("vendor.hisi-ext-low-latency-video-dec.video-scene-for-low-latency-rdy", -1)
                            setInteger("vendor.hisi.extra.low-latency.enable", 1)
                        } else {
                            setInteger(MediaFormat.KEY_OPERATING_RATE, 120)
                        }
                    }
                    var c = MediaCodec.createDecoderByType(m)
                    try {
                        c.configure(buildFormat(vendorHints = true), s, null, 0)
                    } catch (_: Exception) {
                        runCatching { c.release() }
                        c = MediaCodec.createDecoderByType(m)
                        c.configure(buildFormat(vendorHints = false), s, null, 0)
                    }
                    c.start()
                    codec = c
                    hardware = isHardware(c)
                    mime = m
                    width = w
                    height = h
                    startDrain(c)
                    Log.i(TAG, "decoder ${c.name} for $m ${w}x$h")
                    onSize(w, h)
                } catch (e: Exception) {
                    Log.w(TAG, "decoder for $m ${w}x$h: $e")
                    release()
                    return
                }
            }
            val c = codec ?: return
            try {
                // Hardware C2 decoders allocate input buffers asynchronously right after start();
                // give a keyframe up to ~250ms instead of dropping the stream's only IDR after 20ms.
                var i = c.dequeueInputBuffer(if (isKey) 25_000 else 20_000)
                if (i < 0 && isKey) {
                    var tries = 0
                    while (i < 0 && tries < 9 && !closed) {
                        tries += 1
                        i = c.dequeueInputBuffer(25_000)
                    }
                }
                if (i < 0) {
                    val keepNewKey = synchronized(queueLock) {
                        if (pending.firstOrNull()?.isKey == true) {
                            true
                        } else {
                            pending.clear()
                            waitingForKeyframe = true
                            false
                        }
                    }
                    if (!keepNewKey) requestKeyframeThrottled() // the decoder is behind: skip to the next keyframe
                    return
                }
                val buf = c.getInputBuffer(i) ?: return
                buf.clear()
                if (data.size > buf.capacity()) {
                    c.queueInputBuffer(i, 0, 0, 0, 0)
                    val keepNewKey = synchronized(queueLock) {
                        if (pending.firstOrNull()?.isKey == true) {
                            true
                        } else {
                            pending.clear()
                            waitingForKeyframe = true
                            false
                        }
                    }
                    if (!keepNewKey) requestKeyframeThrottled()
                    return
                }
                buf.put(data)
                pts += 16_666
                val flags = if (isKey) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0
                c.queueInputBuffer(i, 0, data.size, pts, flags)
                synchronized(queueLock) { if (savedKey?.data === data) savedKey = null }
            } catch (e: Exception) {
                Log.w(TAG, "queue: $e")
                release()
                val keepNewKey = synchronized(queueLock) {
                    if (pending.firstOrNull()?.isKey == true) {
                        true
                    } else {
                        pending.clear()
                        waitingForKeyframe = true
                        false
                    }
                }
                if (!keepNewKey) requestKeyframeThrottled()
            }
        }
    }

    /// Shows the latest decoded picture immediately, dropping stale frames already queued in the
    /// hardware decoder's output ring so bursts after a stall never lag behind real time.
    private fun startDrain(c: MediaCodec) {
        drain = Thread {
            runCatching { Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_DISPLAY) }
            val info = MediaCodec.BufferInfo()
            while (!Thread.currentThread().isInterrupted) {
                var latest = try {
                    c.dequeueOutputBuffer(info, 50_000)
                } catch (_: Exception) {
                    break
                }
                if (latest >= 0) {
                    // Drain any extra already-decoded frames with 0us timeout and render only the newest.
                    while (true) {
                        val next = try {
                            c.dequeueOutputBuffer(info, 0)
                        } catch (_: Exception) {
                            -1
                        }
                        if (next >= 0) {
                            try {
                                c.releaseOutputBuffer(latest, false)
                            } catch (_: Exception) {
                                break
                            }
                            latest = next
                        } else {
                            if (next == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                                val f = try { c.outputFormat } catch (_: Exception) { null }
                                if (f != null) {
                                    val cw = f.getInteger(MediaFormat.KEY_WIDTH)
                                    val ch = f.getInteger(MediaFormat.KEY_HEIGHT)
                                    if (cw > 0 && ch > 0 && (cw != width || ch != height)) onSize(width, height)
                                }
                            }
                            break
                        }
                    }
                    try {
                        c.releaseOutputBuffer(latest, true)
                        noteRenderedFrame()
                    } catch (_: Exception) {
                        break
                    }
                } else if (latest == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    // Stopped meanwhile, for a picture of another size: that one has its own thread.
                    val f = try { c.outputFormat } catch (_: Exception) { break }
                    val cw = f.getInteger(MediaFormat.KEY_WIDTH)
                    val ch = f.getInteger(MediaFormat.KEY_HEIGHT)
                    if (cw > 0 && ch > 0 && (cw != width || ch != height)) onSize(width, height)
                }
            }
        }.apply {
            name = "anyremote-video"
            start()
        }
    }

    private fun release() {
        drain?.interrupt()
        drain = null
        codec?.let {
            try { it.stop() } catch (_: Exception) {}
            try { it.release() } catch (_: Exception) {}
        }
        codec = null
        mime = ""
        width = 0
        height = 0
    }

    companion object {
        private const val TAG = "AnyRemoteVideo"
        private const val MAX_PENDING_VIDEO = 6
        private const val KEYFRAME_REQ_INTERVAL_MS = 380L

        /// Whether the chip decodes the video now on screen; null before any.
        @Volatile var hardware: Boolean? = null
            private set

        @Volatile private var measuredDecodedFps: Double = 0.0
        @Volatile private var lastRenderedAtNs: Long = 0L

        /// Real locally decoded/rendered FPS over the recent window (0 when still).
        fun currentDecodedFps(): Double {
            val last = lastRenderedAtNs
            if (last == 0L || SystemClock.elapsedRealtimeNanos() - last > 1_500_000_000L) return 0.0
            return measuredDecodedFps
        }

        private fun isAnnexBKeyframe(data: ByteArray, hevc: Boolean): Boolean {
            val n = data.size
            var i = 0
            while (i + 3 < n) {
                var start = -1
                if (data[i].toInt() == 0 && data[i + 1].toInt() == 0) {
                    if (data[i + 2].toInt() == 1) {
                        start = i + 3
                    } else if (i + 4 < n && data[i + 2].toInt() == 0 && data[i + 3].toInt() == 1) {
                        start = i + 4
                    }
                }
                if (start in 0 until n) {
                    val b = data[start].toInt() and 0xFF
                    if (hevc) {
                        val t = (b shr 1) and 0x3F
                        if (t in 16..21) return true
                    } else {
                        val t = b and 0x1F
                        if (t == 5) return true
                    }
                    i = start + 1
                } else {
                    i += 1
                }
            }
            return false
        }

        private fun isHardware(c: MediaCodec): Boolean =
            if (android.os.Build.VERSION.SDK_INT >= 29) c.codecInfo.isHardwareAccelerated
            else !c.name.startsWith("OMX.google.") && !c.name.startsWith("c2.android.")

        const val CODEC_JPEG = 1
        const val CODEC_H264 = 2
        const val CODEC_HEVC = 4

        /// Whether the phone decodes pictures this wide (16:10) so many times a second in hardware.
        fun decodes(width: Int, fps: Int, codec: String = preferredCodec()): Boolean = able.getOrPut(Triple(width, fps, codec)) {
            val mime = if (codec == "hevc") MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
            MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.any { c ->
                !c.isEncoder && (android.os.Build.VERSION.SDK_INT < 29 || c.isHardwareAccelerated) &&
                    c.supportedTypes.any { it.equals(mime, true) } &&
                    c.getCapabilitiesForType(mime).videoCapabilities?.areSizeAndRateSupported(width, width * 5 / 8, fps.toDouble()) == true
            }
        }
        private val able = java.util.concurrent.ConcurrentHashMap<Triple<Int, Int, String>, Boolean>()

        fun supportsHevc(): Boolean {
            val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
            val hevc = list.codecInfos.any { !it.isEncoder && it.supportedTypes.any { t -> t.equals(MediaFormat.MIMETYPE_VIDEO_HEVC, true) } }
            return hevc && !android.os.Build.HARDWARE.contains("ranchu")
        }

        /// The video to ask the computer for: HEVC where the phone decodes it in hardware, else H.264.
        fun preferredCodec(): String = if (supportsHevc()) "hevc" else "h264"
    }
}

/// The surface the picture is on, which stays as one window's decoder gives way to another's.
class DecoderScreen {
    private var surface: Surface? = null
    private var decoder: VideoDecoder? = null

    fun show(d: VideoDecoder) {
        decoder = d
        surface?.let { d.attach(it) }
    }

    fun up(s: Surface) {
        surface = s
        decoder?.attach(s)
    }

    fun down(s: Surface) {
        decoder?.detach(s)
        if (surface === s) surface = null
    }
}
