package com.hyperlocall.hl_customer

import com.google.android.play.core.integrity.IntegrityManagerFactory
import com.google.android.play.core.integrity.IntegrityTokenRequest
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.view.WindowManager

// MainActivity hosts the Flutter app and answers the kit's "hl/integrity" channel (AppCheck): a
// Google Play Integrity statement bound to the server's one-time number. It is sent with a
// login-code request (and the pilot's daily phone check); only the server decodes and judges it.
// It also answers "hl/secure" (kit SecureScreen): FLAG_SECURE on prescription and legal-paper
// pages, so they never appear in screenshots or the recent-apps preview. And "hl/upi" (checkout):
// opens a upi://pay link in the person's UPI app *for a result*, so the app's own answer (Status,
// txnId, txnRef, ApprovalRefNo = the bank's UTR) comes back without anyone typing it. The server
// only records that answer; the shop's own check is what marks the order paid.
class MainActivity : FlutterActivity() {
    // upiResult waits for the UPI app's answer (one payment at a time).
    private var upiResult: MethodChannel.Result? = null

    // upiRequest is the request code of the UPI app activity.
    private val upiRequest = 4721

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
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "hl/upi").setMethodCallHandler { call, result ->
            if (call.method != "pay") {
                result.notImplemented()
                return@setMethodCallHandler
            }
            val link = call.argument<String>("link")
            if (link.isNullOrEmpty() || !link.startsWith("upi://pay?")) {
                result.error("bad_link", "not a UPI payment link", null)
                return@setMethodCallHandler
            }
            // An unanswered earlier payment is closed first, so each answer goes to its own request.
            upiResult?.success(mapOf("status" to "no_result"))
            upiResult = result
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(link))
            try {
                startActivityForResult(Intent.createChooser(intent, "Pay with"), upiRequest)
            } catch (e: ActivityNotFoundException) {
                upiResult = null
                result.error("no_app", "no UPI app", null)
            }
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

    // onActivityResult reads the UPI app's answer. Apps send it as one "response" string
    // ("txnId=..&responseCode=..&Status=SUCCESS&txnRef=..&ApprovalRefNo=..") or as separate extras;
    // key names differ in case between apps. No answer (back button, app closed) is "no_result".
    @Deprecated("Deprecated in Android; FlutterActivity still delivers it")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != upiRequest) {
            return
        }
        val result = upiResult ?: return
        upiResult = null
        val fields = HashMap<String, String>()
        data?.getStringExtra("response")?.split("&")?.forEach { part ->
            val i = part.indexOf('=')
            if (i > 0) {
                fields[part.substring(0, i).trim().lowercase()] = Uri.decode(part.substring(i + 1).trim())
            }
        }
        data?.extras?.keySet()?.forEach { key ->
            val v = data.extras?.get(key)
            if (v is String && key.lowercase() != "response") {
                fields.putIfAbsent(key.lowercase(), v)
            }
        }
        val raw = (fields["status"] ?: "").uppercase()
        val status = when {
            fields.isEmpty() -> "no_result"
            raw == "SUCCESS" || raw == "SUCCEEDED" -> "success"
            raw == "SUBMITTED" || raw == "PENDING" -> "submitted"
            raw.startsWith("FAIL") -> "failure"
            else -> "no_result"
        }
        result.success(mapOf(
            "status" to status,
            "txn_id" to (fields["txnid"] ?: ""),
            "txn_ref" to (fields["txnref"] ?: ""),
            "utr" to (fields["approvalrefno"] ?: fields["approvalref"] ?: fields["utr"] ?: ""),
            "response_code" to (fields["responsecode"] ?: "")
        ))
    }
}
