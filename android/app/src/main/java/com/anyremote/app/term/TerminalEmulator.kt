package com.anyremote.app.term

/// A small VT100/xterm screen: what a shell and the usual full-screen programs (vim, top, less,
/// tmux) print, kept as a grid of cells with colours. Not tied to SSH: it takes bytes and gives
/// back rows to draw, and answers the few queries programs ask (cursor position, device kind)
/// through [reply]. Calls from the core's thread and the UI thread synchronise on the emulator.
class TerminalEmulator(cols: Int, rows: Int, private val reply: (ByteArray) -> Unit) {
    var cols = cols.coerceAtLeast(2); private set
    var rows = rows.coerceAtLeast(2); private set

    class Line(n: Int) {
        var ch = IntArray(n) { ' '.code }
        var st = LongArray(n)
        fun resize(n: Int) {
            if (n == ch.size) return
            val c = IntArray(n) { ' '.code }
            val s = LongArray(n)
            System.arraycopy(ch, 0, c, 0, minOf(n, ch.size))
            System.arraycopy(st, 0, s, 0, minOf(n, st.size))
            if (n < ch.size && n > 0 && c[n - 1] != WIDE_TAIL && width(c[n - 1]) == 2) c[n - 1] = ' '.code
            ch = c; st = s
        }
        fun clear(from: Int, to: Int, style: Long) {
            for (i in from.coerceAtLeast(0) until to.coerceAtMost(ch.size)) { ch[i] = ' '.code; st[i] = style }
        }
    }

    private var mainLines = MutableList(this.rows) { Line(this.cols) }
    private var altLines = MutableList(this.rows) { Line(this.cols) }
    var altScreen = false; private set
    private val screen get() = if (altScreen) altLines else mainLines
    val scrollback = ArrayDeque<Line>()

    var cursorX = 0; private set
    var cursorY = 0; private set
    private var pendingWrap = false
    private var style = 0L
    private var top = 0
    private var bottom = this.rows - 1
    private var saved = intArrayOf(0, 0)
    private var savedStyle = 0L

    var cursorVisible = true; private set
    var appCursorKeys = false; private set
    var bracketedPaste = false; private set
    private var autowrap = true
    private var insertMode = false
    private var originMode = false
    private var lineDrawing = false

    // Parser.
    private var state = GROUND
    private val params = IntArray(32)
    private var nParams = 0
    private var curParam = -1
    private var priv = 0
    private var inter = 0
    private var charsetTarget = 0
    private var utf8Need = 0
    private var utf8Cp = 0

    /// Lines in the history plus on the screen.
    val historySize: Int get() = if (altScreen) 0 else scrollback.size

    /// The line shown at row [row] when scrolled back [offset] lines.
    fun lineAt(row: Int, offset: Int): Line {
        if (offset <= 0 || altScreen) return screen[row]
        val abs = scrollback.size - offset + row
        return if (abs < scrollback.size) scrollback[abs.coerceAtLeast(0)] else screen[abs - scrollback.size]
    }

    @Synchronized
    fun feed(data: ByteArray) {
        for (b in data) {
            val x = b.toInt() and 0xff
            if (utf8Need > 0) {
                if (x and 0xC0 == 0x80) {
                    utf8Cp = (utf8Cp shl 6) or (x and 0x3f)
                    if (--utf8Need == 0) process(utf8Cp)
                    continue
                }
                utf8Need = 0
                process(0xFFFD)
            }
            when {
                x < 0x80 -> process(x)
                x and 0xE0 == 0xC0 -> { utf8Cp = x and 0x1f; utf8Need = 1 }
                x and 0xF0 == 0xE0 -> { utf8Cp = x and 0x0f; utf8Need = 2 }
                x and 0xF8 == 0xF0 -> { utf8Cp = x and 0x07; utf8Need = 3 }
                else -> process(0xFFFD)
            }
        }
    }

    private fun process(c: Int) {
        when (state) {
            GROUND -> when {
                c == 0x1b -> state = ESC
                c < 0x20 || c == 0x7f -> control(c)
                else -> print(c)
            }
            ESC -> escape(c)
            CSI -> when {
                c == 0x1b -> state = ESC
                c < 0x20 -> control(c)
                else -> csi(c)
            }
            OSC -> when (c) {
                0x07 -> state = GROUND
                0x1b -> state = OSC_ESC
            }
            OSC_ESC -> state = if (c == '\\'.code) GROUND else OSC
            DCS -> if (c == 0x1b) state = DCS_ESC
            DCS_ESC -> state = if (c == '\\'.code) GROUND else DCS
            CHARSET -> {
                if (charsetTarget == 0) lineDrawing = c == '0'.code
                state = GROUND
            }
            SKIP1 -> state = GROUND
        }
    }

