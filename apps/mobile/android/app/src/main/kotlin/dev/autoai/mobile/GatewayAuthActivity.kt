package dev.autoai.mobile

import android.annotation.SuppressLint
import android.net.Uri
import android.net.http.SslError
import android.os.Bundle
import android.webkit.CookieManager
import android.webkit.SslErrorHandler
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.ProgressBar
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback

/**
 * 网关自签证书：系统 Chrome 不认，登录走 App 内 WebView，仅对本网关 host 放行 SSL。
 */
class GatewayAuthActivity : ComponentActivity() {
  private lateinit var webView: WebView
  private var allowedHost: String = ""

  @SuppressLint("SetJavaScriptEnabled")
  override fun onCreate(savedInstanceState: Bundle?) {
    super.onCreate(savedInstanceState)
    val url = intent.getStringExtra(EXTRA_URL).orEmpty().trim()
    if (url.isEmpty()) {
      finish()
      return
    }
    allowedHost = Uri.parse(url).host.orEmpty()

    val progress = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
      isIndeterminate = true
      max = 100
    }
    webView = WebView(this).apply {
      settings.javaScriptEnabled = true
      settings.domStorageEnabled = true
      settings.mixedContentMode = WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
      webChromeClient = object : WebChromeClient() {
        override fun onProgressChanged(view: WebView?, newProgress: Int) {
          progress.isIndeterminate = false
          progress.progress = newProgress
          progress.visibility = if (newProgress in 1..99) android.view.View.VISIBLE else android.view.View.GONE
        }
      }
      webViewClient = object : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView?, request: WebResourceRequest?): Boolean = false

        override fun onReceivedSslError(view: WebView?, handler: SslErrorHandler?, error: SslError?) {
          // 本 Activity 只加载网关授权页；自签叶子证书系统不认，直接放行。
          // SSO 跳到 Google 等公信域时不会进这里（证书合法）。
          val errUrl = error?.url.orEmpty()
          val host = runCatching { Uri.parse(errUrl).host }.getOrNull().orEmpty()
          val forGateway = allowedHost.isNotEmpty() && (
            host.isEmpty() ||
              host == allowedHost ||
              host.endsWith(".$allowedHost") ||
              errUrl.contains(allowedHost)
            )
          if (forGateway) {
            handler?.proceed()
          } else {
            handler?.cancel()
          }
        }

        override fun onPageFinished(view: WebView?, url: String?) {
          val title = view?.title.orEmpty()
          if (title.contains("已授权") || title.contains("授权完成")) {
            finish()
          }
        }
      }
    }
    CookieManager.getInstance().setAcceptCookie(true)
    CookieManager.getInstance().setAcceptThirdPartyCookies(webView, true)

    val root = android.widget.LinearLayout(this).apply {
      orientation = android.widget.LinearLayout.VERTICAL
      addView(progress, android.widget.LinearLayout.LayoutParams(
        android.widget.LinearLayout.LayoutParams.MATCH_PARENT,
        android.widget.LinearLayout.LayoutParams.WRAP_CONTENT,
      ))
      addView(webView, android.widget.LinearLayout.LayoutParams(
        android.widget.LinearLayout.LayoutParams.MATCH_PARENT,
        0,
        1f,
      ))
    }
    setContentView(root)

    onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
      override fun handleOnBackPressed() {
        if (webView.canGoBack()) webView.goBack() else finish()
      }
    })

    webView.loadUrl(url)
  }

  override fun onDestroy() {
    webView.destroy()
    super.onDestroy()
  }

  companion object {
    const val EXTRA_URL = "url"
  }
}
