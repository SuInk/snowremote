package com.anyremote.app.stream

import android.app.Application
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.media.MediaCodec
import android.media.MediaFormat
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.util.Log
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.compose.LifecycleStartEffect
import com.anyremote.app.core.AppModel
import mobilecore.AudioSink
import java.nio.ByteBuffer
import java.util.WeakHashMap

/// 远程声音: the computer's sound plays while one of its windows or its desktop is shown. Each computer's
/// own, on unless turned off (or, for one it was never set for, as it was for all of them up to 0.2.6).
class SoundModel private constructor(private val model: AppModel) {
    private val prefs = model.getApplication<Application>().getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    val on: Boolean get() = of(model.connection.host.hostId)
    fun of(hostId: String): Boolean = model.prefsOf(hostId).sound ?: prefs.getBoolean(KEY, true)

    /// The microphone is on: the sound pauses, or it would be recorded too.
    var listening by mutableStateOf(false)
    private var player: AudioPlayer? = null

    fun turn(v: Boolean) {
        val id = model.connection.host.hostId
        model.setPrefs(id, model.prefsOf(id).copy(sound = v))
    }

    internal fun play() {
        if (player != null) return
        val p = AudioPlayer()
        player = p
        model.core?.setAudioSink(p)
        model.core?.setAudio(true)
    }

    internal fun stop() {
        val p = player ?: return
        player = null
        model.core?.setAudio(false)
        model.core?.setAudioSink(null)
        p.close()
    }

    companion object {
        private const val KEY = "remoteSound"
        private val all = WeakHashMap<AppModel, SoundModel>()
        fun of(model: AppModel): SoundModel = all.getOrPut(model) { SoundModel(model) }
    }
}

val AppModel.sound: SoundModel get() = SoundModel.of(this)

/// Plays the computer's sound for as long as it is composed and the app is in front.
@Composable
fun RemoteSound(model: AppModel) {
    val sound = model.sound
    val want = sound.on && !sound.listening
    LifecycleStartEffect(want) {
        if (want) sound.play()
        onStopOrDispose { sound.stop() }
    }
}

/// When to play, wait and skip, by how many frames of sound wait to be played: a few packets are
/// gathered first, and a backlog (a burst after a stall) is skipped rather than kept as a delay.
class SoundPacer(private val packet: Int = 1024) {
    /// Gathering a few packets before playing, at start and after running dry.
    var priming = true
        private set
    private var draining = false

    /// A packet came with this many frames waiting: whether to take it.
    fun take(waiting: Int): Boolean {
        if (waiting >= MAX * packet) draining = true
        if (draining && waiting > DRAIN_TO * packet) return false
        draining = false
        return true
    }

    /// Whether what had been playing ran dry: stop, and gather again.
    fun ranDry(waiting: Int): Boolean {
        if (priming || waiting > 0) return false
        priming = true
        return true
    }

    /// After a packet was handed over: whether to start playing now.
    fun start(waiting: Int): Boolean {
        if (!priming || waiting < PRIME * packet) return false
        priming = false
        return true
    }

    companion object {
        const val PRIME = 3 // ~21 ms each
        const val MAX = 8 // ~170 ms
        const val DRAIN_TO = 4
    }
}

/// The two bytes that tell a decoder what raw AAC-LC packets hold (AudioSpecificConfig); null for a
/// rate AAC doesn't have.
fun aacConfig(sampleRate: Int, channels: Int): ByteArray? {
    val rates = intArrayOf(96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350)
    val i = rates.indexOf(sampleRate)
    if (i < 0 || channels !in 1..2) return null
    val bits = (2 shl 11) or (i shl 7) or (channels shl 3) // 2: AAC-LC
    return byteArrayOf((bits shr 8).toByte(), bits.toByte())
}

