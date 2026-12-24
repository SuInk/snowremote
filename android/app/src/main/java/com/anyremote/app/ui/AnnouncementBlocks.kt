package com.anyremote.app.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AnnouncementBlock
import com.anyremote.app.core.AnnouncementRun
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL

/// The body of an announcement, piece by piece.
@Composable
fun AnnouncementBlocks(blocks: List<AnnouncementBlock>) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        for (b in blocks) {
            val color = if (b.quote) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.onSurface
            Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min)) {
                if (b.quote) {
                    Box(Modifier.padding(end = 11.dp).width(3.dp).fillMaxHeight().background(MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(2.dp)))
                }
                if (b.indent > 0) {
                    Text(
                        b.marker, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.End,
                        modifier = Modifier.padding(start = ((b.indent - 1) * 22).dp, end = 8.dp).widthIn(min = 18.dp),
                    )
                }
                Block(b, color)
            }
        }
    }
}

@Composable
private fun Block(b: AnnouncementBlock, color: Color) {
    val link = MaterialTheme.colorScheme.primary
    val chip = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.08f)
    when (b.kind) {
        "text" -> Text(announcementText(b.runs, link, chip), style = MaterialTheme.typography.bodyLarge, color = color)
        "heading" -> Text(
            announcementText(b.runs, link, chip), color = color, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 4.dp),
            style = if (b.level <= 2) MaterialTheme.typography.titleLarge else MaterialTheme.typography.titleMedium,
        )
        "code" -> Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(chip).horizontalScroll(rememberScrollState()).padding(12.dp)) {
            Text(b.text, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace, color = color, softWrap = false)
        }
        "image" -> NetImage(b.url, b.text)
        "rule" -> HorizontalDivider()
    }
}

/// Runs as one text; a tap on a link in it opens the browser.
fun announcementText(runs: List<AnnouncementRun>, link: Color, chip: Color): AnnotatedString = buildAnnotatedString {
    for (r in runs) {
        val style = SpanStyle(
            fontWeight = if (r.bold) FontWeight.Bold else null,
            fontStyle = if (r.italic) FontStyle.Italic else null,
            fontFamily = if (r.code) FontFamily.Monospace else null,
            background = if (r.code) chip else Color.Unspecified,
            textDecoration = if (r.strike) TextDecoration.LineThrough else null,
        )
        if (listOf("https://", "http://", "mailto:").any { r.url.startsWith(it) }) {
            withLink(LinkAnnotation.Url(r.url, TextLinkStyles(SpanStyle(color = link)))) { withStyle(style) { append(r.text) } }
        } else {
            withStyle(style) { append(r.text) }
        }
    }
}

@Composable
private fun NetImage(url: String, alt: String) {
    val loaded by produceState<Result<Bitmap>?>(null, url) { value = withContext(Dispatchers.IO) { runCatching { fetchImage(url) } } }
    val bitmap = loaded?.getOrNull()
    if (bitmap != null) {
        Image(
            bitmap.asImageBitmap(), alt.ifEmpty { "图片" }, contentScale = ContentScale.Fit,
            modifier = Modifier.widthIn(max = bitmap.width.dp).fillMaxWidth().aspectRatio(bitmap.width.toFloat() / bitmap.height).clip(RoundedCornerShape(12.dp)),
        )
        return
    }
    Box(
        Modifier.fillMaxWidth().height(160.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.06f)),
        contentAlignment = Alignment.Center,
    ) {
        if (loaded == null) CircularProgressIndicator()
        else Text(alt.ifEmpty { "图片加载失败" }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/// Fetches an image, at most about 2000 pixels a side in memory.
private fun fetchImage(url: String): Bitmap {
    val c = URL(url).openConnection() as HttpURLConnection
    try {
        c.connectTimeout = 20_000
        c.readTimeout = 20_000
        check(c.responseCode == 200) { "HTTP ${c.responseCode}" }
        check(c.contentLengthLong <= 10L shl 20) { "too large" }
        val data = c.inputStream.use { it.readBytes() }
        val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, size)
        var sample = 1
        while (maxOf(size.outWidth, size.outHeight) / sample > 2000) sample *= 2
        return checkNotNull(BitmapFactory.decodeByteArray(data, 0, data.size, BitmapFactory.Options().apply { inSampleSize = sample })) { "not an image" }
    } finally {
        c.disconnect()
    }
}
