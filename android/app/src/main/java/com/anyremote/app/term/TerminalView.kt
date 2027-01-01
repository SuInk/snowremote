package com.anyremote.app.term

import android.content.ClipboardManager
import android.content.Context
import android.graphics.Paint
import android.graphics.Typeface
import android.text.InputType
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.WindowInsets

/// What the screen holding a terminal hands it: the emulator, a counter bumped when there's new
/// output to draw, and where typing goes.
class TerminalHandle(val emulator: TerminalEmulator, val send: (ByteArray) -> Unit) {
    var version by mutableIntStateOf(0)
    var ctrl by mutableStateOf(false)
    var alt by mutableStateOf(false)
    internal var input: TermInputView? = null

    fun type(s: String) {
        if (s.isEmpty()) return
        var t = s.replace('\n', '\r')
        if (ctrl && t.length == 1) {
            t = controlOf(t[0])?.toString() ?: t
            ctrl = false
        }
        if (alt) {
            alt = false
            ctrl = false
            send(("\u001b" + t).toByteArray())
            return
        }
        send(t.toByteArray())
    }

    fun key(seq: String) {
        var out = seq
        if (alt && !out.startsWith("\u001b")) {
            out = "\u001b" + out
        }
        ctrl = false
        alt = false
        send(out.toByteArray())
    }

    fun arrow(code: Char) {
        if (alt) {
            alt = false
            ctrl = false
            send("\u001b[1;3$code".toByteArray())
            return
        }
        if (ctrl) {
            ctrl = false
            send("\u001b[1;5$code".toByteArray())
            return
        }
        key(emulator.arrow(code))
    }

    /// Types the text the phone has copied.
    fun paste(context: Context) {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val text = cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
        if (text.isNotEmpty()) key(synchronized(emulator) { emulator.paste(text) })
    }

    /// Puts the keyboard away.
    fun hideKeyboard() {
        val v = input ?: return
        (v.context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0)
    }

    /// Brings up the keyboard on the terminal.
    fun showKeyboard() {
        val v = input ?: return
        v.requestFocus()
        // Just opened, the view isn't yet the one the keyboard types into, and showing it does nothing.
        v.post { (v.context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).showSoftInput(v, 0) }
    }

    companion object {
        fun controlOf(c: Char): Char? = when (c) {
            in 'a'..'z' -> (c - 'a' + 1).toChar()
            in 'A'..'Z' -> (c - 'A' + 1).toChar()
            ' ', '@', '2' -> 0.toChar()
            '[', '3' -> 27.toChar()
            '\\', '4' -> 28.toChar()
            ']', '5' -> 29.toChar()
            '^', '6' -> 30.toChar()
            '_', '-', '7' -> 31.toChar()
            '?', '8' -> 127.toChar()
            else -> null
        }
    }
}

