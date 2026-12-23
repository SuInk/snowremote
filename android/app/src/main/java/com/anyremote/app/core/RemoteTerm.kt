package com.anyremote.app.core

import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anyremote.app.term.TerminalEmulator
import com.anyremote.app.term.TerminalHandle
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import mobilecore.Core
import mobilecore.TermSink
import java.util.concurrent.atomic.AtomicBoolean

/// A terminal session on the computer, open on this phone. Closing it here leaves it running there.
class RemoteTerminal(val session: TermSession, private val core: Core, private val scope: CoroutineScope) {
    enum class Phase { WAITING, OPENING, OPEN, CLOSED, FAILED }

    var phase by mutableStateOf(Phase.WAITING)
        private set
    var failure by mutableStateOf<String?>(null)
        private set

    val terminal = TerminalHandle(TerminalEmulator(80, 24) { core.terminalWrite(it) }) { core.terminalWrite(it) }
    private val main = Handler(Looper.getMainLooper())
    private val redrawPending = AtomicBoolean(false)
    private var generation = 0
    private var cols = 0
    private var rows = 0

    /// The terminal's size, from its view; the first one opens it.
    fun sized(c: Int, r: Int) {
        if (c == cols && r == rows) return
        cols = c; rows = r
        terminal.emulator.resize(c, r)
        terminal.version++
        if (phase == Phase.OPEN) core.terminalResize(c.toLong(), r.toLong())
        if (phase == Phase.WAITING) open()
    }

    fun open() {
        if (cols == 0) return
        failure = null
        phase = Phase.OPENING
        val gen = ++generation
        val sink = object : TermSink {
            override fun onOutput(data: ByteArray) {
                if (gen != generation) return
                terminal.emulator.feed(data)
                if (redrawPending.compareAndSet(false, true)) main.post {
                    redrawPending.set(false)
                    terminal.version++
                }
            }

            override fun onClosed() {
                main.post { if (gen == generation && phase == Phase.OPEN) phase = Phase.CLOSED }
            }
        }
        scope.launch {
            // One at a time, and none that was left meanwhile: going quickly from tab to tab, the last
            // one tapped is the one the core has open.
            val err = opening.withLock {
                if (gen != generation) return@launch
                val c = cols
                val r = rows
                val e = withContext(Dispatchers.IO) {
                    runCatching { core.openTerminal(session.sessionId, c.toLong(), r.toLong(), sink) }.exceptionOrNull()
                }
                if (gen != generation) {
                    if (e == null) core.closeTerminal()
                    return@launch
                }
                // The keyboard came up meanwhile.
                if (e == null && (c != cols || r != rows)) core.terminalResize(cols.toLong(), rows.toLong())
                e
            }
            if (err == null) phase = Phase.OPEN else {
                failure = err.message
                phase = Phase.FAILED
            }
        }
    }

    fun close() {
        generation++
        core.closeTerminal()
    }

    private companion object {
        val opening = Mutex()
    }
}
