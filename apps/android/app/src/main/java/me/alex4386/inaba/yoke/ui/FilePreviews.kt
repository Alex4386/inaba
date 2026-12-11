package me.alex4386.inaba.yoke.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.BitmapRegionDecoder
import android.graphics.ImageDecoder
import android.graphics.drawable.Animatable
import android.graphics.drawable.AnimatedImageDrawable
import android.graphics.drawable.Drawable
import android.graphics.pdf.PdfRenderer
import android.media.ExifInterface
import android.net.Uri
import android.os.Build
import android.os.ParcelFileDescriptor
import android.view.Gravity
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.VideoView
import androidx.compose.foundation.Canvas
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.material3.Text
import androidx.compose.material3.Slider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.IconButton
import androidx.compose.material3.Icon
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Pause
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.caverock.androidsvg.SVG
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.R
import java.io.File
import kotlin.math.ceil
import kotlin.math.min
import kotlin.math.roundToInt

// What a file of the thread's folder that is not text shows in the page: the iPhone hands it to Quick Look
// (FilePreviews.swift's QuickLookPreview), which Android has none of, so each kind it shows is drawn here by the
// platform's own decoder or player. Office documents have no previewer on Android and stay with Open.

/** What kind of file shows in the page, from its type as the host says it or as its name does. */
internal enum class Media { Picture, Pdf, Video, Audio }

internal fun mediaOf(vararg mimes: String): Media? = mimes.firstNotNullOfOrNull {
    when {
        it.startsWith("image/") -> Media.Picture
        it == "application/pdf" -> Media.Pdf
        it.startsWith("video/") -> Media.Video
        it.startsWith("audio/") -> Media.Audio
        else -> null
    }
}

/** A picture that moves (a GIF, a WebP, an animated PNG), playing; null for one that does not, or before Android 9. */
internal fun animated(file: File, mime: String): Drawable? {
    if (Build.VERSION.SDK_INT < 28 || mime !in listOf("image/gif", "image/webp", "image/png", "image/apng", "image/avif", "image/heif")) return null
    return runCatching {
        // Told by the header: a still one is decoded at a pixel and dropped, not at full size, for the sampled path to show.
        ImageDecoder.decodeDrawable(ImageDecoder.createSource(file)) { decoder, info, _ -> if (!info.isAnimated) decoder.setTargetSize(1, 1) } as? AnimatedImageDrawable
    }.getOrNull()
}

/** A picture that moves, fitted and playing, pinched to zoom as a still one is. */
@Composable
internal fun AnimatedPicture(drawable: Drawable, name: String) {
    DisposableEffect(drawable) {
        (drawable as? Animatable)?.start()
        onDispose { (drawable as? Animatable)?.stop() }
    }
    AndroidView(
        factory = { c -> ImageView(c).apply { scaleType = ImageView.ScaleType.FIT_CENTER; contentDescription = name } },
        update = { it.setImageDrawable(drawable) },
        modifier = Modifier.fillMaxSize().clipToBounds().zoomable(remember { Zoom() }),
    )
}

/**
 * A still picture fitted to the page from its copy sampled down, with the part on screen decoded again from the file at
 * the detail the zoom asks for, so a large screenshot or photo is sharp when zoomed, as Quick Look's is.
 * shortcut: a photo the camera stored turned (EXIF) is not sharpened, as the region decoder does not turn it; and only
 * what is on screen is decoded at once, one piece, not tiles kept while panning.
 */