/// The terminal's text on black, sized to fit: tells [onSize] how many columns and rows fit.
/// While the keyboard is up, or with [hold], it keeps its size and moves up instead, as far as the line
/// typed in needs: one that shrank would have the program in it draw everything anew in half the lines.
/// Tap for the keyboard, drag up and down to scroll back, sideways to move the caret, hold to paste.
@Composable
fun TerminalView(handle: TerminalHandle, modifier: Modifier = Modifier, hold: Boolean = false, onSize: (cols: Int, rows: Int) -> Unit) {
    val density = LocalDensity.current
    val context = LocalContext.current
    val fontSize = TerminalFont.size(context)
    val paint = remember(density, fontSize) {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            typeface = Typeface.MONOSPACE
            textSize = with(density) { fontSize.sp.toPx() }
        }
    }
    val cellW = remember(paint) { paint.measureText("M") }
    val metrics = remember(paint) { paint.fontMetrics }
    val cellH = remember(metrics) { kotlin.math.ceil(metrics.descent - metrics.ascent).toFloat() }
    // One view for whichever terminal is shown, so going to another keeps the keyboard up.
    var scroll by remember(handle) { mutableIntStateOf(0) }
    var dragAcc by remember { mutableStateOf(0f) }
    var menu by remember { mutableStateOf(false) }
    val sizeCb by rememberUpdatedState(onSize)
    var box by remember { mutableStateOf(IntSize.Zero) }
    // The size it has, which the room there is may be less than for now.
    var full by remember { mutableStateOf(IntSize.Zero) }
    val holding = hold || WindowInsets.ime.getBottom(density) > 0
    LaunchedEffect(box, holding) {
        if (box.width == 0) return@LaunchedEffect
        if (box.width != full.width) full = box
        // The keyboard and the buttons under the terminal don't come and go at the same moment.
        else if (!holding && box != full) { delay(300); full = box }
    }
    LaunchedEffect(handle, full, cellW, cellH) {
        if (full.width == 0) return@LaunchedEffect
        sizeCb((full.width / cellW).toInt().coerceAtLeast(10), (full.height / cellH).toInt().coerceAtLeast(4))
    }
    val up = remember(handle) { floatArrayOf(0f) }
    val emu = handle.emulator

    Box(modifier.background(TermBgColor)) {
        // Takes the typing: a 1-pixel view the keyboard talks to.
        AndroidView(
            factory = { ctx -> TermInputView(ctx) },
            update = { handle.input = it; it.handle = handle; it.onTyped = { scroll = 0 } },
            modifier = Modifier.size(1.dp),
        )
        Canvas(
            Modifier
                .fillMaxSize()
                .padding(horizontal = 4.dp, vertical = 2.dp)
                .onSizeChanged { box = it }
                .clipToBounds()
                .pointerInput(handle) {
                    detectTapGestures(
                        onTap = { handle.showKeyboard() },
                        onLongPress = { menu = true },
                    )
                }
                .pointerInput(handle, cellH) {
                    detectVerticalDragGestures(
                        onDragStart = { dragAcc = 0f },
                        onVerticalDrag = { _, dy ->
                            dragAcc += dy
                            val lines = (dragAcc / cellH).toInt()
                            if (lines != 0) {
                                dragAcc -= lines * cellH
                                scroll = (scroll + lines).coerceIn(0, synchronized(emu) { emu.historySize })
                            }
                        },
                    )
                }
                // The caret goes along with the finger, a letter for each letter's width. Not while
                // scrolled back, where it isn't in sight.
                .pointerInput(handle, cellW) {
                    var acc = 0f
                    detectHorizontalDragGestures(
                        onDragStart = { acc = 0f },
                        onHorizontalDrag = { _, dx ->
                            acc += dx
                            val letters = (acc / cellW).toInt()
                            acc -= letters * cellW
                            if (scroll == 0 && letters != 0) handle.key(emu.arrow(if (letters < 0) 'D' else 'C').repeat(kotlin.math.abs(letters)))
                        },
                    )
                },
        ) {
            handle.version // redraw on new output
            drawIntoCanvas { canvas ->
                val nc = canvas.nativeCanvas
                synchronized(emu) {
                    up[0] = terminalUp(up[0], emu.cursorY, cellH, maxOf(full.height.toFloat(), size.height), size.height)
                    nc.save()
                    nc.translate(0f, -up[0])
                    val off = scroll.coerceIn(0, emu.historySize)
                    val bgPaint = Paint()
                    val sb = StringBuilder()
                    for (row in 0 until emu.rows) {
                        val line = emu.lineAt(row, off)
                        val y = row * cellH
                        val baseline = y - metrics.ascent
                        val n = minOf(line.ch.size, emu.cols)
                        // Backgrounds.
                        var x = 0
                        while (x < n) {
                            val st = line.st[x]
                            val bg = cellBg(st)
                            var e = x + 1
                            while (e < n && cellBg(line.st[e]) == bg) e++
                            if (bg != DEFAULT_BG) {
                                bgPaint.color = bg
                                nc.drawRect(x * cellW, y, e * cellW, y + cellH, bgPaint)
                            }
                            x = e
                        }
                        // Text, in runs of one style; wide characters one by one at their column.
                        x = 0
                        while (x < n) {
                            val c = line.ch[x]
                            if (c == ' '.code || c == TerminalEmulator.WIDE_TAIL) { x++; continue }
                            val st = line.st[x]
                            styled(paint, st)
                            if (TerminalEmulator.width(c) == 2) {
                                nc.drawText(String(Character.toChars(c)), x * cellW, baseline, paint)
                                x += 2
                                continue
                            }
                            sb.setLength(0)
                            val start = x
                            while (x < n && line.st[x] == st && line.ch[x] != TerminalEmulator.WIDE_TAIL && TerminalEmulator.width(line.ch[x]) == 1) {
                                sb.appendCodePoint(line.ch[x]); x++
                            }
                            nc.drawText(sb, 0, sb.length, start * cellW, baseline, paint)
                        }
                    }
                    if (emu.cursorVisible && off == 0) {
                        bgPaint.color = 0xB37AA2F7.toInt()
                        val cx = emu.cursorX * cellW
                        val cy = emu.cursorY * cellH
                        nc.drawRect(cx, cy, cx + cellW, cy + cellH, bgPaint)
                    }
                    paint.isFakeBoldText = false; paint.isUnderlineText = false; paint.isStrikeThruText = false; paint.textSkewX = 0f
                    nc.restore()
                }
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text(com.anyremote.app.core.say("粘贴", "Paste")) }, onClick = {
                menu = false
                scroll = 0
                handle.paste(context)
            })
            if (scroll > 0) DropdownMenuItem(text = { Text(com.anyremote.app.core.say("回到底部", "Jump to bottom")) }, onClick = { menu = false; scroll = 0 })
        }
    }
}

