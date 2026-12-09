package me.alex4386.inaba.yoke.notify

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** Opens the connection again after the phone starts or the app is updated: YokeApp's start does it. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {}
}