@Composable
internal fun SharpImage(base: ImageBitmap, file: File, name: String) {
    val zoom = remember { Zoom() }
    var box by remember { mutableStateOf(IntSize.Zero) }
    // A piece of the picture at full detail, and where on the unzoomed page it goes.
    var detail by remember { mutableStateOf<Pair<ImageBitmap, Rect>?>(null) }
    val decoder by produceState<BitmapRegionDecoder?>(null, file) {
        value = withContext(Dispatchers.IO) {
            runCatching {
                val turned = ExifInterface(file.path).getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)
                @Suppress("DEPRECATION")
                if (turned > ExifInterface.ORIENTATION_NORMAL) null else BitmapRegionDecoder.newInstance(file.path, false)
            }.getOrNull()
        }
        awaitDispose { value?.let { d -> synchronized(d) { d.recycle() } } }
    }
    LaunchedEffect(decoder) {
        val d = decoder ?: return@LaunchedEffect
        snapshotFlow { Triple(zoom.scale, zoom.offset, box) }.collectLatest { (s, t, b) ->
            if (s <= 1.05f || b == IntSize.Zero) {
                detail = null
                return@collectLatest
            }
            // Once the fingers rest.
            delay(150)
            val (iw, ih) = d.width to d.height
            val f = min(b.width / iw.toFloat(), b.height / ih.toFloat())
            val (left, top) = (b.width - iw * f) / 2 to (b.height - ih * f) / 2
            val (cx, cy) = b.width / 2f to b.height / 2f
            // What of the unzoomed page is on screen, then of the picture.
            val x0 = maxOf(cx + (-t.x - cx) / s, left)
            val x1 = minOf(cx + (b.width - t.x - cx) / s, left + iw * f)
            val y0 = maxOf(cy + (-t.y - cy) / s, top)
            val y1 = minOf(cy + (b.height - t.y - cy) / s, top + ih * f)
            if (x1 <= x0 || y1 <= y0) return@collectLatest
            val src = android.graphics.Rect(
                ((x0 - left) / f).toInt(), ((y0 - top) / f).toInt(),
                ceil((x1 - left) / f).toInt().coerceAtMost(iw), ceil((y1 - top) / f).toInt().coerceAtMost(ih),
            )
            // No more of the picture's pixels than the screen's.
            var sample = 1
            while (sample * 2 <= 1f / (f * s)) sample *= 2
            val piece = withContext(Dispatchers.IO) {
                runCatching { synchronized(d) { d.decodeRegion(src, BitmapFactory.Options().apply { inSampleSize = sample }) } }.getOrNull()
            } ?: return@collectLatest
            detail = piece.asImageBitmap() to Rect(left + src.left * f, top + src.top * f, left + src.right * f, top + src.bottom * f)
        }
    }
    Box(Modifier.fillMaxSize().clipToBounds().onSizeChanged { box = it }) {
        Box(Modifier.fillMaxSize().zoomable(zoom)) {
            Image(base, name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
            detail?.let { (piece, at) ->
                Canvas(Modifier.fillMaxSize()) {
                    drawImage(piece, dstOffset = IntOffset(at.left.roundToInt(), at.top.roundToInt()), dstSize = IntSize(at.width.roundToInt(), at.height.roundToInt()))
                }
            }
        }
    }
}

/**
 * An SVG drawn as a picture, pinched to zoom, from its text (the source shown, or what is being edited). AndroidSVG draws
 * onto a canvas: no script runs, and nothing is fetched, as no SVGExternalFileResolver is registered.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun SvgPreview(text: String, name: String) {
    val drawn by produceState<Result<ImageBitmap>?>(null, text) {
        value = withContext(Dispatchers.Default) {
            runCatching {
                // An entity declared in the file could expand to gigabytes (a billion laughs); entities are not read.
                SVG.setInternalEntitiesEnabled(false)
                val svg = SVG.getFromString(text)
                // Without a view box it would be drawn at its own size in a corner, not scaled to fill (agentPicture).
                if (svg.documentViewBox == null && svg.documentWidth > 0 && svg.documentHeight > 0) svg.setDocumentViewBox(0f, 0f, svg.documentWidth, svg.documentHeight)
                val box = svg.documentViewBox
                val ratio = if (box != null && box.width() > 0 && box.height() > 0) box.width() / box.height() else 1f
                val w = if (ratio >= 1) 2048 else (2048 * ratio).toInt().coerceAtLeast(1)
                val h = if (ratio >= 1) (2048 / ratio).toInt().coerceAtLeast(1) else 2048
                svg.documentWidth = w.toFloat()
                svg.documentHeight = h.toFloat()
                Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also { svg.renderToCanvas(android.graphics.Canvas(it)) }.asImageBitmap()
            }
        }
    }
    val got = drawn
    when {
        got == null -> LoadingIndicator()
        got.isFailure -> Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_open_file), got.exceptionOrNull()?.message.orEmpty())
        else -> ZoomableImage(got.getOrThrow(), name, Modifier.fillMaxSize())
    }
}

/**
 * A PDF's pages one under another, each drawn by the platform's PdfRenderer as it scrolls into view; pinched to zoom,
 * and dragged about and on through the pages while zoomed.
 * shortcut: pages are drawn at one and a half times the page's width, so the finest print blurs past that zoom; draw
 * the zoomed part again, as SharpImage does, if PDFs are read closely here.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun PdfPreview(file: File) {
    // The pages' sizes, read once; the renderer draws one page at a time, so each use holds it.
    val opened by produceState<Result<Pair<PdfRenderer, List<IntSize>>>?>(null, file) {
        val r = withContext(Dispatchers.IO) {
            runCatching {
                val pdf = PdfRenderer(ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY))
                pdf to List(pdf.pageCount) { i -> pdf.openPage(i).let { p -> IntSize(p.width, p.height).also { p.close() } } }
            }
        }
        value = r
        awaitDispose { r.getOrNull()?.first?.let { pdf -> synchronized(pdf) { pdf.close() } } }
    }
    val got = opened
    when {
        got == null -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { LoadingIndicator() }
        got.isFailure -> Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_open_file), got.exceptionOrNull()?.message.orEmpty())
        else -> {
            val (pdf, sizes) = got.getOrThrow()
            val zoom = remember { Zoom() }
            val list = rememberLazyListState()
            val density = LocalDensity.current
            BoxWithConstraints(Modifier.fillMaxSize().clipToBounds()) {
                val width = constraints.maxWidth - with(density) { 16.dp.roundToPx() }
                LazyColumn(
                    Modifier.fillMaxSize().zoomable(zoom) { list.dispatchRawDelta(-it) }, state = list,
                    contentPadding = PaddingValues(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(sizes.size) { i ->
                        val size = sizes[i]
                        val height = width * size.height / maxOf(1, size.width)
                        val page by produceState<ImageBitmap?>(null, i, width) {
                            value = withContext(Dispatchers.IO) {
                                runCatching {
                                    synchronized(pdf) {
                                        val p = pdf.openPage(i)
                                        try {
                                            Bitmap.createBitmap(width * 3 / 2, height * 3 / 2, Bitmap.Config.ARGB_8888).also {
                                                it.eraseColor(android.graphics.Color.WHITE)
                                                p.render(it, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                                            }
                                        } finally {
                                            p.close()
                                        }
                                    }
                                }.getOrNull()?.asImageBitmap()
                            }
                        }
                        val said = stringResource(R.string.page_of, i + 1, sizes.size)
                        Box(Modifier.fillMaxWidth().height(with(density) { height.toDp() }).background(Color.White).semantics { contentDescription = said }) {
                            page?.let { Image(it, null, Modifier.fillMaxSize()) }
                        }
                    }
                }
            }
        }
    }
}

/**
 * A video or a sound played by the platform's player, with its controls (play, pause, the position) under it in the
 * page, as Quick Look plays them. Not the framework's MediaController: its own window takes Back to hide itself, and a
 * sound's, once hidden, could not be had again. A sound shows what it is above its controls.
 */
