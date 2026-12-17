package dev.autoai.mobile

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log

/**
 * 开机、包更新、以及 AlarmManager 延时拉起：若远控曾开启，重新启动前台 runtime。
 */
class BootReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent?) {
    val action = intent?.action ?: return
    when (action) {
      Intent.ACTION_BOOT_COMPLETED,
      Intent.ACTION_LOCKED_BOOT_COMPLETED,
      Intent.ACTION_MY_PACKAGE_REPLACED,
      ACTION_RESTART_RUNTIME -> Unit
      else -> return
    }
    val prefs = context.getSharedPreferences(RuntimeForegroundService.PREFS, Context.MODE_PRIVATE)
    if (!prefs.getBoolean(RuntimeForegroundService.KEY_ENABLED, false)) return
    if (prefs.getBoolean(RuntimeForegroundService.KEY_AUTH_FAILED, false)) {
      Log.w(TAG, "skip restart: authFailed")
      return
    }
    val origin = prefs.getString(RuntimeForegroundService.KEY_ORIGIN, null) ?: return
    val userId = prefs.getString(RuntimeForegroundService.KEY_USER_ID, null) ?: return
    val token = prefs.getString(RuntimeForegroundService.KEY_TOKEN, null) ?: return
    Log.i(TAG, "restart runtime action=$action")
    RuntimeForegroundService.startWithoutProjection(context, origin, userId, token)
  }

  companion object {
    private const val TAG = "AutoAIBoot"
    const val ACTION_RESTART_RUNTIME = "dev.autoai.runtime.RESTART"
  }
}