/// How far up a terminal goes, from where it is, so that the line typed in, with a few below it, is in sight.
internal fun terminalUp(now: Float, row: Int, line: Float, height: Float, shown: Float): Float {
    val top = row * line
    val bottom = top + 4 * line
    var up = now
    if (bottom > up + shown) up = bottom - shown
    if (top < up) up = top
    return up.coerceIn(0f, (height - shown).coerceAtLeast(0f))
}

/// The size of a terminal's text, kept on the phone: the computer's terminals and SSH servers alike.
enum class TerminalFont(val sp: Int, val zhTitle: String, val enTitle: String) {
    SMALL(11, "小", "11sp"),
    MEDIUM(13, "中", "13sp"),
    LARGE(16, "大", "16sp"),
    EXTRA_LARGE(18, "特大", "18sp");

    val title: String get() = com.anyremote.app.core.say(zhTitle, enTitle)

    companion object {
        private const val KEY = "terminalFontSize"
        private var current by mutableIntStateOf(0)

        fun size(context: Context): Int {
            if (current == 0) {
                val saved = context.getSharedPreferences("anyremote", Context.MODE_PRIVATE).getInt(KEY, MEDIUM.sp)
                current = (entries.firstOrNull { it.sp == saved } ?: MEDIUM).sp
            }
            return current
        }

        fun set(context: Context, font: TerminalFont) {
            current = font.sp
            context.getSharedPreferences("anyremote", Context.MODE_PRIVATE).edit().putInt(KEY, font.sp).apply()
        }
    }
}

val TermBgColor = Color(0xFF0E1014)
val TermChromeColor = Color(0xFF15181E)

private val FUNCTION_KEYS = listOf(
    "\u001bOP", "\u001bOQ", "\u001bOR", "\u001bOS",
    "\u001b[15~", "\u001b[17~", "\u001b[18~", "\u001b[19~",
    "\u001b[20~", "\u001b[21~", "\u001b[23~", "\u001b[24~",
)

/// Esc, Tab, Ctrl, Alt and the arrows, which the phone keyboard doesn't have; above the keyboard. With
/// [pinned], what is at its end stays there while the keys are swiped, in place of the keyboard key.
@Composable
fun TerminalKeyBar(handle: TerminalHandle, modifier: Modifier = Modifier, pinned: (@Composable RowScope.() -> Unit)? = null) {
    androidx.compose.foundation.layout.Column(modifier.fillMaxWidth().background(TermChromeColor)) {
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(Color.White.copy(alpha = 0.08f)))
        Row(Modifier.fillMaxWidth().height(42.dp), verticalAlignment = Alignment.CenterVertically) {
            TerminalKeys(handle, Modifier.weight(1f), keyboardKey = pinned == null)
            if (pinned != null) {
                Box(Modifier.padding(vertical = 10.dp).size(width = 0.5.dp, height = 22.dp).background(Color.White.copy(alpha = 0.08f)))
                pinned.invoke(this)
            }
        }
    }
}