    private fun control(c: Int) {
        when (c) {
            0x08 -> { if (cursorX > 0) cursorX--; pendingWrap = false }
            0x09 -> { cursorX = minOf(cols - 1, (cursorX / 8 + 1) * 8); pendingWrap = false }
            0x0a, 0x0b, 0x0c -> lineFeed()
            0x0d -> { cursorX = 0; pendingWrap = false }
        }
    }

    private fun escape(c: Int) {
        state = GROUND
        when (c.toChar()) {
            '[' -> { state = CSI; nParams = 0; curParam = -1; priv = 0; inter = 0 }
            ']' -> state = OSC
            'P' -> state = DCS
            '(' -> { state = CHARSET; charsetTarget = 0 }
            ')', '*', '+' -> { state = CHARSET; charsetTarget = 1 }
            '#', '%' -> state = SKIP1
            '7' -> saveCursor()
            '8' -> restoreCursor()
            'D' -> lineFeed()
            'E' -> { cursorX = 0; lineFeed() }
            'M' -> reverseIndex()
            'c' -> reset()
        }
    }

    private fun csi(c: Int) {
        when (c) {
            in '0'.code..'9'.code -> curParam = ((if (curParam < 0) 0 else curParam) * 10 + (c - '0'.code)).coerceAtMost(99999)
            ';'.code, ':'.code -> pushParam()
            '?'.code, '>'.code, '<'.code, '='.code -> priv = c
            in 0x20..0x2f -> inter = c
            in 0x40..0x7e -> { pushParam(); state = GROUND; dispatch(c.toChar()) }
        }
    }

    private fun pushParam() {
        if (nParams < params.size) params[nParams++] = curParam
        curParam = -1
    }

    private fun p(i: Int, def: Int = 1): Int = if (i < nParams && params[i] > 0) params[i] else def
    private fun p0(i: Int): Int = if (i < nParams && params[i] >= 0) params[i] else 0

    private fun dispatch(f: Char) {
        if (priv == '?'.code) {
            if (f == 'h' || f == 'l') for (i in 0 until nParams) privateMode(params[i], f == 'h')
            return
        }
        if (priv == '>'.code) {
            if (f == 'c') send("\u001b[>0;0;0c")
            return
        }
        if (priv != 0 || inter != 0) return
        pendingWrapReset(f)
        when (f) {
            'A' -> cursorY = maxOf(if (cursorY >= top) top else 0, cursorY - p(0))
            'B', 'e' -> cursorY = minOf(if (cursorY <= bottom) bottom else rows - 1, cursorY + p(0))
            'C', 'a' -> cursorX = minOf(cols - 1, cursorX + p(0))
            'D' -> cursorX = maxOf(0, cursorX - p(0))
            'E' -> { cursorY = minOf(bottom, cursorY + p(0)); cursorX = 0 }
            'F' -> { cursorY = maxOf(top, cursorY - p(0)); cursorX = 0 }
            'G', '`' -> cursorX = (p(0) - 1).coerceIn(0, cols - 1)
            'H', 'f' -> {
                val base = if (originMode) top else 0
                cursorY = (base + p(0) - 1).coerceIn(0, rows - 1)
                cursorX = (p(1) - 1).coerceIn(0, cols - 1)
            }
            'd' -> cursorY = ((if (originMode) top else 0) + p(0) - 1).coerceIn(0, rows - 1)
            'J' -> eraseDisplay(p0(0))
            'K' -> eraseLine(p0(0))
            'L' -> if (cursorY in top..bottom) scrollDownIn(cursorY, bottom, p(0))
            'M' -> if (cursorY in top..bottom) scrollUpIn(cursorY, bottom, p(0), keep = false)
            '@' -> insertChars(p(0))
            'P' -> deleteChars(p(0))
            'X' -> screen[cursorY].clear(cursorX, cursorX + p(0), blank())
            'S' -> scrollUpIn(top, bottom, p(0), keep = false)
            'T' -> scrollDownIn(top, bottom, p(0))
            'm' -> sgr()
            'r' -> {
                val t = p(0) - 1
                val b = (if (nParams > 1 && params[1] > 0) params[1] else rows) - 1
                if (t < b && b < rows) { top = t; bottom = b }
                cursorX = 0; cursorY = if (originMode) top else 0
            }
            'h', 'l' -> for (i in 0 until nParams) if (params[i] == 4) insertMode = f == 'h'
            'n' -> when (p0(0)) {
                5 -> send("\u001b[0n")
                6 -> send("\u001b[${cursorY + 1};${cursorX + 1}R")
            }
            'c' -> send("\u001b[?1;2c")
            's' -> saveCursor()
            'u' -> restoreCursor()
        }
    }

