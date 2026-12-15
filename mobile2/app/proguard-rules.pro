# R8 optimization has produced ART VerifyError failures on older OEM images
# for large Compose methods. Keep shrinking and obfuscation, but preserve the
# verifier-friendly bytecode shape for release builds.
-dontoptimize

-keep class com.termux.terminal.** { *; }
-keep class com.termux.view.** { *; }

# gomobile's generated Java facade and the embedded userspace Tailscale node.
-keep class go.** { *; }
-keep class tsnetbridge.** { *; }
-keepclasseswithmembernames,includedescriptorclasses class * {
    native <methods>;
}

# Keep kotlinx.serialization generated serializers and @Serializable models.
-keepattributes *Annotation*, InnerClasses, Signature, EnclosingMethod
-keep,includedescriptorclasses class app.jeex.terminal.core.model.** { *; }
-keep,includedescriptorclasses class app.jeex.terminal.core.net.**$$serializer { *; }
-keep,includedescriptorclasses class app.jeex.terminal.feature.ai.**$$serializer { *; }
-keepclassmembers class * {
    @kotlinx.serialization.Serializable <fields>;
}
-keepclassmembers class * {
    *** Companion;
}
-keepclasseswithmembers class * {
    public *** serializer(...);
}

# Gson + Sora Editor TextMate (TM4E) load grammar/theme JSON via reflection.
-keep class com.google.gson.** { *; }
-keep class * extends com.google.gson.TypeAdapter
-keep class * extends com.google.gson.TypeAdapterFactory
-keep class * extends com.google.gson.JsonSerializer
-keep class * extends com.google.gson.JsonDeserializer
-keepclassmembers class * {
    @com.google.gson.annotations.SerializedName <fields>;
}
-keep class io.github.rosemoe.sora.langs.textmate.** { *; }
-keep class org.eclipse.tm4e.** { *; }
# TextMate's Oniguruma backend needs its regex tables and encoding classes at
# runtime. R8 can otherwise replace QuantifierNode's enum-table initializer
# with a throw, causing ExceptionInInitializerError when the editor opens.
-keep class org.joni.** { *; }
-keep class org.jcodings.** { *; }
-keep class io.github.rosemoe.sora.event.** { *; }
-dontwarn org.eclipse.tm4e.**
-dontwarn org.jcodings.**
-dontwarn org.joni.**

# OkHttp / Tink optional platform classes.
-dontwarn org.bouncycastle.**
-dontwarn org.conscrypt.**
-dontwarn org.openjsse.**
-dontwarn javax.annotation.**
-dontwarn com.google.errorprone.annotations.**

# Markwon ships SVG and GIF media decoders alongside the base image module.
# Those two require optional dependencies we do not bundle, so the decoders are
# never registered or loaded; R8 only needs to stop warning about their types.
-dontwarn com.caverock.androidsvg.**
-dontwarn pl.droidsonroids.gif.**


