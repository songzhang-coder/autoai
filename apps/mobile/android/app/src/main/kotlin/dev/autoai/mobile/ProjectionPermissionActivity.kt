package dev.autoai.mobile

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.media.projection.MediaProjectionManager
import android.os.Bundle
import android.util.Log

/**
 * 弹出系统「开始录制/投射」授权；通过后把结果交给 [RuntimeForegroundService] 起截屏 + runtime。
 */
class ProjectionPermissionActivity : Activity() {
  override fun onCreate(savedInstanceState: Bundle?) {
    super.onCreate(savedInstanceState)
    val mgr = getSystemService(MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
    @Suppress("DEPRECATION")
    startActivityForResult(mgr.createScreenCaptureIntent(), REQ)
  }

  @Deprecated("Deprecated in Java")
  override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
    super.onActivityResult(requestCode, resultCode, data)
    if (requestCode != REQ) {
      finish()
      return
    }
    if (resultCode != RESULT_OK || data == null) {
      Log.e(TAG, "screen capture permission denied")
      finish()
      return
    }
    val origin = intent.getStringExtra(RuntimeForegroundService.EXTRA_ORIGIN).orEmpty()
    val userId = intent.getStringExtra(RuntimeForegroundService.EXTRA_USER_ID).orEmpty()
    val token = intent.getStringExtra(RuntimeForegroundService.EXTRA_TOKEN).orEmpty()
    RuntimeForegroundService.startWithProjection(this, origin, userId, token, resultCode, data)
    finish()
  }

  companion object {
    private const val TAG = "AutoAIProjection"
    private const val REQ = 4401

    fun open(context: Context, origin: String, userId: String, token: String) {
      val i = Intent(context, ProjectionPermissionActivity::class.java).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        putExtra(RuntimeForegroundService.EXTRA_ORIGIN, origin)
        putExtra(RuntimeForegroundService.EXTRA_USER_ID, userId)
        putExtra(RuntimeForegroundService.EXTRA_TOKEN, token)
      }
      context.startActivity(i)
    }
  }
}
