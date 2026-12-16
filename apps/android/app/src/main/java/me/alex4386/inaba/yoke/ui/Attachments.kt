package me.alex4386.inaba.yoke.ui

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.text.format.Formatter
import android.webkit.MimeTypeMap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.SaveAlt
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.FileProvider
import com.google.protobuf.ByteString
import com.google.protobuf.UnsafeByteOperations
import inaba.v1.Embed.AttachmentProblem
import inaba.v1.Host
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileNotFoundException
import java.nio.ByteBuffer
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.ComposerInput
import me.alex4386.inaba.yoke.thread.Reading
import me.alex4386.inaba.yoke.thread.readUpTo

// Files going with a message, in the open thread's composer, a queued message's editor and a new thread: picked, checked
// against the host's caps, shown, and opened. Inaba Yoke's Attachments.swift, and the attachment half of Composer.swift
// and NewThreadView.swift.

/** The authority of the app's FileProvider (AndroidManifest.xml), which lends other apps the files under cache/shared. */
internal val Context.fileAuthority get() = "$packageName.files"

/**
 * An image's bytes as a bitmap, turned the way it was taken: read at half the size again and again while its shorter side
 * stays at least side pixels, and while it is more than memory and a canvas take. Null when the bytes are no image.
 */
internal fun decodeImage(bytes: ByteArray, side: Int): Bitmap? = runCatching {
    fun sample(w: Int, h: Int): Int {
        var s = 1
        while ((w / (s * 2) >= side && h / (s * 2) >= side) || (w / s).toLong() * (h / s) > 16_000_000) s *= 2
        return s
    }
    if (Build.VERSION.SDK_INT >= 28) {
        ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(bytes))) { d, info, _ ->
            // In ordinary memory: a bitmap kept on the graphics card cannot be scaled or written out as JPEG.
            d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            d.setTargetSampleSize(sample(info.size.width, info.size.height))
        }
    } else {
        // shortcut: before Android 9 a photo taken sideways is not turned upright, with androidx.exifinterface if that is missed.
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample(o.outWidth, o.outHeight) })
    }
}.getOrNull()

/** The formats agents read as they are. */
private val READABLE = setOf("image/jpeg", "image/png", "image/gif", "image/webp")

/**
 * A photo as agents take it: JPEG when it is another format (HEIC, AVIF), made smaller while it is over the host's image
 * cap. Formats agents read under the cap go as they are (agentReadyImage in NewThreadView.swift).
 */
internal fun agentReadyImage(bytes: ByteArray, mime: String): Pair<ByteArray, String> {
    if (mime in READABLE && bytes.size <= ComposerInput.MAX_IMAGE_BYTES) return bytes to mime
    var image = decodeImage(bytes, 2048) ?: return bytes to mime
    fun jpeg() = ByteArrayOutputStream().also { image.compress(Bitmap.CompressFormat.JPEG, 85, it) }.toByteArray()
    var out = jpeg()
    while (out.size > ComposerInput.MAX_IMAGE_BYTES && image.width > 16 && image.height > 16) {
        image = Bitmap.createScaledBitmap(image, (image.width * 0.7).toInt(), (image.height * 0.7).toInt(), true)
        out = jpeg()
    }
    return out to "image/jpeg"
}

/** A file picked: its bytes, or null when it is too large to hold and is read from its Uri as it goes up (Upload.local). */
private class Picked(val name: String, val mime: String, val data: ByteArray?, val size: Long)

/** What another app handed over at a Uri: its name, type and bytes; a photo made agent-ready when convert says so. */
private fun read(context: Context, uri: Uri, convert: Boolean): Picked {
    val resolver = context.contentResolver
    val shown = runCatching { resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null } }.getOrNull()
    val name = shown ?: uri.lastPathSegment?.substringAfterLast('/') ?: "file"
    val mime = resolver.getType(uri) ?: MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()).orEmpty()
    val photo = convert && mime.startsWith("image/")
    // Held in memory up to what a host from before uploads takes in a message; past that only counted, and it goes up
    // from the Uri. A photo is made smaller before it is checked, so more of it is read, but not more than memory surely holds.
    val limit = if (photo) 32 shl 20 else ComposerInput.MAX_FILE_BYTES
    val (data, size) = (resolver.openInputStream(uri) ?: throw FileNotFoundException(name)).use { input ->
        val head = input.readUpTo(limit + 1)
        var size = head.size.toLong()
        // Counted no further than one byte past the upload cap, enough to refuse it.
        val buffer = ByteArray(64 shl 10)
        while (head.size > limit && size <= ComposerInput.MAX_UPLOAD_BYTES) size += input.read(buffer).takeIf { it >= 0 } ?: break
        head to size
    }
    if (data.size > limit) return Picked(name, mime, null, size)
    if (!photo) return Picked(name, mime, data, size)
    val (ready, type) = agentReadyImage(data, mime)
    return Picked(if (type == mime) name else name.substringBeforeLast('.') + ".jpg", type, ready, ready.size.toLong())
}

