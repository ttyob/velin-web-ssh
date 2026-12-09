-keep class com.termux.terminal.** { *; }
-keep class com.termux.view.** { *; }

# Keep kotlinx.serialization generated serializers and @Serializable models.
-keepattributes *Annotation*, InnerClasses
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


