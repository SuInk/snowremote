package com.anyremote.app.stream

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaCodec
import android.media.MediaCodecList
import android.media.MediaFormat
import android.util.Log
import android.view.Surface
import mobilecore.FrameSink

/// Takes a window's pictures from the core and puts them on a surface: HEVC and H.264 through the
/// phone's hardware decoder, JPEG (older computers) as bitmaps. Called on the core's goroutine.
class VideoDecoder(
    private val onSize: (width: Int, height: Int) -> Unit,
    private val onJpeg: (Bitmap) -> Unit,
    private val onBroken: () -> Unit, // a picture couldn't be decoded: ask for a keyframe
) : FrameSink {
    private val lock = Object()
    private var surface: Surface? = null
    private var codec: MediaCodec? = null
    private var mime = ""
    private var width = 0
    private var height = 0
    private var drain: Thread? = null
    private var pts = 0L

    fun attach(s: Surface?) {
        synchronized(lock) {
            if (s === surface) return
            release()
            surface = s
        }
        onBroken() // a fresh surface needs a keyframe to start from
    }

    /// The surface goes away: unless another took its place already.
    fun detach(s: Surface?) = synchronized(lock) {
        if (s === surface) {
            release()
            surface = null
        }
    }

    fun close() = synchronized(lock) {
        release()
        surface = null
    }

    override fun onFrame(windowID: Long, codecId: Long, w: Long, h: Long, seq: Long, data: ByteArray) {
        when (codecId.toInt()) {
            CODEC_JPEG -> BitmapFactory.decodeByteArray(data, 0, data.size)?.let {
                onSize(it.width, it.height)
                onJpeg(it)
            }
            CODEC_H264, CODEC_HEVC -> decode(if (codecId.toInt() == CODEC_HEVC) MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC, w.toInt(), h.toInt(), data)
        }
    }

    private fun decode(m: String, w: Int, h: Int, data: ByteArray) {
        synchronized(lock) {
            val s = surface ?: return
            if (codec == null || m != mime || w != width || h != height) {
                release()
                try {
                    val fmt = MediaFormat.createVideoFormat(m, w, h).apply {
                        setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                        setInteger(MediaFormat.KEY_PRIORITY, 0)
                        // Twice the pictures there are: the chip runs faster and each is done sooner.
                        setInteger(MediaFormat.KEY_OPERATING_RATE, 120)
                        // Room for a keyframe at the bitrate of a local network.
                        setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, maxOf(1 shl 20, w * h / 2))
                    }
                    val c = MediaCodec.createDecoderByType(m)
                    c.configure(fmt, s, null, 0)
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
                val i = c.dequeueInputBuffer(20_000)
                if (i < 0) {
                    onBroken() // the decoder is behind: skip to the next keyframe
                    return
                }
                val buf = c.getInputBuffer(i) ?: return
                buf.clear()
                if (data.size > buf.capacity()) {
                    c.queueInputBuffer(i, 0, 0, 0, 0)
                    onBroken()
                    return
                }
                buf.put(data)
                pts += 16_666
                c.queueInputBuffer(i, 0, data.size, pts, 0)
            } catch (e: Exception) {
                Log.w(TAG, "queue: $e")
                release()
                onBroken()
            }
        }
    }

    /// Shows each picture as soon as it's decoded.
    private fun startDrain(c: MediaCodec) {
        drain = Thread {
            val info = MediaCodec.BufferInfo()
            while (!Thread.currentThread().isInterrupted) {
                val o = try {
                    c.dequeueOutputBuffer(info, 50_000)
                } catch (_: Exception) {
                    break
                }
                if (o >= 0) {
                    try {
                        c.releaseOutputBuffer(o, true)
                    } catch (_: Exception) {
                        break
                    }
                } else if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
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

        /// Whether the chip decodes the video now on screen; null before any.
        @Volatile var hardware: Boolean? = null
            private set

        private fun isHardware(c: MediaCodec): Boolean =
            if (android.os.Build.VERSION.SDK_INT >= 29) c.codecInfo.isHardwareAccelerated
            else !c.name.startsWith("OMX.google.") && !c.name.startsWith("c2.android.")

        const val CODEC_JPEG = 1
        const val CODEC_H264 = 2
        const val CODEC_HEVC = 4

        /// Whether the phone decodes pictures this wide (16:10) so many times a second in hardware.
        fun decodes(width: Int, fps: Int): Boolean = able.getOrPut(width to fps) {
            val mime = if (preferredCodec() == "hevc") MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
            MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.any { c ->
                !c.isEncoder && (android.os.Build.VERSION.SDK_INT < 29 || c.isHardwareAccelerated) &&
                    c.supportedTypes.any { it.equals(mime, true) } &&
                    c.getCapabilitiesForType(mime).videoCapabilities?.areSizeAndRateSupported(width, width * 5 / 8, fps.toDouble()) == true
            }
        }
        private val able = java.util.concurrent.ConcurrentHashMap<Pair<Int, Int>, Boolean>()

        /// The video to ask the computer for: HEVC where the phone decodes it in hardware, else H.264.
        fun preferredCodec(): String {
            val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
            val hevc = list.codecInfos.any { !it.isEncoder && it.supportedTypes.any { t -> t.equals(MediaFormat.MIMETYPE_VIDEO_HEVC, true) } }
            return if (hevc && !android.os.Build.HARDWARE.contains("ranchu")) "hevc" else "h264"
        }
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
