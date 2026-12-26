package com.dejveko.byokkeychain

import android.annotation.SuppressLint
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.WindowInsetsControllerCompat
import java.io.BufferedReader
import java.io.File
import java.io.InputStreamReader
import kotlin.concurrent.thread

class MainActivity : AppCompatActivity() {

    private lateinit var webView: WebView
    private var serverProcess: Process? = null
    private var fileUploadCallback: ValueCallback<Array<Uri>>? = null

    private val fileChooserLauncher =
        registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
            val cb = fileUploadCallback
            fileUploadCallback = null
            if (cb == null) return@registerForActivityResult

            if (result.resultCode != RESULT_OK || result.data == null) {
                cb.onReceiveValue(null)
                return@registerForActivityResult
            }

            val data = result.data!!
            val clip = data.clipData
            if (clip != null && clip.itemCount > 0) {
                val uris = Array(clip.itemCount) { i -> clip.getItemAt(i).uri }
                cb.onReceiveValue(uris)
            } else if (data.data != null) {
                cb.onReceiveValue(arrayOf(data.data!!))
            } else {
                cb.onReceiveValue(null)
            }
        }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        webView = WebView(this)
        webView.setBackgroundColor(Color.parseColor("#0D0F14"))
        setContentView(webView)

        webView.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = true
            databaseEnabled = true
            useWideViewPort = true
            loadWithOverviewMode = true
        }

        webView.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(
                view: WebView?,
                request: WebResourceRequest?
            ): Boolean {
                val uri = request?.url ?: return false
                val host = uri.host ?: ""
                if (host == "127.0.0.1" || host == "localhost") {
                    return false
                }
                if (uri.scheme == "http" || uri.scheme == "https") {
                    try {
                        startActivity(Intent(Intent.ACTION_VIEW, uri))
                    } catch (_: Exception) {
                    }
                    return true
                }
                return false
            }
        }

        webView.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(
                webView: WebView?,
                filePathCallback: ValueCallback<Array<Uri>>?,
                fileChooserParams: FileChooserParams?
            ): Boolean {
                fileUploadCallback?.onReceiveValue(null)
                fileUploadCallback = filePathCallback
                val intent = try {
                    fileChooserParams?.createIntent()
                } catch (_: Exception) {
                    null
                } ?: Intent(Intent.ACTION_GET_CONTENT).apply {
                    addCategory(Intent.CATEGORY_OPENABLE)
                    type = "*/*"
                    putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
                }
                return try {
                    fileChooserLauncher.launch(intent)
                    true
                } catch (_: Exception) {
                    fileUploadCallback = null
                    false
                }
            }
        }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (webView.canGoBack()) {
                    webView.goBack()
                } else {
                    isEnabled = false
                    onBackPressedDispatcher.onBackPressed()
                }
            }
        })

        startGoServerAndLoad()
    }

    private fun applyBarTheme(theme: String) {
        val isLight = theme.equals("light", ignoreCase = true)
        val bgColor = Color.parseColor(if (isLight) "#F7F8FA" else "#0D0F14")
        window.statusBarColor = bgColor
        window.navigationBarColor = bgColor
        webView.setBackgroundColor(bgColor)
        val controller = WindowInsetsControllerCompat(window, window.decorView)
        controller.isAppearanceLightStatusBars = isLight
        controller.isAppearanceLightNavigationBars = isLight
    }

    private fun startGoServerAndLoad() {
        val serverBin = File(applicationInfo.nativeLibraryDir, "libbyokserver.so")
        val dataDir = File(filesDir, "byok-keychain").apply { mkdirs() }

        thread(name = "byok-server", isDaemon = true) {
            try {
                val pb = ProcessBuilder(serverBin.absolutePath)
                pb.environment()["BYOK_DATA_DIR"] = dataDir.absolutePath
                pb.environment()["HOME"] = filesDir.absolutePath
                pb.redirectErrorStream(true)

                val proc = pb.start()
                serverProcess = proc

                BufferedReader(InputStreamReader(proc.inputStream)).use { reader ->
                    var line: String?
                    while (reader.readLine().also { line = it } != null) {
                        val trimmed = line?.trim() ?: continue
                        when {
                            trimmed.startsWith("THEME ") -> {
                                val nextTheme = trimmed.removePrefix("THEME ").trim()
                                runOnUiThread { applyBarTheme(nextTheme) }
                            }
                            trimmed.startsWith("READY ") -> {
                                val url = trimmed.removePrefix("READY ").trim()
                                runOnUiThread { webView.loadUrl(url) }
                            }
                        }
                    }
                }
            } catch (e: Exception) {
                val msg = e.message ?: "Failed to start local server"
                runOnUiThread {
                    webView.loadData(
                        "<html><body style='background:#0d0f14;color:#eceff6;font-family:sans-serif;padding:24px'>" +
                            "<h3>Startup Error</h3><p>$msg</p></body></html>",
                        "text/html",
                        "utf-8"
                    )
                }
            }
        }
    }

    override fun onDestroy() {
        super.onDestroy()
        try {
            serverProcess?.destroy()
        } catch (_: Exception) {
        }
        serverProcess = null
    }
}