/** Why the file named was refused, with the host's caps in it, as the composer and a new thread say it (ComposerInput.Problem.message). */
internal fun AttachmentProblem.message(context: Context, name: String): String {
    return when (this) {
        AttachmentProblem.ATTACHMENT_PROBLEM_EMPTY -> context.getString(R.string.attach_empty, name)
        AttachmentProblem.ATTACHMENT_PROBLEM_TOO_MANY -> context.getString(R.string.attach_too_many, ComposerInput.MAX_ATTACHMENTS, name)
        AttachmentProblem.ATTACHMENT_PROBLEM_FILE_TOO_LARGE -> context.getString(R.string.attach_file_too_large, name, "${ComposerInput.MAX_UPLOAD_BYTES shr 30} GiB")
        else -> context.getString(R.string.attach_refused, name)
    }
}

/** The ways to add files to a message, and how many reads are under way. */
internal class Attach(
    val reading: Int,
    /** Null on a device with no camera. */
    val camera: (() -> Unit)?,
    val photos: () -> Unit,
    val files: () -> Unit,
    val paste: () -> Unit,
    /** Whether the clipboard holds an image or a file; asked while the app has the focus, as the system answers only then. */
    val canPaste: () -> Boolean,
    /** Files another app handed over, as by a drop. */
    val take: (List<Uri>) -> Unit,
)

/**
 * The system's camera, photo picker, document picker and clipboard, each adding what it gives to the attachments held:
 * a file that fits the host's caps beside them is added, one that does not is refused with the reason. started is
 * called as a round of reading begins, for what was refused before to go. The reads run in reading, which the screen's
 * view model keeps: what the callbacks touch has to live as long as it does.
 */
@Composable
internal fun rememberAttach(reading: Reading, held: () -> List<Host.Attachment>, add: (Host.Attachment) -> Unit, refused: (String) -> Unit, started: () -> Unit = {}): Attach {
    val context = LocalContext.current
    val take = { uris: List<Uri>, convert: Boolean ->
        if (uris.isNotEmpty()) {
            if (reading.count == 0) started()
            reading.launch {
                for (uri in uris) {
                    try {
                        // Off the main thread: a file kept in the cloud is fetched first, and a photo is re-encoded.
                        val f = withContext(Dispatchers.IO) { read(context.applicationContext, uri, convert) }
                        val now = held()
                        val problem = ComposerInput.problem(f.size, now.size)
                        if (problem != null) {
                            refused(problem.message(context, f.name))
                        } else {
                            // The host tells images from other files by the type, so an unknown type must not be left empty.
                            val a = Host.Attachment.newBuilder().setName(f.name).setMimeType(f.mime.ifEmpty { "application/octet-stream" })
                            add((if (f.data != null) a.setData(UnsafeByteOperations.unsafeWrap(f.data)) else a.setPath(uri.toString()).setSize(f.size)).build())
                        }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        refused("${uri.lastPathSegment?.substringAfterLast('/') ?: uri}: ${Problem.describe(e)}")
                    }
                }
            }
        }
    }
    // The camera writes its photo where the FileProvider lets it; the one before is written over.
    val shot = remember { File(context.cacheDir, "shared/photo.jpg") }
    val shotUri = remember { FileProvider.getUriForFile(context, context.fileAuthority, shot) }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { if (it) take(listOf(shotUri), true) }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(ComposerInput.MAX_ATTACHMENTS)) { take(it, true) }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { take(it, false) }
    val clipboard = remember { context.getSystemService(ClipboardManager::class.java) }
    return Attach(
        reading = reading.count,
        camera = if (context.packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)) {
            {
                shot.parentFile?.mkdirs()
                // No camera app after all: nothing opens.
                runCatching { camera.launch(shotUri) }
            }
        } else null,
        photos = { runCatching { photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) } },
        files = { runCatching { files.launch(arrayOf("*/*")) } },
        // What was copied is taken as it is, as the Swift takes it: a copied file, or a copied image's own bytes.
        paste = { clipboard.primaryClip?.let { c -> take((0 until c.itemCount).mapNotNull { c.getItemAt(it).uri }, false) } },
        // The description alone is read, which does not bring up the system's "pasted from" notice.
        canPaste = {
            clipboard.primaryClipDescription?.let { d ->
                (0 until d.mimeTypeCount).any { i -> d.getMimeType(i).let { !it.startsWith("text/") || it == ClipDescription.MIMETYPE_TEXT_URILIST } }
            } == true
        },
        take = { take(it, false) },
    )
}

