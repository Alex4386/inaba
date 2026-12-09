package me.alex4386.inaba.yoke.ui

import android.graphics.BitmapFactory
import android.icu.text.ListFormatter
import android.os.Build
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import inaba.v1.Server
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.stableHue

/** People's pictures by the path the server gave, which changes when the picture does. */
private val pictures = LruCache<String, ImageBitmap>(64)

/** A person: their picture, or their initial on a colour made from their id, as the web UI and iOS draw it (Avatar in Shared.swift). */
@Composable
internal fun Avatar(inaba: Inaba, id: String, url: String, name: String, size: Dp, modifier: Modifier = Modifier) {
    val picture by produceState(pictures.get(url), url) {
        // A removed picture goes, not only a changed one.
        value = pictures.get(url)
        if (value == null && url.isNotEmpty()) {
            // The server gives a path under its own address, such as /v1/avatars/{id}?v=….
            value = inaba.bytes(url)?.let { withContext(Dispatchers.Default) { BitmapFactory.decodeByteArray(it, 0, it.size)?.asImageBitmap() } }?.also { pictures.put(url, it) }
        }
    }
    val shown = picture
    if (shown != null) {
        Image(shown, null, modifier.size(size).clip(CircleShape), contentScale = ContentScale.Crop)
    } else {
        Box(modifier.size(size).background(Color.hsv(stableHue(id).toFloat(), 0.55f, 0.65f), CircleShape), contentAlignment = Alignment.Center) {
            Text(name.take(1).uppercase(), color = Color.White, fontSize = with(LocalDensity.current) { (size * 0.45f).toSp() }, fontWeight = FontWeight.SemiBold)
        }
    }
}

/** Who else is here: up to three pictures, then how many more (PeopleStack in ThreadsList.swift). */
@Composable
internal fun PeopleStack(inaba: Inaba, people: List<Server.Presence>) {
    // One circle a person, however many tabs they have open.
    val unique = people.distinctBy { it.userId }
    if (unique.isEmpty()) return
    val names = unique.map { it.name }
    val here = stringResource(R.string.here, if (Build.VERSION.SDK_INT >= 26) ListFormatter.getInstance().format(names) else names.joinToString(", "))
    Row(Modifier.clearAndSetSemantics { contentDescription = here }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy((-6).dp)) {
        for (p in unique.take(3)) Avatar(inaba, p.userId, p.avatarUrl, p.name, 18.dp, Modifier.border(1.5.dp, MaterialTheme.colorScheme.surface, CircleShape))
        if (unique.size > 3) {
            Text("+${unique.size - 3}", Modifier.padding(start = 9.dp), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