    private fun pendingWrapReset(f: Char) {
        if (f != 'm' && f != 'n' && f != 'c') pendingWrap = false
    }

    private fun privateMode(mode: Int, on: Boolean) {
        when (mode) {
            1 -> appCursorKeys = on
            6 -> { originMode = on; cursorX = 0; cursorY = if (on) top else 0 }
            7 -> autowrap = on
            25 -> cursorVisible = on
            47, 1047 -> setAlt(on, clear = mode == 1047)
            1049 -> {
                if (on) { saveCursor(); setAlt(true, clear = true) } else { setAlt(false, clear = false); restoreCursor() }
            }
            2004 -> bracketedPaste = on
        }
    }

    private fun setAlt(on: Boolean, clear: Boolean) {
        if (on == altScreen) return
        altScreen = on
        if (on && clear) altLines.forEach { it.clear(0, cols, 0L) }
        top = 0; bottom = rows - 1
    }

    private fun saveCursor() { saved = intArrayOf(cursorX, cursorY); savedStyle = style }
    private fun restoreCursor() {
        cursorX = saved[0].coerceIn(0, cols - 1); cursorY = saved[1].coerceIn(0, rows - 1)
        style = savedStyle; pendingWrap = false
    }

    private fun reset() {
        mainLines = MutableList(rows) { Line(cols) }
        altLines = MutableList(rows) { Line(cols) }
        altScreen = false; style = 0; top = 0; bottom = rows - 1
        cursorX = 0; cursorY = 0; pendingWrap = false
        cursorVisible = true; appCursorKeys = false; bracketedPaste = false
        autowrap = true; insertMode = false; originMode = false; lineDrawing = false
    }

    private fun blank(): Long = style and BG_MASK

    private fun print(code: Int) {
        var c = code
        if (lineDrawing && c in 0x5f..0x7e) c = DEC_GRAPHICS[c - 0x5f].code
        val w = width(c)
        if (w == 0) return
        if (pendingWrap && autowrap) { cursorX = 0; lineFeed() }
        pendingWrap = false
        if (w == 2 && cursorX == cols - 1) {
            if (autowrap) { screen[cursorY].clear(cursorX, cols, blank()); cursorX = 0; lineFeed() } else cursorX = cols - 2
        }
        val line = screen[cursorY]
        if (insertMode) insertChars(w)
        // Writing over half of a wide character leaves a blank in the other half.
        if (line.ch[cursorX] == WIDE_TAIL && cursorX > 0) line.clear(cursorX - 1, cursorX, line.st[cursorX - 1])
        val end = cursorX + w
        if (end < cols && line.ch[end] == WIDE_TAIL) line.clear(end, end + 1, line.st[end])
        line.ch[cursorX] = c; line.st[cursorX] = style
        if (w == 2) { line.ch[cursorX + 1] = WIDE_TAIL; line.st[cursorX + 1] = style }
        cursorX += w
        if (cursorX >= cols) { cursorX = cols - 1; pendingWrap = true }
    }

    private fun lineFeed() {
        pendingWrap = false
        if (cursorY == bottom) scrollUpIn(top, bottom, 1, keep = true)
        else if (cursorY < rows - 1) cursorY++
    }

    private fun reverseIndex() {
        pendingWrap = false
        if (cursorY == top) scrollDownIn(top, bottom, 1) else if (cursorY > 0) cursorY--
    }

    private fun scrollUpIn(from: Int, to: Int, n: Int, keep: Boolean) {
        val lines = screen
        repeat(minOf(n, to - from + 1)) {
            val gone = lines.removeAt(from)
            if (keep && !altScreen && from == 0) {
                scrollback.addLast(gone)
                if (scrollback.size > MAX_SCROLLBACK) scrollback.removeFirst()
            }
            lines.add(to, Line(cols).also { it.clear(0, cols, blank()) })
        }
    }

