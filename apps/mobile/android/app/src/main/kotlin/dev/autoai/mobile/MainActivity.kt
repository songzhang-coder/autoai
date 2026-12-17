package dev.autoai.mobile

import android.content.Intent
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
  override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
    super.configureFlutterEngine(flutterEngine)
    MethodChannel(flutterEngine.dartExecutor.binaryMessenger, RUNTIME_CHANNEL).setMethodCallHandler { call, result ->
      when (call.method) {
        "start" -> {
          val origin = call.argument<String>("origin").orEmpty()
          val userId = call.argument<String>("userId").orEmpty()
          val token = call.argument<String>("token").orEmpty()
          if (origin.isBlank() || userId.isBlank() || token.isBlank()) {
            result.error("bad_args", "origin/userId/token required", null)
            return@setMethodCallHandler
          }
          RuntimeForegroundService.start(this, origin, userId, token)
          result.success("started")
        }
        "stop" -> {
          RuntimeForegroundService.stop(this)
          result.success(null)
        }
        "status" -> {
          result.success(RuntimeForegroundService.status(this))
        }
        "ensureInput" -> {
          if (!RemoteInputService.isEnabled(this)) {
            RemoteInputService.openSettings(this)
          }
          result.success(null)
        }
        else -> result.notImplemented()
      }
    }
    MethodChannel(flutterEngine.dartExecutor.binaryMessenger, AUTH_CHANNEL).setMethodCallHandler { call, result ->
      when (call.method) {
        "openVerify" -> {
          val url = call.argument<String>("url").orEmpty().trim()
          if (url.isEmpty()) {
            result.error("bad_args", "url required", null)
            return@setMethodCallHandler
          }
          startActivity(
            Intent(this, GatewayAuthActivity::class.java).putExtra(GatewayAuthActivity.EXTRA_URL, url),
          )
          result.success(null)
        }
        else -> result.notImplemented()
      }
    }
  }

  companion object {
    private const val RUNTIME_CHANNEL = "autoai/runtime"
    private const val AUTH_CHANNEL = "autoai/auth"
  }
}
