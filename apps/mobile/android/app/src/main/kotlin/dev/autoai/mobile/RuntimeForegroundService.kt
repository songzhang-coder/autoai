package dev.autoai.mobile

import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.os.SystemClock
import android.util.Log
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 前台常驻 autoai-runtime（rc2）。
 * 截屏走 MediaProjection（写 AUTOAI_FRAME_JPEG）；二进制从 assets 抽出。
 *
 * 进程被系统杀掉后 START_STICKY 会以 null intent 拉起：从 prefs 恢复凭证再上线。
 * runtime 子进程意外退出时由 watchdog 拉起；令牌作废则停自动重启并标 authFailed。
 */
class RuntimeForegroundService : Service() {
  private var process: Process? = null
  private val keepWatching = AtomicBoolean(false)
  private var watchThread: Thread? = null
  private var logThread: Thread? = null
  private var restartAttempts = 0
  private var processStartedAt = 0L
  private var logMarkAtStart = 0L

  override fun onBind(intent: Intent?): IBinder? = null

  override fun onCreate() {
    super.onCreate()
    active = this
  }

  override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
    when (intent?.action) {
      ACTION_STOP -> {
        stopRuntime(clearBoot = true)
        ScreenCapture.stop()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
        return START_NOT_STICKY
      }
      else -> {
        val prefs = getSharedPreferences(PREFS, MODE_PRIVATE)
        val origin = intent?.getStringExtra(EXTRA_ORIGIN).orEmpty().ifBlank {
          prefs.getString(KEY_ORIGIN, "").orEmpty()
        }
        val userId = intent?.getStringExtra(EXTRA_USER_ID).orEmpty().ifBlank {
          prefs.getString(KEY_USER_ID, "").orEmpty()
        }
        val token = intent?.getStringExtra(EXTRA_TOKEN).orEmpty().ifBlank {
          prefs.getString(KEY_TOKEN, "").orEmpty()
        }
        if (origin.isBlank() || userId.isBlank() || token.isBlank()) {
          Log.e(TAG, "missing origin/userId/token (intent=${intent == null})")
          stopSelf()
          return START_NOT_STICKY
        }
        if (intent == null) {
          Log.i(TAG, "sticky restart: restore from prefs")
        }
        val projCode = intent?.getIntExtra(EXTRA_PROJ_CODE, 0) ?: 0
        val projData = if (intent == null) {
          null
        } else if (Build.VERSION.SDK_INT >= 33) {
          intent.getParcelableExtra(EXTRA_PROJ_DATA, Intent::class.java)
        } else {
          @Suppress("DEPRECATION")
          intent.getParcelableExtra(EXTRA_PROJ_DATA)
        }
        val withProjection = projCode != 0 && projData != null
        startAsForeground(withProjection || ScreenCapture.isActive())
        persistBootFlag(true)
        clearAuthFailed()
        if (intent != null) restartAttempts = 0
        saveConfig(origin, userId, token)
        if (withProjection) {
          val frame = File(filesDir, ".autoai/frame.jpg")
          frame.parentFile?.mkdirs()
          if (!ScreenCapture.start(this, projCode, projData!!, frame)) {
            Log.e(TAG, "MediaProjection start failed")
          }
        } else if (!ScreenCapture.isActive()) {
          Log.w(TAG, "no MediaProjection; screencap as app UID usually fails")
        }
        // 录屏补授权会再进一次 onStartCommand：进程已在则只挂投影，避免 ETXTBSY 抽死二进制。
        if (process?.isAlive == true) {
          Log.i(TAG, "runtime already running; keep online")
          ensureWatchdog()
        } else {
          startRuntime()
        }
        scheduleKeepAlive(this)
        return START_STICKY
      }
    }
  }

  override fun onDestroy() {
    val shouldRelive = isEnabled(this) && !isAuthFailed(this)
    if (active === this) active = null
    stopRuntime(clearBoot = false)
    ScreenCapture.stop()
    if (shouldRelive) {
      // 被系统 idle / 内存压力干掉后，延时再拉起（不等开机广播）。
      scheduleRestart(this, RESTART_AFTER_DESTROY_MS)
    } else {
      cancelScheduled(this)
    }
    super.onDestroy()
  }

  private fun startAsForeground(withProjection: Boolean) {
    val notification = buildNotification()
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
      var type = ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
      // targetSdk 34+：拿 MediaProjection 前必须已是 mediaProjection 类型前台服务。
      if (withProjection) {
        type = type or ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION
      }
      startForeground(NOTIFICATION_ID, notification, type)
    } else {
      startForeground(NOTIFICATION_ID, notification)
    }
  }

  private fun saveConfig(origin: String, userId: String, token: String) {
    val http = origin.trimEnd('/')
    val ws = http.replace(Regex("^http"), "ws") + "/ws/device?userId=" + userId
    val dir = File(filesDir, ".autoai").apply { mkdirs() }
    val cfg = JSONObject()
      .put("url", ws)
      .put("token", token)
      .put("workspaceRoot", filesDir.absolutePath)
    File(dir, "config.json").writeText(cfg.toString())
    getSharedPreferences(PREFS, MODE_PRIVATE).edit()
      .putString(KEY_ORIGIN, origin)
      .putString(KEY_USER_ID, userId)
      .putString(KEY_TOKEN, token)
      .apply()
  }

  private fun extractBinary(): File {
    val binDir = File(filesDir, "bin").apply { mkdirs() }
    val out = File(binDir, "autoai-runtime")
    val tmp = File(binDir, "autoai-runtime.new")
    assets.open("autoai-runtime").use { input ->
      FileOutputStream(tmp).use { output -> input.copyTo(output) }
    }
    tmp.setExecutable(true, false)
    if (out.exists() && !out.delete()) {
      // 仍被占用时保留旧文件启动；下次停干净再覆盖。
      if (tmp.renameTo(File(binDir, "autoai-runtime.${System.currentTimeMillis()}"))) {
        Log.w(TAG, "could not replace running binary; using existing")
      }
      return out
    }
    if (!tmp.renameTo(out)) {
      tmp.copyTo(out, overwrite = true)
      tmp.delete()
      out.setExecutable(true, false)
    }
    return out
  }

  private fun startRuntime() {
    stopRuntimeProcess(clearWatch = false)
    val out = try {
      extractBinary()
    } catch (e: Exception) {
      Log.e(TAG, "extract runtime failed", e)
      return
    }
    if (!out.exists() || out.length() == 0L) {
      Log.e(TAG, "runtime binary missing after extract")
      return
    }
    val cfg = File(filesDir, ".autoai/config.json").absolutePath
    val frame = File(filesDir, ".autoai/frame.jpg").absolutePath
    val log = File(filesDir, ".autoai/runtime.log")
    logMarkAtStart = if (log.exists()) log.length() else 0L
    val pb = ProcessBuilder(out.absolutePath)
      .directory(filesDir)
      .redirectErrorStream(true)
      .redirectOutput(ProcessBuilder.Redirect.appendTo(log))
    val inputQueue = File(filesDir, ".autoai/input.queue")
    inputQueue.parentFile?.mkdirs()
    if (!inputQueue.exists()) inputQueue.writeText("")
    pb.environment()["AUTOAI_CONFIG"] = cfg
    pb.environment()["HOME"] = filesDir.absolutePath
    pb.environment()["AUTOAI_FRAME_JPEG"] = frame
    pb.environment()["AUTOAI_INPUT_QUEUE"] = inputQueue.absolutePath
    try {
      process = pb.start()
      processStartedAt = System.currentTimeMillis()
      Log.i(TAG, "runtime started frame=$frame input=${inputQueue.absolutePath}")
      mirrorLogToLogcat(log)
      ensureWatchdog()
    } catch (e: Exception) {
      Log.e(TAG, "start runtime failed", e)
    }
  }

  private fun ensureWatchdog() {
    if (watchThread?.isAlive == true) {
      keepWatching.set(true)
      return
    }
    keepWatching.set(true)
    watchThread = Thread({
      while (keepWatching.get()) {
        val p = process
        if (p == null) {
          Thread.sleep(500)
          continue
        }
        val code = try {
          p.waitFor()
        } catch (_: InterruptedException) {
          return@Thread
        }
        if (!keepWatching.get()) return@Thread
        process = null
        Log.w(TAG, "runtime exited code=$code")
        if (recentAuthReject()) {
          Log.e(TAG, "runtime auth rejected; stop auto-restart")
          markAuthFailed()
          cancelScheduled(this@RuntimeForegroundService)
          return@Thread
        }
        if (System.currentTimeMillis() - processStartedAt > STABLE_MS) {
          restartAttempts = 0
        }
        restartAttempts += 1
        if (restartAttempts > MAX_RESTART_ATTEMPTS) {
          Log.e(TAG, "runtime restart budget exhausted; schedule later")
          // Phantom/OOM 杀子进程耗尽预算后，交给 Alarm 隔一段时间再试。
          scheduleRestart(this@RuntimeForegroundService, RESTART_AFTER_BUDGET_MS)
          return@Thread
        }
        val delayMs = (1000L * restartAttempts).coerceAtMost(5000L)
        Thread.sleep(delayMs)
        if (!keepWatching.get()) return@Thread
        Log.i(TAG, "restarting runtime attempt=$restartAttempts")
        startRuntime()
      }
    }, "autoai-runtime-watch").apply { isDaemon = true; start() }
  }

  private fun mirrorLogToLogcat(log: File) {
    logThread?.interrupt()
    logThread = Thread({
      try {
        var pos = if (log.exists()) log.length() else 0L
        while (!Thread.currentThread().isInterrupted && process != null) {
          if (log.exists() && log.length() > pos) {
            log.inputStream().use { input ->
              input.skip(pos)
              val chunk = input.readBytes()
              pos += chunk.size
              for (line in chunk.toString(Charsets.UTF_8).lineSequence()) {
                if (line.isNotBlank()) Log.i(TAG, "runtime| $line")
              }
            }
          }
          Thread.sleep(500)
        }
      } catch (_: InterruptedException) {
      } catch (e: Exception) {
        Log.w(TAG, "mirror log stopped", e)
      }
    }, "autoai-runtime-log").apply { isDaemon = true; start() }
  }

  private fun recentAuthReject(): Boolean {
    val log = File(filesDir, ".autoai/runtime.log")
    if (!log.exists()) return false
    return try {
      log.inputStream().use { input ->
        input.skip(logMarkAtStart.coerceAtLeast(0L))
        val chunk = input.readBytes().toString(Charsets.UTF_8)
        val lower = chunk.lowercase()
        lower.contains("http error: 401") ||
          lower.contains("401 unauthorized") ||
          lower.contains("device token revoked") ||
          lower.contains("invalid runtime token")
      }
    } catch (_: Exception) {
      false
    }
  }

  private fun stopRuntime(clearBoot: Boolean) {
    keepWatching.set(false)
    watchThread?.interrupt()
    watchThread = null
    stopRuntimeProcess(clearWatch = true)
    restartAttempts = 0
    if (clearBoot) {
      persistBootFlag(false)
      clearAuthFailed()
    }
  }

  private fun stopRuntimeProcess(clearWatch: Boolean) {
    if (clearWatch) {
      keepWatching.set(false)
      watchThread?.interrupt()
      watchThread = null
    }
    logThread?.interrupt()
    logThread = null
    val running = process
    process = null
    try {
      running?.destroy()
      running?.waitFor(2, TimeUnit.SECONDS)
    } catch (_: Exception) {
    }
    try {
      Runtime.getRuntime().exec(arrayOf("pkill", "-f", "bin/autoai-runtime")).waitFor()
      Thread.sleep(200)
    } catch (_: Exception) {
    }
  }

  private fun persistBootFlag(on: Boolean) {
    getSharedPreferences(PREFS, MODE_PRIVATE).edit().putBoolean(KEY_ENABLED, on).apply()
    if (!on) cancelScheduled(this)
  }

  private fun markAuthFailed() {
    getSharedPreferences(PREFS, MODE_PRIVATE).edit().putBoolean(KEY_AUTH_FAILED, true).apply()
  }

  private fun clearAuthFailed() {
    getSharedPreferences(PREFS, MODE_PRIVATE).edit().putBoolean(KEY_AUTH_FAILED, false).apply()
  }

  private fun buildNotification(): Notification {
    val channelId = "autoai_runtime"
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
      val mgr = getSystemService(NotificationManager::class.java)
      mgr.createNotificationChannel(
        NotificationChannel(channelId, "AutoAI Runtime", NotificationManager.IMPORTANCE_LOW),
      )
    }
    val launch = PendingIntent.getActivity(
      this,
      0,
      Intent(this, MainActivity::class.java),
      PendingIntent.FLAG_IMMUTABLE,
    )
    val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
      Notification.Builder(this, channelId)
    } else {
      @Suppress("DEPRECATION")
      Notification.Builder(this)
    }
    return builder
      .setContentTitle("AutoAI 远控")
      .setContentText("本机 runtime 在线")
      .setSmallIcon(R.drawable.ic_stat_autoai)
      .setContentIntent(launch)
      .setOngoing(true)
      .build()
  }

  companion object {
    private const val TAG = "AutoAIRuntime"
    private const val NOTIFICATION_ID = 4201
    private const val MAX_RESTART_ATTEMPTS = 8
    private const val STABLE_MS = 60_000L
    private const val RESTART_AFTER_DESTROY_MS = 15_000L
    private const val RESTART_AFTER_BUDGET_MS = 60_000L
    private const val KEEPALIVE_MS = 15 * 60_000L
    private const val REQ_RESTART = 4202
    private const val REQ_KEEPALIVE = 4203
    @Volatile private var active: RuntimeForegroundService? = null
    const val PREFS = "autoai_runtime"
    const val KEY_ENABLED = "enabled"
    const val KEY_ORIGIN = "origin"
    const val KEY_USER_ID = "userId"
    const val KEY_TOKEN = "token"
    const val KEY_AUTH_FAILED = "authFailed"
    const val ACTION_STOP = "dev.autoai.runtime.STOP"
    const val EXTRA_ORIGIN = "origin"
    const val EXTRA_USER_ID = "userId"
    const val EXTRA_TOKEN = "token"
    const val EXTRA_PROJ_CODE = "projCode"
    const val EXTRA_PROJ_DATA = "projData"

    private fun restartPending(context: Context, requestCode: Int): PendingIntent {
      val intent = Intent(context, BootReceiver::class.java).setAction(BootReceiver.ACTION_RESTART_RUNTIME)
      val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
      return PendingIntent.getBroadcast(context, requestCode, intent, flags)
    }

    /** 服务被毁后短延迟再起，躲开当时的 mem-pressure / app-idle 窗口。 */
    fun scheduleRestart(context: Context, delayMs: Long) {
      val am = context.getSystemService(AlarmManager::class.java) ?: return
      val pi = restartPending(context, REQ_RESTART)
      val at = SystemClock.elapsedRealtime() + delayMs.coerceAtLeast(3_000L)
      try {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
          am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pi)
        } else {
          @Suppress("DEPRECATION")
          am.set(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pi)
        }
        Log.i(TAG, "scheduled restart in ${delayMs}ms")
      } catch (e: Exception) {
        Log.w(TAG, "schedule restart failed", e)
      }
    }

    /** 周期性探活：若服务没了而 enabled，BootReceiver 会再拉起。 */
    fun scheduleKeepAlive(context: Context) {
      val am = context.getSystemService(AlarmManager::class.java) ?: return
      val pi = restartPending(context, REQ_KEEPALIVE)
      val at = SystemClock.elapsedRealtime() + KEEPALIVE_MS
      try {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
          am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pi)
        } else {
          @Suppress("DEPRECATION")
          am.set(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pi)
        }
      } catch (e: Exception) {
        Log.w(TAG, "schedule keepalive failed", e)
      }
    }

    fun cancelScheduled(context: Context) {
      val am = context.getSystemService(AlarmManager::class.java) ?: return
      am.cancel(restartPending(context, REQ_RESTART))
      am.cancel(restartPending(context, REQ_KEEPALIVE))
    }

    /**
     * Flutter 开远控：先拉起 runtime 连网关上线，再弹录屏授权补画面。
     * 录屏被拒或跳去无障碍设置时，设备仍然在线。
     */
    fun start(context: Context, origin: String, userId: String, token: String) {
      startWithoutProjection(context, origin, userId, token)
      ProjectionPermissionActivity.open(context, origin, userId, token)
    }

    /** 开机恢复：无法弹录屏授权，先连上网关；用户再次开远控时补投影。 */
    fun startWithoutProjection(context: Context, origin: String, userId: String, token: String) {
      val i = Intent(context, RuntimeForegroundService::class.java).apply {
        putExtra(EXTRA_ORIGIN, origin)
        putExtra(EXTRA_USER_ID, userId)
        putExtra(EXTRA_TOKEN, token)
      }
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
        context.startForegroundService(i)
      } else {
        context.startService(i)
      }
    }

    fun startWithProjection(
      context: Context,
      origin: String,
      userId: String,
      token: String,
      resultCode: Int,
      data: Intent,
    ) {
      val i = Intent(context, RuntimeForegroundService::class.java).apply {
        putExtra(EXTRA_ORIGIN, origin)
        putExtra(EXTRA_USER_ID, userId)
        putExtra(EXTRA_TOKEN, token)
        putExtra(EXTRA_PROJ_CODE, resultCode)
        putExtra(EXTRA_PROJ_DATA, data)
      }
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
        context.startForegroundService(i)
      } else {
        context.startService(i)
      }
    }

    fun stop(context: Context) {
      val i = Intent(context, RuntimeForegroundService::class.java).apply { action = ACTION_STOP }
      context.startService(i)
    }

    fun isEnabled(context: Context): Boolean =
      context.getSharedPreferences(PREFS, MODE_PRIVATE).getBoolean(KEY_ENABLED, false)

    fun isAuthFailed(context: Context): Boolean =
      context.getSharedPreferences(PREFS, MODE_PRIVATE).getBoolean(KEY_AUTH_FAILED, false)

    /** running / stopped / dead / token_rejected */
    fun status(context: Context): String {
      if (isAuthFailed(context)) return "token_rejected"
      if (!isEnabled(context)) return "stopped"
      return if (active?.process?.isAlive == true) "running" else "dead"
    }
  }
}