    private fun scrollDownIn(from: Int, to: Int, n: Int) {
        val lines = screen
        repeat(minOf(n, to - from + 1)) {
            lines.removeAt(to)
            lines.add(from, Line(cols).also { it.clear(0, cols, blank()) })
        }
    }

    private fun eraseDisplay(mode: Int) {
        val lines = screen
        when (mode) {
            0 -> { lines[cursorY].clear(cursorX, cols, blank()); for (y in cursorY + 1 until rows) lines[y].clear(0, cols, blank()) }
            1 -> { lines[cursorY].clear(0, cursorX + 1, blank()); for (y in 0 until cursorY) lines[y].clear(0, cols, blank()) }
            2, 3 -> { lines.forEach { it.clear(0, cols, blank()) }; if (mode == 3) scrollback.clear() }
        }
    }

    private fun eraseLine(mode: Int) {
        val line = screen[cursorY]
        when (mode) {
            0 -> line.clear(cursorX, cols, blank())
            1 -> line.clear(0, cursorX + 1, blank())
            2 -> line.clear(0, cols, blank())
        }
    }

    private fun insertChars(n: Int) {
        val line = screen[cursorY]
        val k = minOf(n, cols - cursorX)
        System.arraycopy(line.ch, cursorX, line.ch, cursorX + k, cols - cursorX - k)
        System.arraycopy(line.st, cursorX, line.st, cursorX + k, cols - cursorX - k)
        line.clear(cursorX, cursorX + k, blank())
    }

    private fun deleteChars(n: Int) {
        val line = screen[cursorY]
        val k = minOf(n, cols - cursorX)
        System.arraycopy(line.ch, cursorX + k, line.ch, cursorX, cols - cursorX - k)
        System.arraycopy(line.st, cursorX + k, line.st, cursorX, cols - cursorX - k)
        line.clear(cols - k, cols, blank())
    }

    private fun sgr() {
        if (nParams == 0) { style = 0; return }
        var i = 0
        while (i < nParams) {
            val v = params[i].coerceAtLeast(0)
            when (v) {
                0 -> style = 0
                1 -> style = style or (BOLD shl FLAG_SHIFT)
                2 -> style = style or (DIM shl FLAG_SHIFT)
                3 -> style = style or (ITALIC shl FLAG_SHIFT)
                4 -> style = style or (UNDERLINE shl FLAG_SHIFT)
                7 -> style = style or (INVERSE shl FLAG_SHIFT)
                8 -> style = style or (HIDDEN shl FLAG_SHIFT)
                9 -> style = style or (STRIKE shl FLAG_SHIFT)
                21, 22 -> style = style and ((BOLD or DIM) shl FLAG_SHIFT).inv()
                23 -> style = style and (ITALIC shl FLAG_SHIFT).inv()
                24 -> style = style and (UNDERLINE shl FLAG_SHIFT).inv()
                27 -> style = style and (INVERSE shl FLAG_SHIFT).inv()
                28 -> style = style and (HIDDEN shl FLAG_SHIFT).inv()
                29 -> style = style and (STRIKE shl FLAG_SHIFT).inv()
                in 30..37 -> style = withFg(style, (v - 30 + 1).toLong())
                39 -> style = withFg(style, 0)
                in 40..47 -> style = withBg(style, (v - 40 + 1).toLong())
                49 -> style = withBg(style, 0)
                in 90..97 -> style = withFg(style, (v - 90 + 8 + 1).toLong())
                in 100..107 -> style = withBg(style, (v - 100 + 8 + 1).toLong())
                38, 48 -> {
                    var color = -1L
                    if (i + 2 < nParams && params[i + 1] == 5) {
                        color = (params[i + 2].coerceIn(0, 255) + 1).toLong(); i += 2
                    } else if (i + 4 < nParams && params[i + 1] == 2) {
                        val r = params[i + 2].coerceIn(0, 255); val g = params[i + 3].coerceIn(0, 255); val b = params[i + 4].coerceIn(0, 255)
                        color = TRUECOLOR or ((r shl 16) or (g shl 8) or b).toLong(); i += 4
                    }
                    if (color >= 0) style = if (v == 38) withFg(style, color) else withBg(style, color)
                }
            }
            i++
        }
    }

