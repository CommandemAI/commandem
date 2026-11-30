package app.commandem.android.data

import android.content.Context
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine

/**
 * Reads one QR code. The setup screen depends on this interface, not on
 * Google Play services, so tests can fake the scan.
 *
 * [scan] returns the decoded text, or null when the person cancels. It
 * throws when the scanner itself is unavailable.
 */
interface PairingScanner {
    suspend fun scan(): String?
}

/**
 * Google's code scanner module (play-services-code-scanner). The scan UI
 * runs inside Google Play services, so this app needs no CAMERA permission.
 */
class GmsPairingScanner(private val context: Context) : PairingScanner {
    override suspend fun scan(): String? = suspendCancellableCoroutine { cont ->
        val options = GmsBarcodeScannerOptions.Builder()
            .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
            .enableAutoZoom()
            .build()
        GmsBarcodeScanning.getClient(context, options).startScan()
            .addOnSuccessListener { if (cont.isActive) cont.resume(it.rawValue) }
            .addOnCanceledListener { if (cont.isActive) cont.resume(null) }
            .addOnFailureListener { if (cont.isActive) cont.resumeWithException(it) }
    }
}
