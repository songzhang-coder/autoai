package dev.autoai.mobile

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Context
import android.content.Intent
import android.graphics.Path
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.text.TextUtils
import android.util.Log
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import org.json.JSONObject
import java.io.File
import java.io.RandomAccessFile

/**
 * 无障碍键鼠：读 `files/.autoai/input.queue` 行协议（runtime 写入），派发手势。
 * 行格式 JSON：tap/swipe/key/text。
 */
class RemoteInputService : AccessibilityService() {
  private val handler = Handler(Looper.getMainLooper())
  private var poll: Runnable? = null
  private var readPos = 0L

  override fun onServiceConnected() {
    super.onServiceConnected()
    Log.i(TAG, "accessibility connected")
    val queue = queueFile(this)
    queue.parentFile?.mkdirs()
    if (!queue.exists()) queue.writeText("")
    readPos = queue.length()
    readyFile(this).writeText("1")
    val r = object : Runnable {
      override fun run() {
        drain(queue)
        handler.postDelayed(this, 40)
      }
    }
    poll = r
    handler.post(r)
  }

  override fun onAccessibilityEvent(event: AccessibilityEvent?) {}

  override fun onInterrupt() {}

  override fun onDestroy() {
    poll?.let { handler.removeCallbacks(it) }
    poll = null
    readyFile(this).delete()
    super.onDestroy()
  }

  private fun drain(queue: File) {
    if (!queue.exists()) return
    val len = queue.length()
    if (len < readPos) readPos = 0
    if (len == readPos) return
    try {
      RandomAccessFile(queue, "r").use { raf ->
        raf.seek(readPos)
        while (true) {
          val line = raf.readLine() ?: break
          readPos = raf.filePointer
          handleLine(line.trim())
        }
      }
    } catch (e: Exception) {
      Log.w(TAG, "drain failed", e)
    }
  }

  private fun handleLine(line: String) {
    if (line.isEmpty()) return
    try {
      val obj = JSONObject(line)
      when (obj.optString("op")) {
        "tap" -> tap(obj.getDouble("x").toFloat(), obj.getDouble("y").toFloat())
        "swipe" -> swipe(
          obj.getDouble("x0").toFloat(),
          obj.getDouble("y0").toFloat(),
          obj.getDouble("x1").toFloat(),
          obj.getDouble("y1").toFloat(),
          obj.optLong("ms", 120L).coerceIn(30L, 2000L),
        )
        "key" -> key(obj.optInt("code", -1))
        "text" -> typeText(obj.optString("t"))
        else -> Log.w(TAG, "unknown op: $line")
      }
    } catch (e: Exception) {
      Log.w(TAG, "bad input line: $line", e)
    }
  }

  private fun tap(x: Float, y: Float) {
    val path = Path().apply { moveTo(x, y) }
    val stroke = GestureDescription.StrokeDescription(path, 0, 50)
    dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
  }

  private fun swipe(x0: Float, y0: Float, x1: Float, y1: Float, ms: Long) {
    val path = Path().apply {
      moveTo(x0, y0)
      lineTo(x1, y1)
    }
    val stroke = GestureDescription.StrokeDescription(path, 0, ms)
    dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
  }

  private fun key(code: Int) {
    val ok = when (code) {
      // BACK / ESC（远控「返回」偶发打成 Escape）
      4, 111 -> performGlobalAction(GLOBAL_ACTION_BACK)
      3 -> performGlobalAction(GLOBAL_ACTION_HOME)
      187 -> performGlobalAction(GLOBAL_ACTION_RECENTS)
      else -> {
        Log.w(TAG, "key $code not mapped to global action")
        false
      }
    }
    Log.i(TAG, "key $code -> $ok")
  }

  private fun typeText(text: String) {
    if (text.isEmpty()) return
    val root = rootInActiveWindow ?: return
    val focus = root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: root.findFocus(AccessibilityNodeInfo.FOCUS_ACCESSIBILITY)
    if (focus != null && focus.isEditable) {
      val args = android.os.Bundle()
      args.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text)
      focus.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
    }
  }

  companion object {
    private const val TAG = "AutoAIInput"
    const val ACTION = "dev.autoai.REMOTE_INPUT"

    fun queueFile(context: Context): File =
      File(context.filesDir, ".autoai/input.queue")

    fun readyFile(context: Context): File =
      File(context.filesDir, ".autoai/input.ready")

    fun isEnabled(context: Context): Boolean {
      val expected = componentName(context)
      val enabled = Settings.Secure.getString(
        context.contentResolver,
        Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES,
      ) ?: return false
      val splitter = TextUtils.SimpleStringSplitter(':')
      splitter.setString(enabled)
      while (splitter.hasNext()) {
        if (splitter.next().equals(expected, ignoreCase = true)) return true
      }
      return false
    }

    fun componentName(context: Context): String =
      "${context.packageName}/${RemoteInputService::class.java.name}"

    fun openSettings(context: Context) {
      context.startActivity(
        Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
      )
    }
  }
}