@Composable
private fun TerminalKeys(handle: TerminalHandle, modifier: Modifier, keyboardKey: Boolean) {
    Row(
        horizontalArrangement = Arrangement.spacedBy(5.dp),
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = 8.dp),
    ) {
        Key("Esc") { handle.key("\u001b") }
        Key("Tab") { handle.key("\t") }
        Key("Ctrl", active = handle.ctrl) { handle.ctrl = !handle.ctrl }
        Key("Alt", active = handle.alt) { handle.alt = !handle.alt }
        RepeatKey("←") { handle.arrow('D') }
        RepeatKey("↑") { handle.arrow('A') }
        RepeatKey("↓") { handle.arrow('B') }
        RepeatKey("→") { handle.arrow('C') }
        Key("↩") { handle.key("\r") }
        Key("^C") { handle.key("\u0003") }
        Key("^D") { handle.key("\u0004") }
        for (s in listOf("|", "/", "-", "~", ":", "_", "$")) Key(s) { handle.type(s) }
        Key("Home") { handle.key("\u001b[H") }
        Key("End") { handle.key("\u001b[F") }
        Key("PgUp") { handle.key("\u001b[5~") }
        Key("PgDn") { handle.key("\u001b[6~") }
        FUNCTION_KEYS.forEachIndexed { i, seq -> Key("F${i + 1}") { handle.key(seq) } }
        if (keyboardKey) Key("⌨") { handle.showKeyboard() }
    }
}

@Composable
private fun Key(label: String, active: Boolean = false, onClick: () -> Unit) {
    Surface(
        shape = RoundedCornerShape(7.dp),
        color = if (active) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.09f),
        border = if (active) null else androidx.compose.foundation.BorderStroke(0.5.dp, Color.White.copy(alpha = 0.08f)),
        modifier = Modifier.height(30.dp).widthIn(min = 34.dp).clickable(onClick = onClick),
    ) {
        Box(contentAlignment = Alignment.Center, modifier = Modifier.padding(horizontal = 7.dp)) {
            Text(label, color = Color.White.copy(alpha = 0.92f), fontSize = 13.sp, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Medium)
        }
    }
}

@Composable
private fun RepeatKey(label: String, onStep: () -> Unit) {
    val currentStep by rememberUpdatedState(onStep)
    val scope = rememberCoroutineScope()
    Surface(
        shape = RoundedCornerShape(7.dp),
        color = Color.White.copy(alpha = 0.09f),
        border = androidx.compose.foundation.BorderStroke(0.5.dp, Color.White.copy(alpha = 0.08f)),
        modifier = Modifier
            .height(30.dp)
            .widthIn(min = 34.dp)
            .pointerInput(Unit) {
                detectTapGestures(
                    onPress = {
                        currentStep()
                        val job = scope.launch {
                            delay(360)
                            while (true) {
                                currentStep()
                                delay(65)
                            }
                        }
                        try {
                            tryAwaitRelease()
                        } finally {
                            job.cancel()
                        }
                    },
                )
            },
    ) {
        Box(contentAlignment = Alignment.Center, modifier = Modifier.padding(horizontal = 7.dp)) {
            Text(label, color = Color.White.copy(alpha = 0.92f), fontSize = 13.sp, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold)
        }
    }
}

// region Colours (Tokyo-Night / Ghostty low-glare palette matching iOS TerminalTheme)

private const val DEFAULT_FG = 0xFFE6EAF0.toInt()
private const val DEFAULT_BG = 0xFF0E1014.toInt()

private val PALETTE = IntArray(256).also { p ->
    val base = intArrayOf(
        0x24283B, 0xF7768E, 0x9ECE6A, 0xE0AF68, 0x7AA2F7, 0xBB9AF7, 0x7DCFFF, 0xC0CAF5,
        0x565F89, 0xFF899D, 0xB9F27C, 0xFFCC7A, 0x8DB6FF, 0xCCA8FF, 0x9CE0FF, 0xEDF1FA,
    )
    for (i in 0 until 16) p[i] = base[i]
    val steps = intArrayOf(0, 95, 135, 175, 215, 255)
    for (i in 0 until 216) p[16 + i] = (steps[i / 36] shl 16) or (steps[(i / 6) % 6] shl 8) or steps[i % 6]
    for (i in 0 until 24) { val v = 8 + i * 10; p[232 + i] = (v shl 16) or (v shl 8) or v }
}

private fun color(c: Long, def: Int): Int = when {
    c == 0L -> def
    c and TerminalEmulator.TRUECOLOR != 0L -> (0xFF000000 or (c and 0xFFFFFF)).toInt()
    else -> 0xFF000000.toInt() or PALETTE[((c - 1).toInt()).coerceIn(0, 255)]
}

private fun cellBg(st: Long): Int {
    val inverse = TerminalEmulator.flags(st) and TerminalEmulator.INVERSE != 0L
    return if (inverse) color(TerminalEmulator.fg(st), DEFAULT_FG) else color(TerminalEmulator.bg(st), DEFAULT_BG)
}

