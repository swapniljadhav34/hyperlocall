package com.hyperlocall.hl_customer

import com.google.android.play.core.integrity.IntegrityManagerFactory
import com.google.android.play.core.integrity.IntegrityTokenRequest
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import android.view.WindowManager

// MainActivity hosts the Flutter app and answers the kit's "hl/integrity" channel (AppCheck): a
// Google Play Integrity statement bound to the server's one-time number. It is sent with a
// login-code request (and the pilot's daily phone check); only the server decodes and judges it.
// It also answers "hl/secure" (kit SecureScreen): FLAG_SECURE on prescription and legal-paper
// pages, so they never appear in screenshots or the recent-apps preview.
class MainActivity : FlutterActivity() {
    // configureFlutterEngine adds the channel once the Flutter engine is ready.
    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "hl/secure").setMethodCallHandler { call, result ->
            when (call.method) {
                "on" -> window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
                "off" -> window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
                else -> {
                    result.notImplemented()
                    return@setMethodCallHandler
                }
            }
            result.success(null)
        }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "hl/integrity").setMethodCallHandler { call, result ->
            if (call.method != "token") {
                result.notImplemented()
                return@setMethodCallHandler
            }
            // nonce is the server's one-time number (web-safe base64, no padding).
            val nonce = call.argument<String>("nonce")
            if (nonce.isNullOrEmpty()) {
                result.error("bad_nonce", "no one-time number", null)
                return@setMethodCallHandler
            }
            IntegrityManagerFactory.create(applicationContext)
                .requestIntegrityToken(IntegrityTokenRequest.builder().setNonce(nonce).build())
                .addOnSuccessListener { response -> result.success(response.token()) }
                // Only the kind of failure is passed on: the app then asks without a statement.
                .addOnFailureListener { e -> result.error("unavailable", e.javaClass.simpleName, null) }
        }
    }
}