/// Decodes raw AAC-LC packets from the core and plays them.
private class AudioPlayer : AudioSink {
    private val thread = HandlerThread("anyremote-audio").apply { start() }
    private val handler = Handler(thread.looper)
    private var codec: MediaCodec? = null
    private var track: AudioTrack? = null
    private var pacer = SoundPacer()
    private var rate = 0
    private var channels = 0
    private var written = 0 // frames, wrapping as the track's own count does
    private var pts = 0L
    private var packets = 0
    private var failed = false

    // Called on a goroutine of the core's.
    override fun onAudio(sampleRate: Long, channels: Long, data: ByteArray?) {
        if (data == null || data.isEmpty()) return
        handler.post { play(sampleRate.toInt(), channels.toInt(), data) }
    }

    fun close() {
        handler.post { release() }
        thread.quitSafely()
    }

    private fun play(r: Int, ch: Int, data: ByteArray) {
        if (r != rate || ch != channels) {
            release()
            rate = r
            channels = ch
            failed = !setUp()
        }
        if (failed) return
        val c = codec ?: return
        val t = track ?: return
        try {
            var waiting = written - t.playbackHeadPosition
            if (pacer.ranDry(waiting)) t.pause()
            if (!pacer.take(waiting)) return
            val i = c.dequeueInputBuffer(10_000)
            if (i >= 0) {
                val buf = c.getInputBuffer(i) ?: return
                buf.clear()
                buf.put(data)
                pts += 1024 * 1_000_000L / rate
                c.queueInputBuffer(i, 0, data.size, pts, 0)
            }
            val info = MediaCodec.BufferInfo()
            while (true) {
                val o = c.dequeueOutputBuffer(info, 2_000)
                if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) continue
                if (o < 0) break
                c.getOutputBuffer(o)?.let { out ->
                    out.position(info.offset)
                    out.limit(info.offset + info.size)
                    val n = t.write(out, info.size, AudioTrack.WRITE_NON_BLOCKING)
                    if (n > 0) written += n / (2 * channels)
                }
                c.releaseOutputBuffer(o, false)
            }
            waiting = written - t.playbackHeadPosition
            if (pacer.start(waiting)) t.play()
            if (packets++ % 500 == 0) Log.i(TAG, "played $packets packets, $waiting frames waiting")
        } catch (e: Exception) {
            Log.w(TAG, "sound: $e")
            release()
            rate = 0 // set up afresh with the next packet
        }
    }

    private fun setUp(): Boolean = try {
        val config = aacConfig(rate, channels) ?: error("no AAC at $rate Hz × $channels")
        val fmt = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_AAC, rate, channels)
        fmt.setByteBuffer("csd-0", ByteBuffer.wrap(config))
        codec = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_AUDIO_AAC).apply {
            configure(fmt, null, null, 0)
            start()
        }
        val mask = if (channels == 1) AudioFormat.CHANNEL_OUT_MONO else AudioFormat.CHANNEL_OUT_STEREO
        val least = AudioTrack.getMinBufferSize(rate, mask, AudioFormat.ENCODING_PCM_16BIT)
        // Before Android 12 a track only starts once its buffer is full: a buffer of what is gathered.
        val keep = if (Build.VERSION.SDK_INT >= 31) SoundPacer.MAX + 2 else SoundPacer.PRIME
        track = AudioTrack.Builder()
            .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MOVIE).build())
            .setAudioFormat(AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT).setSampleRate(rate).setChannelMask(mask).build())
            .setBufferSizeInBytes(maxOf(least, keep * 1024 * 2 * channels))
            .setTransferMode(AudioTrack.MODE_STREAM)
            .build()
            .apply { if (Build.VERSION.SDK_INT >= 31) setStartThresholdInFrames(SoundPacer.PRIME * 1024) }
        pacer = SoundPacer()
        written = 0
        true
    } catch (e: Exception) {
        Log.w(TAG, "can't play sound: $e")
        release()
        false
    }

    private fun release() {
        codec?.let { runCatching { it.stop() }; it.release() }
        track?.let { runCatching { it.pause(); it.flush() }; it.release() }
        codec = null
        track = null
    }

    private companion object { const val TAG = "SnowRemoteSound" }
}