@Composable
internal fun MediaPreview(file: File, audio: Boolean, above: @Composable () -> Unit) {
    var player by remember { mutableStateOf<VideoView?>(null) }
    var duration by remember { mutableIntStateOf(0) }
    var position by remember { mutableIntStateOf(0) }
    var playing by remember { mutableStateOf(false) }
    // Where the thumb is while dragged, so the player's position does not pull it back.
    var dragging by remember { mutableStateOf<Float?>(null) }
    LaunchedEffect(player, duration) {
        val p = player ?: return@LaunchedEffect
        if (duration <= 0) return@LaunchedEffect
        while (true) {
            position = p.currentPosition
            playing = p.isPlaying
            delay(250)
        }
    }
    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            if (audio) Box(Modifier.align(Alignment.Center)) { above() }
            AndroidView(
                factory = { c ->
                    FrameLayout(c).apply {
                        val video = VideoView(c)
                        val size = if (audio) 1 else FrameLayout.LayoutParams.MATCH_PARENT
                        addView(video, FrameLayout.LayoutParams(size, size, Gravity.CENTER))
                        // The first frame shows until played, as Quick Look waits to be.
                        video.setOnPreparedListener {
                            video.seekTo(1)
                            duration = it.duration
                        }
                        video.setOnCompletionListener { playing = false }
                        video.setVideoURI(Uri.fromFile(file))
                        player = video
                    }
                },
                onRelease = { (it.getChildAt(0) as? VideoView)?.stopPlayback() },
                modifier = Modifier.fillMaxSize(),
            )
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(enabled = duration > 0, onClick = {
                val p = player ?: return@IconButton
                if (p.isPlaying) p.pause() else p.start()
                playing = p.isPlaying
            }) {
                Icon(if (playing) Icons.Filled.Pause else Icons.Filled.PlayArrow, stringResource(if (playing) R.string.pause else R.string.play))
            }
            Text(clock(dragging?.toInt() ?: position), style = MaterialTheme.typography.labelMedium)
            val label = stringResource(R.string.position)
            Slider(
                value = dragging ?: position.toFloat(), valueRange = 0f..duration.coerceAtLeast(1).toFloat(), enabled = duration > 0,
                onValueChange = { dragging = it },
                onValueChangeFinished = {
                    dragging?.let { player?.seekTo(it.toInt()); position = it.toInt() }
                    dragging = null
                },
                modifier = Modifier.weight(1f).padding(horizontal = 8.dp).semantics { contentDescription = label },
            )
            Text(clock(duration), style = MaterialTheme.typography.labelMedium)
        }
    }
}

/** A position in milliseconds as m:ss, or h:mm:ss for an hour or more. */
private fun clock(ms: Int): String {
    val s = ms.coerceAtLeast(0) / 1000
    return if (s >= 3600) "%d:%02d:%02d".format(s / 3600, s / 60 % 60, s % 60) else "%d:%02d".format(s / 60, s % 60)
}