/** The + beside a message box: Camera, Choose Photo, Choose Files, Paste (Composer.attachMenu). */
@Composable
internal fun AttachMenu(attach: Attach, enabled: Boolean = true) {
    var open by remember { mutableStateOf(false) }
    Box {
        FilledTonalIconButton(onClick = { open = true }, enabled = enabled) { Icon(Icons.Filled.Add, stringResource(R.string.attach_files)) }
        DropdownMenu(open, { open = false }) {
            val pick = { way: () -> Unit ->
                open = false
                way()
            }
            attach.camera?.let { Item(stringResource(R.string.camera), Icons.Outlined.PhotoCamera) { pick(it) } }
            Item(stringResource(R.string.choose_photo), Icons.Outlined.PhotoLibrary) { pick(attach.photos) }
            Item(stringResource(R.string.choose_files), Icons.Outlined.Folder) { pick(attach.files) }
            Item(stringResource(R.string.paste), Icons.Outlined.ContentPaste, enabled = remember { attach.canPaste() }) { pick(attach.paste) }
        }
    }
}

/**
 * The files going with a message: images as thumbnails, other files by name, each with a button to take it off; a spinner
 * while more are read. progress has, by place, how much of each file going up the host has.
 */
@Composable
internal fun AttachmentRow(attachments: List<Host.Attachment>, reading: Boolean, enabled: Boolean = true, progress: Map<Int, Float> = emptyMap(), onRemove: (Int) -> Unit) {
    val tile = Modifier.size(64.dp).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceContainerHighest)
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        attachments.forEachIndexed { i, a -> Uploading(progress[i]) {
            val remove = stringResource(R.string.remove_named, a.name.ifEmpty { a.path })
            if (a.mimeType.startsWith("image/") && !a.data.isEmpty) {
                Box {
                    Thumbnail(a.data, a.name, 64.dp)
                    // Material's smallest button over the picture's corner, its touch target the full 48dp around it.
                    FilledIconButton(
                        onClick = { onRemove(i) }, enabled = enabled,
                        colors = IconButtonDefaults.filledIconButtonColors(containerColor = Color.Black.copy(alpha = 0.6f), contentColor = Color.White),
                        modifier = Modifier.align(Alignment.TopEnd).offset(6.dp, (-6).dp).minimumInteractiveComponentSize().size(IconButtonDefaults.extraSmallContainerSize()),
                    ) { Icon(Icons.Filled.Close, remove, Modifier.size(IconButtonDefaults.extraSmallIconSize)) }
                }
            } else {
                Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(10.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        FileChip(a)
                        IconButton(onClick = { onRemove(i) }, enabled = enabled) { Icon(Icons.Filled.Close, remove, Modifier.size(18.dp)) }
                    }
                }
            }
        } }
        if (reading) Box(tile, contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) }
    }
}

/** A file going up ahead of its message, while it does: a bar along the foot of what shows it, filling as the host takes its pieces. */
@Composable
internal fun Uploading(progress: Float?, content: @Composable () -> Unit) {
    Box {
        content()
        if (progress != null) {
            Box(Modifier.matchParentSize().padding(horizontal = 8.dp, vertical = 2.dp), contentAlignment = Alignment.BottomCenter) {
                LinearProgressIndicator(progress = { progress }, Modifier.fillMaxWidth())
            }
        }
    }
}

