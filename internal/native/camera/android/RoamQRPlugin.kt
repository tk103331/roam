package dev.mygo

import android.app.Activity
import com.journeyapps.barcodescanner.CaptureActivity
import com.journeyapps.barcodescanner.ScanOptions
import org.json.JSONObject

// RoamScanActivity is the CaptureActivity subclass the app manifest
// declares with fullSensor orientation and zxing_CaptureTheme, so the
// scanner follows the phone's rotation instead of the library default.
class RoamScanActivity : CaptureActivity()

// RoamQRPlugin opens zxing-android-embedded's live camera scanner. Camera
// preview and QR decoding stay in ZXing on the phone; Go receives only the
// result text.
class RoamQRPlugin : MyGoPlugin {
    private var scanning = false

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        if (method != "scan") {
            reply.failure(PluginFailure("NoMethod", method))
            return
        }
        if (scanning) {
            reply.failure(PluginFailure("Busy", "a scan is already open"))
            return
        }
        val ctx = PluginHost.context
        val prompt = args.optString("prompt").ifBlank { "Scan a Roam pairing QR code" }
        val options = ScanOptions()
            .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
            .setPrompt(prompt)
            .setBeepEnabled(false)
            .setOrientationLocked(false)
            .setCaptureActivity(RoamScanActivity::class.java)
        val intent = try {
            options.createScanIntent(ctx)
        } catch (e: Exception) {
            reply.failure(PluginFailure("Failed", e.message ?: "could not create the scanner"))
            return
        }
        scanning = true
        try {
            PluginHost.startForResult(intent) { code, data ->
                scanning = false
                if (data?.getBooleanExtra("MISSING_CAMERA_PERMISSION", false) == true) {
                    reply.failure(PluginFailure("PermissionDenied", "camera permission was denied"))
                    return@startForResult
                }
                val text = if (code == Activity.RESULT_OK) data?.getStringExtra("SCAN_RESULT") ?: "" else ""
                reply.success(JSONObject().put("text", text))
            }
        } catch (e: Exception) {
            scanning = false
            reply.failure(PluginFailure("NoCamera", e.message ?: "could not open the scanner"))
        }
    }
}
