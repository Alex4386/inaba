package me.alex4386.inaba.yoke.notify

import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.YokeApp

/** F-Droid's build has no FCM: notifications come over the app's own connection alone. */
object Relay {
    const val available = false

    suspend fun register(app: YokeApp): String? = null

    suspend fun leave(app: YokeApp, inaba: Inaba? = app.inaba.value) {}
}
