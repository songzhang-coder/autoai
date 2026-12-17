package dev.autoai.mobile

import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.PixelFormat
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.ImageReader
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Handler
import android.os.HandlerThread
import android.util.DisplayMetrics
import android.util.Log
import android.view.WindowManager
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean

/**
 * MediaProjection 截屏：把最新 JPEG 写到 [frameFile]，runtime 经 AUTOAI_FRAME_JPEG 读取。
 */
object ScreenCapture {
  private const val TAG = "AutoAIScreen"
  private var projection: MediaProjection? = null
  private var virtualDisplay: VirtualDisplay? = null
  private var reader: ImageReader? = null
  private var thread: HandlerThread? = null
  private val running = AtomicBoolean(false)
  @Volatile private var frameFile: File? = null
  @Volatile var width: Int = 0
    private set
  @Volatile var height: Int = 0
    private set

  fun isActive(): Boolean = running.get() && projection != null

  fun start(context: Context, resultCode: Int, data: Intent, outFile: File): Boolean {
    stop()
    frameFile = outFile
    val mgr = context.getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
    val proj = try {
      mgr.getMediaProjection(resultCode, data)
    } catch (e: Exception) {
      Log.e(TAG, "getMediaProjection failed", e)
      return false
    } ?: return false
    projection = proj
    proj.registerCallback(object : MediaProjection.Callback() {
      override fun onStop() {
        Log.i(TAG, "projection stopped")
        stop()
      }
    }, null)

    val (w, h, dpi) = displayMetrics(context)
    width = w
    height = h
    val ht = HandlerThread("autoai-screencap").also { it.start(); thread = it }
    val handler = Handler(ht.looper)
    val ir = ImageReader.newInstance(w, h, PixelFormat.RGBA_8888, 2)
    reader = ir
    ir.setOnImageAvailableListener({ r ->
      val image = r.acquireLatestImage() ?: return@setOnImageAvailableListener
      try {
        val plane = image.planes[0]
        val buf = plane.buffer
        val pixelStride = plane.pixelStride
        val rowStride = plane.rowStride
        val rowPadding = rowStride - pixelStride * w
        val bmp = Bitmap.createBitmap(w + rowPadding / pixelStride, h, Bitmap.Config.ARGB_8888)
        bmp.copyPixelsFromBuffer(buf)
        val cropped = if (bmp.width == w) bmp else Bitmap.createBitmap(bmp, 0, 0, w, h)
        val baos = ByteArrayOutputStream()
        cropped.compress(Bitmap.CompressFormat.JPEG, 70, baos)
        if (cropped !== bmp) cropped.recycle()
        bmp.recycle()
        val bytes = baos.toByteArray()
        val target = frameFile ?: return@setOnImageAvailableListener
        val tmp = File(target.absolutePath + ".tmp")
        tmp.writeBytes(bytes)
        if (!tmp.renameTo(target)) {
          target.writeBytes(bytes)
          tmp.delete()
        }
      } catch (e: Exception) {
        Log.w(TAG, "frame encode failed", e)
      } finally {
        image.close()
      }
    }, handler)

    virtualDisplay = proj.createVirtualDisplay(
      "autoai-rc",
      w,
      h,
      dpi,
      DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,
      ir.surface,
      null,
      handler,
    )
    running.set(true)
    Log.i(TAG, "capture started ${w}x$h -> ${outFile.absolutePath}")
    return true
  }

  fun stop() {
    running.set(false)
    try {
      virtualDisplay?.release()
    } catch (_: Exception) {
    }
    virtualDisplay = null
    try {
      reader?.close()
    } catch (_: Exception) {
    }
    reader = null
    try {
      projection?.stop()
    } catch (_: Exception) {
    }
    projection = null
    try {
      thread?.quitSafely()
    } catch (_: Exception) {
    }
    thread = null
  }

  private fun displayMetrics(context: Context): Triple<Int, Int, Int> {
    val wm = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
    val metrics = DisplayMetrics()
    @Suppress("DEPRECATION")
    wm.defaultDisplay.getRealMetrics(metrics)
    val w = metrics.widthPixels.coerceAtLeast(1)
    val h = metrics.heightPixels.coerceAtLeast(1)
    val dpi = if (metrics.densityDpi > 0) metrics.densityDpi else DisplayMetrics.DENSITY_DEFAULT
    return Triple(w, h, dpi)
  }
}