private fun styled(paint: Paint, st: Long) {
    val f = TerminalEmulator.flags(st)
    val inverse = f and TerminalEmulator.INVERSE != 0L
    var fg = if (inverse) color(TerminalEmulator.bg(st), DEFAULT_BG) else {
        // Bold in one of the eight plain colours shows the bright one, as most terminals do.
        val c = TerminalEmulator.fg(st)
        if (f and TerminalEmulator.BOLD != 0L && c in 1L..8L) color(c + 8, DEFAULT_FG) else color(c, DEFAULT_FG)
    }
    if (f and TerminalEmulator.HIDDEN != 0L) fg = cellBg(st)
    if (f and TerminalEmulator.DIM != 0L) fg = (fg and 0x00FFFFFF) or 0x99000000.toInt()
    paint.color = fg
    paint.isFakeBoldText = f and TerminalEmulator.BOLD != 0L
    paint.isUnderlineText = f and TerminalEmulator.UNDERLINE != 0L
    paint.isStrikeThruText = f and TerminalEmulator.STRIKE != 0L
    paint.textSkewX = if (f and TerminalEmulator.ITALIC != 0L) -0.2f else 0f
}

// endregion

/// The view the keyboard types into. It keeps nothing: each committed piece of text, backspace
/// and key goes straight to the terminal.
internal class TermInputView(context: Context) : View(context) {
    var handle: TerminalHandle? = null
    var onTyped: () -> Unit = {}

    init {
        isFocusable = true
        isFocusableInTouchMode = true
    }

    override fun onCheckIsTextEditor() = true

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection {
        outAttrs.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        outAttrs.imeOptions = EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_ACTION_NONE
        return object : BaseInputConnection(this, true) {
            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                editable?.clear()
                text?.toString()?.let { typed(it) }
                return true
            }

            override fun finishComposingText(): Boolean {
                val e = editable
                val s = e?.toString().orEmpty()
                super.finishComposingText()
                e?.clear()
                if (s.isNotEmpty()) typed(s)
                return true
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                val e = editable
                if (e != null && e.isNotEmpty()) return super.deleteSurroundingText(beforeLength, afterLength)
                repeat(beforeLength.coerceAtLeast(1)) { key("\u007f") }
                return true
            }

            override fun sendKeyEvent(event: KeyEvent): Boolean {
                if (event.action == KeyEvent.ACTION_DOWN) onKeyDown(event.keyCode, event)
                return true
            }
        }
    }

    private fun typed(s: String) {
        onTyped()
        handle?.type(s)
    }

    private fun key(seq: String) {
        onTyped()
        handle?.key(seq)
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        val h = handle ?: return super.onKeyDown(keyCode, event)
        val emu = h.emulator
        val seq = when (keyCode) {
            KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> "\r"
            KeyEvent.KEYCODE_DEL -> "\u007f"
            KeyEvent.KEYCODE_FORWARD_DEL -> "\u001b[3~"
            KeyEvent.KEYCODE_TAB -> "\t"
            KeyEvent.KEYCODE_ESCAPE -> "\u001b"
            KeyEvent.KEYCODE_DPAD_UP -> emu.arrow('A')
            KeyEvent.KEYCODE_DPAD_DOWN -> emu.arrow('B')
            KeyEvent.KEYCODE_DPAD_RIGHT -> emu.arrow('C')
            KeyEvent.KEYCODE_DPAD_LEFT -> emu.arrow('D')
            KeyEvent.KEYCODE_MOVE_HOME -> "\u001b[H"
            KeyEvent.KEYCODE_MOVE_END -> "\u001b[F"
            KeyEvent.KEYCODE_PAGE_UP -> "\u001b[5~"
            KeyEvent.KEYCODE_PAGE_DOWN -> "\u001b[6~"
            else -> null
        }
        if (seq != null) { key(seq); return true }
        val u = event.getUnicodeChar(event.metaState and (KeyEvent.META_CTRL_MASK or KeyEvent.META_ALT_MASK).inv())
        if (u == 0) return super.onKeyDown(keyCode, event)
        var s = String(Character.toChars(u))
        if (event.isCtrlPressed) TerminalHandle.controlOf(s[0])?.let { s = it.toString() }
        if (event.isAltPressed) s = "\u001b" + s
        if (event.isCtrlPressed || event.isAltPressed) key(s) else typed(s)
        return true
    }
}
