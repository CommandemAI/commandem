# The TLS provider calls these interface methods on the pinned trust manager.
# The rest of the HTTP client is statically called and can shrink normally.
-keepclassmembers,allowoptimization class app.commandem.android.data.PinnedTrustManager {
    public void checkClientTrusted(java.security.cert.X509Certificate[], java.lang.String);
    public void checkServerTrusted(java.security.cert.X509Certificate[], java.lang.String);
    public java.security.cert.X509Certificate[] getAcceptedIssuers();
}

# Kotlin serialization ships consumer rules for its runtime. Keep only the
# generated wire models' serializer entry points; their fields can obfuscate.
-keepclassmembers,allowoptimization class app.commandem.android.contract.**$Companion {
    kotlinx.serialization.KSerializer serializer(...);
}

# Both the platform intent and QR scanner feed this parser. Keep its entry
# point without keeping the whole pairing or scanner implementation.
-keepclassmembers,allowoptimization,allowobfuscation class app.commandem.android.data.PairingPayload$Companion {
    app.commandem.android.data.PairingPayload parse(java.lang.String);
}

# Android creates MainActivity from the manifest. This is the Compose root
# and the deep-link lifecycle boundary. Compose library rules are inherited.
-keep,allowoptimization class app.commandem.android.MainActivity {
    public <init>();
    void onCreate(android.os.Bundle);
    void onNewIntent(android.content.Intent);
}

# The Play services scanner starts its delegate by manifest activity name.
-keep,allowoptimization class com.google.mlkit.vision.codescanner.internal.GmsBarcodeScanningDelegateActivity {
    public <init>();
}