/** A file the host saved for the agent, or one pointed at by path: its name, and its size when known (FileChip). */
@Composable
internal fun FileChip(a: Host.Attachment, modifier: Modifier = Modifier) {
    val size = if (a.data.isEmpty) a.size else a.data.size().toLong()
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(8.dp), modifier = modifier.widthIn(max = 240.dp)) {
        Row(Modifier.padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(Icons.Outlined.Description, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(a.name.ifEmpty { a.path }, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.MiddleEllipsis, style = MaterialTheme.typography.labelLarge)
            if (size > 0) Text(Formatter.formatShortFileSize(LocalContext.current, size), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/**
 * An image's bytes drawn as a square: scaled down once, off the main thread, rather than decoded in full each time the
 * box around it is drawn again, as on every key typed (Thumbnail).
 */
@Composable
internal fun Thumbnail(data: ByteString, name: String, side: Dp) {
    val px = with(LocalDensity.current) { side.roundToPx() }
    val image by produceState<ImageBitmap?>(null, data) { value = withContext(Dispatchers.Default) { decodeImage(data.toByteArray(), px)?.asImageBitmap() } }
    Box(Modifier.size(side).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceContainerHighest)) {
        image?.let { Image(it, name, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize()) }
    }
}

/**
 * An image at full size over the screen: pinched or double-tapped to zoom, dragged about, shared with another app or
 * saved to a place the person picks. What Quick Look does for the iPhone app (SentImage's quickLookPreview).
 */
@Composable
internal fun ImageViewer(a: Host.Attachment, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    // A name from the host is not a path here.
    val name = File(a.name).name.ifEmpty { "image." + (MimeTypeMap.getSingleton().getExtensionFromMimeType(a.mimeType) ?: "png") }
    val image by produceState<ImageBitmap?>(null, a) { value = withContext(Dispatchers.Default) { decodeImage(a.data.toByteArray(), 2048)?.asImageBitmap() } }
    val save = rememberLauncherForActivityResult(remember(a.mimeType) { ActivityResultContracts.CreateDocument(a.mimeType) }) { to ->
        if (to != null) scope.launch(Dispatchers.IO) { runCatching { context.contentResolver.openOutputStream(to)?.use { a.data.writeTo(it) } } }
    }
    Dialog(onDismiss, DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black), contentAlignment = Alignment.Center) {
            val shown = image
            if (shown == null) CircularProgressIndicator(color = Color.White) else ZoomableImage(shown, name, Modifier.fillMaxSize())
            Row(Modifier.align(Alignment.TopCenter).fillMaxWidth().background(Color.Black.copy(alpha = 0.5f)).padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClick = onDismiss) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back), tint = Color.White) }
                Text(name, Modifier.weight(1f), color = Color.White, maxLines = 1, overflow = TextOverflow.MiddleEllipsis, style = MaterialTheme.typography.titleMedium)
                IconButton(onClick = { scope.launch { share(context, a, name) } }) { Icon(Icons.Outlined.Share, stringResource(R.string.share), tint = Color.White) }
                IconButton(onClick = { runCatching { save.launch(name) } }) { Icon(Icons.Outlined.SaveAlt, stringResource(R.string.save), tint = Color.White) }
            }
        }
    }
}

/** An image fitted to its place: pinched or double-tapped to zoom, and dragged about no further than its edge. */
@Composable
internal fun ZoomableImage(image: ImageBitmap, name: String, modifier: Modifier = Modifier) {
    Image(image, name, contentScale = ContentScale.Fit, modifier = modifier.zoomable(remember { Zoom() }))
}

/** How far something shown is zoomed and moved, for zoomable. */
internal class Zoom {
    var scale by mutableFloatStateOf(1f)
    var offset by mutableStateOf(Offset.Zero)
}

/**
 * Pinched or double-tapped to zoom, up to 8 times, and dragged about no further than its edge while zoomed. One finger
 * at the size it fits is left to what is under it, so a list zoomed this way still scrolls; zoomed, a drag up or down
 * past the edge goes to onOverflowY (as a distance in the unzoomed content), for a list to scroll by.
 */
internal fun Modifier.zoomable(zoom: Zoom, onOverflowY: ((Float) -> Unit)? = null): Modifier = this
    .pointerInput(zoom) {
        detectTapGestures(onDoubleTap = {
            zoom.scale = if (zoom.scale > 1f) 1f else 2.5f
            zoom.offset = Offset.Zero
        })
    }
    .pointerInput(zoom) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false)
            do {
                // Before what is under it, which would take two fingers' drag for a scroll of its own.
                val event = awaitPointerEvent(PointerEventPass.Initial)
                if (event.changes.count { it.pressed } > 1 || zoom.scale > 1f) {
                    zoom.scale = (zoom.scale * event.calculateZoom()).coerceIn(1f, 8f)
                    val pan = event.calculatePan()
                    val (x, y) = size.width * (zoom.scale - 1) / 2 to size.height * (zoom.scale - 1) / 2
                    val wantY = zoom.offset.y + pan.y
                    zoom.offset = Offset((zoom.offset.x + pan.x).coerceIn(-x, x), wantY.coerceIn(-y, y))
                    onOverflowY?.invoke((wantY - zoom.offset.y) / zoom.scale)
                    event.changes.forEach { if (it.positionChanged()) it.consume() }
                }
            } while (event.changes.any { it.pressed })
        }
    }
    .graphicsLayer {
        scaleX = zoom.scale
        scaleY = zoom.scale
        translationX = zoom.offset.x
        translationY = zoom.offset.y
    }

/** Hands an image to the system's share sheet, as a file the app lends for that. */
private suspend fun share(context: Context, a: Host.Attachment, name: String) {
    runCatching {
        val file = File(context.cacheDir, "shared/$name")
        withContext(Dispatchers.IO) {
            file.parentFile?.mkdirs()
            file.outputStream().use { a.data.writeTo(it) }
        }
        val uri = FileProvider.getUriForFile(context, context.fileAuthority, file)
        val send = Intent(Intent.ACTION_SEND).setType(a.mimeType).putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        // The sheet's own preview reads the image through this.
        send.clipData = ClipData.newRawUri(null, uri)
        context.startActivity(Intent.createChooser(send, null))
    }
}