    /// A new size, in characters. Lines aren't reflowed; on the main screen lines that no longer
    /// fit go to the history (and come back when it grows again), keeping the cursor in view.
    @Synchronized
    fun resize(newCols: Int, newRows: Int) {
        val c = newCols.coerceAtLeast(2); val r = newRows.coerceAtLeast(2)
        if (c == cols && r == rows) return
        for (lines in listOf(mainLines, altLines)) lines.forEach { it.resize(c) }
        scrollback.forEach { it.resize(c) }
        if (r < rows) {
            val lift = (cursorY - (r - 1)).coerceAtLeast(0)
            repeat(lift) {
                val gone = screen.removeAt(0)
                if (!altScreen) scrollback.addLast(gone)
            }
            while (mainLines.size > r) mainLines.removeAt(mainLines.size - 1)
            while (altLines.size > r) altLines.removeAt(altLines.size - 1)
            cursorY -= lift
        } else if (r > rows) {
            var add = r - rows
            if (!altScreen) {
                while (add > 0 && scrollback.isNotEmpty()) {
                    mainLines.add(0, scrollback.removeLast()); cursorY++; add--
                }
            }
            repeat(add) { mainLines.add(Line(c)) }
            repeat(r - rows) { altLines.add(Line(c)) }
        }
        while (scrollback.size > MAX_SCROLLBACK) scrollback.removeFirst()
        cols = c; rows = r
        top = 0; bottom = r - 1
        cursorX = cursorX.coerceIn(0, c - 1); cursorY = cursorY.coerceIn(0, r - 1)
        pendingWrap = false
    }

    private fun send(s: String) = reply(s.toByteArray())

    // region Keys, as this terminal's mode wants them

    fun arrow(dir: Char): String = if (appCursorKeys) "\u001bO$dir" else "\u001b[$dir"

    fun paste(text: String): String {
        val t = text.replace("\r\n", "\r").replace('\n', '\r')
        return if (bracketedPaste) "\u001b[200~$t\u001b[201~" else t
    }

    // endregion

    companion object {
        const val WIDE_TAIL = -1
        const val MAX_SCROLLBACK = 3000

        const val BOLD = 1L
        const val DIM = 2L
        const val ITALIC = 4L
        const val UNDERLINE = 8L
        const val INVERSE = 16L
        const val HIDDEN = 32L
        const val STRIKE = 64L

        /// A style: fg colour in bits 0–24, bg in 25–49, flags from 50. A colour is 0 (default),
        /// 1…256 (palette index + 1) or TRUECOLOR | rgb.
        const val TRUECOLOR = 1L shl 24
        private const val COLOR_MASK = (1L shl 25) - 1
        private const val BG_SHIFT = 25
        const val FLAG_SHIFT = 50
        private const val BG_MASK = COLOR_MASK shl BG_SHIFT

        fun fg(st: Long): Long = st and COLOR_MASK
        fun bg(st: Long): Long = (st shr BG_SHIFT) and COLOR_MASK
        fun flags(st: Long): Long = st shr FLAG_SHIFT
        private fun withFg(st: Long, c: Long) = (st and COLOR_MASK.inv()) or c
        private fun withBg(st: Long, c: Long) = (st and BG_MASK.inv()) or (c shl BG_SHIFT)

        private const val GROUND = 0
        private const val ESC = 1
        private const val CSI = 2
        private const val OSC = 3
        private const val OSC_ESC = 4
        private const val DCS = 5
        private const val DCS_ESC = 6
        private const val CHARSET = 7
        private const val SKIP1 = 8

        // DEC special graphics for 0x5f…0x7e: the box-drawing that ncurses programs use.
        private const val DEC_GRAPHICS = " ◆▒␉␌␍␊°±␤␋┘┐┌└┼⎺⎻─⎼⎽├┤┴┬│≤≥π≠£·"

        /// Columns a character takes: 0 for combining marks, 2 for CJK and emoji, else 1.
        fun width(c: Int): Int = when {
            c < 0x300 -> 1
            c in 0x300..0x36F || c in 0x200B..0x200F || c in 0xFE00..0xFE0F || c == 0x20E3 -> 0
            c in 0x1100..0x115F || c in 0x2E80..0x303E || c in 0x3041..0x33FF || c in 0x3400..0x4DBF ||
                c in 0x4E00..0x9FFF || c in 0xA000..0xA4CF || c in 0xAC00..0xD7A3 || c in 0xF900..0xFAFF ||
                c in 0xFE30..0xFE4F || c in 0xFF00..0xFF60 || c in 0xFFE0..0xFFE6 ||
                c in 0x1F300..0x1F64F || c in 0x1F900..0x1F9FF || c in 0x20000..0x3FFFD -> 2
            else -> 1
        }
    }
}
